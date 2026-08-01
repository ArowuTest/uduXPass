"use client";

import axios, { type AxiosResponse } from "axios";
import { api } from "@/api";

const csrfMaxAgeSeconds = 7 * 24 * 60 * 60;

type BrowserWindow = Window & {
  __uduxpassCsrfBridgeInstalled?: boolean;
};

type Principal = "user" | "admin" | "organizer";

function principalForURL(rawURL?: string): Principal {
  const url = rawURL ?? "";
  if (url.includes("/admin/")) return "admin";
  if (url.includes("/organizer/")) return "organizer";
  return "user";
}

function csrfCookieName(principal: Principal): string {
  return `${principal}_csrf_token`;
}

function writeFirstPartyCSRFCookie(principal: Principal, token: string): void {
  if (typeof document === "undefined" || typeof window === "undefined") return;
  const secure = window.location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `${encodeURIComponent(csrfCookieName(principal))}=${encodeURIComponent(token)}; Path=/; Max-Age=${csrfMaxAgeSeconds}; SameSite=Strict${secure}`;
}

function clearFirstPartyCSRFCookie(principal: Principal): void {
  if (typeof document === "undefined" || typeof window === "undefined") return;
  const secure = window.location.protocol === "https:" ? "; Secure" : "";
  document.cookie = `${encodeURIComponent(csrfCookieName(principal))}=; Path=/; Max-Age=0; SameSite=Strict${secure}`;
}

function responseCSRFToken(response: AxiosResponse): string | null {
  const value = response.headers?.["x-csrf-token"];
  if (Array.isArray(value)) return value[0] ? String(value[0]) : null;
  if (value === undefined || value === null || value === "") return null;
  return String(value);
}

function isSessionTermination(rawURL?: string): boolean {
  const url = rawURL ?? "";
  return /\/(?:auth\/logout|sessions\/revoke-all|logout-all)(?:\?|$)/.test(url);
}

function synchronizeCSRFResponse(response: AxiosResponse): AxiosResponse {
  const principal = principalForURL(response.config.url);
  const token = responseCSRFToken(response);
  if (token) writeFirstPartyCSRFCookie(principal, token);
  if (isSessionTermination(response.config.url)) clearFirstPartyCSRFCookie(principal);
  return response;
}

function installBridge(): void {
  if (typeof window === "undefined") return;
  const browserWindow = window as BrowserWindow;
  if (browserWindow.__uduxpassCsrfBridgeInstalled) return;
  browserWindow.__uduxpassCsrfBridgeInstalled = true;

  // The configured API instance handles ordinary application calls. The default
  // axios instance is also intercepted because the 401 recovery path deliberately
  // uses axios.post directly to avoid recursively entering the API interceptor.
  // Refresh rotates both the API-origin CSRF cookie and X-CSRF-Token header; failing
  // to mirror that raw-axios response leaves the web-origin cookie stale and makes
  // the next full-page recovery (notably a Paystack return) fail with 403.
  api.interceptors.response.use(
    synchronizeCSRFResponse,
    (error: unknown) => Promise.reject(error),
  );
  axios.interceptors.response.use(
    synchronizeCSRFResponse,
    (error: unknown) => Promise.reject(error),
  );
}

// Install before child layout effects run. This lets a full-page navigation use
// the first-party mirror written by the preceding login or refresh response when
// it calls the API-origin refresh endpoint.
installBridge();

export default function CsrfBridge() {
  return null;
}
