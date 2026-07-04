/**
 * Auth store — Zustand with memory-only access token (ISSUE-026 fix).
 * Access token lives ONLY in JavaScript memory, never localStorage or sessionStorage.
 * Refresh token lives in HttpOnly SameSite=Strict cookie (set by backend).
 */
"use client";

import { create } from "zustand";
import type { User } from "@/types";

interface AuthState {
  accessToken:    string | null;
  user:           User | null;
  adminToken:     string | null;   // admin sessions also memory-only
  scannerToken:   string | null;   // scanner sessions memory-only
  organizerToken: string | null;   // organizer portal sessions also memory-only

  setAccessToken: (token: string) => void;
  setUser:        (user: User) => void;
  setAdminToken:  (token: string) => void;
  setScannerToken:(token: string) => void;
  setOrganizerToken:(token: string) => void;
  clear:          () => void;
  clearAdmin:     () => void;
  clearScanner:   () => void;
  clearOrganizer: () => void;
  isAuthenticated: () => boolean;
  isAdminAuth:    () => boolean;
  isScannerAuth:  () => boolean;
  isOrganizerAuth: () => boolean;
  // convenience aliases used by auth pages
  setTokens:      (access: string, refresh?: string) => void;
  clearTokens:    () => void;
}

/**
 * Read a non-HttpOnly cookie value by name. The admin access token is mirrored into
 * the admin_access_token cookie at login (intentionally readable) so it survives a
 * full page load / hard refresh — the in-memory fields below are wiped on reload.
 */
function readCookie(name: string): string | null {
  if (typeof document === "undefined") return null;
  const m = document.cookie.match(new RegExp("(?:^|;\\s*)" + name + "=([^;]+)"));
  return m?.[1] ?? null;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  accessToken:  null,
  user:         null,
  // Hydrate adminToken from its cookie at store creation so a full-page load of any
  // /admin/* route has the token synchronously available to route guards and request
  // headers — without this the empty store caused spurious redirects / 401 logouts on
  // refresh. (accessToken is intentionally NOT hydrated here: the public Navbar renders
  // from isAuthenticated(), and seeding it would cause an SSR/client hydration mismatch.
  // The request interceptor falls back to the access_token cookie for user API calls.)
  adminToken:   readCookie("admin_access_token"),
  scannerToken: null,
  // Same rationale as adminToken above — hydrate from cookie so a hard refresh of
  // /organizer/* doesn't bounce the organizer back to login before rehydration runs.
  organizerToken: readCookie("organizer_access_token"),

  setAccessToken:  (token) => set({ accessToken: token }),
  setUser:         (user)  => set({ user }),
  setAdminToken:   (token) => set({ adminToken: token }),
  setScannerToken: (token) => set({ scannerToken: token }),
  setOrganizerToken: (token) => set({ organizerToken: token }),

  clear: () => set({ accessToken: null, user: null }),
  clearAdmin:   () => set({ adminToken: null }),
  clearScanner: () => set({ scannerToken: null }),
  clearOrganizer: () => set({ organizerToken: null }),

  // convenience aliases
  setTokens:   (access) => set({ accessToken: access }),
  clearTokens: () => set({ accessToken: null, user: null }),

  isAuthenticated: () => Boolean(get().accessToken),
  isAdminAuth:     () => Boolean(get().adminToken),
  isScannerAuth:   () => Boolean(get().scannerToken),
  isOrganizerAuth: () => Boolean(get().organizerToken),
}));
