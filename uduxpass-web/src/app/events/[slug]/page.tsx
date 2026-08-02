import type { Metadata } from "next";
import { notFound } from "next/navigation";
import EventDetailClient from "./EventDetailClient";
import { apiV1 } from "@/lib/apiBase";

interface Params { params: Promise<{ slug: string }> }

async function fetchEvent(slug: string) {
  try {
    // no-store: this response carries live ticket-tier availability
    // (available = quota - sold). The client component renders the SSR
    // snapshot as-is and does not re-fetch when initialEvent is present, so a
    // cached response here showed stale "N of M remaining" after a purchase
    // (e.g. DB at 197 sold-adjusted while the page still showed 199). Stock is
    // real-time inventory and must never be served from the ISR data cache.
    const res = await fetch(
      apiV1(`/events/${slug}`),
      { cache: "no-store" }
    );
    if (!res.ok) return null;
    const json = await res.json();
    return json.data ?? null;
  } catch {
    return null;
  }
}

export async function generateMetadata({ params }: Params): Promise<Metadata> {
  const { slug } = await params;
  const event = await fetchEvent(slug);
  if (!event) return { title: "Event Unavailable" };
  return {
    title: event.name,
    description: event.description ?? `Book tickets for ${event.name}`,
    openGraph: {
      images: event.banner_url ? [event.banner_url] : [],
    },
  };
}

export default async function EventDetailPage({ params }: Params) {
  const { slug } = await params;
  const event = await fetchEvent(slug);

  // Never substitute purchasable-looking synthetic inventory when the API is
  // unavailable or an event does not exist. The route returns the standard
  // not-found surface and no checkout URL can be constructed from fake tiers.
  if (!event) notFound();

  return <EventDetailClient slug={slug} initialEvent={event} />;
}
