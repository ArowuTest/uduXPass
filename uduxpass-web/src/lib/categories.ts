import { apiV1 } from "@/lib/apiBase";

export interface Category {
  id: string;
  name: string;
  slug: string;
  color?: string;
  icon?: string;
}

/**
 * Fetches the public category list and returns a lookup keyed by category id.
 * Cached for an hour — categories rarely change. Returns {} on any failure so
 * callers can render cards without badges rather than erroring.
 */
export async function getCategoryMap(): Promise<Record<string, Category>> {
  try {
    const res = await fetch(apiV1("/categories"), { next: { revalidate: 3600 } });
    if (!res.ok) return {};
    const json = await res.json();
    const list: Category[] = Array.isArray(json.data) ? json.data : [];
    return Object.fromEntries(list.map((c) => [c.id, c]));
  } catch {
    return {};
  }
}

/** Picks black or white text for legibility against a hex background. */
export function badgeTextColor(hex?: string): string {
  if (!hex) return "#fff";
  const h = hex.replace("#", "");
  if (h.length < 6) return "#fff";
  const r = parseInt(h.slice(0, 2), 16);
  const g = parseInt(h.slice(2, 4), 16);
  const b = parseInt(h.slice(4, 6), 16);
  const lum = (0.299 * r + 0.587 * g + 0.114 * b) / 255;
  return lum > 0.6 ? "#0A0A0F" : "#fff";
}
