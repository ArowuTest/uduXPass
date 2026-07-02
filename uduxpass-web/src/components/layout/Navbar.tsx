"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState, useEffect } from "react";
import { motion, AnimatePresence } from "framer-motion";
import { Menu, X, User, LogOut } from "lucide-react";
import { ROUTES } from "@/lib/utils";
import { useAuthStore } from "@/store/auth";
import { authApi } from "@/api";
import ThemeToggle from "@/components/ThemeToggle";

const NAV_LINKS = [
  { href: ROUTES.EVENTS,        label: "Events" },
  { href: "/#how-it-works",     label: "How It Works" },
  { href: "/#why",              label: "Why uduXPass" },
];

export default function Navbar() {
  const [open, setOpen] = useState(false);
  const [scrolled, setScrolled] = useState(false);
  const pathname = usePathname();
  const { isAuthenticated, user, clear } = useAuthStore();

  useEffect(() => {
    const onScroll = () => setScrolled(window.scrollY > 12);
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => window.removeEventListener("scroll", onScroll);
  }, []);

  const isActive = (href: string) => {
    // Hash anchors (e.g. "/#tour") are in-page jumps, not route-active states
    if (href.includes("#")) return false;
    return href === ROUTES.HOME ? pathname === href : !!pathname?.startsWith(href);
  };

  const handleLogout = async () => {
    try { await authApi.logout(); } catch {}
    clear();
    // Also drop the non-HttpOnly access_token cookie so no phantom session lingers (the
    // checkout gate and request interceptor both fall back to this cookie).
    document.cookie = "access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Lax; Secure";
    setOpen(false);
  };

  return (
    <header className="fixed top-0 inset-x-0 z-50 h-16">
      {/* Backdrop — always solid (light theme), shadow deepens on scroll */}
      <div
        className={`absolute inset-0 bg-[var(--color-bg-primary)]/90 backdrop-blur-xl border-b transition-all duration-300 ${
          scrolled
            ? "border-[var(--color-border-secondary)] shadow-[var(--shadow-sm)]"
            : "border-[var(--color-border-secondary)]/60"
        }`}
      />

      <nav className="relative max-w-7xl mx-auto h-full px-4 sm:px-6 flex items-center justify-between">
        {/* Logo */}
        <Link href={ROUTES.HOME} className="flex items-center gap-2 group">
          <div
            className="w-8 h-8 rounded-lg flex items-center justify-center shadow-[var(--shadow-brand)] group-hover:scale-105 transition-transform duration-150"
            style={{ background: "linear-gradient(135deg, #FF5A1F, #FF8C42)" }}
          >
            <svg viewBox="0 0 24 24" className="w-[18px] h-[18px]" fill="none" stroke="#fff" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round">
              <path d="M12 2 2 7l10 5 10-5-10-5zM2 17l10 5 10-5M2 12l10 5 10-5" />
            </svg>
          </div>
          <span className="font-black text-lg tracking-tight">
            udu<span className="text-[var(--color-brand-500)]">X</span>Pass
          </span>
        </Link>

        {/* Desktop nav */}
        <div className="hidden md:flex items-center gap-1">
          {NAV_LINKS.map((link) => {
            const active = isActive(link.href);
            return (
              <Link
                key={link.href}
                href={link.href}
                className={`relative px-4 py-2 rounded-lg text-sm font-medium transition-colors ${
                  active
                    ? "text-[var(--color-text-primary)]"
                    : "text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:bg-[var(--color-bg-secondary)]"
                }`}
              >
                {link.label}
                {active && (
                  <span className="absolute left-4 right-4 -bottom-0.5 h-0.5 rounded-full bg-[image:var(--gradient-brand)]" />
                )}
              </Link>
            );
          })}
        </div>

        {/* Desktop actions */}
        <div className="hidden md:flex items-center gap-2">
          <ThemeToggle withLabel />
          {isAuthenticated() ? (
            <>
              <Link
                href={ROUTES.DASHBOARD}
                className="flex items-center gap-2 px-4 py-2 rounded-lg text-sm font-medium text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:bg-[var(--color-bg-secondary)] transition-colors"
              >
                <User className="w-4 h-4" />
                {user?.first_name ?? "Account"}
              </Link>
              <button
                onClick={handleLogout}
                className="flex items-center gap-2 px-4 py-2 rounded-lg text-sm text-[var(--color-text-tertiary)] hover:text-[var(--color-error-fg)] transition-colors"
              >
                <LogOut className="w-4 h-4" />
              </button>
            </>
          ) : (
            <>
              <Link href={ROUTES.LOGIN} className="px-4 py-2 text-sm font-medium text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] transition-colors">
                Sign In
              </Link>
              <Link
                href={ROUTES.REGISTER}
                className="px-5 py-2 rounded-xl text-sm font-semibold bg-[image:var(--gradient-brand)] text-[var(--color-bg-primary)] hover:opacity-90 transition-opacity shadow-[var(--shadow-brand)]"
              >
                Get Tickets
              </Link>
            </>
          )}
        </div>

        {/* Mobile menu button (theme switch lives inside the menu, clearly labelled) */}
        <button
          className="md:hidden p-2 text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)]"
          onClick={() => setOpen(!open)}
          aria-label="Toggle menu"
        >
          {open ? <X className="w-5 h-5" /> : <Menu className="w-5 h-5" />}
        </button>
      </nav>

      {/* Mobile menu */}
      <AnimatePresence>
        {open && (
          <motion.div
            initial={{ opacity: 0, y: -8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={{ opacity: 0, y: -8 }}
            transition={{ duration: 0.2 }}
            className="md:hidden absolute top-16 inset-x-0 bg-[var(--color-bg-secondary)] border-b border-[var(--color-border-primary)] px-4 py-4 space-y-1"
          >
            {NAV_LINKS.map((link) => (
              <Link
                key={link.href}
                href={link.href}
                onClick={() => setOpen(false)}
                className="block px-4 py-3 rounded-xl text-sm font-medium text-[var(--color-text-secondary)] hover:bg-[var(--color-bg-tertiary)] hover:text-[var(--color-text-primary)] transition-colors"
              >
                {link.label}
              </Link>
            ))}
            {/* Appearance / theme — clearly labelled so it's obvious on mobile */}
            <div className="pt-3 border-t border-[var(--color-border-secondary)] flex items-center justify-between px-4 py-2">
              <span className="text-sm font-medium text-[var(--color-text-secondary)]">Appearance</span>
              <ThemeToggle withLabel />
            </div>
            <div className="pt-1 flex flex-col gap-2">
              {isAuthenticated() ? (
                <>
                  <Link href={ROUTES.DASHBOARD} onClick={() => setOpen(false)}
                    className="px-4 py-3 rounded-xl text-sm font-medium text-[var(--color-text-secondary)]">
                    My Account
                  </Link>
                  <button onClick={handleLogout} className="px-4 py-3 rounded-xl text-sm text-left text-[var(--color-error-fg)]">
                    Sign Out
                  </button>
                </>
              ) : (
                <>
                  <Link href={ROUTES.LOGIN} onClick={() => setOpen(false)}
                    className="px-4 py-3 rounded-xl text-sm font-medium text-[var(--color-text-secondary)]">
                    Sign In
                  </Link>
                  <Link href={ROUTES.REGISTER} onClick={() => setOpen(false)}
                    className="px-4 py-3 rounded-xl text-sm font-semibold bg-[var(--color-brand-600)] text-[var(--color-bg-primary)] text-center">
                    Get Tickets
                  </Link>
                </>
              )}
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </header>
  );
}
