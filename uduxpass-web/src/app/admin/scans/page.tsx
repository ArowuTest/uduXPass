"use client";
/**
 * Admin Scan Operations — event-centric view of ticket check-ins.
 * Pick an event → see scanned / not-yet-scanned / failed-attempt counts, the
 * per-scanner breakdown, and a paginated, status-filterable list of tickets.
 * Uses existing endpoints only:
 *   GET /admin/events                      — event picker
 *   GET /admin/events/:id/analytics        — { stats, scan_stats }
 *   GET /admin/tickets?event_id&status&page — paginated ticket list
 */
import { useState, useEffect, useCallback } from "react";
import { CheckCircle2, Clock, XCircle, Users, Ticket, ScanLine, Search } from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 20 };
const inpS: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };

interface EventLite { id: string; name: string; status?: string }
interface ScanStats {
  total_scanners?: number; active_scanners?: number;
  total_scans?: number; valid_scans?: number; invalid_scans?: number;
  scanner_breakdown?: { scanner_id: string; scanner_name: string; total_scans: number; valid_scans: number; invalid_scans: number; success_rate: number }[];
}
interface EventStats { sold_tickets?: number; total_tickets?: number; redeemed_tickets?: number; voided_tickets?: number }
interface TicketRow {
  id: string; serial_number?: string; tier_name?: string; status?: string;
  holder_name?: string; customer_name?: string; redeemed_at?: string | null;
}

const STATUS_TABS: { key: string; label: string }[] = [
  { key: "", label: "All" },
  { key: "redeemed", label: "Scanned in" },
  { key: "active", label: "Not scanned" },
  { key: "voided", label: "Voided" },
];

interface TierLite { id: string; name: string }

export default function AdminScanOpsPage() {
  const [events, setEvents] = useState<EventLite[]>([]);
  const [eventId, setEventId] = useState("");
  const [stats, setStats] = useState<EventStats | null>(null);
  const [scan, setScan] = useState<ScanStats | null>(null);
  const [tickets, setTickets] = useState<TicketRow[]>([]);
  const [statusFilter, setStatusFilter] = useState("");
  const [tierId, setTierId] = useState("");
  const [tiers, setTiers] = useState<TierLite[]>([]);
  const [searchInput, setSearchInput] = useState("");
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [totalPages, setTotalPages] = useState(1);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);

  // Event picker
  useEffect(() => {
    adminFetch("/api/v1/admin/events?limit=200")
      .then(r => r.json())
      .then(d => {
        const items = d?.data?.events ?? d?.data ?? [];
        const list: EventLite[] = (Array.isArray(items) ? items : []).map((e: EventLite) => ({ id: e.id, name: e.name, status: e.status }));
        setEvents(list);
        if (list.length && !eventId) setEventId(list[0].id);
      })
      .catch(() => undefined);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const loadStats = useCallback(() => {
    if (!eventId) return;
    adminFetch(`/api/v1/admin/events/${eventId}/analytics`)
      .then(r => r.json())
      .then(d => { setStats(d?.data?.stats ?? null); setScan(d?.data?.scan_stats ?? null); })
      .catch(() => { setStats(null); setScan(null); });
  }, [eventId]);

  const loadTickets = useCallback(() => {
    if (!eventId) return;
    setLoading(true);
    const qs = new URLSearchParams({ event_id: eventId, page: String(page), limit: "20" });
    if (statusFilter) qs.set("status", statusFilter);
    if (tierId) qs.set("ticket_tier_id", tierId);
    if (search) qs.set("search", search);
    adminFetch(`/api/v1/admin/tickets?${qs.toString()}`)
      .then(r => r.json())
      .then(d => {
        const items = d?.data?.tickets ?? d?.data ?? [];
        setTickets(Array.isArray(items) ? items : []);
        const pag = d?.data?.pagination ?? d?.pagination;
        setTotalPages(pag?.total_pages ?? 1);
        setTotal(pag?.total ?? (Array.isArray(items) ? items.length : 0));
      })
      .catch(() => setTickets([]))
      .finally(() => setLoading(false));
  }, [eventId, page, statusFilter, tierId, search]);

  // Load the event's tiers for the tier filter; reset the selected tier on event change.
  useEffect(() => {
    setTierId("");
    if (!eventId) { setTiers([]); return; }
    adminFetch(`/api/v1/admin/events/${eventId}/ticket-tiers`)
      .then(r => r.json())
      .then(d => {
        const items = d?.data ?? [];
        setTiers(Array.isArray(items) ? items.map((t: TierLite) => ({ id: t.id, name: t.name })) : []);
      })
      .catch(() => setTiers([]));
  }, [eventId]);

  // Debounce the search box so we don't fire a request per keystroke.
  useEffect(() => {
    const t = setTimeout(() => setSearch(searchInput.trim()), 400);
    return () => clearTimeout(t);
  }, [searchInput]);

  useEffect(() => { loadStats(); }, [loadStats]);
  useEffect(() => { loadTickets(); }, [loadTickets]);
  // Reset to page 1 when the event or any filter changes.
  useEffect(() => { setPage(1); }, [eventId, statusFilter, tierId, search]);

  const scannedIn = stats?.redeemed_tickets ?? 0;
  const sold = stats?.sold_tickets ?? 0;
  const notScanned = Math.max(sold - scannedIn, 0);
  const failed = scan?.invalid_scans ?? 0;
  const pct = sold > 0 ? Math.round((scannedIn / sold) * 100) : 0;

  const fmt = (n: number) => new Intl.NumberFormat().format(n || 0);
  const fmtDate = (s?: string | null) => s ? new Date(s).toLocaleString("en-NG", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "—";

  const statCards = [
    { icon: CheckCircle2, label: "Scanned in", value: fmt(scannedIn), color: "#10b981" },
    { icon: Clock,        label: "Not scanned", value: fmt(notScanned), color: "#F59E0B" },
    { icon: XCircle,      label: "Failed attempts", value: fmt(failed), color: "#f87171" },
    { icon: Ticket,       label: "Sold", value: fmt(sold), color: "#3b82f6" },
    { icon: Users,        label: "Scanners active", value: `${scan?.active_scanners ?? 0} / ${scan?.total_scanners ?? 0}`, color: "#a78bfa" },
  ];

  return (
    <div className="space-y-6">
      {/* Header + event picker */}
      <div className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="text-xs font-semibold uppercase tracking-widest mb-1" style={{ color: "#F59E0B" }}>Operations</p>
          <h1 className="text-2xl font-bold flex items-center gap-2" style={{ color: "#f1f5f9" }}>
            <ScanLine size={22} style={{ color: "#F59E0B" }} /> Scan Operations
          </h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Check-in status and scan records per event</p>
        </div>
        <div className="min-w-[240px]">
          <label className="block text-xs font-medium mb-1.5 text-slate-300">Event</label>
          <select value={eventId} onChange={e => setEventId(e.target.value)}
            className="w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none" style={inpS}>
            {events.length === 0 && <option value="">No events</option>}
            {events.map(e => <option key={e.id} value={e.id}>{e.name}</option>)}
          </select>
        </div>
      </div>

      {/* Progress bar */}
      <div style={card}>
        <div className="flex items-center justify-between mb-2">
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Check-in progress</p>
          <p className="text-sm font-bold" style={{ color: "#10b981" }}>{pct}%</p>
        </div>
        <div className="w-full h-2.5 rounded-full" style={{ background: "rgba(255,255,255,0.08)" }}>
          <div className="h-2.5 rounded-full transition-all" style={{ width: `${pct}%`, background: "linear-gradient(90deg,#10b981,#34d399)" }} />
        </div>
        <p className="text-xs mt-2" style={{ color: "#64748b" }}>{fmt(scannedIn)} of {fmt(sold)} sold tickets scanned in · {fmt(notScanned)} remaining</p>
      </div>

      {/* Stat cards */}
      <div className="grid grid-cols-2 md:grid-cols-5 gap-4">
        {statCards.map(s => (
          <div key={s.label} style={card}>
            <s.icon size={18} className="mb-2" style={{ color: s.color }} />
            <p className="text-xl font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
            <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      {/* Per-scanner breakdown */}
      {scan?.scanner_breakdown && scan.scanner_breakdown.length > 0 && (
        <div style={card}>
          <h3 className="font-semibold text-sm mb-3" style={{ color: "#f1f5f9" }}>By scanner</h3>
          <div className="space-y-2">
            {scan.scanner_breakdown.map(s => (
              <div key={s.scanner_id} className="flex items-center justify-between p-3 rounded-xl" style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(255,255,255,0.07)" }}>
                <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>{s.scanner_name}</p>
                <p className="text-xs" style={{ color: "#64748b" }}>
                  <span style={{ color: "#10b981" }}>{fmt(s.valid_scans)} ok</span> · <span style={{ color: "#f87171" }}>{fmt(s.invalid_scans)} failed</span> · {fmt(s.total_scans)} total
                </p>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Ticket list */}
      <div style={card}>
        <div className="flex items-center justify-between gap-3 mb-3 flex-wrap">
          <h3 className="font-semibold text-sm" style={{ color: "#f1f5f9" }}>Tickets ({fmt(total)})</h3>
          <div className="flex gap-1 p-1 rounded-xl" style={{ background: "#0f1729" }}>
            {STATUS_TABS.map(t => (
              <button key={t.key} onClick={() => setStatusFilter(t.key)}
                className="px-3 py-1.5 rounded-lg text-xs font-semibold transition-all"
                style={{ background: statusFilter === t.key ? "#F59E0B" : "transparent", color: statusFilter === t.key ? "#0f1729" : "#64748b" }}>
                {t.label}
              </button>
            ))}
          </div>
        </div>

        {/* Search + tier filter */}
        <div className="flex flex-wrap gap-3 mb-4">
          <div className="relative flex-1 min-w-[200px]">
            <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
            <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border" style={inpS}
              placeholder="Search serial, holder or email..." value={searchInput} onChange={e => setSearchInput(e.target.value)} />
          </div>
          <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
            value={tierId} onChange={e => setTierId(e.target.value)}>
            <option value="">All tiers</option>
            {tiers.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}
          </select>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left">
            <thead>
              <tr>
                {["Serial", "Tier", "Holder", "Status", "Scanned at"].map(h => (
                  <th key={h} className="px-4 py-2 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {loading ? (
                <tr><td colSpan={5} className="text-center py-10 text-sm" style={{ color: "#64748b" }}>Loading…</td></tr>
              ) : tickets.length === 0 ? (
                <tr><td colSpan={5} className="text-center py-10 text-sm" style={{ color: "#64748b" }}>No tickets{statusFilter ? " for this filter" : ""} yet.</td></tr>
              ) : tickets.map(t => {
                const scanned = t.status === "redeemed";
                return (
                  <tr key={t.id} className="border-b" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                    <td className="px-4 py-3 font-mono text-xs" style={{ color: "#f1f5f9" }}>{t.serial_number || t.id.slice(0, 8)}</td>
                    <td className="px-4 py-3 text-xs" style={{ color: "#94a3b8" }}>{t.tier_name || "—"}</td>
                    <td className="px-4 py-3 text-xs" style={{ color: "#94a3b8" }}>{t.holder_name || t.customer_name || "—"}</td>
                    <td className="px-4 py-3">
                      <span className="text-xs font-semibold px-2 py-0.5 rounded-full"
                        style={scanned
                          ? { background: "rgba(16,185,129,0.15)", color: "#10b981" }
                          : t.status === "voided"
                            ? { background: "rgba(239,68,68,0.12)", color: "#f87171" }
                            : { background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
                        {scanned ? "Scanned" : t.status === "voided" ? "Voided" : "Not scanned"}
                      </span>
                    </td>
                    <td className="px-4 py-3 text-xs" style={{ color: "#64748b" }}>{fmtDate(t.redeemed_at)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>

        {totalPages > 1 && (
          <div className="flex items-center justify-between gap-3 pt-4 mt-2">
            <p className="text-xs" style={{ color: "#64748b" }}>Page {page} of {totalPages}</p>
            <div className="flex items-center gap-2">
              <button disabled={page <= 1} onClick={() => setPage(p => p - 1)}
                className="px-3 py-1.5 rounded-lg text-xs font-semibold border disabled:opacity-40"
                style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}>← Previous</button>
              <button disabled={page >= totalPages} onClick={() => setPage(p => p + 1)}
                className="px-3 py-1.5 rounded-lg text-xs font-semibold border disabled:opacity-40"
                style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}>Next →</button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
