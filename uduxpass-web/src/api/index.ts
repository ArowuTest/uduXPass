/**
 * API Client — ISSUE-026 fix: access token in Zustand memory only (never localStorage).
 * Refresh token is stored in HttpOnly SameSite=Strict cookie by the backend's
 * POST /v1/auth/refresh endpoint — never readable by JavaScript.
 *
 * Flow:
 *  1. Login  → backend sets refresh-token cookie (HttpOnly); browser JSON exposes only access_token
 *  2. Requests → attach access_token from Zustand store as Bearer header
 *  3. 401   → auto-call POST /v1/auth/refresh (browser sends cookie automatically)
 *           → backend rotates cookie + returns new access_token
 *  4. Logout → POST /v1/auth/logout (backend clears cookie); clear Zustand store
 */

import axios, { AxiosInstance, AxiosError, InternalAxiosRequestConfig } from "axios";
import { useAuthStore } from "@/store/auth";
import { buyerTokenActor } from "@/lib/pendingCheckout";

const API_ORIGIN = (process.env.NEXT_PUBLIC_API_URL ?? "")
  .replace(/\/(?:api\/)?v1\/?$/, "")
  .replace(/\/$/, "");
// In the browser, call the API through the frontend's OWN origin (same-origin
// "/v1/*", proxied to the backend by next.config.ts rewrites) so the HttpOnly
// refresh-token cookie is first-party and actually sent on the return from
// Paystack — a third-party cookie (frontend/API on unrelated domains) is
// blocked by browsers. On the server (SSR / build) there is no same-origin, so
// use the absolute backend origin.
const API_PREFIX = typeof window === "undefined" ? `${API_ORIGIN}/v1` : "/v1";

type Principal = "user" | "admin" | "organizer";

type RefreshWaiter = {
  resolve: (token: string) => void;
  reject: (error: unknown) => void;
};

const refreshState: Record<Principal, { active: boolean; queue: RefreshWaiter[] }> = {
  user: { active: false, queue: [] },
  admin: { active: false, queue: [] },
  organizer: { active: false, queue: [] },
};

export const api: AxiosInstance = axios.create({
  baseURL: API_PREFIX,
  withCredentials: true,
  headers: { "Content-Type": "application/json" },
  timeout: 15_000,
});

function principalForURL(url: string): Principal {
  if (url.startsWith("/admin/") || url === "/admin") return "admin";
  if (url.startsWith("/organizer/") || url === "/organizer") return "organizer";
  return "user";
}

function cookieValue(name: string): string | null {
  if (typeof document === "undefined") return null;
  const prefix = `${encodeURIComponent(name)}=`;
  for (const part of document.cookie.split(";")) {
    const trimmed = part.trim();
    if (trimmed.startsWith(prefix)) return decodeURIComponent(trimmed.slice(prefix.length));
  }
  return null;
}

function csrfTokenForPrincipal(principal: Principal): string | null {
  return cookieValue(`${principal}_csrf_token`);
}

function tokenForPrincipal(principal: Principal): string | null {
  const state = useAuthStore.getState();
  if (principal === "admin") return state.adminToken;
  if (principal === "organizer") return state.organizerToken;
  return state.accessToken;
}

function setPrincipalToken(principal: Principal, token: string): void {
  const state = useAuthStore.getState();
  if (principal === "admin") state.setAdminToken(token);
  else if (principal === "organizer") state.setOrganizerToken(token);
  else state.setAccessToken(token);
}

function clearPrincipal(principal: Principal): void {
  const state = useAuthStore.getState();
  if (principal === "admin") state.clearAdmin();
  else if (principal === "organizer") state.clearOrganizer();
  else state.clear();
}

function settleRefreshQueue(principal: Principal, token: string | null, error: unknown): void {
  const queue = refreshState[principal].queue.splice(0);
  for (const waiter of queue) token ? waiter.resolve(token) : waiter.reject(error);
}

async function refreshPrincipal(principal: Principal): Promise<string> {
  const endpoint = principal === "admin"
    ? "/admin/auth/refresh"
    : principal === "organizer"
      ? "/organizer/auth/refresh"
      : "/auth/refresh";
  const response = await axios.post(
    `${API_PREFIX}${endpoint}`,
    {},
    { withCredentials: true, headers: { "Content-Type": "application/json", ...(csrfTokenForPrincipal(principal) ? { "X-CSRF-Token": csrfTokenForPrincipal(principal)! } : {}) } },
  );
  const token: string | undefined = response.data?.data?.access_token;
  if (!token) throw new Error("refresh response did not contain an access token");
  setPrincipalToken(principal, token);
  return token;
}

api.interceptors.request.use((config: InternalAxiosRequestConfig) => {
  const principal = principalForURL(config.url ?? "");
  const token = tokenForPrincipal(principal);
  const expectedBuyer = (config as InternalAxiosRequestConfig & { expectedBuyer?: string }).expectedBuyer;
  if (expectedBuyer && (principal !== "user" || buyerTokenActor(token) !== expectedBuyer)) {
    throw new Error("RESERVATION_ACCOUNT_CHANGED");
  }
  if (token) config.headers.Authorization = `Bearer ${token}`;
  const csrfToken = csrfTokenForPrincipal(principal);
  if (csrfToken) config.headers["X-CSRF-Token"] = csrfToken;
  return config;
});

api.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const original = error.config as InternalAxiosRequestConfig & { _retry?: boolean };
    const responseData = error.response?.data as { code?: string } | undefined;
    const url = original?.url ?? "";
    const principal = principalForURL(url);
    const isLoginRequest = url.includes("/auth/login") || url.includes("/auth/email/login");
    const isRefreshRequest = url.includes("/auth/refresh");
    if (isLoginRequest || isRefreshRequest || responseData?.code === "TOTP_REQUIRED" || responseData?.code === "INVALID_TOTP") {
      return Promise.reject(error);
    }
    if (error.response?.status !== 401 || original._retry) return Promise.reject(error);

    const state = refreshState[principal];
    if (state.active) {
      return new Promise<string>((resolve, reject) => state.queue.push({ resolve, reject }))
        .then((token) => {
          original.headers.Authorization = `Bearer ${token}`;
          return api(original);
        });
    }

    original._retry = true;
    state.active = true;
    try {
      const token = await refreshPrincipal(principal);
      settleRefreshQueue(principal, token, null);
      original.headers.Authorization = `Bearer ${token}`;
      return api(original);
    } catch (refreshError) {
      settleRefreshQueue(principal, null, refreshError);
      clearPrincipal(principal);
      if (typeof window !== "undefined") {
        window.location.href = principal === "admin"
          ? "/admin/login?session=expired"
          : principal === "organizer"
            ? "/organizer/login?session=expired"
            : "/auth/login?session=expired";
      }
      return Promise.reject(refreshError);
    } finally {
      state.active = false;
    }
  },
);

/* ── Auth endpoints ─────────────────────────────────────────────────────── */
export const authApi = {
  // email/password login
  login:         (email: string, password: string) =>
    api.post("/auth/email/login", { email, password }),
  loginEmail:    (email: string, password: string) =>
    api.post("/auth/email/login", { email, password }),
  // Google Sign-In — exchange a Google ID token (credential) for our session
  google:        (credential: string) =>
    api.post("/auth/google", { credential }),
  // phone OTP flow
  sendOTP:       (phone: string) =>
    api.post("/auth/momo/initiate", { phone }),
  loginPhone:    (phone: string) =>
    api.post("/auth/momo/initiate", { phone }),
  verifyOTP:     (phone: string, otp: string) =>
    api.post("/auth/momo/verify", { phone, otp }),
  // registration – accepts object OR individual params
  register:      (firstOrObj: string | { first_name: string; last_name: string; email: string; password: string }, last?: string, email?: string, password?: string) => {
    if (typeof firstOrObj === "object") {
      return api.post("/auth/register", {
        ...firstOrObj,
        firstName: firstOrObj.first_name,
        lastName: firstOrObj.last_name,
      });
    }
    return api.post("/auth/register", { firstName: firstOrObj, lastName: last, email, password });
  },
  logout:        () =>
    api.post("/auth/logout"),
  refresh:       () =>
    api.post("/auth/refresh"),
};

/* ── Events endpoints ───────────────────────────────────────────────────── */
export const eventsApi = {
  list:   (params?: Record<string, string | number>) =>
    api.get("/events", { params }),
  get:    (slug: string) =>
    api.get(`/events/${slug}`),
  tiers:  (eventId: string) =>
    api.get(`/events/${eventId}/tiers`),
};

/* ── Orders endpoints ───────────────────────────────────────────────────── */
export const paymentsApi = {
  initiate: (data: { order_id: string; expected_payment: { currency: string; amount_minor: number }; method: "card" | "momo"; phone?: string; callback_url?: string }) =>
    api.post("/payments/initiate", {
      order_id:       data.order_id,
      expected_payment: data.expected_payment,
      payment_method: data.method === "card" ? "paystack" : "momo",
      customer_info:  data.phone ? { phone: data.phone } : {},
      callback_url:   data.callback_url,
    }),
  verify: (reference: string) =>
    api.get(`/payments/${reference}/verify`),
  // Advisory only — the discount is re-verified and applied authoritatively
  // server-side at initiate time regardless of what this reports.
  checkMomoEligibility: (eventId: string, phone: string) =>
    api.post<{ data: { eligible: boolean; discount_percent: number } }>("/payments/momo/eligibility", { event_id: eventId, phone }),
};

/* ── Waiting room (high-demand on-sales) ──────────────────────────────────── */
// The entry token (issued when the queue admits a buyer) is kept per-event in
// sessionStorage and attached to the order-create call so the backend gate accepts it.
export function getQueueToken(eventId: string): string | null {
  if (typeof window === "undefined") return null;
  return sessionStorage.getItem(`queue_token:${eventId}`);
}
export function setQueueToken(eventId: string, token: string): void {
  if (typeof window !== "undefined") sessionStorage.setItem(`queue_token:${eventId}`, token);
}

export interface QueueStatus {
  enabled: boolean;
  admitted: boolean;
  position: number;
  ahead: number;
  total: number;
  eta_seconds: number;
  token?: string;
}

export const queueApi = {
  status: (eventId: string) =>
    api.get<{ data: QueueStatus }>(`/queue/${eventId}/status`),
  join: (eventId: string) =>
    api.post<{ data: QueueStatus }>(`/queue/${eventId}/join`),
};

export const ordersApi = {
  // accepts either old { lines } format OR new { items: {tier_id, quantity}[] } format from checkout
  create: (data: {
    event_id: string;
    expected_prices?: { currency: string; unit_prices_minor: Record<string, number> };
    items?: { tier_id: string; quantity: number; beneficiaries?: { self: boolean; email?: string }[] }[];
    lines?: { ticket_tier_id: string; quantity: number; beneficiaries?: { self: boolean; email?: string }[] }[];
  }, reservation?: { key: string; actor: string }) => {
    const order_lines = data.lines ?? (data.items ?? []).map(i => ({
      ticket_tier_id: i.tier_id, quantity: i.quantity, beneficiaries: i.beneficiaries,
    }));
    // Attach the waiting-room entry token if we hold one for this event (no-op otherwise).
    const queueToken = getQueueToken(data.event_id);
    const headers = {
      ...(queueToken ? { "X-Queue-Token": queueToken } : {}),
      ...(reservation ? { "Idempotency-Key": reservation.key } : {}),
    };
    const config = { headers, expectedBuyer: reservation?.actor };
    return api.post("/orders", { event_id: data.event_id, order_lines, expected_prices: data.expected_prices }, config);
  },
  get:       (orderId: string, actor?: string) => {
    const config = { expectedBuyer: actor, headers: {} };
    return api.get(`/orders/${orderId}`, config);
  },
  getMyOrders: (cursor?: string, limit = 20) =>
    api.get("/user/orders", { params: { pagination: "cursor", limit, ...(cursor ? { cursor } : {}) } }),
  getById:   (orderId: string) =>
    api.get(`/orders/${orderId}`),
  cancel:    (orderId: string) =>
    api.post(`/orders/${orderId}/cancel`),
  // FE-013: initiatePayment removed — use paymentsApi.initiate() instead (avoids API drift)
};

/* ── Tickets endpoints ──────────────────────────────────────────────────── */
export const ticketsApi = {
  getMyTickets: (cursor?: string, limit = 100) =>
    api.get("/user/tickets", { params: { pagination: "cursor", limit, ...(cursor ? { cursor } : {}) } }),
  getById: (ticketId: string) =>
    api.get(`/user/tickets/${ticketId}`),
};

/* ── User endpoints ─────────────────────────────────────────────────────── */
export const userApi = {
  getProfile:    () =>
    api.get("/user/profile"),
  // Name-only update. Email/phone go through the OTP-verified flows below.
  updateProfile: (data: { first_name?: string; last_name?: string }) =>
    api.put("/user/profile", data),
  updatePassword: (data: { current_password: string; new_password: string; confirm_password: string }) =>
    api.put("/user/password", data),
  // OTP-verified email change
  requestEmailChange: (email: string) =>
    api.post("/user/profile/email/request", { email }),
  confirmEmailChange: (email: string, otp: string) =>
    api.post("/user/profile/email/confirm", { email, otp }),
  // OTP-verified phone change
  requestPhoneChange: (phone: string) =>
    api.post("/user/profile/phone/request", { phone }),
  confirmPhoneChange: (phone: string, otp: string) =>
    api.post("/user/profile/phone/confirm", { phone, otp }),
};

/* ── Admin endpoints ────────────────────────────────────────────────────── */
export const adminApi = {
  login:        (email: string, password: string, totp_code?: string) =>
    api.post("/admin/auth/login", { email, password, totp_code }),
  refresh:      () => api.post("/admin/auth/refresh", {}),
  logout:       () => api.post("/admin/auth/logout", {}),
  getEvents:    (params?: Record<string, string | number>) =>
    api.get("/admin/events", { params }),
  getDashboard: () =>
    api.get("/admin/analytics/dashboard"),
  getOrders:    (params?: Record<string, string | number>) =>
    api.get("/admin/orders", { params }),
  getUsers:     (params?: Record<string, string | number>) =>
    api.get("/admin/users", { params }),
  exportOrders:  (eventId?: string) =>
    api.get("/admin/export/orders",  { params: eventId ? { event_id: eventId } : {}, responseType: "blob" }),
  exportTickets: (eventId: string) =>
    api.get("/admin/export/tickets", { params: { event_id: eventId }, responseType: "blob" }),
  exportUsers:   () =>
    api.get("/admin/export/users", { responseType: "blob" }),

  // ── Scanner management (SRS FR-4.x) ─────────────────────────────────────
  // List / search scanner users
  getScannerUsers: (params?: Record<string, string | number>) =>
    api.get("/admin/scanner-users", { params }),
  // Get a single scanner user
  getScannerUser: (id: string) =>
    api.get(`/admin/scanner-users/${id}`),
  // Device-bound offline authority is separately Admin approved.
  getScannerDevices: (scannerId: string) =>
    api.get(`/admin/scanner-users/${scannerId}/devices`),
  approveScannerDevice: (scannerId: string, deviceId: string) =>
    api.post(`/admin/scanner-users/${scannerId}/devices/${deviceId}/approve`),
  revokeScannerDevice: (scannerId: string, deviceId: string) =>
    api.post(`/admin/scanner-users/${scannerId}/devices/${deviceId}/revoke`),
  // Get a scanner's ticket-validation (scan) history
  getScannerValidations: (id: string, params?: Record<string, string | number>) =>
    api.get(`/admin/scanner-users/${id}/validations`, { params }),
  // Create scanner account
  createScannerUser: (data: {
    username: string; password: string; name: string; email: string;
    role?: string; permissions?: string[]; event_ids?: string[];
  }) => api.post("/admin/scanner-users", data),
  // Update scanner account (name, status, etc.)
  updateScannerUser: (id: string, data: Partial<{
    name: string; email: string; role: string; status: string; permissions: string[];
  }>) => api.put(`/admin/scanner-users/${id}`, data),
  // Soft-delete scanner
  deleteScannerUser: (id: string) =>
    api.delete(`/admin/scanner-users/${id}`),
  // Reset scanner password (admin only)
  resetScannerPassword: (id: string, new_password: string) =>
    api.post(`/admin/scanner-users/${id}/reset-password`, { new_password }),
  // Toggle active/inactive
  updateScannerStatus: (id: string, status: "active" | "inactive" | "locked" | "suspended") =>
    api.put(`/admin/scanner-users/${id}/status`, { status }),
  // Get events assigned to scanner
  getScannerEvents: (scannerId: string) =>
    api.get(`/admin/scanner-users/${scannerId}/events`),
  // Assign event to scanner
  assignEventToScanner: (scannerId: string, event_id: string) =>
    api.post(`/admin/scanner-users/${scannerId}/events`, { event_id }),
  // Remove event assignment
  unassignEventFromScanner: (scannerId: string, eventId: string) =>
    api.delete(`/admin/scanner-users/${scannerId}/events/${eventId}`),

  // ── Complimentary (free) ticket allocation ──────────────────────────────
  // List ticket tiers for an event (admin view).
  getEventTiers: (eventId: string) =>
    api.get(`/admin/events/${eventId}/ticket-tiers`),
  // Bulk-allocate free tickets to a list of MSISDNs for a partner event.
  allocateCompTickets: (eventId: string, data: { ticket_tier_id: string; phone_numbers: string[]; note?: string }) =>
    api.post(`/admin/events/${eventId}/comp-tickets`, data),

  // ── Organizer account management (create the brand record + first login) ──
  createOrganizer: (data: { name: string; slug: string; email: string; password: string; contact_name?: string; phone?: string; website?: string; description?: string }) =>
    api.post("/admin/organizers", data),
  updateOrganizer: (id: string, data: Partial<{ name: string; email: string; phone: string; website: string; description: string }>) =>
    api.patch(`/admin/organizers/${id}`, data),
  updateOrganizerStatus: (id: string, is_active: boolean) =>
    api.patch(`/admin/organizers/${id}/status`, { is_active }),
  resetOrganizerPassword: (id: string, password: string) =>
    api.post(`/admin/organizers/${id}/reset-password`, { password }),
};

/* ── Organizer self-service portal endpoints ───────────────────────────── */
export const organizerApi = {
  login: (email: string, password: string) =>
    api.post("/organizer/auth/login", { email, password }),
  refreshToken: () =>
    api.post("/organizer/auth/refresh", {}),
  logout: () =>
    api.post("/organizer/auth/logout", {}),
  changePassword: (current_password: string, new_password: string) =>
    api.post("/organizer/auth/change-password", { current_password, new_password }),
  getProfile: () =>
    api.get("/organizer/profile"),
  getDashboard: () =>
    api.get("/organizer/dashboard"),

  getEvents: (params?: Record<string, string | number>) =>
    api.get("/organizer/events", { params }),
  getEvent: (id: string) =>
    api.get(`/organizer/events/${id}`),
  createEvent: (data: Record<string, unknown>) =>
    api.post("/organizer/events", data),
  updateEvent: (id: string, data: Record<string, unknown>) =>
    api.patch(`/organizer/events/${id}`, data),

  getEventTiers: (eventId: string) =>
    api.get(`/organizer/events/${eventId}/ticket-tiers`),
  createTicketTier: (eventId: string, data: Record<string, unknown>) =>
    api.post(`/organizer/events/${eventId}/ticket-tiers`, data),
  updateTicketTier: (eventId: string, tierId: string, data: Record<string, unknown>) =>
    api.patch(`/organizer/events/${eventId}/ticket-tiers/${tierId}`, data),
  deleteTicketTier: (eventId: string, tierId: string) =>
    api.delete(`/organizer/events/${eventId}/ticket-tiers/${tierId}`),

  getOrders: (params?: Record<string, string | number>) =>
    api.get("/organizer/orders", { params }),
};

/* ── Scanner endpoints ──────────────────────────────────────────────────── */
export const scannerApi = {
  // Authentication
  login:   (username: string, password: string) =>
    api.post("/scanner/auth/login", { username, password }),
  refresh: (refreshToken: string) =>
    api.post("/scanner/auth/refresh", null, { headers: { "X-Refresh-Token": refreshToken } }),
  logout:  () =>
    api.post("/scanner/logout"),

  // Profile
  getProfile: () =>
    api.get("/scanner/profile"),

  // Events
  getAssignedEvents: () =>
    api.get("/scanner/events"),

  // Session management (required before scanning)
  startSession: (event_id: string) =>
    api.post("/scanner/session/start", { event_id }),
  endSession: () =>
    api.post("/scanner/session/end"),
  getCurrentSession: () =>
    api.get("/scanner/session/current"),

  // Ticket validation — the critical endpoint
  // ticket_code = the RS256 JWT from the QR code
  validate: (ticket_code: string, event_id: string, notes?: string) =>
    api.post("/scanner/validate", { ticket_code, event_id, notes }),

  // Analytics
  getStats: (event_id?: string) =>
    api.get("/scanner/stats", { params: event_id ? { event_id } : {} }),
  getValidationHistory: (params?: {
    cursor?: string; pagination?: "cursor"; limit?: number;
    session_id?: string; validation_result?: string;
    date_from?: string; date_to?: string;
  }) => api.get("/scanner/validation-history", { params }),
};

export default api;
