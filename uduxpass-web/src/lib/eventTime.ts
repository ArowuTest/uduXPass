// Use an explicit zone for both server rendering and hydration. The event
// contract currently has a venue country and timestamps but no IANA zone.
export function eventTime(country: string | null | undefined, value?: string | null) {
  if (!value || !Number.isFinite(Date.parse(value))) return "To be announced";
  const nigeria = /^(NG|NGA|Nigeria)$/i.test(country?.trim() ?? "");
  const date = new Intl.DateTimeFormat("en-GB", {
    timeZone: nigeria ? "Africa/Lagos" : "UTC",
    day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit",
  }).format(new Date(value));
  return date + (nigeria ? " WAT" : " UTC");
}
