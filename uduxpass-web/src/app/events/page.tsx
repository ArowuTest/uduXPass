/* eslint-disable @typescript-eslint/no-explicit-any */
import type { Metadata } from "next";
import Link from "next/link";
import { MapPin, Clock, ChevronRight, Search } from "lucide-react";
import Navbar from "@/components/layout/Navbar";
import { formatCurrency, formatDate, ROUTES, tierStatus } from "@/lib/utils";

export const metadata: Metadata = {
  title: "Events — uduXPass",
  description: "Browse all upcoming concert events and secure your tickets.",
};

async function getEvents() {
  try {
    const res = await fetch(
      `${process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080"}/api/v1/events?status=published`,
      { next: { revalidate: 60 } }
    );
    if (!res.ok) throw new Error("fetch failed");
    const json = await res.json();
    return json.data ?? MOCK_EVENTS;
  } catch {
    return MOCK_EVENTS;
  }
}

const MOCK_EVENTS = [
  { id:"e1", name:"5IVE THE CONCERT — Lagos",        slug:"davido-5ive-lagos",  city:"Lagos",        venue:"Eko Convention Centre",          starts_at:"2026-07-18T20:00:00Z", currency:"NGN", status:"published", tiers:[{available:312, price:10000, sold_count:5688, capacity:6000}] },
  { id:"e2", name:"5IVE THE CONCERT — Abuja",        slug:"davido-5ive-abuja",  city:"Abuja",        venue:"International Conference Centre", starts_at:"2026-07-25T20:00:00Z", currency:"NGN", status:"published", tiers:[{available:890, price:10000, sold_count:3110, capacity:4000}] },
  { id:"e3", name:"5IVE THE CONCERT — Port Harcourt",slug:"davido-5ive-ph",     city:"Port Harcourt",venue:"Carnival Arena",                  starts_at:"2026-08-01T20:00:00Z", currency:"NGN", status:"published", tiers:[{available:2100,price:8000, sold_count:900,  capacity:3000}] },
  { id:"e4", name:"5IVE THE CONCERT — Kano",         slug:"davido-5ive-kano",   city:"Kano",         venue:"Coronation Hall",                 starts_at:"2026-08-08T20:00:00Z", currency:"NGN", status:"published", tiers:[{available:3000,price:7000, sold_count:0,    capacity:3000}] },
  { id:"e5", name:"5IVE THE CONCERT — Accra",        slug:"davido-5ive-accra",  city:"Accra, Ghana", venue:"Accra Sports Stadium",            starts_at:"2026-08-15T20:00:00Z", currency:"USD", status:"published", tiers:[{available:4200,price:35,   sold_count:0,    capacity:6000}] },
];

const CITIES = ["All", "Lagos", "Abuja", "Port Harcourt", "Kano", "Accra"];

export default async function EventsPage({
  searchParams,
}: {
  searchParams: Promise<{ city?: string }>;
}) {
  const params = await searchParams;
  const events = await getEvents();
  const activeCity = params.city ?? "All";
  const filtered = activeCity === "All"
    ? events
    : events.filter((e: any) => e.city?.toLowerCase().includes(activeCity.toLowerCase()));

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />

      <div className="pt-16">
        {/* Page header */}
        <div className="max-w-7xl mx-auto px-4 sm:px-6 py-12">
          <p className="text-xs font-semibold text-[var(--color-brand-400)] uppercase tracking-widest mb-2">Davido · 5IVE Tour 2026</p>
          <h1 className="text-4xl sm:text-5xl font-black tracking-tight mb-8">All Events</h1>

          {/* City filter — client-side navigation */}
          <div className="flex gap-2 flex-wrap">
            {CITIES.map((city) => (
              <Link
                key={city}
                href={city === "All" ? "/events" : `/events?city=${city}`}
                className={`px-4 py-2 rounded-xl text-sm font-medium transition-colors ${
                  activeCity === city
                    ? "bg-[var(--color-brand-600)] text-[var(--color-bg-primary)]"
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
            {filtered.map((event: any, idx: number) => {
              const minTier = event.tiers?.[0];
              const status = minTier ? tierStatus(minTier.sold_count, minTier.capacity) : "available";

              return (
                <Link
                  key={event.id}
                  href={ROUTES.eventDetail(event.slug)}
                  className="group block bg-[var(--color-bg-secondary)] border border-[var(--color-border-secondary)] hover:border-[var(--color-border-brand)] rounded-2xl overflow-hidden transition-all duration-200 hover:shadow-brand"
                >
                  {/* Gradient banner */}
                  <div className="relative h-40 bg-gradient-to-br from-[var(--color-brand-900)] to-[var(--color-bg-tertiary)] flex items-end p-5">
                    <div className="absolute inset-0 opacity-20"
                      style={{ backgroundImage: "linear-gradient(45deg, oklch(0.66 0.22 65), oklch(0.38 0.12 58))" }}
                    />
                    {/* Tour stop number */}
                    <span className="absolute top-4 right-4 w-9 h-9 rounded-xl bg-[var(--color-bg-primary)]/60 border border-[var(--color-border-primary)] flex items-center justify-center text-xs font-black text-[var(--color-brand-400)]">
                      {String(idx + 1).padStart(2, "0")}
                    </span>
                    {/* Status badge */}
                    {status === "sold_out" && (
                      <span className="absolute top-4 left-4 px-2.5 py-1 rounded-full text-xs font-semibold bg-[var(--color-error-bg)] text-[var(--color-error-fg)] border border-[var(--color-error-fg)]/20">
                        Sold Out
                      </span>
                    )}
                    {status === "low_stock" && (
                      <span className="absolute top-4 left-4 px-2.5 py-1 rounded-full text-xs font-semibold bg-[var(--color-warning-bg)] text-[var(--color-warning-fg)] border border-[var(--color-warning-fg)]/20">
                        Almost Gone
                      </span>
                    )}
                    <h2 className="relative text-lg font-black leading-tight">{event.name}</h2>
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
                        <div className="font-black text-[var(--color-brand-400)]">
                          {formatCurrency(minTier?.price ?? 0, event.currency)}
                        </div>
                      </div>
                      <span className={`flex items-center gap-1 text-sm font-medium ${
                        status === "sold_out" ? "text-[var(--color-error-fg)]" :
                        status === "low_stock" ? "text-[var(--color-warning-fg)]" :
                        "text-[var(--color-success-fg)]"
                      }`}>
                        {status === "sold_out" ? "Sold Out" :
                         status === "low_stock" ? `${minTier?.available} left` :
                         "Available"}
                        {status !== "sold_out" && <ChevronRight className="w-4 h-4 group-hover:translate-x-0.5 transition-transform" />}
                      </span>
                    </div>
                  </div>
                </Link>
              );
            })}
          </div>

          {filtered.length === 0 && (
            <div className="text-center py-20">
              <Search className="w-12 h-12 mx-auto text-[var(--color-text-tertiary)]/30 mb-4" />
              <p className="text-[var(--color-text-secondary)]">No events found for this city</p>
              <Link href="/events" className="mt-4 inline-block text-sm text-[var(--color-brand-400)] hover:text-[var(--color-brand-300)]">
                View all events
              </Link>
            </div>
          )}
        </div>
      </div>
    </main>
  );
}
