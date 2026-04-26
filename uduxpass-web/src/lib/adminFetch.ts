/**
 * adminFetch — thin wrapper around fetch() that automatically injects the
 * admin Bearer token from Zustand memory store (FE-014).
 *
 * Usage (identical to native fetch):
 *   const res = await adminFetch("/api/v1/admin/events");
 *   const res = await adminFetch("/api/v1/admin/settings", { method: "PUT", body: JSON.stringify(data) });
 *
 * Falls back to sessionStorage("adminSession") for page-reload persistence,
 * matching the sessionStorage write done by admin/login on successful auth.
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

/** Resolve the current admin token from Zustand memory first, then sessionStorage fallback */
function getAdminToken(): string | null {
  // Primary: in-memory Zustand store (fastest, most secure)
  const memToken = useAuthStore.getState().adminToken;
  if (memToken) return memToken;

  // Fallback: sessionStorage (survives page refresh within the same browser tab)
  if (typeof window !== "undefined") {
    return sessionStorage.getItem("adminSession");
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
