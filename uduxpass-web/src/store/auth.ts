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

  setAccessToken: (token: string) => void;
  setUser:        (user: User) => void;
  setAdminToken:  (token: string) => void;
  setScannerToken:(token: string) => void;
  clear:          () => void;
  clearAdmin:     () => void;
  clearScanner:   () => void;
  isAuthenticated: () => boolean;
  isAdminAuth:    () => boolean;
  isScannerAuth:  () => boolean;
  // convenience aliases used by auth pages
  setTokens:      (access: string, refresh?: string) => void;
  clearTokens:    () => void;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  accessToken:  null,
  user:         null,
  adminToken:   null,
  scannerToken: null,

  setAccessToken:  (token) => set({ accessToken: token }),
  setUser:         (user)  => set({ user }),
  setAdminToken:   (token) => set({ adminToken: token }),
  setScannerToken: (token) => set({ scannerToken: token }),

  clear: () => set({ accessToken: null, user: null }),
  clearAdmin:   () => set({ adminToken: null }),
  clearScanner: () => set({ scannerToken: null }),

  // convenience aliases
  setTokens:   (access) => set({ accessToken: access }),
  clearTokens: () => set({ accessToken: null, user: null }),

  isAuthenticated: () => Boolean(get().accessToken),
  isAdminAuth:     () => Boolean(get().adminToken),
  isScannerAuth:   () => Boolean(get().scannerToken),
}));
