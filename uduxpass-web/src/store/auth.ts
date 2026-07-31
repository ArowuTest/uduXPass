/**
 * Auth store — all access tokens are memory-only.
 *
 * Buyer, admin and organizer refresh credentials are backend-managed HttpOnly
 * cookies. The scanner is a separate PWA with its own secure-storage strategy.
 */
"use client";

import { create } from "zustand";
import type { User } from "@/types";

interface AuthState {
  accessToken: string | null;
  user: User | null;
  adminToken: string | null;
  scannerToken: string | null;
  organizerToken: string | null;

  setAccessToken: (token: string) => void;
  setUser: (user: User) => void;
  setAdminToken: (token: string) => void;
  setScannerToken: (token: string) => void;
  setOrganizerToken: (token: string) => void;
  clear: () => void;
  clearAdmin: () => void;
  clearScanner: () => void;
  clearOrganizer: () => void;
  isAuthenticated: () => boolean;
  isAdminAuth: () => boolean;
  isScannerAuth: () => boolean;
  isOrganizerAuth: () => boolean;
  setTokens: (access: string, refresh?: string) => void;
  clearTokens: () => void;
}

export const useAuthStore = create<AuthState>((set, get) => ({
  accessToken: null,
  user: null,
  adminToken: null,
  scannerToken: null,
  organizerToken: null,

  setAccessToken: (token) => set({ accessToken: token }),
  setUser: (user) => set({ user }),
  setAdminToken: (token) => set({ adminToken: token }),
  setScannerToken: (token) => set({ scannerToken: token }),
  setOrganizerToken: (token) => set({ organizerToken: token }),

  clear: () => set({ accessToken: null, user: null }),
  clearAdmin: () => set({ adminToken: null }),
  clearScanner: () => set({ scannerToken: null }),
  clearOrganizer: () => set({ organizerToken: null }),

  setTokens: (access) => set({ accessToken: access }),
  clearTokens: () => set({ accessToken: null, user: null }),

  isAuthenticated: () => Boolean(get().accessToken),
  isAdminAuth: () => Boolean(get().adminToken),
  isScannerAuth: () => Boolean(get().scannerToken),
  isOrganizerAuth: () => Boolean(get().organizerToken),
}));
