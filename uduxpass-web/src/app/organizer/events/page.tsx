"use client";
/**
 * Organizer's own events list — backend already scopes results to the caller's
 * organizer_id, so no client-side ownership filtering is needed here.
 */
import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { Calendar, MapPin, Plus, Search, Eye } from "lucide-react";
import { organizerFetch } from "@/lib/organizerFetch";
import CursorPagination from "@/components/pagination/CursorPagination";
import { useCursorPagination } from "@/hooks/useCursorPagination";

interface Event {
  id: string;
  name: string;
  slug: string;
  event_date?: string;
  venue_name?: string;
  venue_city?: string;
  status: string;
  created_by_role?: string;
}

const STATUS_COLORS: Record<string, { bg: string; text: string }> = {
  published: { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  on_sale:   { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  draft:     { bg: "rgba(100,116,139,0.15)", text: "#94a3b8" },
  cancelled: { bg: "rgba(239,68,68,0.15)", text: "#f87171" },
  completed: { bg: "rgba(139,92,246,0.15)", text: "#a78bfa" },
};

function StatusBadge({ status }: { status: string }) {
  const c = STATUS_COLORS[status] || { bg: "rgba(255,255,255,0.1)", text: "#94a3b8" };
  return (
    <span className="text-xs font-semibold px-2 py-0.5 rounded-full" style={{ background: c.bg, color: c.text }}>
      {status.charAt(0).toUpperCase() + status.slice(1)}
    </span>
  );
}

const fmtDate = (s?: string) => !s ? "TBD" : new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 20 };
const inpS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9", outline: "none" };

export default function OrganizerEventsPage() {
  const router = useRouter();
  const [events, setEvents] = useState<Event[]>([]);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const cursorPagination = useCursorPagination();

  useEffect(() => {
    const qs = new URLSearchParams({ limit: "24", pagination: "cursor" });
    if (cursorPagination.cursor) qs.set("cursor", cursorPagination.cursor);
    if (search.trim()) qs.set("search", search.trim());
    if (statusFilter !== "all") qs.set("status", statusFilter);
    const timer = window.setTimeout(() => {
      setLoading(true);
      organizerFetch(`/api/v1/organizer/events?${qs.toString()}`)
      .then(r => r.json())
      .then(d => {
        setEvents(d?.data?.events ?? []);
        cursorPagination.accept(d?.data?.pagination ?? d?.pagination);
      })
      .catch(() => setEvents([]))
      .finally(() => setLoading(false));
    }, 250);
    return () => window.clearTimeout(timer);
  }, [cursorPagination.cursor, search, statusFilter]); // eslint-disable-line react-hooks/exhaustive-deps

  const filtered = events.filter(ev => {
    const matchSearch = !search || ev.name.toLowerCase().includes(search.toLowerCase()) || (ev.venue_name || "").toLowerCase().includes(search.toLowerCase());
    const matchStatus = statusFilter === "all" || ev.status === statusFilter;
    return matchSearch && matchStatus;
  });

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>My Events</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Events</h1>
        </div>
        <button onClick={() => router.push("/organizer/events/new")}
          className="flex items-center gap-2 px-4 py-2.5 rounded-xl text-sm font-bold" style={{ background: "#F59E0B", color: "#0f1729" }}>
          <Plus size={16} /> New Event
        </button>
      </div>

      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border" style={inpS}
            placeholder="Search your events..." value={search} onChange={e => { cursorPagination.reset(); setSearch(e.target.value); }} />
        </div>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
          value={statusFilter} onChange={e => { cursorPagination.reset(); setStatusFilter(e.target.value); }}>
          <option value="all">All Status</option>
          <option value="draft">Draft</option>
          <option value="published">Published</option>
          <option value="on_sale">On Sale</option>
          <option value="completed">Completed</option>
          <option value="cancelled">Cancelled</option>
        </select>
      </div>

      {loading ? (
        <div className="flex justify-center py-16">
          <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
        </div>
      ) : filtered.length === 0 ? (
        <div className="text-center py-16">
          <Calendar size={40} className="mx-auto mb-3" style={{ color: "#334155" }} />
          <p className="text-sm" style={{ color: "#64748b" }}>
            {search || statusFilter !== "all" ? "No events match your filters" : "You haven't created any events yet"}
          </p>
          {!search && statusFilter === "all" && (
            <button onClick={() => router.push("/organizer/events/new")} className="mt-4 px-4 py-2 rounded-xl text-sm font-bold"
              style={{ background: "#F59E0B", color: "#0f1729" }}>
              Create your first event
            </button>
          )}
        </div>
      ) : (
        <div className="grid gap-5 md:grid-cols-2 lg:grid-cols-3">
          {filtered.map(ev => (
            <div key={ev.id} style={card} className="hover:border-[rgba(245,158,11,0.3)] transition-colors cursor-pointer"
              onClick={() => router.push(`/organizer/events/${ev.id}`)}>
              <div className="flex items-start justify-between mb-3">
                <div className="flex-1 min-w-0 mr-2">
                  <p className="font-bold text-sm truncate" style={{ color: "#f1f5f9" }}>{ev.name}</p>
                  <p className="text-xs mt-0.5 flex items-center gap-1" style={{ color: "#64748b" }}>
                    <Calendar size={11} />{fmtDate(ev.event_date)}
                  </p>
                </div>
                <StatusBadge status={ev.status} />
              </div>
              <p className="text-xs flex items-center gap-1 mb-4" style={{ color: "#475569" }}>
                <MapPin size={11} />{[ev.venue_name, ev.venue_city].filter(Boolean).join(", ") || "TBD"}
              </p>
              <button
                onClick={e => { e.stopPropagation(); router.push(`/organizer/events/${ev.id}`); }}
                className="w-full flex items-center justify-center gap-1.5 py-2 rounded-xl text-xs font-semibold border"
                style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}>
                <Eye size={13} /> View / Edit
              </button>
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
