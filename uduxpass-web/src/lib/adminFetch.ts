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
  return `${API_ORIGIN}${canonicalPath}`;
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

export async function adminFetch(
  url: string,
  init: RequestInit = {},
): Promise<Response> {
  const token = getAdminToken();

  const headers: Record<string, string> = {
    ...(init.headers as Record<string, string> ?? {}),
  };

  if (token) {
    headers["Authorization"] = `Bearer ${token}`;
  }

  // Auto-set Content-Type for JSON bodies
  if (init.body && typeof init.body === "string" && !headers["Content-Type"]) {
    headers["Content-Type"] = "application/json";
  }

  return fetch(normalizeApiUrl(url), { ...init, headers });
}
