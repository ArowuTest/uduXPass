import { notFound } from "next/navigation";
import type { Metadata } from "next";
import EventDetailClient from "./EventDetailClient";

interface Params { params: Promise<{ slug: string }> }

// Server-side fetch for SEO metadata
async function fetchEvent(slug: string) {
  try {
    const res = await fetch(
      `${process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080/api/v1"}/events/${slug}`,
      { next: { revalidate: 60 } }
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
  if (!event) return { title: "Event Not Found" };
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
  // Pass null on 404 — client component shows mock during development
  return <EventDetailClient slug={slug} initialEvent={event} />;
}
