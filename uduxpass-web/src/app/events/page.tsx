/* eslint-disable @typescript-eslint/no-explicit-any */
import type { Metadata } from "next";
import Link from "next/link";
import Image from "next/image";
import { MapPin, Clock, ChevronRight, Search } from "lucide-react";
import Navbar from "@/components/layout/Navbar";
import { formatCurrency, formatDate, ROUTES, tierStatus } from "@/lib/utils";
import { apiV1 } from "@/lib/apiBase";

export const metadata: Metadata = {
  title: "Events — uduXPass",
  description: "Browse concerts, festivals, comedy shows and live events across Africa. Buy secure QR tickets instantly.",
  keywords: ["event tickets", "Nigeria", "Africa", "concerts", "festivals", "live events"],
};

export const dynamic = "force-dynamic";

async function getEvents() {
  try {
    const res = await fetch(
      apiV1("/events?status=on_sale,published&limit=100"),
      { cache: "no-store" }
    );
    if (!res.ok) throw new Error("fetch failed");
    const json = await res.json();
    const items = Array.isArray(json.data) ? json.data : json.data?.events;
    if (!Array.isArray(items)) return MOCK_EVENTS;
    return items.map(normalizeEvent);
  } catch {
    return MOCK_EVENTS;
  }
}

function normalizeEvent(event: any) {
  const tiers = Array.isArray(event.tiers) ? event.tiers : (event.ticket_tiers ?? []);

  return {
    ...event,
    city: event.city ?? event.venue_city ?? "",
    venue: event.venue ?? event.venue_name ?? "Venue TBA",
    starts_at: event.starts_at ?? event.event_date ?? event.start_time,
    // event_image_url is the admin-controlled field (create/edit forms only set
    // this one); banner_url/thumbnail_url are seed-only. Prefer it so admin edits show.
    banner_url: event.event_image_url ?? event.banner_url ?? "",
    min_price: parseMoney(event.min_price ?? event.minPrice),
    max_price: parseMoney(event.max_price ?? event.maxPrice),
    has_livestream: Boolean(event.has_livestream),
    livestream_url: event.livestream_url ?? undefined,
    tiers: tiers.map(normalizeTier),
  };
}

function normalizeTier(tier: any) {
  return {
    ...tier,
    price: parseMoney(tier.price ?? tier.amount ?? tier.unit_price),
    available: Number(tier.available ?? tier.available_count ?? Math.max((tier.capacity ?? tier.quota ?? 0) - (tier.sold_count ?? tier.sold ?? 0), 0)),
    sold_count: Number(tier.sold_count ?? tier.sold ?? 0),
    capacity: Number(tier.capacity ?? tier.quota ?? 0),
  };
}

function parseMoney(value: unknown): number | undefined {
  if (value === null || value === undefined || value === "") return undefined;
  const amount = typeof value === "number" ? value : Number(value);
  return Number.isFinite(amount) ? amount : undefined;
}

function lowestDisplayPrice(event: any): number | undefined {
  if (typeof event.min_price === "number") return event.min_price;

  const prices = (event.tiers ?? [])
    .map((tier: any) => parseMoney(tier.price))
    .filter((price: unknown): price is number => typeof price === "number");

  return prices.length > 0 ? Math.min(...prices) : undefined;
}

const MOCK_EVENTS = [
  { id:"e1", name:"Afrobeats Night — Lagos",         slug:"afrobeats-night-lagos",   city:"Lagos",         venue:"Eko Convention Centre",          starts_at:"2026-06-14T20:00:00Z", currency:"NGN", status:"on_sale",   has_livestream:true, tiers:[{available:312,  price:15000, sold_count:2688, capacity:3000}] },
  { id:"e2", name:"Gospel Praise Festival — Abuja",   slug:"gospel-praise-abuja",     city:"Abuja",         venue:"National Stadium",               starts_at:"2026-06-21T17:00:00Z", currency:"NGN", status:"on_sale",   tiers:[{available:1200, price:5000,  sold_count:800,  capacity:2000}] },
  { id:"e3", name:"Comedy Night — Port Harcourt",     slug:"comedy-night-ph",         city:"Port Harcourt", venue:"Carnival Arena",                 starts_at:"2026-07-04T19:30:00Z", currency:"NGN", status:"on_sale",   tiers:[{available:320,  price:10000, sold_count:680,  capacity:1000}] },
  { id:"e4", name:"Accra Music Festival 2026",         slug:"accra-music-fest-2026",   city:"Accra, Ghana",  venue:"Accra Sports Stadium",           starts_at:"2026-07-12T16:00:00Z", currency:"USD", status:"on_sale",   tiers:[{available:3000, price:40,    sold_count:0,    capacity:6000}] },
  { id:"e5", name:"Udulife Rave — Ibadan",             slug:"udulife-rave-ibadan",     city:"Ibadan",        venue:"Lekan Salami Stadium",           starts_at:"2026-07-26T21:00:00Z", currency:"NGN", status:"on_sale",   tiers:[{available:0,    price:8000,  sold_count:4000, capacity:4000}] },
  { id:"e6", name:"Tech & Music Fest — Kano",          slug:"tech-music-fest-kano",    city:"Kano",          venue:"Coronation Hall",                starts_at:"2026-08-08T18:00:00Z", currency:"NGN", status:"published", tiers:[{available:2500, price:7500,  sold_count:0,    capacity:2500}] },
];

const CITIES = ["All", "Lagos", "Abuja", "Port Harcourt", "Kano", "Ibadan", "Accra"];

const PAGE_SIZE = 12;

export default async function EventsPage({
  searchParams,
}: {
  searchParams: Promise<{ q?: string; city?: string; page?: string }>;
}) {
  const params = await searchParams;
  const events = await getEvents();
  const query = (params.q ?? "").trim();
  const activeCity = (params.city ?? "").trim() || "All";

  // Free-text search (name / venue / city / description) + city filter, combined.
  let matching = events;
  if (query) {
    const ql = query.toLowerCase();
    matching = matching.filter((e: any) =>
      [e.name, e.venue, e.city, e.description].some(
        (f: any) => typeof f === "string" && f.toLowerCase().includes(ql),
      ),
    );
  }
  if (activeCity !== "All") {
    matching = matching.filter((e: any) =>
      e.city?.toLowerCase().includes(activeCity.toLowerCase()),
    );
  }

  // Pagination (12/page). Clamp the requested page into range.
  const totalPages = Math.max(1, Math.ceil(matching.length / PAGE_SIZE));
  const page = Math.min(Math.max(1, parseInt(params.page ?? "1", 10) || 1), totalPages);
  const filtered = matching.slice((page - 1) * PAGE_SIZE, page * PAGE_SIZE);

  // Builds an /events URL that preserves the active search + city across links
  // (city chips, pagination). Pass overrides to change one dimension at a time.
  const buildQS = (overrides: { q?: string; city?: string; page?: string }) => {
    const sp = new URLSearchParams();
    const q = overrides.q !== undefined ? overrides.q : query;
    const c = overrides.city !== undefined ? overrides.city : (activeCity === "All" ? "" : activeCity);
    if (q) sp.set("q", q);
    if (c) sp.set("city", c);
    if (overrides.page && overrides.page !== "1") sp.set("page", overrides.page);
    const s = sp.toString();
    return s ? `/events?${s}` : "/events";
  };

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />

      <div className="pt-16">
        {/* Page header */}
        <div className="max-w-7xl mx-auto px-4 sm:px-6 py-12">
          <p className="text-xs font-semibold text-[var(--color-brand-600)] uppercase tracking-widest mb-2">Live &amp; On Sale</p>
          <h1 className="text-4xl sm:text-5xl font-black tracking-tight mb-2">
            {query ? <>Results for <span className="ux-gradient-text">&ldquo;{query}&rdquo;</span></> : "All Events"}
          </h1>
          {(query || activeCity !== "All") && (
            <p className="text-sm text-[var(--color-text-secondary)] mb-6">
              {matching.length} {matching.length === 1 ? "event" : "events"}
              {activeCity !== "All" && <> in {activeCity}</>}
              {"  ·  "}
              <Link href="/events" className="text-[var(--color-brand-600)] hover:underline">Clear filters</Link>
            </p>
          )}

          {/* On-page search — mirrors the landing search bar, lets users refine here */}
          <form action="/events" className="ux-search-bar mb-6 max-w-3xl">
            <div className="ux-search-field">
              <Search className="w-[18px] h-[18px] shrink-0 text-[var(--color-text-secondary)]" />
              <input name="q" defaultValue={query} placeholder="Search events, artists, venues" aria-label="Search events" />
            </div>
            <div className="ux-search-field">
              <MapPin className="w-[18px] h-[18px] shrink-0 text-[var(--color-text-secondary)]" />
              <input name="city" defaultValue={activeCity === "All" ? "" : activeCity} placeholder="Location" aria-label="Location" />
            </div>
            <button type="submit" className="ux-search-submit">Search</button>
          </form>

          {/* City filter — preserves any active search query */}
          <div className="flex gap-2 flex-wrap">
            {CITIES.map((city) => (
              <Link
                key={city}
                href={city === "All" ? buildQS({ city: "", page: "1" }) : buildQS({ city, page: "1" })}
                className={`px-4 py-2 rounded-xl text-sm font-medium transition-colors ${
                  activeCity === city
                    ? "bg-[var(--color-brand-500)] text-[var(--color-text-on-brand)]"
                    : "bg-[var(--color-bg-secondary)] border border-[var(--color-border-secondary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:border-[var(--color-border-primary)]"
                }`}
              >
                {city}
              </Link>
            ))}
          </div>
        </div>

        {/* Events grid */}
        <div className="max-w-7xl mx-auto px-4 sm:px-6 pb-24">
          <div className="grid sm:grid-cols-2 lg:grid-cols-3 gap-5">
            {filtered.map((event: any) => {
              const minTier = event.tiers
                ?.filter((tier: any) => typeof tier.price === "number")
                ?.sort((a: any, b: any) => a.price - b.price)[0];
              const displayPrice = lowestDisplayPrice(event);
              // Prefer the event's authoritative status; only fall back to tier math when the
              // tier counts are actually present (the list endpoint usually omits them, so
              // inferring sold-out from missing data would wrongly mark every card sold out).
              const status: "available" | "low_stock" | "sold_out" =
                event.status === "sold_out"
                  ? "sold_out"
                  : (minTier && typeof minTier.sold_count === "number" && typeof minTier.capacity === "number")
                    ? tierStatus(minTier.sold_count, minTier.capacity)
                    : "available";

              return (
                <Link
                  key={event.id}
                  href={ROUTES.eventDetail(event.slug)}
                  className="group block bg-[image:var(--gradient-surface)] border border-[var(--color-border-secondary)] hover:border-[var(--color-border-brand)] rounded-2xl overflow-hidden card-glow-hover"
                >
                  {/* Image banner */}
                  <div className="relative h-44 flex items-end p-5 overflow-hidden">
                    {(event.banner_url || event.thumbnail_url) ? (
                      <Image
                        src={event.banner_url || event.thumbnail_url}
                        alt={event.name}
                        fill
                        sizes="(min-width: 1024px) 384px, (min-width: 640px) 50vw, 100vw"
                        className="object-cover transition-transform duration-500 group-hover:scale-105"
                      />
                    ) : (
                      <div className="absolute inset-0 bg-gradient-to-br from-[var(--color-brand-800)] via-[var(--color-bg-tertiary)] to-[var(--color-accent-900)]" />
                    )}
                    {/* Scrim for legible title + badges */}
                    <div className="absolute inset-0 img-overlay" />

                    {/* Livestream badge */}
                    {event.has_livestream && (
                      <span className="absolute top-4 right-4 flex items-center gap-1.5 pl-2 pr-2.5 py-1 rounded-full text-xs font-semibold text-white bg-black/45 backdrop-blur-md border border-white/15 shadow-md">
                        <span className="relative flex w-1.5 h-1.5">
                          <span className="absolute inset-0 rounded-full bg-[var(--color-accent-400)] animate-ping opacity-75" />
                          <span className="relative w-1.5 h-1.5 rounded-full bg-[var(--color-accent-400)]" />
                        </span>
                        Livestream Available
                      </span>
                    )}
                    {/* Status badges */}
                    <div className="absolute top-4 left-4 flex flex-col items-start gap-1.5">
                      {status === "sold_out" && (
                        <span className="px-2.5 py-1 rounded-full text-xs font-semibold bg-black/45 backdrop-blur-md text-[var(--color-error-fg)] border border-[var(--color-error-fg)]/30">
                          Sold Out
                        </span>
                      )}
                      {status === "low_stock" && (
                        <span className="px-2.5 py-1 rounded-full text-xs font-semibold bg-black/45 backdrop-blur-md text-[var(--color-warning-fg)] border border-[var(--color-warning-fg)]/30">
                          Almost Gone
                        </span>
                      )}
                    </div>
                    <h2 className="relative text-lg font-black leading-tight text-white drop-shadow-lg">{event.name}</h2>
                  </div>

                  <div className="p-5 space-y-3">
                    <div className="flex items-start gap-3 text-sm">
                      <div className="flex-1 space-y-1.5">
                        <p className="flex items-center gap-1.5 text-[var(--color-text-secondary)]">
                          <MapPin className="w-3.5 h-3.5 flex-shrink-0" />
                          {event.venue}
                        </p>
                        <p className="flex items-center gap-1.5 text-[var(--color-text-tertiary)]">
                          <Clock className="w-3.5 h-3.5 flex-shrink-0" />
                          {formatDate(event.starts_at)}
                        </p>
                      </div>
                    </div>

                    <div className="flex items-center justify-between pt-2 border-t border-[var(--color-border-secondary)]">
                      <div>
                        <div className="text-xs text-[var(--color-text-tertiary)]">From</div>
                        <div className="font-black text-[var(--color-brand-600)]">
                          {displayPrice === undefined ? "Price TBA" : formatCurrency(displayPrice, event.currency)}
                        </div>
                      </div>
                      <span className={`flex items-center gap-1 text-sm font-medium ${
                        status === "sold_out" ? "text-[var(--color-error-fg)]" :
                        "text-[var(--color-success-fg)]"
                      }`}>
                        {/* The list endpoint carries no per-tier counts, so cards show a simple
                            available/sold-out state; exact numbers live on the event page. */}
                        {status === "sold_out" ? "Sold Out" : "Tickets Available"}
                        {status !== "sold_out" && <ChevronRight className="w-4 h-4 group-hover:translate-x-0.5 transition-transform" />}
                      </span>
                    </div>
                  </div>
                </Link>
              );
            })}
          </div>

          {matching.length === 0 && (
            <div className="text-center py-20">
              <Search className="w-12 h-12 mx-auto text-[var(--color-text-tertiary)]/30 mb-4" />
              <p className="text-[var(--color-text-secondary)]">
                No events found
                {query ? <> for &ldquo;{query}&rdquo;</> : null}
                {activeCity !== "All" ? <> in {activeCity}</> : null}
              </p>
              <Link href="/events" className="mt-4 inline-block text-sm text-[var(--color-brand-600)] hover:text-[var(--color-brand-300)]">
                View all events
              </Link>
            </div>
          )}

          {/* Pagination — only shows when there is more than one page. Preserves
              the active search query + city via buildQS. */}
          {totalPages > 1 && (
            <div className="mt-10 flex items-center justify-center gap-3">
              {page > 1 ? (
                <Link href={buildQS({ page: String(page - 1) })}
                  className="px-4 py-2 rounded-xl text-sm font-medium bg-[var(--color-bg-secondary)] border border-[var(--color-border-secondary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:border-[var(--color-border-primary)] transition-colors">
                  ← Previous
                </Link>
              ) : (
                <span className="px-4 py-2 rounded-xl text-sm font-medium border border-[var(--color-border-secondary)] text-[var(--color-text-tertiary)] opacity-50 cursor-not-allowed">← Previous</span>
              )}
              <span className="text-sm text-[var(--color-text-secondary)]">Page {page} of {totalPages}</span>
              {page < totalPages ? (
                <Link href={buildQS({ page: String(page + 1) })}
                  className="px-4 py-2 rounded-xl text-sm font-medium bg-[var(--color-bg-secondary)] border border-[var(--color-border-secondary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:border-[var(--color-border-primary)] transition-colors">
                  Next →
                </Link>
              ) : (
                <span className="px-4 py-2 rounded-xl text-sm font-medium border border-[var(--color-border-secondary)] text-[var(--color-text-tertiary)] opacity-50 cursor-not-allowed">Next →</span>
              )}
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
