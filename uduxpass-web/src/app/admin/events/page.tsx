"use client";
/**
 * Admin Events Page — tabbed review queue (All / Live / Draft / Organizer Drafts /
 * Past) with search + organizer filter + pagination, so the list stays usable as the
 * organizer self-service portal adds submitted-but-unpublished events.
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect, useMemo } from "react";
import { useRouter } from "next/navigation";
import { adminFetch } from "@/lib/adminFetch";
import {
  Calendar, MapPin, Plus, Search, Eye, Edit, RefreshCw, Sparkles,
} from "lucide-react";
import CursorPagination from "@/components/pagination/CursorPagination";
import { useCursorPagination } from "@/hooks/useCursorPagination";

interface Event {
  id: string;
  organizer_id?: string;
  title?: string;
  name?: string;
  event_date?: string;
  event_end_date?: string | null;
  startDate?: string;
  venue?: { name: string; city: string } | string | null;
  venue_name?: string;
  venue_city?: string;
  status: string;
  created_by_role?: string;
  submitted_for_review_at?: string | null;
  ticketsSold?: number;
  capacity?: number;
  revenue?: number;
}

interface OrganizerLite { id: string; name: string }

const STATUS_COLORS: Record<string, { bg: string; text: string }> = {
  published: { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  on_sale:   { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  draft:     { bg: "rgba(100,116,139,0.15)", text: "#94a3b8" },
  upcoming:  { bg: "rgba(245,158,11,0.15)", text: "#F59E0B" },
  completed: { bg: "rgba(139,92,246,0.15)", text: "#a78bfa" },
  cancelled: { bg: "rgba(239,68,68,0.15)", text: "#f87171" },
};

const LIVE_STATUSES = new Set(["published", "on_sale"]);

type TabKey = "all" | "live" | "draft" | "organizer_drafts" | "past";
const TABS: { key: TabKey; label: string }[] = [
  { key: "all", label: "All" },
  { key: "live", label: "Live" },
  { key: "draft", label: "Draft" },
  { key: "organizer_drafts", label: "Organizer Drafts" },
  { key: "past", label: "Past" },
];

function getVenueText(ev: Event): string {
  if (ev.venue_name) return `${ev.venue_name}${ev.venue_city ? `, ${ev.venue_city}` : ""}`;
  if (!ev.venue) return "TBD";
  if (typeof ev.venue === "string") return ev.venue;
  return `${ev.venue.name || "TBD"}${ev.venue.city ? `, ${ev.venue.city}` : ""}`;
}

function StatusBadge({ status }: { status: string }) {
  const c = STATUS_COLORS[status] || { bg: "rgba(255,255,255,0.1)", text: "#94a3b8" };
  return (
    <span className="text-xs font-semibold px-2 py-0.5 rounded-full" style={{ background: c.bg, color: c.text }}>
      {status.charAt(0).toUpperCase() + status.slice(1)}
    </span>
  );
}

function fmt(n: number) { return new Intl.NumberFormat().format(n || 0); }
function fmtMoney(n: number) {
  return new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);
}
function fmtDate(s?: string) {
  if (!s) return "TBD";
  return new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
}

const card: React.CSSProperties = {
  background: "#141e35",
  border: "1px solid rgba(255,255,255,0.07)",
  borderRadius: 16,
  padding: 20,
};
const inpS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };

export default function AdminEventsPage() {
  const access = useStaffAccess();
  const router = useRouter();
  const [events, setEvents] = useState<Event[]>([]);
  const [organizers, setOrganizers] = useState<OrganizerLite[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [tab, setTab] = useState<TabKey>("all");
  const [organizerFilter, setOrganizerFilter] = useState("all");
  const cursorPagination = useCursorPagination();

  const fetchEvents = async () => {
    setLoading(true);
    setError(null);
    try {
      // Fetch the full set once and filter/paginate client-side — matches the
      // Users/Orders/Organizers pattern so search covers every event, not one page.
      const qs = new URLSearchParams({ limit: "24", pagination: "cursor", view: tab });
      if (cursorPagination.cursor) qs.set("cursor", cursorPagination.cursor);
      if (search.trim()) qs.set("search", search.trim());
      if (organizerFilter !== "all") qs.set("organizer_id", organizerFilter);
      const res = await adminFetch(`/api/v1/admin/events?${qs.toString()}`);
      if (res.ok) {
        const result = await res.json();
        setEvents(result.data?.events || result.data || []);
        cursorPagination.accept(result.data?.pagination ?? result.pagination);
      } else {
        setError(`API error ${res.status}`);
      }
    } catch {
      setError("Network error");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (!access.organizers) return;
    adminFetch("/api/v1/admin/organizers")
      .then(r => r.json())
      .then(d => {
        const list = d?.data?.organizers ?? d?.data ?? [];
        setOrganizers(Array.isArray(list) ? list.map((o: OrganizerLite) => ({ id: o.id, name: o.name })) : []);
      })
      .catch(() => setOrganizers([]));
  }, [access.organizers]);

  useEffect(() => {
    const timer = window.setTimeout(fetchEvents, 250);
    return () => window.clearTimeout(timer);
  }, [cursorPagination.cursor, search, tab, organizerFilter]); // eslint-disable-line react-hooks/exhaustive-deps

  const now = useMemo(() => Date.now(), []);

  const filtered = events.filter(ev => {
    const name = (ev.title || ev.name || "").toLowerCase();
    const venue = getVenueText(ev).toLowerCase();
    const matchSearch = !search || name.includes(search.toLowerCase()) || venue.includes(search.toLowerCase());
    const matchOrganizer = organizerFilter === "all" || ev.organizer_id === organizerFilter;

    let matchTab = true;
    // Effective end = event_end_date if set (multi-day events), else the start date —
    // a 3-day festival shouldn't show as "Past" the moment day 1's date has elapsed.
    const effectiveEndSource = ev.event_end_date || ev.event_date || ev.startDate;
    const eventTime = effectiveEndSource ? new Date(effectiveEndSource).getTime() : NaN;
    switch (tab) {
      case "live": matchTab = LIVE_STATUSES.has(ev.status); break;
      case "draft": matchTab = ev.status === "draft"; break;
      // Two-stage submit: only events an organizer has actually submitted show up
      // here — a not-yet-submitted organizer draft is still theirs to finish, not
      // something admin needs to act on.
      case "organizer_drafts": matchTab = ev.status === "draft" && ev.created_by_role === "organizer" && !!ev.submitted_for_review_at; break;
      case "past": matchTab = !isNaN(eventTime) && eventTime < now; break;
      default: matchTab = true;
    }
    return matchSearch && matchOrganizer && matchTab;
  });

  const organizerDraftCount = events.filter(e => e.status === "draft" && e.created_by_role === "organizer" && !!e.submitted_for_review_at).length;

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Management</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Events</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Manage and monitor all events</p>
        </div>
        {access.allows("/admin/events/create") && (<button
          onClick={() => router.push("/admin/events/create")}
          className="flex items-center gap-2 px-4 py-2.5 rounded-xl text-sm font-bold"
          style={{ background: "#F59E0B", color: "#0f1729" }}
        >
          <Plus size={16} /> Create Event
        </button>)}
      </div>

      {/* Stats row */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
        {[
          { label: "Total", value: fmt(events.length) },
          { label: "Live", value: fmt(events.filter(e => LIVE_STATUSES.has(e.status)).length) },
          { label: "Draft", value: fmt(events.filter(e => e.status === "draft").length) },
          { label: "Revenue", value: fmtMoney(events.reduce((s, e) => s + (e.revenue || 0), 0)) },
        ].map(s => (
          <div key={s.label} style={card}>
            <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
            <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      {/* Tabs */}
      <div className="flex gap-1 p-1 rounded-xl w-fit flex-wrap" style={{ background: "#141e35" }}>
        {TABS.map(t => (
          <button key={t.key} onClick={() => { cursorPagination.reset(); setTab(t.key); }}
            className="px-3.5 py-2 rounded-lg text-xs font-semibold transition-all flex items-center gap-1.5"
            style={{ background: tab === t.key ? "#F59E0B" : "transparent", color: tab === t.key ? "#0f1729" : "#64748b" }}>
            {t.key === "organizer_drafts" && <Sparkles size={12} />}
            {t.label}
            {t.key === "organizer_drafts" && organizerDraftCount > 0 && (
              <span className="text-[10px] font-bold px-1.5 rounded-full"
                style={{ background: tab === t.key ? "rgba(15,23,41,0.2)" : "rgba(245,158,11,0.2)", color: tab === t.key ? "#0f1729" : "#F59E0B" }}>
                {organizerDraftCount}
              </span>
            )}
          </button>
        ))}
      </div>

      {/* Filters */}
      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input
            className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border"
            style={{ ...inpS, outline: "none" }}
            placeholder="Search events..."
            value={search}
            onChange={e => { cursorPagination.reset(); setSearch(e.target.value); }}
          />
        </div>
        {access.organizers && <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
          value={organizerFilter} onChange={e => { cursorPagination.reset(); setOrganizerFilter(e.target.value); }}>
          <option value="all">All organizers</option>
          {organizers.map(o => <option key={o.id} value={o.id}>{o.name}</option>)}
        </select>}
        <button onClick={fetchEvents} className="flex items-center gap-2 px-3 py-2.5 rounded-xl text-sm border"
          style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
          <RefreshCw size={14} /> Refresh
        </button>
      </div>

      {error && (
        <div className="p-3 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>
          {error}
        </div>
      )}

      {/* Events grid */}
      {loading ? (
        <div className="flex justify-center py-16">
          <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
        </div>
      ) : filtered.length === 0 ? (
        <div className="text-center py-16">
          <Calendar size={40} className="mx-auto mb-3" style={{ color: "#334155" }} />
          <p className="text-sm" style={{ color: "#64748b" }}>
            {search || tab !== "all" || organizerFilter !== "all" ? "No events match your filters" : "No events yet"}
          </p>
          {!search && tab === "all" && organizerFilter === "all" && (
            (access.allows("/admin/events/create") && (<button onClick={() => router.push("/admin/events/create")} className="mt-4 px-4 py-2 rounded-xl text-sm font-bold"
              style={{ background: "#F59E0B", color: "#0f1729" }}>
              Create First Event
            </button>))
          )}
        </div>
      ) : (
        <div className="grid gap-5 md:grid-cols-2 lg:grid-cols-3">
          {filtered.map(ev => (
            <div key={ev.id} style={card} className="hover:border-[rgba(245,158,11,0.3)] transition-colors">
              <div className="flex items-start justify-between mb-3">
                <div className="flex-1 min-w-0 mr-2">
                  <p className="font-bold text-sm truncate" style={{ color: "#f1f5f9" }}>{ev.title || ev.name}</p>
                  <p className="text-xs mt-0.5 flex items-center gap-1" style={{ color: "#64748b" }}>
                    <Calendar size={11} />
                    {fmtDate(ev.event_date || ev.startDate)}
                  </p>
                </div>
                <div className="flex flex-col items-end gap-1">
                  <StatusBadge status={ev.status} />
                  {ev.created_by_role === "organizer" && (
                    ev.submitted_for_review_at ? (
                      <span className="text-[10px] font-bold px-1.5 py-0.5 rounded-full flex items-center gap-1"
                        style={{ background: "rgba(245,158,11,0.12)", color: "#F59E0B" }}>
                        <Sparkles size={9} /> Submitted for review
                      </span>
                    ) : (
                      <span className="text-[10px] font-bold px-1.5 py-0.5 rounded-full flex items-center gap-1"
                        style={{ background: "rgba(100,116,139,0.15)", color: "#94a3b8" }}>
                        <Sparkles size={9} /> Organizer — in progress
                      </span>
                    )
                  )}
                </div>
              </div>

              <p className="text-xs flex items-center gap-1 mb-4" style={{ color: "#475569" }}>
                <MapPin size={11} />{getVenueText(ev)}
              </p>

              <div className="grid grid-cols-3 gap-3 text-center mb-4">
                <div>
                  <p className="text-base font-bold" style={{ color: "#3b82f6" }}>{fmt(ev.ticketsSold || 0)}</p>
                  <p className="text-xs" style={{ color: "#475569" }}>Sold</p>
                </div>
                <div>
                  <p className="text-base font-bold" style={{ color: "#10b981" }}>{fmtMoney(ev.revenue || 0)}</p>
                  <p className="text-xs" style={{ color: "#475569" }}>Revenue</p>
                </div>
                <div>
                  <p className="text-base font-bold" style={{ color: "#a78bfa" }}>{fmt(ev.capacity || 0)}</p>
                  <p className="text-xs" style={{ color: "#475569" }}>Capacity</p>
                </div>
              </div>

              <div className="flex gap-2">
                <button
                  onClick={() => router.push(`/admin/events/${ev.id}`)}
                  className="flex-1 flex items-center justify-center gap-1.5 py-2 rounded-xl text-xs font-semibold border"
                  style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}
                >
                  <Eye size={13} /> View
                </button>
                <button
                  onClick={() => router.push(`/admin/events/${ev.id}`)}
                  className="flex-1 flex items-center justify-center gap-1.5 py-2 rounded-xl text-xs font-semibold border"
                  style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}
                >
                  <Edit size={13} /> Edit
                </button>
              </div>
            </div>
          ))}
        </div>
      )}

      {!loading && filtered.length > 0 && (
        <CursorPagination state={cursorPagination} loading={loading} />
      )}
    </div>
  );
}
