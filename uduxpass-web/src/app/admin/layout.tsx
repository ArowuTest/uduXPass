"use client";

import { useEffect, useMemo, useState } from "react";
import { useRouter, usePathname } from "next/navigation";
import Link from "next/link";
import { useAuthStore } from "@/store/auth";
import {
  LayoutDashboard, CalendarDays, ShoppingCart, Users, Scan,
  CreditCard, Building, BarChart3, Settings, LogOut, Menu, X,
  ChevronRight, Gift, ScanLine,
} from "lucide-react";

const NAV = [
  { href: "/admin/dashboard", icon: LayoutDashboard, label: "Dashboard", perm: null },
  { href: "/admin/events",    icon: CalendarDays,    label: "Events",    perm: "events_view" },
  { href: "/admin/comp-tickets", icon: Gift,         label: "Free Tickets", perm: "events_view" },
  { href: "/admin/orders",    icon: ShoppingCart,    label: "Orders",    perm: "orders_view" },
  { href: "/admin/users",     icon: Users,           label: "Admin Users", perm: "users_view" },
  { href: "/admin/scans",    icon: ScanLine,         label: "Scan Ops", perm: "scanners_view" },
  { href: "/admin/scanners", icon: Scan,             label: "Scanners", perm: "scanners_view" },
  { href: "/admin/payments",  icon: CreditCard,      label: "Payments",  perm: "orders_view" },
  { href: "/admin/organizers",icon: Building,        label: "Organizers",perm: null },
  { href: "/admin/analytics", icon: BarChart3,       label: "Analytics", perm: "analytics_view" },
  { href: "/admin/settings",  icon: Settings,        label: "Settings",  perm: null },
];

export default function AdminLayout({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const pathname = usePathname();
  const [sidebarOpen, setSidebarOpen] = useState(false);
  // Track hydration: anything derived from client-only state (cookies) must render the
  // SAME on the server and the first client render, then update after mount. Without this,
  // the admin name/avatar initial differ (server "Admin"/"A" vs client "Tunde"/"T"),
  // causing a React #418 hydration mismatch.
  const [mounted, setMounted] = useState(false);
  // eslint-disable-next-line react-hooks/set-state-in-effect -- canonical hydration gate: flip once after mount
  useEffect(() => { setMounted(true); }, []);
  // Reactively track the admin token from the store. The admin layout is SHARED
  // between /admin/login and the authenticated pages, so it does NOT remount on a
  // client-side navigation. Reading the token via a Zustand selector (instead of a
  // one-time useState initializer) means the token the login page sets via
  // setAdminToken() right before router.push("/admin/dashboard") is reflected here
  // immediately — without this, the guard below saw a stale `null` after login and
  // bounced straight back to /admin/login.
  const adminToken = useAuthStore((s) => s.adminToken);

  // Rehydrate the store from the admin_access_token cookie on direct navigation or
  // a hard refresh, where the in-memory store starts empty but the cookie is present.
  useEffect(() => {
    if (adminToken || typeof document === "undefined") return;
    const match = document.cookie.match(/(?:^|;\s*)admin_access_token=([^;]+)/);
    if (match?.[1]) useAuthStore.getState().setAdminToken(match[1]);
  }, [adminToken]);

  // Admin display name. Prefer the friendly name persisted at login (the JWT carries no
  // name/email claim, so decoding it would surface the UUID `sub`). Fall back to the JWT
  // email if present, then "Admin" — never the raw UUID.
  const adminName = useMemo<string>(() => {
    // Until mounted, return the SSR-safe default so server + first client render match.
    if (!mounted) return "Admin";
    if (typeof document !== "undefined") {
      const named = document.cookie.match(/(?:^|;\s*)admin_name=([^;]+)/)?.[1];
      if (named) {
        try { return decodeURIComponent(named); } catch { return named; }
      }
    }
    const token =
      adminToken ??
      (typeof document !== "undefined"
        ? document.cookie.match(/(?:^|;\s*)admin_access_token=([^;]+)/)?.[1]
        : undefined);
    if (!token) return "Admin";
    try {
      const payload = JSON.parse(atob(token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/")));
      // email only — never payload.sub (that's the UUID)
      return payload.email || "Admin";
    } catch {
      return "Admin";
    }
  }, [adminToken, mounted]);

  // Guard: redirect to login only when there is genuinely no session — neither the
  // reactive store token NOR the cookie (the cookie check covers the brief window on
  // a fresh load before the rehydration effect above populates the store).
  useEffect(() => {
    if (pathname === "/admin/login") return;
    const cookieToken =
      typeof document !== "undefined"
        ? document.cookie.match(/(?:^|;\s*)admin_access_token=([^;]+)/)?.[1]
        : undefined;
    if (!adminToken && !cookieToken) {
      router.push("/admin/login");
    }
  }, [pathname, adminToken, router]);

  const handleLogout = () => {
    useAuthStore.getState().clearAdmin();
    if (typeof window !== "undefined") {
      // Fix #8: no sessionStorage to clear
      // Clear the admin_access_token cookie so the middleware stops granting access
      document.cookie = "admin_access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict; Secure";
    }
    router.push("/admin/login");
  };

  // Don't render sidebar on login page
  if (pathname === "/admin/login") return <>{children}</>;

  return (
    <div className="flex h-screen overflow-hidden" style={{ background: "var(--color-bg-primary, #0a0a1a)", color: "#f1f5f9" }}>
      {/* Mobile overlay */}
      {sidebarOpen && (
        <div className="fixed inset-0 z-40 bg-black/60 lg:hidden" onClick={() => setSidebarOpen(false)} />
      )}

      {/* Sidebar */}
      <aside
        className={`fixed lg:relative inset-y-0 left-0 z-50 w-64 flex flex-col transition-transform duration-200 lg:translate-x-0 ${
          sidebarOpen ? "translate-x-0" : "-translate-x-full"
        }`}
        style={{
          background: "#0f1729",
          borderRight: "1px solid rgba(255,255,255,0.07)",
        }}
      >
        {/* Logo */}
        <div className="flex items-center justify-between px-6 py-5 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <Link href="/admin/dashboard" className="flex items-center gap-2">
            <span className="text-xl font-black tracking-tight" style={{ fontFamily: "var(--font-display, sans-serif)", color: "#F59E0B" }}>
              uduX<span style={{ color: "#f1f5f9" }}>Pass</span>
            </span>
            <span className="text-xs px-1.5 py-0.5 rounded font-semibold" style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
              Admin
            </span>
          </Link>
          <button onClick={() => setSidebarOpen(false)} className="lg:hidden p-1" style={{ color: "#64748b" }}>
            <X size={18} />
          </button>
        </div>

        {/* Nav */}
        <nav className="flex-1 px-3 py-4 overflow-y-auto space-y-0.5">
          {NAV.map(({ href, icon: Icon, label }) => {
            const isActive = pathname === href || pathname.startsWith(href + "/");
            return (
              <Link
                key={href}
                href={href}
                onClick={() => setSidebarOpen(false)}
                className="flex items-center gap-3 px-3 py-2.5 rounded-xl text-sm font-medium transition-all duration-150"
                style={{
                  background: isActive ? "rgba(245,158,11,0.12)" : "transparent",
                  color: isActive ? "#F59E0B" : "#64748b",
                  border: isActive ? "1px solid rgba(245,158,11,0.2)" : "1px solid transparent",
                }}
              >
                <Icon size={17} />
                {label}
                {isActive && <ChevronRight size={14} className="ml-auto" />}
              </Link>
            );
          })}
        </nav>

        {/* User + Logout */}
        <div className="px-4 py-4 border-t" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <div className="flex items-center gap-3 mb-3 px-1">
            <div className="w-8 h-8 rounded-xl flex items-center justify-center text-xs font-bold"
              style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
              {adminName.charAt(0).toUpperCase()}
            </div>
            <div className="flex-1 min-w-0">
              <p className="text-sm font-semibold truncate" style={{ color: "#f1f5f9" }} suppressHydrationWarning>{adminName}</p>
              <p className="text-xs" style={{ color: "#475569" }}>Admin</p>
            </div>
          </div>
          <button
            onClick={handleLogout}
            className="flex items-center gap-2 w-full px-3 py-2 rounded-xl text-sm font-medium transition-colors hover:opacity-80"
            style={{ color: "#f87171", background: "rgba(239,68,68,0.08)" }}
          >
            <LogOut size={15} /> Logout
          </button>
        </div>
      </aside>

      {/* Main */}
      <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
        {/* Top bar */}
        <header className="flex items-center justify-between px-6 py-4 border-b flex-shrink-0"
          style={{ background: "#0f1729", borderColor: "rgba(255,255,255,0.07)" }}>
          <button onClick={() => setSidebarOpen(true)} className="lg:hidden p-2 rounded-lg"
            style={{ color: "#94a3b8", background: "rgba(255,255,255,0.05)" }}>
            <Menu size={20} />
          </button>
          <div className="text-sm" style={{ color: "#475569" }} suppressHydrationWarning>
            {new Date().toLocaleDateString("en-NG", { weekday: "long", year: "numeric", month: "long", day: "numeric" })}
          </div>
        </header>

        {/* Page content */}
        <main className="flex-1 overflow-y-auto p-6">
          {children}
        </main>
      </div>
    </div>
  );
}
