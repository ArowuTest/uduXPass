/**
 * adminFetch — thin wrapper around fetch() that automatically injects the
 * admin Bearer token from Zustand memory store (FE-014).
 *
 * Usage (identical to native fetch):
 *   const res = await adminFetch("/api/v1/admin/events");
 *   const res = await adminFetch("/api/v1/admin/settings", { method: "PUT", body: JSON.stringify(data) });
 *
 * Fix #8: Falls back to admin_access_token cookie for page-reload persistence.
 * All admin auth state is now consolidated to a single mechanism (cookie + Zustand memory).
 * sessionStorage and localStorage are no longer used for admin auth.
 */

import { useAuthStore } from "@/store/auth";

const API_ORIGIN = (process.env.NEXT_PUBLIC_API_URL ?? "")
  .replace(/\/(?:api\/)?v1\/?$/, "")
  .replace(/\/$/, "");

function normalizeApiUrl(url: string): string {
  if (/^https?:\/\//i.test(url)) return url;
  const canonicalPath = url.replace(/^\/api\/v1(?=\/|$)/, "/v1");
  // Browser: same-origin relative /v1/* (proxied to the backend by next.config
  // rewrites) so auth cookies are first-party. Server (SSR): absolute origin.
  return typeof window === "undefined" ? `${API_ORIGIN}${canonicalPath}` : canonicalPath;
}

/** Resolve the current admin token from Zustand memory first, then cookie fallback (Fix #8) */
function getAdminToken(): string | null {
  // Primary: in-memory Zustand store (fastest, most secure)
  const memToken = useAuthStore.getState().adminToken;
  if (memToken) return memToken;

  // Fix #8: Fallback to admin_access_token cookie — consistent with Edge Middleware
  if (typeof document !== "undefined") {
    const match = document.cookie.match(/(?:^|;\s*)admin_access_token=([^;]+)/);
    const cookieToken = match?.[1] ?? null;
    if (cookieToken) {
      // Sync back into Zustand so subsequent calls use the memory path
      useAuthStore.getState().setAdminToken(cookieToken);
    }
    return cookieToken;
  }
  return null;
}

/**
 * Centralised handling for an expired/invalid admin session. The admin access
 * token is short-lived (15 min); when it lapses, every admin API call returns
 * 401. Without this, pages surfaced a raw "API error 401" plus a misleading
 * empty state. Instead: clear the session and bounce to the login page with an
 * ?expired=1 flag so the user gets a clear "session expired, sign in again"
 * message. Guards against redirect loops (no-op if already on /admin/login).
 */
function handleAdminUnauthorized() {
  if (typeof window === "undefined") return;
  useAuthStore.getState().clearAdmin();
  document.cookie = "admin_access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
  document.cookie = "admin_name=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
  if (!window.location.pathname.startsWith("/admin/login")) {
    const back = encodeURIComponent(window.location.pathname + window.location.search);
    window.location.href = `/admin/login?expired=1&redirect=${back}`;
  }
}

// Single-flight refresh: many admin pages fire several requests at once, and the
// 15-minute access token expires mid-session. Rather than bounce the user to
// login on the first 401 (the old behaviour — jarring, and needless when a valid
// refresh cookie exists), try one refresh and retry. Concurrent 401s share the
// same in-flight refresh so we never issue a refresh storm.
let refreshInFlight: Promise<boolean> | null = null;

async function refreshAdminToken(): Promise<boolean> {
  if (refreshInFlight) return refreshInFlight;
  refreshInFlight = (async () => {
    try {
      const res = await fetch(normalizeApiUrl("/v1/admin/auth/refresh"), {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
      });
      if (!res.ok) return false;
      const body = await res.json().catch(() => null);
      const token: string | undefined =
        body?.data?.access_token ?? body?.access_token ?? body?.data?.token ?? body?.token;
      if (!token) return false;
      useAuthStore.getState().setAdminToken(token);
      if (typeof document !== "undefined") {
        document.cookie = `admin_access_token=${token}; path=/; SameSite=Strict`;
      }
      return true;
    } catch {
      return false;
    } finally {
      // Cleared on the next tick so all callers awaiting THIS refresh observe the
      // same result before a fresh attempt can start.
      setTimeout(() => {
        refreshInFlight = null;
      }, 0);
    }
  })();
  return refreshInFlight;
}

function buildHeaders(init: RequestInit): Record<string, string> {
  const token = getAdminToken();
  const headers: Record<string, string> = {
    ...((init.headers as Record<string, string>) ?? {}),
  };
  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }
  // Auto-set Content-Type for JSON bodies
  if (init.body && typeof init.body === "string" && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }
  return headers;
}

export async function adminFetch(
  url: string,
  init: RequestInit = {},
): Promise<Response> {
  const target = normalizeApiUrl(url);
  let res = await fetch(target, { ...init, headers: buildHeaders(init) });

  // Expired/invalid session → try one refresh + retry before giving up.
  if (res.status === 401 && !url.includes("/auth/refresh")) {
    const refreshed = await refreshAdminToken();
    if (refreshed) {
      res = await fetch(target, { ...init, headers: buildHeaders(init) });
    }
    if (res.status === 401) {
      handleAdminUnauthorized();
    }
  }

  // A seeded/reset admin must change their password before doing anything else;
  // the backend gate returns 403 PASSWORD_CHANGE_REQUIRED on every admin call
  // except the change-password endpoint. Send them to the change-password screen.
  if (res.status === 403 && typeof window !== "undefined" && !window.location.pathname.startsWith("/admin/change-password")) {
    const peek = await res.clone().json().catch(() => null);
    if (peek?.code === "PASSWORD_CHANGE_REQUIRED") {
      window.location.href = "/admin/change-password";
    }
  }

  return res;
}
