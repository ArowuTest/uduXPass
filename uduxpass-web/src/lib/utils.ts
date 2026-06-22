import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

/** Tailwind class merger — canonical utility */
export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs));
}

/** Format currency — NGN default */
export function formatCurrency(amount: number, currency = "NGN"): string {
  return new Intl.NumberFormat("en-NG", {
    style: "currency",
    currency,
    minimumFractionDigits: 0,
    maximumFractionDigits: 0,
  }).format(amount);
}

/** Format event date — "Fri, 18 Jul 2026 · 8:00 PM" */
export function formatDate(iso: string): string {
  const date = new Date(iso);
  if (!iso || Number.isNaN(date.getTime())) return "Date TBA";
  return new Intl.DateTimeFormat("en-NG", {
    weekday: "short",
    day: "numeric",
    month: "short",
    year: "numeric",
    hour: "numeric",
    minute: "2-digit",
    hour12: true,
  }).format(date);
}

/** Format relative time — "in 3 days", "2 months ago" */
export function formatRelativeTime(iso: string): string {
  const diff = new Date(iso).getTime() - Date.now();
  const rtf = new Intl.RelativeTimeFormat("en", { numeric: "auto" });
  const abs = Math.abs(diff);
  if (abs < 60_000)     return rtf.format(Math.round(diff / 1_000), "second");
  if (abs < 3_600_000)  return rtf.format(Math.round(diff / 60_000), "minute");
  if (abs < 86_400_000) return rtf.format(Math.round(diff / 3_600_000), "hour");
  if (abs < 2_592_000_000) return rtf.format(Math.round(diff / 86_400_000), "day");
  return rtf.format(Math.round(diff / 2_592_000_000), "month");
}

/** Countdown seconds from an ISO expiry string — returns 0 when expired */
export function secondsUntil(iso: string): number {
  return Math.max(0, Math.floor((new Date(iso).getTime() - Date.now()) / 1_000));
}

/** Format mm:ss from a raw second count */
export function formatCountdown(seconds: number): string {
  const m = Math.floor(seconds / 60).toString().padStart(2, "0");
  const s = (seconds % 60).toString().padStart(2, "0");
  return `${m}:${s}`;
}

/** Tier availability helpers */
export function tierStatus(sold: number, capacity: number): "available" | "low_stock" | "sold_out" {
  if (sold >= capacity) return "sold_out";
  if (sold / capacity >= 0.85) return "low_stock";
  return "available";
}

/** App routes — single source of truth */
export const ROUTES = {
  HOME:               "/",
  EVENTS:             "/events",
  EVENT_DETAIL:       "/events/[slug]",
  eventDetail:        (slug: string) => `/events/${slug}`,
  LOGIN:              "/auth/login",
  REGISTER:           "/auth/register",
  VERIFY_OTP:         "/auth/verify-otp",
  CHECKOUT:           "/checkout",
  ORDER_CONFIRMATION: "/orders/[id]",
  orderConfirmation:  (id: string) => `/orders/${id}`,
  DASHBOARD:          "/dashboard",
  TICKET_VIEW:        "/tickets/[id]",
  ticketView:         (id: string) => `/tickets/${id}`,
  ADMIN_LOGIN:        "/admin/login",
  ADMIN_DASHBOARD:    "/admin/dashboard",
  ADMIN_EVENTS:       "/admin/events",
  ADMIN_USERS:        "/admin/users",
  ADMIN_ORDERS:       "/admin/orders",
  SCANNER_LOGIN:      "/scanner/login",
  SCANNER_SCAN:       "/scanner/scan",
} as const;
