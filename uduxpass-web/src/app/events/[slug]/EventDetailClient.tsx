"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import Image from "next/image";
import { motion } from "framer-motion";
import { Calendar, MapPin, Clock, Minus, Plus, ShoppingCart, AlertCircle, Navigation, ExternalLink, Radio } from "lucide-react";
import { Button, Card } from "@/components/ui";
import Navbar from "@/components/layout/Navbar";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { eventsApi } from "@/api";

// ── Types ────────────────────────────────────────────────────────────────────
interface TicketTier {
  id: string;
  name: string;
  description: string;
  price: number;
  available: number;
  capacity: number;
  min_purchase: number;
  max_purchase: number;
  sort_order: number;
  seating_type?: string; // "assigned" => seats auto-allocated; else general admission
  is_on_sale?: boolean;  // backend: within the tier's sale window and active
  sale_start?: string;
  sale_end?: string;
}

interface Event {
  id: string;
  slug: string;
  name: string;
  description: string;
  venue_name: string;
  venue_address?: string;   // FE-009: full street address for map embed
  venue_lat?: number;        // FE-009: lat/lng for precise pin
  venue_lng?: number;
  city: string;
  country: string;
  starts_at: string;
  ends_at: string;
  doors_open?: string | null;
  banner_url: string;
  event_image_url?: string;
  status: string;
  is_on_sale?: boolean;
  tiers: TicketTier[];
  has_livestream?: boolean;
  livestream_url?: string;
  promo_video_url?: string;
  seating_chart_url?: string;
}

/** Returns a YouTube/Vimeo embed URL for a watch link, or null if not embeddable. */
function videoEmbedUrl(url?: string): string | null {
  if (!url) return null;
  try {
    const u = new URL(url);
    const host = u.hostname.replace(/^www\./, "");
    if (host === "youtube.com" || host === "m.youtube.com") {
      const v = u.searchParams.get("v");
      if (v) return `https://www.youtube.com/embed/${v}`;
    }
    if (host === "youtu.be") {
      const idp = u.pathname.slice(1);
      if (idp) return `https://www.youtube.com/embed/${idp}`;
    }
    if (host === "vimeo.com") {
      const seg = u.pathname.split("/").filter(Boolean)[0];
      if (seg && /^\d+$/.test(seg)) return `https://player.vimeo.com/video/${seg}`;
    }
  } catch { /* not a URL */ }
  return null;
}

/** True for a direct video file that can play in a <video> element. */
function isDirectVideo(url?: string): boolean {
  return !!url && /\.(mp4|webm|ogg|mov)(\?|#|$)/i.test(url);
}

// Use an explicit zone for both server rendering and hydration. The event
// contract currently has a venue country and timestamps but no IANA zone.
function eventTime(country: string, value?: string | null) {
  if (!value || !Number.isFinite(Date.parse(value))) return "To be announced";
  const nigeria = /^(NG|NGA|Nigeria)$/i.test(country?.trim() ?? "");
  const date = new Intl.DateTimeFormat("en-GB", {
    timeZone: nigeria ? "Africa/Lagos" : "UTC",
    day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit",
  }).format(new Date(value));
  return date + (nigeria ? " WAT" : " UTC");
}

function limit(tier: TicketTier) {
  return tier.max_purchase > 0 ? Math.min(tier.max_purchase, tier.available) : tier.available;
}

function saleOpen(event: Event) {
  return ["published", "on_sale"].includes(event.status) && event.is_on_sale !== false &&
    Date.parse(event.ends_at) > Date.now();
}

// ── FE-011: Tier status badge helper ─────────────────────────────────────────
/**
 * Returns a descriptive availability badge for a ticket tier based on
 * the real available / capacity counts from the backend.
 *
 * Thresholds:
 *   - 0            → Sold Out   (red)
 *   - ≤ 10% cap   → Last Few   (red pulsing)
 *   - ≤ 25% cap   → Almost Gone (amber)
 *   - ≤ 50% cap   → Selling Fast (amber)
 *   - > 50% cap   → Available  (no badge — normal state)
 */
function TierStatusBadge({ tier }: { tier: TicketTier }) {
  const { available, capacity } = tier;
  const pct = capacity > 0 ? available / capacity : 0;

  if (available === 0) {
    return (
      <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded-full"
        style={{ background: "rgba(239,68,68,0.15)", color: "#f87171" }}>
        Sold Out
      </span>
    );
  }
  if (pct <= 0.10) {
    return (
      <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded-full animate-pulse"
        style={{ background: "rgba(239,68,68,0.12)", color: "#fca5a5" }}>
        <span className="w-1.5 h-1.5 rounded-full bg-red-400 inline-block" />
        Last Few
      </span>
    );
  }
  if (pct <= 0.25) {
    return (
      <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded-full"
        style={{ background: "rgba(245,158,11,0.15)", color: "#fbbf24" }}>
        Almost Gone
      </span>
    );
  }
  if (pct <= 0.50) {
    return (
      <span className="inline-flex items-center gap-1 text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded-full"
        style={{ background: "rgba(245,158,11,0.10)", color: "#f59e0b" }}>
        Selling Fast
      </span>
    );
  }
  // > 50% available — no badge needed
  return null;
}

// ── FE-009: Venue Map ─────────────────────────────────────────────────────────
function VenueMap({ event }: { event: Event }) {
  const query = event.venue_address
    ? event.venue_address
    : `${event.venue_name}, ${event.city}, ${event.country}`;
  const directionsUrl = `https://www.google.com/maps/search/?api=1&query=${encodeURIComponent(query)}`;

  return (
    <motion.div variants={staggerItem}>
      <Card className="p-0 overflow-hidden">
        <div className="flex items-center justify-between px-5 py-3.5 border-b border-[var(--color-border)]">
          <div className="flex items-center gap-2">
            <MapPin className="w-4 h-4 text-[var(--color-primary)]" />
            <span className="font-semibold text-sm">Venue Location</span>
          </div>
          <a
            href={directionsUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1.5 rounded-lg border border-[var(--color-border)] px-3 py-1.5 text-xs font-semibold text-[var(--color-text)] hover:border-[var(--color-primary)] hover:text-[var(--color-primary)] transition-colors"
          >
            <Navigation className="w-3 h-3" />
            Get Directions
          </a>
        </div>

        <div className="relative min-h-72 overflow-hidden bg-[var(--color-bg-tertiary)]">
          <div className="absolute inset-0 opacity-25"
            style={{
              backgroundImage:
                "linear-gradient(var(--color-border-secondary) 1px, transparent 1px), linear-gradient(90deg, var(--color-border-secondary) 1px, transparent 1px)",
              backgroundSize: "36px 36px",
            }}
          />
          <div className="relative flex min-h-72 flex-col items-center justify-center px-6 text-center">
            <div className="mb-4 flex h-14 w-14 items-center justify-center rounded-full bg-[var(--color-primary)] text-[var(--color-primary-fg)] shadow-lg shadow-[var(--color-primary)]/25">
              <MapPin className="h-7 w-7" />
            </div>
            <h3 className="text-xl font-black">{event.venue_name}</h3>
            <p className="mt-2 max-w-md text-sm text-[var(--color-text-muted)]">
              {event.venue_address || `${event.city}, ${event.country}`}
            </p>
            <a
              href={directionsUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="mt-5 inline-flex items-center justify-center gap-2 rounded-xl bg-[var(--color-primary)] px-5 py-3 text-sm font-black text-[var(--color-primary-fg)] shadow-lg shadow-[var(--color-primary)]/25 transition-opacity hover:opacity-90"
            >
              Open in Maps
              <ExternalLink className="h-4 w-4" />
            </a>
          </div>
        </div>

        <div className="px-5 py-3 bg-[var(--color-surface-2)] border-t border-[var(--color-border)] text-xs text-[var(--color-text-muted)]">
          <span className="font-medium text-[var(--color-text)]">{event.venue_name}</span>
          {event.venue_address && (
            <span className="ml-1.5">{event.venue_address}</span>
          )}
          {!event.venue_address && (
            <span className="ml-1.5">{event.city}, {event.country}</span>
          )}
        </div>
      </Card>
    </motion.div>
  );
}

// ── Component ────────────────────────────────────────────────────────────────
export default function EventDetailClient({ slug, initialEvent }: { slug: string; initialEvent: Event }) {
  const router = useRouter();
  const [event, setEvent] = useState(initialEvent);
  const [quantities, setQuantities] = useState<Record<string, number>>({});
  const [notice, setNotice] = useState("");
  const [checking, setChecking] = useState(false);
  const request = useRef(0);
  const submitting = useRef(false);

  // A selection is a quote. Only the reservation transaction can hold inventory.
  const refresh = useCallback(async (signal?: AbortSignal) => {
    const id = ++request.current;
    try {
      const res = await eventsApi.get(slug);
      if (signal?.aborted || id !== request.current) return false;
      const fresh: Event = res.data?.data;
      if (!fresh || fresh.id !== event.id || !Array.isArray(fresh.tiers)) {
        throw new Error("Event unavailable");
      }
      const changed = event.tiers.some(old => {
        const qty = quantities[old.id];
        if (!qty) return false;
        const next = fresh.tiers.find(t => t.id === old.id);
        return !next || next.is_on_sale === false || next.price !== old.price ||
          next.name !== old.name || next.seating_type !== old.seating_type ||
          qty < (next.min_purchase || 1) || !(qty <= limit(next));
      });
      setEvent(fresh);
      if (!saleOpen(fresh) || changed) {
        setQuantities({});
        setNotice(changed ? "Prices or availability changed. Please select your tickets again." : "");
        return false;
      }
      setNotice("");
      return true;
    } catch (error) {
      if (signal?.aborted || id !== request.current) return false;
      if ((error as { response?: { status?: number } })?.response?.status === 404) {
        setQuantities({});
        setEvent(prev => ({ ...prev, is_on_sale: false, tiers: [] }));
        return false;
      }
      setNotice("We could not confirm availability. Please try again.");
      return false;
    }
  }, [event, quantities, slug]);

  useEffect(() => {
    const controller = new AbortController();
    const onReturn = () => {
      if (!submitting.current && document.visibilityState === "visible") void refresh(controller.signal);
    };
    window.addEventListener("focus", onReturn);
    window.addEventListener("online", onReturn);
    window.addEventListener("pageshow", onReturn);
    return () => {
      controller.abort();
      window.removeEventListener("focus", onReturn);
      window.removeEventListener("online", onReturn);
      window.removeEventListener("pageshow", onReturn);
    };
  }, [refresh]);

  const setQty = (tierId: string, delta: number, tier: TicketTier) => {
    request.current++;
    setNotice("");
    setQuantities(prev => {
      const cur = prev[tierId] ?? 0;
      const min = tier.min_purchase && tier.min_purchase > 0 ? tier.min_purchase : 1;
      const ceil = limit(tier);
      if (ceil < min) return prev;
      let next = cur + delta;
      if (next <= 0) {
        next = 0;
      } else if (next < min) {
        // Enforce the tier minimum: the first increment jumps straight to it, and
        // stepping below the minimum clears the selection (the backend rejects a
        // sub-minimum quantity at reservation, so don't let the buyer get there).
        next = delta > 0 ? Math.min(min, ceil) : 0;
      } else {
        next = Math.min(next, ceil);
      }
      return { ...prev, [tierId]: Math.max(0, next) };
    });
  };

  const totalTickets = Object.values(quantities).reduce((a, b) => a + b, 0);
  const totalPrice = event?.tiers.reduce((sum, t) => sum + (quantities[t.id] ?? 0) * t.price, 0) ?? 0;

  const handleCheckout = async () => {
    const cartItems = event.tiers
      .filter(t => (quantities[t.id] ?? 0) > 0)
      .map(t => `${t.id}:${quantities[t.id]}`)
      .join(",");
    if (!cartItems || submitting.current) return;
    submitting.current = true;
    setChecking(true);
    try {
      if (await refresh()) {
        // Checkout owns session recovery and any existing reservation.
        router.push(ROUTES.CHECKOUT + "?event_id=" + event.id + "&items=" + cartItems);
      }
    } finally {
      submitting.current = false;
      setChecking(false);
    }
  };

  const hasEnded = Date.parse(event.ends_at) <= Date.now();
  const saleClosed = !saleOpen(event);
  const saleClosedMessage = hasEnded
    ? "This event has ended. Tickets are no longer available."
    : event.status === "sold_out" ? "This event is sold out." : "Tickets are currently unavailable. Please check back later.";

  const availabilityPct = (tier: TicketTier) =>
    tier.capacity > 0 ? Math.round(((tier.capacity - tier.available) / tier.capacity) * 100) : 0;

  return (
    <motion.div
      variants={staggerContainer}
      initial="hidden"
      animate="visible"
    >
      <Navbar />

      {/* Hero Banner */}
      <motion.div variants={staggerItem} className="relative h-80 sm:h-[28rem] w-full overflow-hidden">
        {(event.banner_url || event.event_image_url) ? (
          <Image src={event.banner_url || event.event_image_url!} alt={event.name} fill priority className="object-cover -z-10" />
        ) : (
          <div className="absolute inset-0 -z-10 bg-gradient-to-br from-[var(--color-brand-800)] via-[var(--color-bg-tertiary)] to-[var(--color-accent-900)]" />
        )}
        {/* Ambient mesh + bottom scrim for legibility */}
        <div className="absolute inset-0 bg-hero-gradient opacity-70" />
        <div className="absolute inset-0 img-overlay" />
        <div className="relative h-full flex flex-col justify-end p-6 sm:p-10 max-w-7xl mx-auto">
          <span className="mb-3 self-start inline-flex items-center gap-1.5 rounded-full bg-black/45 backdrop-blur-md border border-white/15 px-3 py-1 text-[10px] font-semibold uppercase tracking-wider text-[var(--color-brand-300)]">
            <span className={`w-1.5 h-1.5 rounded-full bg-[var(--color-brand-400)] ${!saleClosed ? "animate-pulse" : ""}`} />
            {!saleClosed ? "On Sale Now" : hasEnded ? "Event Ended" : "Not On Sale"}
          </span>
          <h1 className="text-3xl sm:text-5xl font-black leading-tight mb-2 text-white max-w-2xl">
            {event.name}
          </h1>
          <div className="flex flex-wrap items-center gap-4 text-sm text-white/70 mt-2">
            <span className="flex items-center gap-1.5"><Calendar className="w-4 h-4" />{eventTime(event.country, event.starts_at)}</span>
            <span className="flex items-center gap-1.5"><MapPin className="w-4 h-4" />{event.venue_name}, {event.city}</span>
          </div>
        </div>
      </motion.div>

      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-10">
        <div className="grid lg:grid-cols-3 gap-8">
          {/* Left — info + tiers + map */}
          <div className="lg:col-span-2 space-y-6">
            {/* About */}
            <motion.div variants={staggerItem}>
              <Card>
                <h2 className="font-bold text-lg mb-3">About This Event</h2>
                <p className="text-[var(--color-text-muted)] leading-relaxed">{event.description}</p>
                <div className="mt-4 grid grid-cols-2 gap-4 text-sm">
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">Venue</div>
                    <div className="font-medium">{event.venue_name}</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">City</div>
                    <div className="font-medium">{event.city}, {event.country}</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">Doors Open</div>
                    <div className="font-medium flex items-center gap-1.5"><Clock className="w-3.5 h-3.5" />{eventTime(event.country, event.doors_open)}</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">Show Starts</div>
                    <div className="font-medium flex items-center gap-1.5"><Clock className="w-3.5 h-3.5" />{eventTime(event.country, event.starts_at)}</div>
                  </div>
                </div>
              </Card>
            </motion.div>

            {/* Promo / trailer video — embedded for YouTube/Vimeo/direct files, else a link */}
            {event.promo_video_url && (
              <motion.div variants={staggerItem}>
                <Card>
                  <h2 className="font-bold text-lg mb-3">Watch</h2>
                  {videoEmbedUrl(event.promo_video_url) ? (
                    <div className="relative w-full rounded-xl overflow-hidden border border-[var(--color-border)]" style={{ aspectRatio: "16 / 9" }}>
                      <iframe
                        src={videoEmbedUrl(event.promo_video_url)!}
                        title={`${event.name} video`}
                        className="absolute inset-0 w-full h-full"
                        allow="accelerometer; autoplay; clipboard-write; encrypted-media; gyroscope; picture-in-picture"
                        allowFullScreen
                      />
                    </div>
                  ) : isDirectVideo(event.promo_video_url) ? (
                    <video controls className="w-full rounded-xl border border-[var(--color-border)]" src={event.promo_video_url} />
                  ) : (
                    <a href={event.promo_video_url} target="_blank" rel="noopener noreferrer"
                      className="inline-flex items-center gap-1.5 text-sm font-semibold text-[var(--color-primary)] hover:underline">
                      Watch video <ExternalLink className="w-4 h-4" />
                    </a>
                  )}
                </Card>
              </motion.div>
            )}

            {/* Seating chart — static venue image for orientation (assigned-seating events) */}
            {event.seating_chart_url && (
              <motion.div variants={staggerItem}>
                <Card>
                  <h2 className="font-bold text-lg mb-3">Seating Chart</h2>
                  <div className="relative w-full overflow-hidden rounded-xl border border-[var(--color-border)]">
                    {/* eslint-disable-next-line @next/next/no-img-element */}
                    <img src={event.seating_chart_url} alt={`${event.name} seating chart`} className="w-full h-auto" />
                  </div>
                  <p className="mt-2 text-xs text-[var(--color-text-muted)]">Seats are assigned automatically at checkout. This chart is for orientation.</p>
                </Card>
              </motion.div>
            )}

            {/* Livestream CTA — deep-links to uduxConcerts.com for remote viewers */}
            {event.has_livestream && event.livestream_url && (
              <motion.div variants={staggerItem}>
                <Card className="relative overflow-hidden border-[var(--color-accent-500)]/40 bg-[var(--color-accent-950)]/40">
                  <div className="absolute -right-10 -top-10 w-40 h-40 rounded-full bg-[var(--color-accent-500)]/20 blur-3xl pointer-events-none" />
                  <div className="relative flex flex-col sm:flex-row sm:items-center justify-between gap-4">
                    <div className="flex items-start gap-3">
                      <div className="flex-shrink-0 w-10 h-10 rounded-xl bg-[var(--color-accent-500)]/15 border border-[var(--color-accent-500)]/30 flex items-center justify-center">
                        <Radio className="w-5 h-5 text-[var(--color-accent-300)]" />
                      </div>
                      <div>
                        <h2 className="font-bold text-lg mb-1">Can&apos;t Make It In Person?</h2>
                        <p className="text-sm text-[var(--color-text-muted)]">
                          Stream this event live on uduXConcerts and get a front-row view from anywhere.
                        </p>
                      </div>
                    </div>
                    <a
                      href={event.livestream_url}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="inline-flex"
                    >
                      <Button variant="accent" className="whitespace-nowrap">
                        Get Livestream Access
                        <ExternalLink className="w-4 h-4 ml-1.5" />
                      </Button>
                    </a>
                  </div>
                </Card>
              </motion.div>
            )}

            {/* Ticket Tiers — FE-011 badges wired to real available/capacity.
             * Hidden when the event has ended OR is not on sale (draft/paused/
             * pre-sale) — buyers can still read every other section, they just
             * can't buy. The backend also rejects these at reservation. */}
            {saleClosed ? (
              <motion.div variants={staggerItem}>
                <Card>
                  <div className="flex items-start gap-3">
                    <Clock className="w-5 h-5 mt-0.5 flex-shrink-0 text-[var(--color-text-muted)]" />
                    <div>
                      <h2 className="font-bold text-lg mb-1">{hasEnded ? "This event has ended" : "Tickets not on sale"}</h2>
                      <p className="text-sm text-[var(--color-text-muted)]">{saleClosedMessage}</p>
                    </div>
                  </div>
                </Card>
              </motion.div>
            ) : (
            <motion.div variants={staggerItem}>
              <h2 className="font-bold text-lg mb-4">Select Tickets</h2>
              <div className="space-y-4">
                {event.tiers.length === 0 && <p>No tickets are currently available.</p>}
                {event.tiers.map(tier => {
                  const qty = quantities[tier.id] ?? 0;
                  const soldOut = tier.available <= 0;
                  const belowMinimum = !soldOut && limit(tier) < (tier.min_purchase || 1);
                  const pct = availabilityPct(tier);

                  return (
                    <Card
                      key={tier.id}
                      className={`transition-all duration-200 ${qty > 0 ? "border-[var(--color-primary)]/50 shadow-md shadow-[var(--color-primary)]/10" : ""} ${soldOut ? "opacity-50" : ""}`}
                    >
                      <div className="flex items-start justify-between gap-4">
                        <div className="flex-1">
                          {/* FE-011: name + dynamic availability badge */}
                          <div className="flex items-center gap-2 mb-1 flex-wrap">
                            <h3 className="font-bold">{tier.name}</h3>
                            {!belowMinimum && <TierStatusBadge tier={tier} />}
                          </div>
                          <p className="text-sm text-[var(--color-text-muted)] mb-2">{tier.description}</p>
                          {tier.seating_type === "assigned" && (
                            <div className="inline-flex items-center gap-1.5 mb-2 px-2 py-0.5 rounded-full text-[11px] font-semibold bg-[var(--color-accent-500)]/12 text-[var(--color-accent-700)] border border-[var(--color-accent-500)]/25">
                              🎟️ Reserved seating — your seat is assigned automatically
                            </div>
                          )}
                          <div className="text-xl font-black text-[var(--color-primary)]">
                            {formatCurrency(tier.price)}
                          </div>
                          {!soldOut && (
                            <div className="mt-2 text-xs text-[var(--color-text-muted)]">
                              {tier.available.toLocaleString()} of {tier.capacity.toLocaleString()} remaining
                            </div>
                          )}
                          {/* Availability bar — colour driven by sold percentage */}
                          <div className="mt-1.5 w-full h-1 rounded-full bg-[var(--color-border)]">
                            <div
                              className={`h-1 rounded-full transition-all ${pct > 80 ? "bg-red-500" : pct > 50 ? "bg-amber-400" : "bg-[var(--color-primary)]"}`}
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        </div>

                        {belowMinimum && (
                          <p className="text-sm">Not enough tickets left for the minimum of {tier.min_purchase}.</p>
                        )}
                        {!soldOut && !belowMinimum && tier.is_on_sale !== false && (
                          <div className="flex items-center gap-2 mt-1">
                            <button
                              aria-label={`Decrease ${tier.name}`}
                              onClick={() => setQty(tier.id, -1, tier)}
                              disabled={checking || qty === 0}
                              className="w-8 h-8 rounded-lg border border-[var(--color-border)] flex items-center justify-center text-[var(--color-text-muted)] hover:border-[var(--color-primary)]/50 disabled:opacity-30 transition-colors"
                            >
                              <Minus className="w-3 h-3" />
                            </button>
                            <span className="w-6 text-center font-bold text-sm">{qty}</span>
                            <button
                              aria-label={`Increase ${tier.name}`}
                              onClick={() => setQty(tier.id, 1, tier)}
                              disabled={checking || qty >= limit(tier)}
                              className="w-8 h-8 rounded-lg border border-[var(--color-border)] flex items-center justify-center text-[var(--color-text-muted)] hover:border-[var(--color-primary)]/50 disabled:opacity-30 transition-colors"
                            >
                              <Plus className="w-3 h-3" />
                            </button>
                          </div>
                        )}
                      </div>
                    </Card>
                  );
                })}
              </div>
            </motion.div>
            )}
          </div>

          {/* Right — sticky order summary.
           * On mobile (single-column stack) this must sit immediately after the
           * ticket picker and BEFORE the venue map, so it's the 2nd grid child.
           * On desktop it's the sticky right sidebar; the venue map (3rd child,
           * col-span-2) wraps to the next row under the ticket content.
           * Hidden entirely once the event has ended — nothing to check out. */}
          {!saleClosed && (
          <motion.div variants={staggerItem} className="lg:sticky lg:top-24 space-y-4 h-fit">
            <Card glow>
              <h2 className="font-bold mb-4">Order Summary</h2>
              <p role="status" className="text-sm font-medium text-amber-600 empty:hidden mb-3">{notice}</p>
              {totalTickets === 0 ? (
                <p className="text-sm text-[var(--color-text-muted)] text-center py-4">
                  Select tickets above to continue
                </p>
              ) : (
                <div className="space-y-3 mb-5">
                  {event.tiers.filter(t => (quantities[t.id] ?? 0) > 0).map(t => (
                    <div key={t.id} className="flex justify-between text-sm">
                      <span className="text-[var(--color-text-muted)]">{t.name} ×{quantities[t.id]}</span>
                      <span className="font-medium">{formatCurrency(t.price * (quantities[t.id] ?? 0))}</span>
                    </div>
                  ))}
                  <div className="border-t border-[var(--color-border)] pt-3 flex justify-between font-black">
                    <span>Total</span>
                    <span className="text-[var(--color-primary)]">{formatCurrency(totalPrice)}</span>
                  </div>
                </div>
              )}

              <Button
                variant="primary"
                size="lg"
                className="w-full text-base font-black shadow-xl"
                disabled={checking || totalTickets === 0}
                onClick={handleCheckout}
                data-testid="event-checkout-cta"
              >
                <ShoppingCart className="w-4 h-4 mr-2" />
                {checking ? "Checking availability..." : totalTickets === 0 ? "Select Tickets" : `Continue to Checkout — ${formatCurrency(totalPrice)}`}
              </Button>

              <div className="mt-4 flex items-start gap-2 text-xs text-[var(--color-text-muted)] bg-[var(--color-surface-2)] rounded-xl p-3">
                <AlertCircle className="w-3.5 h-3.5 mt-0.5 flex-shrink-0 text-amber-400" />
                Complete payment before the reservation countdown expires.
              </div>
            </Card>
          </motion.div>
          )}

          {/* FE-009: Venue Map — 3rd grid child so it renders below the ticket
           * content on desktop (col-span-2, next row) and after the order summary
           * on mobile. */}
          <motion.div variants={staggerItem} className="lg:col-span-2">
            <VenueMap event={event} />
          </motion.div>
        </div>
      </div>
    </motion.div>
  );
}
