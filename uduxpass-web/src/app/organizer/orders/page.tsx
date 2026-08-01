"use client";
/**
 * Organizer Orders — read-only. Organizers can see who bought what for their own
 * events, but order actions (confirm/refund/cancel) stay admin-only.
 */
import { useState, useEffect } from "react";
import { Search, ShoppingCart } from "lucide-react";
import { organizerFetch } from "@/lib/organizerFetch";
import CursorPagination from "@/components/pagination/CursorPagination";
import { useCursorPagination } from "@/hooks/useCursorPagination";

interface Order {
  id: string; code: string;
  customer_first_name?: string; customer_last_name?: string;
  customer_email?: string; event_title?: string;
  total_amount: number; status: string; created_at: string;
}

// "failed" isn't a valid order_status value (payment failures leave an order
// "pending" or "expired", never a distinct order-level "failed") — omitted so this
// never matches, was previously a dead filter option, same fix as admin's Orders page.
const STATUS_OPTIONS = ["pending", "confirmed", "paid", "expired", "cancelled", "refunded"];

const STATUS_C: Record<string, { bg: string; text: string }> = {
  pending:   { bg: "rgba(245,158,11,0.15)", text: "#F59E0B" },
  paid:      { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  completed: { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  cancelled: { bg: "rgba(239,68,68,0.15)", text: "#f87171" },
  refunded:  { bg: "rgba(139,92,246,0.15)", text: "#a78bfa" },
  expired:   { bg: "rgba(107,114,128,0.18)", text: "#9ca3af" },
};

const fmt = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);
const fmtDate = (s: string) => new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const inpS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9", outline: "none" };

export default function OrganizerOrdersPage() {
  const [orders, setOrders] = useState<Order[]>([]);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const cursorPagination = useCursorPagination();

  useEffect(() => {
    const qs = new URLSearchParams({ limit: "25", pagination: "cursor" });
    if (cursorPagination.cursor) qs.set("cursor", cursorPagination.cursor);
    if (search.trim()) qs.set("search", search.trim());
    if (statusFilter !== "all") qs.set("status", statusFilter);
    const timer = window.setTimeout(() => {
      setLoading(true);
      organizerFetch(`/api/v1/organizer/orders?${qs.toString()}`)
      .then(r => r.json())
      .then(d => {
		setOrders(d?.data?.orders ?? []);
		cursorPagination.accept(d?.data?.pagination ?? d?.pagination);
	  })
      .catch(() => setOrders([]))
      .finally(() => setLoading(false));
    }, 250);
	return () => window.clearTimeout(timer);
  }, [cursorPagination.cursor, search, statusFilter]); // eslint-disable-line react-hooks/exhaustive-deps

  const filtered = orders.filter(o => {
    const lower = search.toLowerCase();
    const name = `${o.customer_first_name || ""} ${o.customer_last_name || ""}`.trim();
    const matchSearch = !search || o.code.toLowerCase().includes(lower) || name.toLowerCase().includes(lower) || (o.customer_email || "").toLowerCase().includes(lower);
    const matchStatus = statusFilter === "all" || o.status === statusFilter;
    return matchSearch && matchStatus;
  });
  const totalRevenue = orders.filter(o => o.status === "paid" || o.status === "completed").reduce((s, o) => s + (o.total_amount || 0), 0);

  return (
    <div className="space-y-6">
      <div>
        <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Sales</p>
        <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Orders</h1>
        <p className="text-sm mt-1" style={{ color: "#64748b" }}>{fmt(totalRevenue)} confirmed revenue across {orders.length} orders</p>
      </div>

      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px] max-w-md">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border" style={inpS}
            placeholder="Search orders..." value={search} onChange={e => { cursorPagination.reset(); setSearch(e.target.value); }} />
        </div>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
          value={statusFilter} onChange={e => { cursorPagination.reset(); setStatusFilter(e.target.value); }}>
          <option value="all">All Status</option>
          {STATUS_OPTIONS.map(s => (
            <option key={s} value={s}>{s.charAt(0).toUpperCase() + s.slice(1)}</option>
          ))}
        </select>
      </div>

      <div style={{ ...card, overflow: "hidden" }}>
        <div className="px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Orders ({filtered.length})</p>
        </div>
        {loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : filtered.length === 0 ? (
          <div className="text-center py-12">
            <ShoppingCart size={32} className="mx-auto mb-2" style={{ color: "#334155" }} />
            <p className="text-sm" style={{ color: "#64748b" }}>No orders yet</p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                  {["Order", "Customer", "Event", "Amount", "Status", "Date"].map(h => (
                    <th key={h} className="text-left px-5 py-3 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {filtered.map(o => {
                  const c = STATUS_C[o.status] || { bg: "rgba(255,255,255,0.1)", text: "#94a3b8" };
                  const name = `${o.customer_first_name || ""} ${o.customer_last_name || ""}`.trim() || o.customer_email || "—";
                  return (
                    <tr key={o.id} className="border-b hover:bg-white/[0.02] transition-colors" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                      <td className="px-5 py-3 font-mono text-xs font-medium" style={{ color: "#f1f5f9" }}>{o.code}</td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#94a3b8" }}>{name}</td>
                      <td className="px-5 py-3 text-xs max-w-[160px] truncate" style={{ color: "#94a3b8" }}>{o.event_title || "—"}</td>
                      <td className="px-5 py-3 text-xs font-bold" style={{ color: "#F59E0B" }}>
                        {o.total_amount === 0 ? <span style={{ color: "#10b981" }}>Free</span> : fmt(o.total_amount)}
                      </td>
                      <td className="px-5 py-3">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full" style={{ background: c.bg, color: c.text }}>{o.status}</span>
                      </td>
                      <td className="px-5 py-3 text-xs whitespace-nowrap" style={{ color: "#64748b" }}>{fmtDate(o.created_at)}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            <CursorPagination state={cursorPagination} loading={loading} />
          </div>
        )}
      </div>
    </div>
  );
}
