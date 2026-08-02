/**
 * organizerFetch — thin wrapper around fetch() that injects the organizer-portal
 * Bearer token from Zustand memory (falling back to its cookie), mirroring adminFetch.
 *
 * Usage (identical to native fetch):
 *   const res = await organizerFetch("/api/v1/organizer/events");
 *   const res = await organizerFetch("/api/v1/organizer/events/1", { method: "PATCH", body: JSON.stringify(data) });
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

function getOrganizerToken(): string | null {
  const memToken = useAuthStore.getState().organizerToken;
  if (memToken) return memToken;

  if (typeof document !== "undefined") {
    const match = document.cookie.match(/(?:^|;\s*)organizer_access_token=([^;]+)/);
    const cookieToken = match?.[1] ?? null;
    if (cookieToken) {
      useAuthStore.getState().setOrganizerToken(cookieToken);
    }
    return cookieToken;
  }
  return null;
}

/**
 * Mirrors handleAdminUnauthorized: on an expired/invalid organizer session, clear
 * state and bounce to the organizer login with a clear "session expired" flag rather
 * than surfacing a raw 401 to the page.
 */
function handleOrganizerUnauthorized() {
  if (typeof window === "undefined") return;
  useAuthStore.getState().clearOrganizer();
  document.cookie = "organizer_access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
  document.cookie = "organizer_name=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
  if (!window.location.pathname.startsWith("/organizer/login")) {
    const back = encodeURIComponent(window.location.pathname + window.location.search);
    window.location.href = `/organizer/login?expired=1&redirect=${back}`;
  }
}

export async function organizerFetch(
  url: string,
  init: RequestInit = {},
): Promise<Response> {
  const token = getOrganizerToken();

  const headers: Record<string, string> = {
    ...(init.headers as Record<string, string> ?? {}),
  };

  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }

  if (init.body && typeof init.body === "string" && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }

  const res = await fetch(normalizeApiUrl(url), { ...init, headers });

  if (res.status === 401) {
    handleOrganizerUnauthorized();
  } else if (res.status === 403 && typeof window !== "undefined" && !window.location.pathname.startsWith("/organizer/change-password")) {
    // Server-side forced-password-change gate — if the browser somehow reached a
    // gated page directly (bookmark, back button) instead of via the login redirect,
    // send them to change-password instead of showing a page full of broken calls.
    // Clone so the caller can still read the original response body normally.
    try {
      const body = await res.clone().json();
      if (body?.code === "MUST_CHANGE_PASSWORD") {
        window.location.href = "/organizer/change-password";
      }
    } catch {
      // non-JSON 403 body — nothing to act on
    }
  }

  return res;
}
