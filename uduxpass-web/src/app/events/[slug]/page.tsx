import type { Metadata } from "next";
import { notFound } from "next/navigation";
import EventDetailClient from "./EventDetailClient";
import { apiV1 } from "@/lib/apiBase";

interface Params { params: Promise<{ slug: string }> }

async function fetchEvent(slug: string) {
  try {
    // Live availability includes outstanding holds and shared venue capacity.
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

  return <EventDetailClient key={event.id} slug={slug} initialEvent={event} />;
}
