"use client";

import { useEffect, useMemo, useState } from "react";
import { useRouter, usePathname } from "next/navigation";
import Link from "next/link";
import { useAuthStore } from "@/store/auth";
import { adminFetch } from "@/lib/adminFetch";
import { parseStaffProfile, staffAccess, StaffContext, type StaffProfile } from "@/lib/adminAccess";
import { adminApi } from "@/api";
import {
  LayoutDashboard, CalendarDays, ShoppingCart, Users, Scan,
  CreditCard, Building, BarChart3, Settings, LogOut, Menu, X,
  ChevronRight, Gift, ScanLine, AlertTriangle,
} from "lucide-react";

const NAV = [
  { href: "/admin/dashboard", icon: LayoutDashboard, label: "Dashboard" },
  { href: "/admin/events",    icon: CalendarDays,    label: "Events" },
  { href: "/admin/comp-tickets", icon: Gift,         label: "Free Tickets" },
  { href: "/admin/orders",    icon: ShoppingCart,    label: "Orders" },
  { href: "/admin/users",     icon: Users,           label: "Admin Users" },
  { href: "/admin/scans",    icon: ScanLine,         label: "Scan Ops" },
  { href: "/admin/scanners", icon: Scan,             label: "Scanners" },
  { href: "/admin/payments",  icon: CreditCard,      label: "Payments" },
  { href: "/admin/payments/resolution", icon: AlertTriangle, label: "Resolutions" },
  { href: "/admin/organizers",icon: Building,        label: "Organizers" },
  { href: "/admin/analytics", icon: BarChart3,       label: "Analytics" },
  { href: "/admin/settings",  icon: Settings,        label: "Settings" },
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
  useEffect(() => { setMounted(true); }, []);
  const adminToken = useAuthStore((state) => state.adminToken);
  const [profile, setProfile] = useState<{ token: string; path: string; data: StaffProfile | null } | null>(null);
  const sessionReady = Boolean(adminToken);
  const passwordPage = pathname === "/admin/change-password";
  const current = profile?.token === adminToken && profile?.path === pathname ? profile : null;
  const access = current?.data ? staffAccess(current.data) : null;
  const navigation = NAV.filter(item => access?.allows(item.href)).map(item =>
    item.href === "/admin/settings" && !access?.has("system_settings")
      ? { ...item, label: "Account security" } : item
  );
  const home = navigation[0]?.href;
  const personalOnly = navigation.length === 1 && home === "/admin/settings" && !access?.has("system_settings");

  useEffect(() => {
    if (!adminToken || pathname === "/admin/login" || passwordPage) return;
    let sequence = 0;
    const load = async () => {
      const request = ++sequence;
      try {
        const response = await adminFetch("/v1/admin/auth/me", { cache: "no-store" });
        if (!response.ok) throw new Error("Profile unavailable");
        const data = parseStaffProfile((await response.json()).data);
        if (sequence === request) setProfile({ token: adminToken, path: pathname, data });
      } catch {
        if (sequence === request) setProfile({ token: adminToken, path: pathname, data: null });
      }
    };
    void load();
    window.addEventListener("focus", load);
    return () => { sequence++; window.removeEventListener("focus", load); };
  }, [adminToken, passwordPage, pathname]);

  useEffect(() => {
    if (pathname === "/admin/dashboard" && home && home !== pathname && !personalOnly) router.replace(home);
  }, [pathname, home, router, personalOnly]);

  useEffect(() => {
    let cancelled = false;
    if (pathname === "/admin/login" || adminToken) {
      return () => { cancelled = true; };
    }
    adminApi.refresh()
      .then((response) => {
        if (cancelled) return;
        const token = response.data?.data?.access_token;
        if (!token) throw new Error("admin refresh token missing");
        useAuthStore.getState().setAdminToken(token);
      })
      .catch(() => {
        if (!cancelled) router.replace(`/admin/login?redirect=${encodeURIComponent(pathname)}`);
      });
    return () => { cancelled = true; };
  }, [adminToken, pathname, router]);

  const adminName = useMemo<string>(() => {
    if (!mounted || typeof document === "undefined") return "Admin";
    const named = document.cookie.match(/(?:^|;\s*)admin_name=([^;]+)/)?.[1];
    if (!named) return "Admin";
    try { return decodeURIComponent(named); } catch { return named; }
  }, [mounted]);

  const handleLogout = async () => {
    try { await adminApi.logout(); } catch { /* local logout still proceeds */ }
    useAuthStore.getState().clearAdmin();
    if (typeof document !== "undefined") {
      document.cookie = "admin_name=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
    }
    router.replace("/admin/login");
  };

  // Don't render portal chrome on login; hold protected UI until the
  // HttpOnly-cookie refresh has definitively succeeded or failed.
  if (pathname === "/admin/login") return <>{children}</>;
  if (!sessionReady) {
    return <div className="min-h-screen grid place-items-center bg-[#0a0a1a] text-[#94a3b8]">Verifying session…</div>;
  }

  if (passwordPage) return <>{children}</>;
  if (!current) return <div role="status" className="p-8">Checking your access...</div>;
  if (!access) return (
    <main className="p-8 space-y-4">
      <p role="alert">We could not verify your access. Please try again.</p>
      <button className="underline" onClick={() => window.location.reload()}>Retry</button>
      <button className="ml-6 underline" onClick={handleLogout}>Logout</button>
    </main>
  );
  if (!home || (personalOnly && pathname !== home)) return (
    <main className="p-8 space-y-4">
      <h1 className="text-xl font-bold">No sections assigned</h1>
      <p>Ask your administrator to review your access.</p>
      <Link className="block underline" href="/admin/settings">Account security</Link>
      <button className="underline" onClick={handleLogout}>Logout</button>
    </main>
  );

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
          <Link href={home} className="flex items-center gap-2">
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
          {navigation.map(({ href, icon: Icon, label }) => {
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
          {access.allows(pathname) ? (
            <StaffContext.Provider key={JSON.stringify(current.data)} value={access}>
              {children}
            </StaffContext.Provider>
          ) : (
            <section className="space-y-4">
              <h1 className="text-xl font-bold">This section is unavailable to your account</h1>
              <Link className="underline" href={home}>Go to {navigation[0].label}</Link>
            </section>
          )}
        </main>
      </div>
    </div>
  );
}
