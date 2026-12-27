"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useEffect, useState } from "react";
import { adminApi } from "@/api";
import { toast } from "sonner";
import { compAllocationSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

interface AllocationTier {
  id: string;
  name: string;
  available?: number;
}

interface AllocResult {
  total: number;
  issued: number;
  skipped: number;
  failed: number;
  results: { phone: string; status: string; message?: string }[];
}

const fmtEventDate = (s?: string) =>
  !s ? "" : new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric" });

export default function CompTicketsPage() {
  const [eventId, setEventId] = useState("");
  const [eventLabel, setEventLabel] = useState("");   // selected event display text
  const [eventQuery, setEventQuery] = useState("");   // search box text
  const [eventResults, setEventResults] = useState<any[]>([]);
  const [eventOpen, setEventOpen] = useState(false);
  const [eventLoading, setEventLoading] = useState(false);
  const [tiers, setTiers] = useState<AllocationTier[]>([]);
  const [refresh, setRefresh] = useState(0);
  const [tierId, setTierId] = useState("");
  const [numbersText, setNumbersText] = useState("");
  const [note, setNote] = useState("");
  const [loading, setLoading] = useState(false);
  const [result, setResult] = useState<AllocResult | null>(null);

  // Server-side event search (scales past a single page). Debounced; runs on mount
  // with an empty query to show the most recent events before the admin types.
  useEffect(() => {
    let active = true;
    const t = setTimeout(async () => {
      setEventLoading(true);
      try {
        const q = eventQuery.trim();
        const res = await adminApi.getEvents(q ? { search: q, limit: 20 } : { limit: 20 });
        if (!active) return;
        const d = res.data?.data;
        setEventResults(Array.isArray(d) ? d : d?.events ?? d?.items ?? []);
      } catch {
        if (active) setEventResults([]);
      } finally {
        if (active) setEventLoading(false);
      }
    }, 300);
    return () => { active = false; clearTimeout(t); };
  }, [eventQuery]);

  useEffect(() => {
    if (!eventId) return;
    let active = true;
    adminApi.getEventTiers(eventId)
      .then((res) => {
        if (!active) return;
        const d = res.data?.data;
        const list: AllocationTier[] = Array.isArray(d) ? d : d?.tiers ?? d?.items ?? [];
        setTiers(list);
        setTierId(previous => list.some(t => t.id === previous) ? previous : list[0]?.id ?? "");
      })
      .catch(() => {
        if (active) toast.error("Could not load ticket tiers. Select the event again to retry.");
      });
    return () => { active = false; };
  }, [eventId, refresh]);

  // Count local and +234 versions of the same recipient only once.
  const numbers = Array.from(new Set(numbersText.split(/[\s,;]+/).filter(Boolean).map(value => {
    const digits = value.replace(/\D/g, "");
    return digits.startsWith("0") ? "234" + digits.slice(1) : digits;
  })));

  const handleSubmit = async () => {
    const parsed = compAllocationSchema.safeParse({ eventId, tierId, phoneNumbers: numbers, note });
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setLoading(true);
    setResult(null);
    try {
      const res = await adminApi.allocateCompTickets(parsed.data!.eventId, {
        ticket_tier_id: parsed.data!.tierId,
        phone_numbers: parsed.data!.phoneNumbers,
        note: parsed.data!.note || undefined,
      });
      const data: AllocResult = res.data?.data ?? res.data;
      setResult(data);
      if (data.issued > 0 && data.issued === data.total && !data.failed && !data.skipped) {
        toast.success(`Issued ${data.issued} of ${data.total} free tickets`);
      } else if (data.issued > 0) {
        toast.warning(`Issued ${data.issued} of ${data.total} free tickets. Review the remaining recipients.`);
      } else if (data.failed > 0) {
        toast.error("No tickets issued. Check the results for each recipient.");
      } else {
        toast.info("No new tickets issued. Check the skipped recipients.");
      }
    } catch (err: any) {
      toast.error(err?.response?.data?.error ?? "Allocation failed");
    } finally {
      setTiers([]);
      setRefresh(value => value + 1);
      setLoading(false);
    }
  };

  return (
    <div className="max-w-2xl mx-auto p-6 space-y-6">
      <div>
        <h1 className="text-2xl font-black">Free Ticket Allocation</h1>
        <p className="text-sm text-[var(--color-text-muted)] mt-1">
          Enter mobile numbers to issue complimentary tickets. Recipients sign in with their number and a one-time code to view their ticket.
        </p>
      </div>

      <div className="space-y-4 rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface-1)] p-5">
        <div>
          <label className="block text-sm font-medium mb-1.5">Event</label>
          <div className="relative">
            <input
              disabled={loading}
              value={eventOpen ? eventQuery : eventLabel}
              onChange={(e) => { setEventQuery(e.target.value); setEventOpen(true); }}
              onFocus={() => { setEventOpen(true); setEventQuery(""); }}
              placeholder="Search event by name, venue or city…"
              className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm"
            />
            {eventOpen && (
              <>
                {/* click-away backdrop */}
                <div className="fixed inset-0 z-10" onClick={() => setEventOpen(false)} />
                <div className="absolute z-20 mt-1 w-full max-h-72 overflow-auto rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-1)] shadow-xl">
                  {eventLoading ? (
                    <div className="px-3 py-3 text-sm text-[var(--color-text-muted)]">Searching…</div>
                  ) : eventResults.length === 0 ? (
                    <div className="px-3 py-3 text-sm text-[var(--color-text-muted)]">No events found</div>
                  ) : eventResults.map((ev) => (
                    <button
                      key={ev.id}
                      type="button"
                      onClick={() => {
                        setTiers([]);
                        setTierId("");
                        setResult(null);
                        setRefresh(value => value + 1);
                        setEventId(String(ev.id));
                        setEventLabel(ev.name ?? ev.title ?? "Event");
                        setEventOpen(false);
                      }}
                      className="w-full text-left px-3 py-2.5 hover:bg-[var(--color-surface-2)] border-b border-[var(--color-border)]/40 last:border-0"
                    >
                      <div className="text-sm font-medium">{ev.name ?? ev.title}</div>
                      <div className="text-xs text-[var(--color-text-muted)]">
                        {[fmtEventDate(ev.event_date), ev.venue_name, ev.venue_city].filter(Boolean).join(" · ") || "—"}
                      </div>
                    </button>
                  ))}
                </div>
              </>
            )}
          </div>
        </div>

        <div>
          <label className="block text-sm font-medium mb-1.5">Ticket Tier</label>
          <select
            value={tierId}
            onChange={(e) => { setTierId(e.target.value); setResult(null); }}
            disabled={loading || !eventId || tiers.length === 0}
            className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm disabled:opacity-50"
          >
            {tiers.length === 0 && <option value="">No tiers</option>}
            {tiers.map((t) => (
              <option key={t.id} value={t.id}>
                {t.name} {typeof t.available === "number" ? `(${t.available} left)` : ""}
              </option>
            ))}
          </select>
        </div>

        <div>
          <label className="block text-sm font-medium mb-1.5">
            Mobile numbers{" "}
            <span className="text-[var(--color-text-muted)] font-normal">
              ({numbers.length} unique)
            </span>
          </label>
          <textarea
            disabled={loading}
            value={numbersText}
            onChange={(e) => setNumbersText(e.target.value)}
            rows={8}
            placeholder={"08031234567\n08123456789\n+2348099999999"}
            className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm font-mono"
          />
          <p className="text-xs text-[var(--color-text-muted)] mt-1">
            One per line, or separated by commas/spaces. Duplicates are ignored.
          </p>
        </div>

        <div>
          <label className="block text-sm font-medium mb-1.5">Note (optional)</label>
          <input
            disabled={loading}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="e.g. Guest list"
            className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm"
          />
        </div>

        <button
          onClick={handleSubmit}
          disabled={loading || !eventId || !tiers.some(t => t.id === tierId) || numbers.length === 0}
          className="w-full rounded-xl bg-[var(--color-primary)] text-[var(--color-primary-fg)] font-bold py-3 text-sm disabled:opacity-50"
        >
          {loading ? "Allocating…" : `Allocate ${numbers.length} free ticket(s)`}
        </button>
      </div>

      {result && (
        <div className="rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface-1)] p-5">
          <div role="status" className="flex flex-wrap gap-4 text-sm font-medium mb-3">
            <span>Total: {result.total}</span>
            <span className="text-green-500">Issued: {result.issued}</span>
            <span className="text-amber-500">Skipped: {result.skipped}</span>
            <span className="text-red-500">Failed: {result.failed}</span>
          </div>
          <div className="max-h-64 overflow-auto text-xs font-mono space-y-1">
            {result.results.map((r, i) => (
              <div key={i} className="flex justify-between gap-2">
                <span>{r.phone}</span>
                <span
                  className={
                    r.status === "issued"
                      ? "text-green-500"
                      : r.status === "skipped_duplicate"
                        ? "text-amber-500"
                        : "text-red-500"
                  }
                >
                  {r.status}
                  {r.message ? ` — ${r.message}` : ""}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
