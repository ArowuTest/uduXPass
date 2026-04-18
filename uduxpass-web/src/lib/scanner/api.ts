/**
 * Scanner API client — for uduxpass-web Next.js scanner pages
 * FE-002 fix: access token in Zustand memory; refresh token in sessionStorage
 * (sessionStorage is cleared when the tab closes — safer than localStorage)
 *
 * Token hierarchy:
 *  - Access token  → Zustand memory only (useAuthStore.scannerToken)
 *  - Refresh token → sessionStorage only (not localStorage, not accessible cross-tab)
 *  - User info     → sessionStorage only
 */
import { useAuthStore } from "@/store/auth";

const SCANNER_RTOKEN_KEY = "scanner_refresh_token";
const SCANNER_USER_KEY   = "scanner_user";

/** Get the live access token from Zustand memory */
function getToken(): string | null {
  return useAuthStore.getState().scannerToken;
}

/** Persist refresh token and user in sessionStorage (tab-scoped) */
function saveSession(accessToken: string, refreshToken: string | undefined, user: unknown) {
  useAuthStore.getState().setScannerToken(accessToken);
  if (typeof window === "undefined") return;
  if (refreshToken) sessionStorage.setItem(SCANNER_RTOKEN_KEY, refreshToken);
  if (user)         sessionStorage.setItem(SCANNER_USER_KEY,   JSON.stringify(user));
}

/** Clear all scanner session data */
function clearSession() {
  useAuthStore.getState().clearScanner();
  if (typeof window === "undefined") return;
  sessionStorage.removeItem(SCANNER_RTOKEN_KEY);
  sessionStorage.removeItem(SCANNER_USER_KEY);
}

/** Hydrate Zustand from sessionStorage on page reload */
export function hydrateScannerSession() {
  if (typeof window === "undefined") return;
  // If Zustand already has a token (same session), nothing to do
  if (useAuthStore.getState().scannerToken) return;
  // On reload the Zustand store is empty; check if sessionStorage has a refresh token
  // we can't restore the access token from sessionStorage (intentionally not stored)
  // so we just note that the session needs to be refreshed when the next API call fires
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
    const refreshToken = typeof window !== "undefined"
      ? sessionStorage.getItem(SCANNER_RTOKEN_KEY)
      : null;
    if (refreshToken) {
      try {
        const refreshRes = await fetch("/api/v1/scanner/auth/refresh", {
          method: "POST",
          headers: { "Content-Type": "application/json", "X-Refresh-Token": refreshToken },
        });
        if (refreshRes.ok) {
          const refreshData = await refreshRes.json();
          const newToken: string | undefined =
            refreshData.access_token || refreshData.data?.access_token;
          if (newToken) {
            useAuthStore.getState().setScannerToken(newToken);
            // Retry original request with new token
            const retryHeaders = { ...headers, Authorization: `Bearer ${newToken}` };
            return fetch(`/api/v1${path}`, { ...init, headers: retryHeaders });
          }
        }
      } catch { /* fall through to clear */ }
    }
    // Refresh failed or no token — clear session
    clearSession();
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
    const json: ScannerLoginResponse = await res.json();
    // FE-002: persist tokens safely
    if (json.access_token) {
      saveSession(json.access_token, json.refresh_token, json.scanner);
    }
    return json;
  },

  logout: () => {
    clearSession();
  },

  isLoggedIn: () => !!getToken(),

  getEvents: async (): Promise<ScannerEvent[]> => {
    const res = await scannerFetch("/scanner/events");
    const data = await res.json();
    const events = data?.data?.events || data?.events || [];
    return events.map((e: Record<string, unknown>) => ({
      id:         (e.event_id as string)   || (e.id as string),
      name:       (e.event_name as string) || (e.name as string),
      description:(e.description as string)|| "",
      start_time: (e.event_date as string) || (e.start_time as string),
      end_time:   (e.end_time as string)   || "",
      location:   [(e.venue_name as string), (e.venue_city as string)].filter(Boolean).join(", ") || (e.location as string) || "",
      status:     (e.status as string)     || "published",
    }));
  },

  createSession: async (data: CreateSessionRequest): Promise<ScanningSession> => {
    const res = await scannerFetch("/scanner/session/start", {
      method: "POST",
      body: JSON.stringify({
        event_id: data.event_id,
        ...(data.location && { location: data.location }),
        ...(data.notes    && { notes:    data.notes }),
      }),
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

  /** Read the cached scanner user from sessionStorage (set at login) */
  getCachedUser: (): ScannerLoginResponse["scanner"] | null => {
    if (typeof window === "undefined") return null;
    try {
      const raw = sessionStorage.getItem(SCANNER_USER_KEY);
      return raw ? JSON.parse(raw) : null;
    } catch { return null; }
  },
};
