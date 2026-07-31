"use client";

import { useEffect, useMemo, useState } from "react";
import { useRouter, usePathname } from "next/navigation";
import Link from "next/link";
import { useAuthStore } from "@/store/auth";
import { organizerApi } from "@/api";
import {
  LayoutDashboard, CalendarDays, ShoppingCart, User,
  LogOut, Menu, X, ChevronRight, Ticket,
} from "lucide-react";

const NAV = [
  { href: "/organizer/dashboard", icon: LayoutDashboard, label: "Dashboard" },
  { href: "/organizer/events",    icon: CalendarDays,    label: "My Events" },
  { href: "/organizer/orders",    icon: ShoppingCart,    label: "Orders" },
  { href: "/organizer/profile",   icon: User,            label: "Profile" },
];

export default function OrganizerLayout({ children }: { children: React.ReactNode }) {
  const router = useRouter();
  const pathname = usePathname();
  const [sidebarOpen, setSidebarOpen] = useState(false);
  // Same hydration-gate pattern as the admin layout — cookie-derived display data must
  // render identically on server and first client paint, then update after mount.
  const [mounted, setMounted] = useState(false);
  // eslint-disable-next-line react-hooks/set-state-in-effect -- canonical hydration gate: flip once after mount
  useEffect(() => { setMounted(true); }, []);

  const organizerToken = useAuthStore((state) => state.organizerToken);
  const publicPortalPath = pathname === "/organizer/login";
  const hidePortalChrome = pathname === "/organizer/change-password";
  const [refreshReady, setRefreshReady] = useState(false);
  const sessionReady = publicPortalPath || Boolean(organizerToken) || refreshReady;

  useEffect(() => {
    let cancelled = false;
    if (publicPortalPath || organizerToken) {
      return () => { cancelled = true; };
    }
    organizerApi.refreshToken()
      .then((response) => {
        if (cancelled) return;
        const token = response.data?.data?.access_token;
        if (!token) throw new Error("organizer refresh token missing");
        useAuthStore.getState().setOrganizerToken(token);
        setRefreshReady(true);
      })
      .catch(() => {
        if (!cancelled) router.replace(`/organizer/login?redirect=${encodeURIComponent(pathname)}`);
      });
    return () => { cancelled = true; };
  }, [organizerToken, pathname, publicPortalPath, router]);

  const orgName = useMemo<string>(() => {
    if (!mounted || typeof document === "undefined") return "Organizer";
    const named = document.cookie.match(/(?:^|;\s*)organizer_name=([^;]+)/)?.[1];
    if (!named) return "Organizer";
    try { return decodeURIComponent(named); } catch { return named; }
  }, [mounted]);

  const handleLogout = async () => {
    try { await organizerApi.logout(); } catch { /* local logout still proceeds */ }
    useAuthStore.getState().clearOrganizer();
    if (typeof document !== "undefined") {
      document.cookie = "organizer_name=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict";
    }
    router.replace("/organizer/login");
  };

  if (publicPortalPath) return <>{children}</>;
  if (!sessionReady) {
    return <div className="min-h-screen grid place-items-center bg-[#0a0a1a] text-[#94a3b8]">Verifying session…</div>;
  }
  if (hidePortalChrome) return <>{children}</>;

  return (
    <div className="flex h-screen overflow-hidden" style={{ background: "#0a0a1a", color: "#f1f5f9" }}>
      {sidebarOpen && (
        <div className="fixed inset-0 z-40 bg-black/60 lg:hidden" onClick={() => setSidebarOpen(false)} />
      )}

      <aside
        className={`fixed lg:relative inset-y-0 left-0 z-50 w-64 flex flex-col transition-transform duration-200 lg:translate-x-0 ${
          sidebarOpen ? "translate-x-0" : "-translate-x-full"
        }`}
        style={{ background: "#0f1729", borderRight: "1px solid rgba(255,255,255,0.07)" }}
      >
        <div className="flex items-center justify-between px-6 py-5 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <Link href="/organizer/dashboard" className="flex items-center gap-2">
            <span className="text-xl font-black tracking-tight" style={{ color: "#F59E0B" }}>
              uduX<span style={{ color: "#f1f5f9" }}>Pass</span>
            </span>
            <span className="text-xs px-1.5 py-0.5 rounded font-semibold" style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
              Organizer
            </span>
          </Link>
          <button onClick={() => setSidebarOpen(false)} className="lg:hidden p-1" style={{ color: "#64748b" }}>
            <X size={18} />
          </button>
        </div>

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

        <div className="px-4 py-4 border-t" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <div className="flex items-center gap-3 mb-3 px-1">
            <div className="w-8 h-8 rounded-xl flex items-center justify-center text-xs font-bold"
              style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
              {orgName.charAt(0).toUpperCase()}
            </div>
            <div className="flex-1 min-w-0">
              <p className="text-sm font-semibold truncate" style={{ color: "#f1f5f9" }} suppressHydrationWarning>{orgName}</p>
              <p className="text-xs" style={{ color: "#475569" }}>Organizer</p>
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

      <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
        <header className="flex items-center justify-between px-6 py-4 border-b flex-shrink-0"
          style={{ background: "#0f1729", borderColor: "rgba(255,255,255,0.07)" }}>
          <button onClick={() => setSidebarOpen(true)} className="lg:hidden p-2 rounded-lg"
            style={{ color: "#94a3b8", background: "rgba(255,255,255,0.05)" }}>
            <Menu size={20} />
          </button>
          <div className="flex items-center gap-2 text-sm" style={{ color: "#475569" }}>
            <Ticket size={14} />
            <span suppressHydrationWarning>
              {new Date().toLocaleDateString("en-NG", { weekday: "long", year: "numeric", month: "long", day: "numeric" })}
            </span>
          </div>
        </header>

        <main className="flex-1 overflow-y-auto p-6">
          {children}
        </main>
      </div>
    </div>
  );
}
