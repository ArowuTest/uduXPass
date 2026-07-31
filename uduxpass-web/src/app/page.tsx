import type { Metadata } from "next";
import Link from "next/link";
import Image from "next/image";
import {
  MapPin, Clock, ChevronRight, Search, CreditCard, QrCode,
  Zap, Shield, Ticket, Smartphone,
  BadgeCheck, Wallet, Radio,
} from "lucide-react";
import Navbar from "@/components/layout/Navbar";
import Footer from "@/components/layout/Footer";
import { formatCurrency, formatDate, ROUTES } from "@/lib/utils";
import { apiV1 } from "@/lib/apiBase";
import { getCategoryMap, badgeTextColor } from "@/lib/categories";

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
    description: "Secure tickets to Africa's biggest live events. Instant QR delivery, fraud-resistant, mobile-first.",
    type: "website",
  },
};

export const dynamic = "force-dynamic";

async function getFeaturedEvents() {
  try {
    const controller = new AbortController();
    const timeout = setTimeout(() => controller.abort(), 5000);
    const res = await fetch(
      apiV1("/events?status=on_sale&limit=6"),
      { next: { revalidate: 60 }, signal: controller.signal },
    );
    clearTimeout(timeout);
    if (!res.ok) throw new Error("fetch failed");
    const json = await res.json();
    return Array.isArray(json.data) ? json.data : json.data?.events ?? json.data?.items ?? [];
  } catch {
    return [];
  }
}

const FEATURES = [
  {
    icon: Zap,
    title: "Instant Delivery",
    desc: "QR tickets land in your inbox within seconds of payment confirmation.",
  },
  {
    icon: Shield,
    title: "Signed QR Tickets",
    desc: "Every ticket is signed with RS256 and verified before redemption at the gate.",
  },
  {
    icon: Smartphone,
    title: "MoMo & Card",
    desc: "Pay with MTN MoMo, Paystack, or a supported debit or credit card.",
  },
  {
    icon: Ticket,
    title: "Every Tier, Every Show",
    desc: "GA, VIP, VVIP, table packages — organisers set the tiers, you choose your experience.",
  },
];

const HOW_IT_WORKS = [
  { step: "01", icon: Search,     title: "Find Your Event", desc: "Browse concerts, festivals, and shows happening near you." },
  { step: "02", icon: Ticket,     title: "Choose Your Tier", desc: "Select GA, VIP or any available tier and pick your quantity." },
  { step: "03", icon: CreditCard, title: "Pay Securely", desc: "Complete payment with MoMo or card." },
  { step: "04", icon: QrCode,     title: "Show Your QR", desc: "Your ticket arrives digitally. Present the QR at the gate — it redeems once." },
];

const WHY_CARDS = [
  { icon: BadgeCheck, title: "Capacity Controls", desc: "Transactional inventory holds help prevent overselling.", gold: false },
  { icon: Wallet, title: "Local Payments", desc: "MTN MoMo and supported cards, subject to each event's settings.", gold: true },
  { icon: QrCode, title: "Signed QR", desc: "RS256 signature verification and single-use redemption at the gate.", gold: true },
  { icon: Radio, title: "Livestream", desc: "Selected events can offer an authorised livestream experience.", gold: false },
];

// These are platform capabilities proven by the current implementation, not
// unsupported sales or geographic-volume claims.
const STATS = [
  { value: "RS256", label: "Signed Tickets" },
  { value: "MoMo + Card", label: "Payment Options" },
  { value: "Single-use", label: "Gate Redemption" },
];

const HERO_IMAGE =
  "https://res.cloudinary.com/kz08ypn8/image/upload/w_2400,q_auto:best,f_auto,e_improve,e_sharpen:60/v1783001389/concert_landscape_cgsepf.png";

export default async function HomePage() {
  const events = await getFeaturedEvents();
  const categoryMap = await getCategoryMap();

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />

      <section className="ux-hero pt-16 flex flex-col justify-center min-h-[560px] lg:h-[660px]">
        <div
          className="ux-hero-bg"
          style={{ backgroundImage: `url('${HERO_IMAGE}')` }}
          aria-hidden
        />
        <div className="ux-hero-scrim" aria-hidden />
        <div className="ux-hero-scrim-b" aria-hidden />

        <div className="relative z-[2] w-full max-w-[1400px] mx-auto px-5 sm:px-10">
          <div className="max-w-[720px] animate-slide-up">
            <div className="ux-eyebrow mb-6">
              <span className="ux-eyebrow-dot" />
              Africa&apos;s Premier Ticketing Platform
            </div>

            <h1 className="ux-hero-h1 mb-5 text-white">
              Your Ticket to Every{" "}
              <span className="ux-gradient-text">Live Moment</span>
            </h1>

            <p className="text-lg text-white/65 mb-9 max-w-[540px] leading-relaxed">
              Concerts, festivals, comedy nights, gospel shows — discover and book
              tickets to Africa&apos;s best live events. Instant QR delivery, zero stress.
            </p>

            <div className="flex flex-wrap gap-3.5 items-center">
              <Link
                href={ROUTES.EVENTS}
                className="inline-flex items-center gap-2.5 px-9 py-4 rounded-full text-white font-extrabold text-[15px] shadow-[0_0_28px_rgba(255,90,31,0.28)] hover:opacity-95 transition-opacity"
                style={{ background: "var(--gradient-brand)" }}
              >
                Browse Events <ChevronRight className="w-4 h-4" />
              </Link>
              <Link
                href="/#how-it-works"
                className="px-8 py-3.5 rounded-full border-[1.5px] border-white/20 bg-white/[0.06] text-white font-medium text-[15px] hover:border-white/40 transition-colors"
              >
                How It Works
              </Link>
            </div>
          </div>
        </div>

        <div className="ux-hero-stats hidden md:flex absolute right-10 bottom-14 z-[2]">
          {STATS.map((s) => (
            <div key={s.label} className="text-right">
              <div className="ux-hstat-val">{s.value}</div>
              <div className="ux-hstat-label">{s.label}</div>
            </div>
          ))}
        </div>
      </section>

      <div className="relative z-10 max-w-[1400px] mx-auto px-5 sm:px-10 -mt-8">
        <form action={ROUTES.EVENTS} className="ux-search-bar">
          <div className="ux-search-field">
            <Search className="w-[18px] h-[18px] shrink-0 text-[var(--color-text-secondary)]" />
            <input name="q" placeholder="Search events, artists, venues" aria-label="Search events" />
          </div>
          <div className="ux-search-field">
            <MapPin className="w-[18px] h-[18px] shrink-0 text-[var(--color-text-secondary)]" />
            <input name="city" placeholder="Location" aria-label="Location" />
          </div>
          <button type="submit" className="ux-search-submit">Search</button>
        </form>
      </div>

      <section id="events" className="ux-section max-w-[1400px] mx-auto">
        <div className="ux-section-header">
          <h2 className="ux-section-title">Featured <em>Events</em></h2>
          <Link href={ROUTES.EVENTS} className="ux-see-all">
            View all events <ChevronRight className="w-4 h-4" />
          </Link>
        </div>

        {events.length > 0 && (
          <div className="ux-cat-row flex gap-2 mb-8 flex-wrap">
            <Link href={ROUTES.EVENTS} className="ux-cat-pill active">All Events</Link>
            {Object.values(categoryMap).map((c) => (
              <Link key={c.id} href={`${ROUTES.EVENTS}?category=${c.slug}`} className="ux-cat-pill">
                {c.icon ? `${c.icon} ` : ""}{c.name}
              </Link>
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
              const img = event.event_image_url ?? event.thumbnail_url ?? event.banner_url ?? "";
              const cat = event.category_id ? categoryMap[event.category_id] : undefined;
              return (
                <Link key={event.id} href={ROUTES.eventDetail(slug)} className="ux-ec group">
                  <div className="ux-ec-img bg-[var(--color-bg-tertiary)]">
                    {img && (
                      <Image src={img} alt={event.name} fill sizes="(max-width:620px) 100vw, (max-width:1100px) 50vw, 25vw"
                        className="object-cover transition-transform duration-300 group-hover:scale-105" />
                    )}
                    {(cat || event.has_livestream) && (
                      <div className="ux-ec-badges">
                        {cat && (
                          <span className="ux-ec-cat" style={{ background: cat.color, color: badgeTextColor(cat.color) }}>
                            {cat.name}
                          </span>
                        )}
                        {event.has_livestream && (
                          <span className="ux-ec-live"><span className="ux-ec-live-dot" />LIVE STREAM</span>
                        )}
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

      <section id="how-it-works" className="ux-section max-w-[1400px] mx-auto scroll-mt-20">
        <div className="ux-section-header">
          <h2 className="ux-section-title">How It <em>Works</em></h2>
        </div>
        <div className="ux-how-grid">
          {HOW_IT_WORKS.map((step) => (
            <div key={step.step} className="ux-how-step">
              <div className="ux-how-num">STEP {step.step}</div>
              <div className="ux-how-icon"><step.icon className="w-6 h-6" /></div>
              <div className="ux-how-title">{step.title}</div>
              <div className="ux-how-desc">{step.desc}</div>
            </div>
          ))}
        </div>
      </section>

      <section id="why" className="ux-why scroll-mt-20">
        <div className="ux-why-inner">
          <div>
            <div className="ux-why-eyebrow">Why uduXPass</div>
            <h2 className="ux-why-title">
              Built for the way <em>Africa</em> goes out
            </h2>
            <p className="ux-why-sub">
              No hidden fees. Just fast, secure tickets delivered straight to your phone — and paid for the way you already pay.
            </p>
            <div className="ux-why-features">
              {FEATURES.map((feat) => (
                <div key={feat.title} className="ux-why-feat">
                  <div className="ux-why-feat-icon"><feat.icon className="w-5 h-5" /></div>
                  <div>
                    <div className="ux-why-feat-title">{feat.title}</div>
                    <div className="ux-why-feat-desc">{feat.desc}</div>
                  </div>
                </div>
              ))}
            </div>
          </div>

          <div className="ux-why-cards">
            {WHY_CARDS.map((card) => (
              <div key={card.title} className={`ux-why-card${card.gold ? " gold" : ""}`}>
                <div className="ux-why-card-icon"><card.icon className="w-6 h-6" /></div>
                <div className="ux-why-card-title">{card.title}</div>
                <div className="ux-why-card-desc">{card.desc}</div>
              </div>
            ))}
          </div>
        </div>
      </section>

      <section className="ux-section max-w-[1400px] mx-auto">
        <div className="ux-cta">
          <div>
            <div className="ux-cta-eyebrow">Don&apos;t miss out</div>
            <h2 className="ux-cta-title">
              Your next live experience is <span className="ux-gradient-text">one tap away</span>
            </h2>
            <p className="ux-cta-sub">
              Browse what&apos;s on now and lock yours in — QR code delivered after confirmed payment.
            </p>
          </div>
          <div className="ux-cta-actions">
            <Link href={ROUTES.EVENTS} className="ux-cta-btn">Browse All Events</Link>
            <div className="ux-cta-note">No account needed to explore</div>
          </div>
        </div>
      </section>

      <Footer />
    </main>
  );
}
