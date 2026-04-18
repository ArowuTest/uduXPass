/**
 * Scanner API client — for uduxpass-web Next.js scanner pages
 * Mirrors uduxpass-scanner-app/src/lib/api.ts but uses fetch (no axios)
 * Tokens stored in localStorage (scanner_token) separate from admin/user tokens
 */

const SCANNER_TOKEN_KEY  = "scanner_token";
const SCANNER_RTOKEN_KEY = "scanner_refresh_token";
const SCANNER_USER_KEY   = "scanner_user";

function getToken() {
  if (typeof window === "undefined") return null;
  return localStorage.getItem(SCANNER_TOKEN_KEY);
}

async function scannerFetch(path: string, init: RequestInit = {}) {
  const token = getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(init.headers as Record<string, string> || {}),
  };
  if (token) headers["Authorization"] = `Bearer ${token}`;

  const res = await fetch(`/api/v1${path}`, { ...init, headers });

  // Attempt token refresh on 401
  if (res.status === 401) {
    const refreshToken = typeof window !== "undefined" ? localStorage.getItem(SCANNER_RTOKEN_KEY) : null;
    if (refreshToken) {
      try {
        const refreshRes = await fetch("/api/v1/scanner/auth/refresh", {
          method: "POST",
          headers: { "Content-Type": "application/json", "X-Refresh-Token": refreshToken },
        });
        if (refreshRes.ok) {
          const refreshData = await refreshRes.json();
          const newToken = refreshData.access_token || refreshData.data?.access_token;
          if (newToken) {
            localStorage.setItem(SCANNER_TOKEN_KEY, newToken);
            // Retry original request
            const retryHeaders = { ...headers, Authorization: `Bearer ${newToken}` };
            return fetch(`/api/v1${path}`, { ...init, headers: retryHeaders });
          }
        }
      } catch {}
    }
    // Clear auth on failed refresh
    if (typeof window !== "undefined") {
      localStorage.removeItem(SCANNER_TOKEN_KEY);
      localStorage.removeItem(SCANNER_RTOKEN_KEY);
      localStorage.removeItem(SCANNER_USER_KEY);
    }
  }

  return res;
}

// ─── Types ────────────────────────────────────────────────────────────────────

export interface ScannerLoginRequest { username: string; password: string }
export interface ScannerLoginResponse {
  success: boolean; access_token: string; refresh_token: string;
  scanner: { id: string; username: string; name: string; email: string; role: string; status: string };
  expires_in: number; message: string;
}

export interface ScannerEvent {
  id: string; name: string; description: string; start_time: string;
  end_time: string; location: string; status: string;
}

export interface ScanningSession {
  id: string; event_id: string; event_name?: string; scanner_id: string;
  start_time: string; end_time: string | null; scans_count: number;
  valid_scans: number; invalid_scans: number; total_revenue: number;
  is_active: boolean; status: string; location?: string; notes?: string;
  event?: ScannerEvent;
}

export interface CreateSessionRequest { event_id: string; location?: string; notes?: string }

export interface ValidateTicketRequest { ticket_code: string; event_id: string; notes?: string }
export interface ValidateTicketResponse {
  success: boolean; valid: boolean; message: string;
  ticket_id?: string; serial_number?: string; ticket_type?: string;
  holder_name?: string; validation_time: string; already_validated: boolean;
}

export interface ScannerStats {
  scanner_id: string; total_sessions: number; total_scans: number;
  valid_scans: number; invalid_scans: number; total_revenue: number;
  success_rate: number; last_active_at: string; events_assigned: number;
}

// ─── API Methods ─────────────────────────────────────────────────────────────

export const scannerApiClient = {
  login: async (data: ScannerLoginRequest): Promise<ScannerLoginResponse> => {
    const res = await fetch("/api/v1/scanner/auth/login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(data),
    });
    return res.json();
  },

  logout: () => {
    if (typeof window !== "undefined") {
      localStorage.removeItem(SCANNER_TOKEN_KEY);
      localStorage.removeItem(SCANNER_RTOKEN_KEY);
      localStorage.removeItem(SCANNER_USER_KEY);
    }
  },

  isLoggedIn: () => !!getToken(),

  getEvents: async (): Promise<ScannerEvent[]> => {
    const res = await scannerFetch("/scanner/events");
    const data = await res.json();
    const events = data?.data?.events || data?.events || [];
    return events.map((e: any) => ({
      id: e.event_id || e.id,
      name: e.event_name || e.name,
      description: e.description || "",
      start_time: e.event_date || e.start_time,
      end_time: e.end_time || "",
      location: [e.venue_name, e.venue_city].filter(Boolean).join(", ") || e.location || "",
      status: e.status || "published",
    }));
  },

  createSession: async (data: CreateSessionRequest): Promise<ScanningSession> => {
    const res = await scannerFetch("/scanner/session/start", {
      method: "POST",
      body: JSON.stringify({ event_id: data.event_id, ...(data.location && { location: data.location }), ...(data.notes && { notes: data.notes }) }),
    });
    const d = await res.json();
    return d?.data || d;
  },

  getCurrentSession: async (): Promise<ScanningSession | null> => {
    try {
      const res = await scannerFetch("/scanner/session/current");
      if (res.status === 404) return null;
      const d = await res.json();
      return d?.data || null;
    } catch { return null; }
  },

  endSession: async (): Promise<void> => {
    await scannerFetch("/scanner/session/end", { method: "POST", body: JSON.stringify({}) });
  },

  getStats: async (): Promise<ScannerStats> => {
    const res = await scannerFetch("/scanner/stats");
    const d = await res.json();
    return d?.data || d;
  },

  validateTicket: async (data: ValidateTicketRequest): Promise<ValidateTicketResponse> => {
    const res = await scannerFetch("/scanner/validate", {
      method: "POST",
      body: JSON.stringify({ ticket_code: data.ticket_code, event_id: data.event_id, notes: data.notes }),
    });
    return res.json();
  },
};
