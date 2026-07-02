import type { Metadata } from "next";
import Link from "next/link";
import Image from "next/image";
import {
  MapPin, Clock, ChevronRight,
  Zap, Shield, Ticket, Smartphone,
  Users, Star, TrendingUp,
} from "lucide-react";
import Navbar from "@/components/layout/Navbar";
import Footer from "@/components/layout/Footer";
import { formatCurrency, formatDate, ROUTES } from "@/lib/utils";
import { apiV1 } from "@/lib/apiBase";

export const metadata: Metadata = {
  title: "uduXPass — Africa's Premier Event Ticketing Platform",
  description:
    "Buy tickets to concerts, festivals, shows and live events across Africa. Secure QR tickets delivered instantly. Pay with MoMo or card.",
  keywords: [
    "event tickets", "concert tickets", "Nigeria", "Africa",
    "uduXPass", "live events", "Lagos", "Abuja", "Ghana", "festival tickets",
  ],
  openGraph: {
    title: "uduXPass — Africa's Premier Event Ticketing Platform",
    description: "Secure tickets to Africa's biggest live events. Instant QR delivery, fraud-proof, mobile-first.",
    type: "website",
  },
};

// Force dynamic rendering — this page fetches live event data at request time.
// Avoids build-time fetch timeouts when the backend is not yet deployed.
export const dynamic = "force-dynamic";

/* ── Server-side data fetch ── revalidate every 60 s ─────────────────────── */
async function getFeaturedEvents() {
  try {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 5000); // 5 s max
    const res = await fetch(
      apiV1("/events?status=on_sale&limit=6"),
      { next: { revalidate: 60 }, signal: controller.signal },
    );
    clearTimeout(timeout);
    if (!res.ok) throw new Error("fetch failed");
    const json = await res.json();
    // Accept both array and paginated response shapes
    const items = Array.isArray(json.data) ? json.data : json.data?.events ?? json.data?.items ?? [];
    // Return real events only. Never fall back to fake placeholders — their slugs
    // don't exist and would 404. An empty list renders a proper empty state instead.
    return items;
  } catch {
    return [];
  }
}

/* ── Static content ───────────────────────────────────────────────────────── */
const FEATURES = [
  {
    icon: Zap,
    title: "Instant Delivery",
    desc: "QR tickets land in your inbox within seconds of payment confirmation.",
  },
  {
    icon: Shield,
    title: "Fraud-Proof QR",
    desc: "Every ticket is RSA-256 signed. Unique, tamper-proof, and verified at the gate.",
  },
  {
    icon: Smartphone,
    title: "MoMo & Card",
    desc: "Pay with MTN MoMo, Paystack, or any major debit/credit card.",
  },
  {
    icon: Ticket,
    title: "Every Tier, Every Show",
    desc: "GA, VIP, VVIP, table packages — organisers set the tiers, you choose your experience.",
  },
];

const HOW_IT_WORKS = [
  { step: "01", title: "Find Your Event", desc: "Browse concerts, festivals, and shows happening near you." },
  { step: "02", title: "Choose Your Tier", desc: "Select GA, VIP or any available tier and pick your quantity." },
  { step: "03", title: "Pay Securely", desc: "Complete payment with MoMo or card — takes under 60 seconds." },
  { step: "04", title: "Show Your QR", desc: "Your ticket arrives by email. Present the QR at the gate — scans once." },
];

const STATS = [
  { icon: Users,     value: "50,000+", label: "Tickets Sold" },
  { icon: Star,      value: "4.9 / 5", label: "Customer Rating" },
  { icon: TrendingUp,value: "99.9%",   label: "Scan Success Rate" },
];

/* ═══════════════════════════════════════════════════════════════════════════ */
export default async function HomePage() {
  const events = await getFeaturedEvents();

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />

      {/* ── HERO ─────────────────────────────────────────────────────────── */}
      <section className="relative pt-16 min-h-[90dvh] flex items-center overflow-hidden">
        {/* Background glow */}
        <div className="absolute inset-0 bg-hero-gradient pointer-events-none" aria-hidden />
        {/* Subtle grid */}
        <div
          className="absolute inset-0 opacity-[0.03] pointer-events-none"
          style={{
            backgroundImage:
              "linear-gradient(var(--color-border-primary) 1px, transparent 1px), linear-gradient(90deg, var(--color-border-primary) 1px, transparent 1px)",
            backgroundSize: "40px 40px",
          }}
          aria-hidden
        />

        <div className="relative max-w-7xl mx-auto px-4 sm:px-6 py-24 grid lg:grid-cols-2 gap-16 items-center">
          {/* Left — copy */}
          <div className="animate-slide-up">
            <div className="inline-flex items-center gap-2 px-3 py-1.5 rounded-full border border-[var(--color-brand-200)] bg-[var(--color-brand-50)] text-[var(--color-brand-700)] text-xs font-semibold uppercase tracking-widest mb-6">
              <span className="w-1.5 h-1.5 rounded-full bg-[var(--color-brand-500)] animate-pulse" />
              Africa&apos;s Premier Ticketing Platform
            </div>

            <h1 className="text-5xl sm:text-6xl lg:text-7xl font-black leading-none tracking-tight mb-6">
              Your Ticket<br />
              to Every<br />
              <span className="text-gradient">Live Moment</span>
            </h1>

            <p className="text-lg text-[var(--color-text-secondary)] mb-8 max-w-md leading-relaxed">
              Concerts, festivals, comedy nights, gospel shows — discover and book
              tickets to Africa&apos;s best live events. Instant QR delivery, zero stress.
            </p>

            <div className="flex flex-wrap gap-3">
              <Link
                href={ROUTES.EVENTS}
                className="inline-flex items-center gap-2 px-6 py-3.5 rounded-2xl bg-[var(--color-brand-500)] hover:bg-[var(--color-brand-600)] text-[var(--color-text-on-brand)] font-bold text-base transition-colors shadow-[var(--shadow-brand)]"
              >
                Browse Events <ChevronRight className="w-4 h-4" />
              </Link>
              <Link
                href="/#how-it-works"
                className="inline-flex items-center gap-2 px-6 py-3.5 rounded-2xl border border-[var(--color-border-primary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:bg-[var(--color-bg-secondary)] font-medium text-base transition-colors"
              >
                How It Works
              </Link>
            </div>

            {/* Stats row */}
            <div className="mt-12 flex flex-wrap items-center gap-6 text-sm text-[var(--color-text-tertiary)] divide-x divide-[var(--color-border-secondary)]">
              {STATS.map((s, i) => (
                <div key={s.label} className={i > 0 ? "pl-6" : ""}>
                  <span className="text-[var(--color-text-primary)] font-black">{s.value}</span>
                  &nbsp;{s.label}
                </div>
              ))}
            </div>
          </div>

          {/* Right — live event card (only when there's a real event to feature) */}
          {events.length > 0 && (
          <div className="relative hidden lg:block">
            <div className="relative w-full aspect-[4/5] max-w-sm ml-auto">
              <div className="absolute inset-0 translate-x-4 translate-y-4 rounded-3xl bg-[var(--color-accent-200)]/50 border border-[var(--color-accent-300)]/40" />
              <div className="absolute inset-0 translate-x-2 translate-y-2 rounded-3xl bg-[var(--color-brand-200)]/60 border border-[var(--color-brand-300)]/50" />
              <div className="relative rounded-3xl bg-[var(--color-bg-secondary)] border border-[var(--color-border-primary)] overflow-hidden h-full">
                {(events[0]?.event_image_url ?? events[0]?.banner_url ?? events[0]?.thumbnail_url) ? (
                  <Image
                    src={events[0].event_image_url ?? events[0].banner_url ?? events[0].thumbnail_url}
                    alt={events[0]?.name ?? "Featured event"}
                    fill
                    sizes="(min-width: 1024px) 24rem, 0px"
                    className="object-cover"
                    priority
                  />
                ) : (
                  <div className="absolute inset-0 bg-gradient-to-br from-[var(--color-brand-800)] via-[var(--color-bg-tertiary)] to-[var(--color-accent-900)]" />
                )}
                <div className="absolute inset-0 img-overlay" />
                <div className="absolute bottom-0 inset-x-0 p-6">
                  <div className="inline-flex items-center gap-1.5 text-xs font-semibold text-[var(--color-brand-300)] uppercase tracking-widest mb-2">
                    <span className="w-1.5 h-1.5 rounded-full bg-[var(--color-brand-400)] animate-pulse" />
                    On Sale Now
                  </div>
                  <h3 className="text-xl font-black leading-tight mb-1 text-white">{events[0]?.name}</h3>
                  <p className="text-sm text-white/80 flex items-center gap-1.5">
                    <MapPin className="w-3.5 h-3.5" />
                    {events[0]?.venue ?? events[0]?.venue_name ?? ""}
                  </p>
                  <p className="text-sm text-white/65 flex items-center gap-1.5 mt-1">
                    <Clock className="w-3.5 h-3.5" />
                    {events[0] ? formatDate(events[0].starts_at ?? events[0].event_date) : ""}
                  </p>
                  <div className="mt-4 flex items-center justify-between">
                    <span className="text-lg font-black text-[var(--color-brand-300)]">
                      from {events[0]
                        ? formatCurrency(events[0].min_price ?? events[0].tiers?.[0]?.price ?? 0, events[0].currency)
                        : ""}
                    </span>
                    {(events[0]?.tiers?.[0]?.available ?? 0) > 0 && (
                      <span className="text-xs text-emerald-300 font-medium">
                        {events[0].tiers[0].available.toLocaleString()} left
                      </span>
                    )}
                  </div>
                </div>
              </div>
            </div>
          </div>
          )}
        </div>
      </section>

      {/* ── FEATURED EVENTS ──────────────────────────────────────────────── */}
      <section id="events" className="ux-section max-w-[1400px] mx-auto">
        <div className="ux-section-header">
          <h2 className="ux-section-title">Featured <em>Events</em></h2>
          <Link href={ROUTES.EVENTS} className="ux-see-all">
            View all events <ChevronRight className="w-4 h-4" />
          </Link>
        </div>

        {/* Category pills (browse by type) */}
        {events.length > 0 && (
          <div className="ux-cat-row flex gap-2 mb-8 flex-wrap">
            {["All Events", "Music", "Comedy", "Festival", "Sports", "Nightlife"].map((c, i) => (
              <Link key={c} href={ROUTES.EVENTS} className={`ux-cat-pill${i === 0 ? " active" : ""}`}>{c}</Link>
            ))}
          </div>
        )}

        {events.length > 0 && (
          <div className="ux-events-grid">
            {/* eslint-disable-next-line @typescript-eslint/no-explicit-any */}
            {events.map((event: any) => {
              const minPrice = event.min_price ?? event.tiers?.[0]?.price ?? 0;
              const soldOut = event.status === "sold_out";
              const slug = event.slug ?? event.id;
              const city = event.city ?? event.venue_city ?? "";
              const venue = event.venue ?? event.venue_name ?? "";
              const date = event.starts_at ?? event.event_date ?? "";
              const img = event.thumbnail_url ?? event.event_image_url ?? event.banner_url ?? "";
              return (
                <Link key={event.id} href={ROUTES.eventDetail(slug)} className="ux-ec group">
                  <div className="ux-ec-img bg-[var(--color-bg-tertiary)]">
                    {img && (
                      <Image src={img} alt={event.name} fill sizes="(max-width:620px) 100vw, (max-width:1100px) 50vw, 25vw"
                        className="object-cover transition-transform duration-300 group-hover:scale-105" />
                    )}
                    {event.has_livestream && (
                      <div className="ux-ec-badges">
                        <span className="ux-ec-live"><span className="ux-ec-live-dot" />LIVE STREAM</span>
                      </div>
                    )}
                  </div>
                  <div className="ux-ec-body">
                    <div className="ux-ec-name">{event.name}</div>
                    {date && (
                      <div className="ux-ec-meta"><Clock className="w-3.5 h-3.5" />{formatDate(date)}</div>
                    )}
                    {venue && (
                      <div className="ux-ec-meta"><MapPin className="w-3.5 h-3.5" />{venue}{city ? `, ${city}` : ""}</div>
                    )}
                    <div className="ux-ec-footer">
                      <span className="ux-ec-price">From {formatCurrency(minPrice, event.currency)}</span>
                      {soldOut ? (
                        <span className="ux-ec-avail text-[var(--color-error-fg)]">Sold Out</span>
                      ) : (
                        <span className="ux-ec-avail"><span className="ux-avail-dot" />Available</span>
                      )}
                    </div>
                  </div>
                </Link>
              );
            })}
          </div>
        )}

        <div>
          {/* Empty state — no live events right now (e.g. just after launch) */}
          {events.length === 0 && (
            <div className="rounded-2xl border border-[var(--color-border-secondary)] bg-[image:var(--gradient-surface)] px-6 py-16 text-center">
              <div className="w-14 h-14 rounded-2xl bg-[var(--color-brand-50)] border border-[var(--color-brand-200)] flex items-center justify-center mx-auto mb-4">
                <Ticket className="w-7 h-7 text-[var(--color-brand-600)]" />
              </div>
              <h3 className="text-lg font-black">No live events right now</h3>
              <p className="text-sm text-[var(--color-text-secondary)] mt-1 max-w-md mx-auto">
                Fresh concerts, festivals and shows are dropping soon. Check back shortly — or follow us to hear first.
              </p>
              <div className="mt-5 flex flex-wrap items-center justify-center gap-3">
                <Link href={ROUTES.EVENTS}
                  className="inline-flex items-center gap-2 px-5 py-2.5 rounded-xl bg-[var(--color-brand-500)] hover:bg-[var(--color-brand-600)] text-[var(--color-text-on-brand)] font-bold text-sm transition-colors shadow-[var(--shadow-brand)]">
                  View all events <ChevronRight className="w-4 h-4" />
                </Link>
                <a href="https://instagram.com/uduxpass" target="_blank" rel="noopener noreferrer"
                  className="inline-flex items-center gap-2 px-5 py-2.5 rounded-xl border border-[var(--color-border-primary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:border-[var(--color-border-brand)] font-medium text-sm transition-colors">
                  Follow for updates
                </a>
              </div>
            </div>
          )}
        </div>
      </section>

      {/* ── HOW IT WORKS ─────────────────────────────────────────────────── */}
      <section
        id="how-it-works"
        className="max-w-7xl mx-auto px-4 sm:px-6 py-24 border-t border-[var(--color-border-secondary)] scroll-mt-20"
      >
        <div className="text-center mb-14">
          <p className="text-xs font-semibold text-[var(--color-brand-600)] uppercase tracking-widest mb-3">
            Simple &amp; Fast
          </p>
          <h2 className="text-3xl sm:text-4xl font-black tracking-tight">How It Works</h2>
        </div>

        <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-6">
          {HOW_IT_WORKS.map((step) => (
            <div
              key={step.step}
              className="p-6 rounded-2xl bg-[image:var(--gradient-surface)] border border-[var(--color-border-secondary)] card-glow-hover"
            >
              <div className="text-4xl font-black text-gradient mb-4 leading-none">
                {step.step}
              </div>
              <h3 className="font-bold mb-2">{step.title}</h3>
              <p className="text-sm text-[var(--color-text-secondary)] leading-relaxed">
                {step.desc}
              </p>
            </div>
          ))}
        </div>
      </section>

      {/* ── WHY uduXPASS ─────────────────────────────────────────────────── */}
      <section id="why" className="max-w-7xl mx-auto px-4 sm:px-6 py-24 border-t border-[var(--color-border-secondary)] scroll-mt-20">
        <div className="text-center mb-14">
          <p className="text-xs font-semibold text-[var(--color-brand-600)] uppercase tracking-widest mb-3">
            Why uduXPass
          </p>
          <h2 className="text-3xl sm:text-4xl font-black tracking-tight">
            Built for African live events
          </h2>
          <p className="mt-4 text-[var(--color-text-secondary)] max-w-md mx-auto">
            No hidden fees. No overselling. Just fast, secure tickets delivered to your phone.
          </p>
        </div>

        <div className="grid sm:grid-cols-2 lg:grid-cols-4 gap-6">
          {FEATURES.map((feat) => (
            <div
              key={feat.title}
              className="p-6 rounded-2xl bg-[image:var(--gradient-surface)] border border-[var(--color-border-secondary)] card-glow-hover group"
            >
              <div className="w-11 h-11 rounded-xl bg-[image:var(--gradient-brand)] flex items-center justify-center mb-4 shadow-[var(--shadow-brand)] group-hover:scale-110 transition-transform duration-200">
                <feat.icon className="w-5 h-5 text-[var(--color-bg-primary)]" />
              </div>
              <h3 className="font-bold mb-2">{feat.title}</h3>
              <p className="text-sm text-[var(--color-text-secondary)] leading-relaxed">
                {feat.desc}
              </p>
            </div>
          ))}
        </div>
      </section>

      {/* ── CTA ──────────────────────────────────────────────────────────── */}
      <section className="max-w-7xl mx-auto px-4 sm:px-6 pb-24">
        <div className="relative overflow-hidden rounded-3xl bg-[var(--color-brand-50)] border border-[var(--color-brand-200)] p-10 sm:p-16 text-center">
          <div className="absolute inset-0 bg-hero-gradient pointer-events-none" aria-hidden />
          <p className="relative text-xs font-semibold text-[var(--color-brand-700)] uppercase tracking-widest mb-4">
            Don&apos;t miss out
          </p>
          <h2 className="relative text-3xl sm:text-5xl font-black tracking-tight mb-5">
            Your next live experience<br />is one tap away
          </h2>
          <p className="relative text-[var(--color-text-secondary)] mb-8 max-w-sm mx-auto">
            Tickets sell fast. Browse events now and secure yours — QR code delivered instantly.
          </p>
          <Link
            href={ROUTES.EVENTS}
            className="relative inline-flex items-center gap-2 px-8 py-4 rounded-2xl bg-[var(--color-brand-500)] hover:bg-[var(--color-brand-600)] text-[var(--color-text-on-brand)] font-bold text-base transition-colors shadow-[var(--shadow-brand)]"
          >
            Browse All Events <ChevronRight className="w-5 h-5" />
          </Link>
        </div>
      </section>

      <Footer />
    </main>
  );
}
