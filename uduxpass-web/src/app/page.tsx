/* eslint-disable @typescript-eslint/no-explicit-any */
import type { Metadata } from "next";
import Link from "next/link";
import { MapPin, Clock, ChevronRight, Zap, Shield, Ticket, Smartphone } from "lucide-react";
import Navbar from "@/components/layout/Navbar";
import { formatCurrency, formatDate, ROUTES } from "@/lib/utils";

export const metadata: Metadata = {
  title: "uduXPass — Premium Concert Ticketing",
  description: "Get your tickets to Davido's 5IVE THE CONCERT — the biggest tour in Nigerian music history.",
};

/* Server-side data fetch — revalidate every 60s */
async function getEvents() {
  try {
    const res = await fetch(
      `${process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080"}/api/v1/events?status=published&limit=6`,
      { next: { revalidate: 60 } }
    );
    if (!res.ok) return MOCK_EVENTS;
    const json = await res.json();
    return json.data ?? MOCK_EVENTS;
  } catch {
    return MOCK_EVENTS;
  }
}

/* Mock data for dev / API-down fallback */
const MOCK_EVENTS = [
  { id: "e1", name: "5IVE THE CONCERT — Lagos",        slug: "davido-5ive-lagos",  city: "Lagos",        venue: "Eko Convention Centre",          starts_at: "2026-07-18T20:00:00Z", currency: "NGN", tiers: [{ available: 312, price: 10000 }] },
  { id: "e2", name: "5IVE THE CONCERT — Abuja",        slug: "davido-5ive-abuja",  city: "Abuja",        venue: "International Conference Centre", starts_at: "2026-07-25T20:00:00Z", currency: "NGN", tiers: [{ available: 890, price: 10000 }] },
  { id: "e3", name: "5IVE THE CONCERT — Port Harcourt",slug: "davido-5ive-ph",     city: "Port Harcourt",venue: "Carnival Arena",                  starts_at: "2026-08-01T20:00:00Z", currency: "NGN", tiers: [{ available: 2100, price: 8000  }] },
  { id: "e4", name: "5IVE THE CONCERT — Kano",         slug: "davido-5ive-kano",   city: "Kano",         venue: "Coronation Hall",                 starts_at: "2026-08-08T20:00:00Z", currency: "NGN", tiers: [{ available: 3000, price: 7000  }] },
  { id: "e5", name: "5IVE THE CONCERT — Accra",        slug: "davido-5ive-accra",  city: "Accra",        venue: "Accra Sports Stadium",            starts_at: "2026-08-15T20:00:00Z", currency: "USD", tiers: [{ available: 4200, price: 35    }] },
];

const FEATURES = [
  { icon: Zap,        title: "Instant Delivery",     desc: "QR tickets delivered to your phone within seconds of payment." },
  { icon: Shield,     title: "Fraud-Proof QR",       desc: "RSA-256 signed tickets. Each code is unique and tamper-proof." },
  { icon: Ticket,     title: "Flexible Tiers",       desc: "GA to VVIP — choose the experience that fits you." },
  { icon: Smartphone, title: "Pay with MoMo or Card",desc: "MTN MoMo and all major cards accepted. No bank account needed." },
];

export default async function HomePage() {
  const events = await getEvents();

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />

      {/* ── Hero Section ─────────────────────────────────────────────────── */}
      <section className="relative pt-16 min-h-[92dvh] flex items-center overflow-hidden">
        {/* Radial glow */}
        <div className="absolute inset-0 bg-hero-gradient pointer-events-none" aria-hidden />
        {/* Grid pattern */}
        <div
          className="absolute inset-0 opacity-[0.03] pointer-events-none"
          style={{ backgroundImage: "linear-gradient(var(--color-border-primary) 1px, transparent 1px), linear-gradient(90deg, var(--color-border-primary) 1px, transparent 1px)", backgroundSize: "40px 40px" }}
          aria-hidden
        />

        <div className="relative max-w-7xl mx-auto px-4 sm:px-6 py-20 grid lg:grid-cols-2 gap-16 items-center">
          {/* Left — copy */}
          <div className="animate-slide-up">
            <div className="inline-flex items-center gap-2 px-3 py-1.5 rounded-full border border-[var(--color-brand-700)] bg-[var(--color-brand-950)]/60 text-[var(--color-brand-400)] text-xs font-semibold uppercase tracking-widest mb-6">
              <span className="w-1.5 h-1.5 rounded-full bg-[var(--color-brand-500)] animate-pulse" />
              Official Ticket Partner
            </div>

            <h1 className="text-5xl sm:text-6xl lg:text-7xl font-black leading-none tracking-tight mb-6">
              Davido<br />
              <span className="text-gradient">5IVE THE</span><br />
              CONCERT
            </h1>

            <p className="text-lg text-[var(--color-text-secondary)] mb-8 max-w-md leading-relaxed">
              Five cities. One legend. The biggest tour in Nigerian music history.
              Secure your ticket today — limited capacity per city.
            </p>

            <div className="flex flex-wrap gap-3">
              <Link
                href={ROUTES.EVENTS}
                className="inline-flex items-center gap-2 px-6 py-3.5 rounded-2xl bg-[var(--color-brand-600)] hover:bg-[var(--color-brand-500)] text-[var(--color-bg-primary)] font-bold text-base transition-colors shadow-brand"
              >
                Get Tickets <ChevronRight className="w-4 h-4" />
              </Link>
              <Link
                href="/#tour"
                className="inline-flex items-center gap-2 px-6 py-3.5 rounded-2xl border border-[var(--color-border-primary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:bg-[var(--color-bg-secondary)] font-medium text-base transition-colors"
              >
                Tour Dates
              </Link>
            </div>

            {/* Social proof */}
            <div className="mt-10 flex items-center gap-6 text-sm text-[var(--color-text-tertiary)]">
              <span><strong className="text-[var(--color-text-primary)]">50,000+</strong> tickets sold</span>
              <span>·</span>
              <span><strong className="text-[var(--color-text-primary)]">5</strong> cities</span>
              <span>·</span>
              <span><strong className="text-[var(--color-text-primary)]">1</strong> legend</span>
            </div>
          </div>

          {/* Right — event card stack */}
          <div className="relative hidden lg:block">
            <div className="relative w-full aspect-[4/5] max-w-sm ml-auto">
              {/* Background cards (decorative) */}
              <div className="absolute inset-0 translate-x-4 translate-y-4 rounded-3xl bg-[var(--color-brand-900)]/40 border border-[var(--color-brand-800)]/30" />
              <div className="absolute inset-0 translate-x-2 translate-y-2 rounded-3xl bg-[var(--color-brand-900)]/60 border border-[var(--color-brand-800)]/50" />

              {/* Main card */}
              <div className="relative rounded-3xl bg-[var(--color-bg-secondary)] border border-[var(--color-border-primary)] overflow-hidden h-full">
                <div className="absolute inset-0 bg-gradient-to-b from-[var(--color-brand-900)]/30 via-transparent to-[var(--color-bg-secondary)]" />
                <div className="absolute bottom-0 inset-x-0 p-6">
                  <div className="text-xs font-semibold text-[var(--color-brand-400)] uppercase tracking-widest mb-2">Next Show</div>
                  <h3 className="text-xl font-black leading-tight mb-1">{events[0]?.name}</h3>
                  <p className="text-sm text-[var(--color-text-secondary)] flex items-center gap-1.5">
                    <MapPin className="w-3.5 h-3.5" />{events[0]?.venue}
                  </p>
                  <p className="text-sm text-[var(--color-text-tertiary)] flex items-center gap-1.5 mt-1">
                    <Clock className="w-3.5 h-3.5" />{events[0] ? formatDate(events[0].starts_at) : ""}
                  </p>
                  <div className="mt-4 flex items-center justify-between">
                    <span className="text-lg font-black text-[var(--color-brand-400)]">
                      from {events[0] ? formatCurrency(events[0].tiers[0]?.price ?? 0, events[0].currency) : ""}
                    </span>
                    <span className="text-xs text-[var(--color-success-fg)] font-medium">
                      {events[0]?.tiers[0]?.available} left
                    </span>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* ── Tour Dates ───────────────────────────────────────────────────── */}
      <section id="tour" className="max-w-7xl mx-auto px-4 sm:px-6 py-24">
        <div className="flex items-end justify-between mb-10">
          <div>
            <p className="text-xs font-semibold text-[var(--color-brand-400)] uppercase tracking-widest mb-2">5-City Tour</p>
            <h2 className="text-3xl sm:text-4xl font-black tracking-tight">Tour Dates</h2>
          </div>
          <Link
            href={ROUTES.EVENTS}
            className="text-sm font-medium text-[var(--color-brand-400)] hover:text-[var(--color-brand-300)] flex items-center gap-1 transition-colors"
          >
            All events <ChevronRight className="w-4 h-4" />
          </Link>
        </div>

        <div className="space-y-3">
          {events.map((event: any, idx: number) => {
            const minPrice = event.tiers?.[0]?.price ?? 0;
            const available = event.tiers?.[0]?.available ?? 0;
            const soldOut = available === 0;

            return (
              <Link
                key={event.id}
                href={ROUTES.eventDetail(event.slug)}
                className="group flex items-center gap-4 sm:gap-6 p-4 sm:p-5 rounded-2xl bg-[var(--color-bg-secondary)] border border-[var(--color-border-secondary)] hover:border-[var(--color-border-brand)] transition-all duration-200 hover:bg-[var(--color-bg-tertiary)]"
              >
                {/* Tour stop number */}
                <div className="flex-shrink-0 w-10 h-10 rounded-xl bg-[var(--color-bg-tertiary)] border border-[var(--color-border-primary)] flex items-center justify-center text-sm font-black text-[var(--color-brand-400)]">
                  {String(idx + 1).padStart(2, "0")}
                </div>

                <div className="flex-1 min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="font-bold text-base truncate">{event.name}</span>
                    {soldOut && (
                      <span className="px-2 py-0.5 rounded-full text-xs font-semibold bg-[var(--color-error-bg)] text-[var(--color-error-fg)]">Sold Out</span>
                    )}
                    {!soldOut && available < 200 && (
                      <span className="px-2 py-0.5 rounded-full text-xs font-semibold bg-[var(--color-warning-bg)] text-[var(--color-warning-fg)]">Low Stock</span>
                    )}
                  </div>
                  <div className="flex items-center gap-3 mt-1 text-sm text-[var(--color-text-tertiary)]">
                    <span className="flex items-center gap-1"><MapPin className="w-3.5 h-3.5" />{event.venue}</span>
                    <span className="hidden sm:flex items-center gap-1"><Clock className="w-3.5 h-3.5" />{formatDate(event.starts_at)}</span>
                  </div>
                </div>

                <div className="flex-shrink-0 flex items-center gap-4">
                  <div className="hidden sm:block text-right">
                    <div className="text-sm font-bold text-[var(--color-brand-400)]">from {formatCurrency(minPrice, event.currency)}</div>
                    {!soldOut && <div className="text-xs text-[var(--color-text-tertiary)]">{available.toLocaleString()} available</div>}
                  </div>
                  <ChevronRight className="w-5 h-5 text-[var(--color-text-tertiary)] group-hover:text-[var(--color-brand-400)] group-hover:translate-x-0.5 transition-all" />
                </div>
              </Link>
            );
          })}
        </div>
      </section>

      {/* ── Features Section ─────────────────────────────────────────────── */}
      <section id="how" className="max-w-7xl mx-auto px-4 sm:px-6 py-24 border-t border-[var(--color-border-secondary)]">
        <div className="text-center mb-14">
          <p className="text-xs font-semibold text-[var(--color-brand-400)] uppercase tracking-widest mb-3">Why uduXPass</p>
          <h2 className="text-3xl sm:text-4xl font-black tracking-tight">Built for African concert fans</h2>
          <p className="mt-4 text-[var(--color-text-secondary)] max-w-md mx-auto">
            No hidden fees, no sold-out surprises. Just fast, secure tickets delivered to your phone.
          </p>
        </div>

        <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-6">
          {FEATURES.map((feat) => (
            <div key={feat.title} className="p-6 rounded-2xl bg-[var(--color-bg-secondary)] border border-[var(--color-border-secondary)] hover:border-[var(--color-border-brand)] transition-colors group">
              <div className="w-11 h-11 rounded-xl bg-[var(--color-brand-950)] border border-[var(--color-brand-800)]/50 flex items-center justify-center mb-4 group-hover:scale-110 transition-transform duration-200">
                <feat.icon className="w-5 h-5 text-[var(--color-brand-400)]" />
              </div>
              <h3 className="font-bold mb-2">{feat.title}</h3>
              <p className="text-sm text-[var(--color-text-secondary)] leading-relaxed">{feat.desc}</p>
            </div>
          ))}
        </div>
      </section>

      {/* ── CTA ──────────────────────────────────────────────────────────── */}
      <section className="max-w-7xl mx-auto px-4 sm:px-6 pb-24">
        <div className="relative overflow-hidden rounded-3xl bg-gradient-to-br from-[var(--color-brand-900)] via-[var(--color-bg-tertiary)] to-[var(--color-bg-secondary)] border border-[var(--color-border-brand)] p-10 sm:p-16 text-center">
          <div className="absolute inset-0 bg-hero-gradient opacity-50 pointer-events-none" aria-hidden />
          <p className="text-xs font-semibold text-[var(--color-brand-400)] uppercase tracking-widest mb-4">Limited Tickets Remaining</p>
          <h2 className="text-3xl sm:text-5xl font-black tracking-tight mb-5">
            Don&apos;t miss your city&apos;s show
          </h2>
          <p className="text-[var(--color-text-secondary)] mb-8 max-w-sm mx-auto">
            Tickets are selling fast. Secure yours now and we&apos;ll deliver your QR code instantly.
          </p>
          <Link
            href={ROUTES.EVENTS}
            className="inline-flex items-center gap-2 px-8 py-4 rounded-2xl bg-[var(--color-brand-600)] hover:bg-[var(--color-brand-500)] text-[var(--color-bg-primary)] font-bold text-base transition-colors shadow-brand"
          >
            Buy Tickets Now <ChevronRight className="w-5 h-5" />
          </Link>
        </div>
      </section>

      {/* ── Footer ───────────────────────────────────────────────────────── */}
      <footer className="border-t border-[var(--color-border-secondary)] py-10">
        <div className="max-w-7xl mx-auto px-4 sm:px-6 flex flex-col sm:flex-row items-center justify-between gap-4 text-sm text-[var(--color-text-tertiary)]">
          <span className="font-bold text-[var(--color-text-primary)]">uduXPass</span>
          <span>© 2026 uduXPass. All rights reserved.</span>
          <div className="flex gap-4">
            <Link href="#" className="hover:text-[var(--color-text-secondary)] transition-colors">Privacy</Link>
            <Link href="#" className="hover:text-[var(--color-text-secondary)] transition-colors">Terms</Link>
            <Link href="/admin/login" className="hover:text-[var(--color-text-secondary)] transition-colors">Admin</Link>
          </div>
        </div>
      </footer>
    </main>
  );
}
