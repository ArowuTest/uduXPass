"use client";

import { createContext, useContext } from "react";

export interface StaffProfile {
  id: string;
  role: string;
  permissions: string[];
  two_factor_enabled?: boolean;
}

export function parseStaffProfile(data: Partial<StaffProfile> | null): StaffProfile {
  if (!data || typeof data.id !== "string" || !data.id ||
      typeof data.role !== "string" || !data.role ||
      !Array.isArray(data.permissions) || !data.permissions.every(p => typeof p === "string")) {
    throw new Error("Missing administrator permissions");
  }
  return { id: data.id, role: data.role, permissions: data.permissions, two_factor_enabled: data.two_factor_enabled === true };
}

// Presentation only. The API enforces the exact method and route on every request.
export function staffAccess(profile: StaffProfile) {
  const root = profile.role === "super_admin";
  const has = (permission: string) => root || profile.permissions.includes(permission);
  const events = ["event_create", "event_edit", "event_delete", "event_publish", "analytics_view"].some(has);
  const organizers = ["organizer_create", "organizer_edit", "organizer_approve"].some(has);
  const sections: Record<string, boolean> = {
    "/admin/dashboard": has("analytics_view"),
    "/admin/events": events,
    "/admin/events/create": has("event_create") && organizers,
    "/admin/comp-tickets": has("event_edit"),
    "/admin/orders": has("order_view"),
    "/admin/users": has("admin_management"),
    "/admin/scans": has("analytics_view") && has("order_view"),
    "/admin/scanners": has("scanner_view"),
    "/admin/scanner-users": has("scanner_view"),
    "/admin/payments": has("order_view"),
    "/admin/payments/resolution": has("order_view") || has("order_refund"),
    "/admin/organizers": organizers,
    "/admin/analytics": has("analytics_view"),
    "/admin/settings": true, // Personal authenticator setup is available to all staff.
  };
  const allows = (path: string) => {
    if (Object.hasOwn(sections, path)) return sections[path];
    if (/^\/admin\/events\/creation-operations\/[^/]+$/.test(path)) return has("event_create");
    return /^\/admin\/events\/[^/]+$/.test(path) && events;
  };
  return { root, has, allows, organizers, events, id: profile.id, enrolled: profile.two_factor_enabled };
}

export const StaffContext = createContext<ReturnType<typeof staffAccess> | null>(null);

export function useStaffAccess() {
  const access = useContext(StaffContext);
  if (!access) throw new Error("Staff profile required");
  return access;
}
