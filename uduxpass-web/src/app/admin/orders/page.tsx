"use client";
/**
 * Admin Orders Page — ported from frontend/src/pages/admin/AdminOrderManagementPage.tsx
 * All features: search, status/payment filters, order table, view dialog, confirm/refund/cancel,
 * export CSV, pagination, order details tabs
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect } from "react";
import { ShoppingCart, Search, Eye, Download, RefreshCw, Mail, Phone, CheckCircle, Clock, CreditCard, X } from "lucide-react";
import { toast } from "sonner";
import { adminFetch } from "@/lib/adminFetch";
import CursorPagination from "@/components/pagination/CursorPagination";
import { useCursorPagination } from "@/hooks/useCursorPagination";

interface Order {
  id: string; code: string;
  customer_first_name: string; customer_last_name: string;
  customer_email: string; customer_phone?: string;
  event_title?: string; total_amount: number;
  status: string; payment_method?: string;
  payment_reference?: string; paid_at?: string; created_at: string;
  meta_info?: { comp?: boolean; comp_note?: string; comp_source?: string; comp_issued_by?: string } | null;
}

// A comp/complimentary order: explicitly flagged, or a zero-total order with no
// payment method (admin free-ticket allocation). Used to show a "Free" tag
// instead of the misleading "Paid ₦0".
const isComp = (o: { meta_info?: { comp?: boolean } | null; total_amount: number; payment_method?: string }) =>
  o.meta_info?.comp === true || (o.total_amount === 0 && !o.payment_method);

const STATUS_C: Record<string, { bg: string; text: string }> = {
  pending:   { bg: "rgba(245,158,11,0.15)", text: "#F59E0B" },
  confirmed: { bg: "rgba(59,130,246,0.15)", text: "#60a5fa" },
  completed: { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  paid:      { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  cancelled: { bg: "rgba(239,68,68,0.15)", text: "#f87171" },
  refunded:  { bg: "rgba(139,92,246,0.15)", text: "#a78bfa" },
  expired:   { bg: "rgba(107,114,128,0.18)", text: "#9ca3af" },
  failed:    { bg: "rgba(239,68,68,0.15)", text: "#f87171" },
};

// Statuses the order table can filter by (must include every status the API emits,
// e.g. "expired", or those rows become invisible to the filter). "failed" removed —
// it isn't a valid order_status value (payment failures leave an order "pending" or
// "expired", never a distinct order-level "failed"); it was a dead filter option that
// could never match a real row.
const STATUS_OPTIONS = ["pending", "confirmed", "paid", "expired", "cancelled", "refunded"];

function Badge({ status }: { status: string }) {
  const c = STATUS_C[status] || { bg: "rgba(255,255,255,0.1)", text: "#94a3b8" };
  return <span className="text-xs font-semibold px-2 py-0.5 rounded-full" style={{ background: c.bg, color: c.text }}>{status}</span>;
}

const fmt = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);
const fmtDate = (s?: string) => !s ? "N/A" : new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const iS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };

export default function AdminOrdersPage() {
  const access = useStaffAccess();
  const [orders, setOrders] = useState<Order[]>([]);
  const [loading, setLoading] = useState(true);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [selected, setSelected] = useState<Order | null>(null);
  const [exporting, setExporting] = useState(false);
  const cursorPagination = useCursorPagination();

  // Fetch the full order set so search + status filter cover ALL orders (not just
  // one server page), then filter + paginate client-side.
  const fetchOrders = async () => {
    setLoading(true);
    try {
      const qs = new URLSearchParams({ pagination: "cursor", limit: "25" });
      if (cursorPagination.cursor) qs.set("cursor", cursorPagination.cursor);
      if (search.trim()) qs.set("search", search.trim());
      if (statusFilter !== "all") qs.set("status", statusFilter);
      const res = await adminFetch(`/api/v1/admin/orders?${qs.toString()}`);
      if (res.ok) {
        const result = await res.json();
        setOrders(result.data?.orders || []);
        cursorPagination.accept(result.data?.pagination ?? result.pagination);
      }
    } catch { toast.error("Failed to load orders"); }
    finally { setLoading(false); }
  };

  useEffect(() => {
    const timer = window.setTimeout(fetchOrders, 250);
    return () => window.clearTimeout(timer);
  }, [cursorPagination.cursor, search, statusFilter]); // eslint-disable-line react-hooks/exhaustive-deps

  const filtered = orders.filter(o => {
    const name = `${o.customer_first_name || ""} ${o.customer_last_name || ""}`.trim();
    const lower = search.toLowerCase();
    // Searchable haystack: order code, customer name/email/phone, event title,
    // payment ref, and comp keywords ("free"/"comp"/"complimentary") so a search for
    // "free" surfaces complimentary orders (which have no customer name/email).
    const haystack = [
      o.code, name, o.customer_email, o.customer_phone, o.event_title,
      o.payment_reference,
      isComp(o) ? "free complimentary comp complimentary recipient" : (o.payment_method || ""),
    ].filter(Boolean).join(" ").toLowerCase();
    const matchSearch = !search || haystack.includes(lower);
    const matchStatus = statusFilter === "all" || o.status === statusFilter;
    return matchSearch && matchStatus;
  });

  const handleAction = async (orderId: string, action: string) => {
    const order = orders.find(o => o.id === orderId);
    try {
      if (action === "refund-status") {
        const response = await adminFetch(`/api/v1/admin/orders/${orderId}/refund-operation`);
        const data = await response.json().catch(() => ({}));
        if (response.status === 404) {
          toast.info("No Paystack refund operation has been requested for this Order.");
        } else if (!response.ok) {
          toast.error(data.error || "Refund status could not be retrieved.");
        } else {
          const state = String(data.data?.status || "unknown");
          const reference = String(data.data?.provider_reference || "");
          const message = `Refund ${state} (${reference}). ${state === "processed" ? "Provider marked it processed." : "Funds are not confirmed returned; financial and ticket status remain authoritative."}`;
          if (state === "processed") toast.success(message);
          else toast.warning(message);
        }
        return;
      }
      let url = "", method = "POST", body = "{}";
      if (action === "confirm") {
        // Manual payment confirmation requires a real provider reference + amount + reason.
        const reference = window.prompt("Provider payment reference for this manual confirmation:")?.trim();
        if (!reference) return;
        const reason = window.prompt("Reason for manual confirmation:")?.trim();
        if (!reason) return;
        url = `/api/v1/admin/orders/${orderId}/confirm-payment`;
        body = JSON.stringify({ payment_reference: reference, amount: order?.total_amount ?? 0, reason });
      } else if (action === "cancel") {
        if (!window.confirm("Cancel this order? Held inventory is released. (Paid orders must be refunded instead.)")) return;
        const reason = window.prompt("Reason for cancellation (optional):")?.trim() ?? "";
        url = `/api/v1/admin/orders/${orderId}/cancel`;
        body = JSON.stringify({ reason });
      } else if (action === "refund") {
        if (!window.confirm("Request a refund? Completed provider refunds void unredeemed tickets; MoMo refunds require a separately verified manual payout and remain pending until then.")) return;
        const reason = window.prompt("Reason for refund:")?.trim();
        if (!reason) return;
        url = `/api/v1/admin/orders/${orderId}/refund`;
        body = JSON.stringify({ reason });
      } else {
        url = `/api/v1/admin/orders/${orderId}`; method = "PUT"; body = JSON.stringify({ status: action });
      }
      const res = await adminFetch(url, { method, body });
      const data = await res.json().catch(() => ({}));
      if (res.status === 202 && (data.status === "manual_payout_pending" || data.status === "refund_processing")) {
        toast.warning(data.message || "Refund operation recorded. Provider settlement is not yet complete.");
        fetchOrders();
        setSelected(null);
      } else if (res.ok && data.success === true) {
        toast.success(action === "refund" ? "Provider refund completed" : "Order updated");
        fetchOrders();
        setSelected(null);
      } else {
        toast.error(data.error || data.message || "Failed to update");
      }
    } catch { toast.error("An error occurred"); }
  };

  const handleExport = async () => {
    setExporting(true);
    try {
      const res = await adminFetch("/api/v1/admin/export/orders");
      if (res.ok) {
        const blob = await res.blob();
        const url = window.URL.createObjectURL(blob);
        const a = document.createElement("a"); a.href = url;
        a.download = `orders-${new Date().toISOString().split("T")[0]}.csv`; a.click();
        window.URL.revokeObjectURL(url);
        toast.success("Exported!");
      } else toast.error("Export failed");
    } catch { toast.error("Export failed"); }
    finally { setExporting(false); }
  };

  // Revenue counts only realised (paid/confirmed/completed) orders — not pending,
  // expired, cancelled or refunded — so it matches the dashboard/payments figures.
  const REVENUE_STATUSES = new Set(["paid", "confirmed", "completed"]);
  const totalRevenue = orders
    .filter(o => REVENUE_STATUSES.has(o.status))
    .reduce((s, o) => s + (o.total_amount || 0), 0);
  const completed = orders.filter(o => o.status === "completed" || o.status === "paid").length;
  const pending = orders.filter(o => o.status === "pending").length;

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Management</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Order Management</h1>
        </div>
        <div className="flex gap-2">
          <button onClick={() => fetchOrders()} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <RefreshCw size={14} /> Refresh
          </button>
          {access.has("reports_export") && (<button onClick={handleExport} disabled={exporting} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <Download size={14} />{exporting ? "Exporting..." : "Export CSV"}
          </button>)}
        </div>
      </div>

      {/* Stats */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
        {[
          { icon: ShoppingCart, label: "Total Orders", value: orders.length, color: "#3b82f6" },
          { icon: CreditCard,   label: "Revenue",      value: fmt(totalRevenue),           color: "#10b981" },
          { icon: CheckCircle,  label: "Completed",    value: completed,                    color: "#10b981" },
          { icon: Clock,        label: "Pending",      value: pending,                      color: "#F59E0B" },
        ].map(s => (
          <div key={s.label} style={{ ...card, padding: 16 }}>
            <s.icon size={18} className="mb-2" style={{ color: s.color }} />
            <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
            <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      {/* Filters */}
      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border" style={{ ...iS, outline: "none" }}
            placeholder="Search orders..." value={search} onChange={e => { cursorPagination.reset(); setSearch(e.target.value); }} />
        </div>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={iS}
          value={statusFilter} onChange={e => { cursorPagination.reset(); setStatusFilter(e.target.value); }}>
          <option value="all">All Status</option>
          {STATUS_OPTIONS.map(s => (
            <option key={s} value={s}>{s.charAt(0).toUpperCase() + s.slice(1)}</option>
          ))}
        </select>
      </div>

      {/* Table */}
      <div style={{ ...card, overflow: "hidden" }}>
        <div className="px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Orders ({filtered.length})</p>
        </div>
        {loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                  {["Order", "Customer", "Event", "Amount", "Status", "Payment", "Date", "Actions"].map(h => (
                    <th key={h} className="text-left px-5 py-3 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {filtered.length === 0 ? (
                  <tr><td colSpan={8} className="text-center py-12 text-sm" style={{ color: "#64748b" }}>No orders found</td></tr>
                ) : filtered.map(o => {
                  const name = `${o.customer_first_name || ""} ${o.customer_last_name || ""}`.trim() || o.customer_email || (isComp(o) ? "Complimentary recipient" : "—");
                  return (
                    <tr key={o.id} className="border-b hover:bg-white/[0.02] transition-colors"
                      style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                      <td className="px-5 py-3">
                        <span className="font-mono text-xs font-medium" style={{ color: "#f1f5f9" }}>{o.code}</span>
                      </td>
                      <td className="px-5 py-3">
                        <p className="font-medium text-xs" style={{ color: "#f1f5f9" }}>{name}</p>
                        <p className="text-xs flex items-center gap-1 mt-0.5" style={{ color: "#64748b" }}>
                          <Mail size={10} />{o.customer_email}
                        </p>
                        {o.customer_phone && <p className="text-xs flex items-center gap-1" style={{ color: "#64748b" }}><Phone size={10} />{o.customer_phone}</p>}
                      </td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#94a3b8" }}>{o.event_title || "N/A"}</td>
                      <td className="px-5 py-3 text-xs font-bold" style={{ color: "#F59E0B" }}>
                        {isComp(o) ? <span style={{ color: "#10b981" }}>Free</span> : fmt(o.total_amount)}
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-1.5">
                          <Badge status={o.status} />
                          {isComp(o) && <span className="text-[10px] font-bold px-1.5 py-0.5 rounded-full" style={{ background: "rgba(16,185,129,0.15)", color: "#10b981" }}>COMP</span>}
                        </div>
                      </td>
                      <td className="px-5 py-3 text-xs capitalize" style={{ color: "#64748b" }}>{isComp(o) ? "Complimentary" : (o.payment_method || "—")}</td>
                      <td className="px-5 py-3 text-xs whitespace-nowrap" style={{ color: "#64748b" }}>{fmtDate(o.created_at)}</td>
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-1">
                          <button onClick={() => setSelected(o)} className="p-1.5 rounded-lg" style={{ color: "#94a3b8", background: "rgba(255,255,255,0.05)" }}>
                            <Eye size={13} />
                          </button>
                          <select className="px-1.5 py-1 rounded-lg text-xs border" style={{ background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}
                            defaultValue=""
                            onChange={e => { if (e.target.value) { handleAction(o.id, e.target.value); e.target.value = ""; } }}>
                            <option value="" disabled>Actions</option>
                            <option value="confirm">Confirm Payment</option>
                            <option value="cancel">Cancel</option>
                            {(o.status === "paid" || o.status === "completed") && <option value="refund">Request refund</option>}
                            {(o.status === "paid" || o.status === "refunded" || o.status === "completed") && <option value="refund-status">Paystack refund status</option>}
                          </select>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}

        {/* Pagination — client-side over the filtered set */}
        <div className="px-5 pb-2">
          <CursorPagination state={cursorPagination} loading={loading} />
        </div>
      </div>

      {/* Order Detail Modal */}
      {selected && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ background: "rgba(0,0,0,0.7)" }}
          onClick={() => setSelected(null)}>
          <div className="w-full max-w-lg rounded-2xl p-6 space-y-4" style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}
            onClick={e => e.stopPropagation()}>
            <div className="flex items-start justify-between">
              <div>
                <p className="text-base font-bold" style={{ color: "#f1f5f9" }}>Order {selected.code}</p>
                <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{fmtDate(selected.created_at)}</p>
              </div>
              <button onClick={() => setSelected(null)} style={{ color: "#64748b" }}><X size={18} /></button>
            </div>

            <div className="grid grid-cols-2 gap-3 text-sm">
              {[
                ["Customer", `${selected.customer_first_name || ""} ${selected.customer_last_name || ""}`.trim() || selected.customer_email],
                ["Email", selected.customer_email],
                ["Phone", selected.customer_phone || "Not provided"],
                ["Event", selected.event_title || "N/A"],
                ["Amount", isComp(selected) ? "Free (complimentary)" : fmt(selected.total_amount)],
                ["Status", selected.status],
                ["Payment Method", isComp(selected) ? "Complimentary" : (selected.payment_method || "N/A")],
                ...(isComp(selected) ? [["Comp note", selected.meta_info?.comp_note || "—"] as [string, string]] : []),
                ...(isComp(selected) ? [["Issued by (admin ID)", selected.meta_info?.comp_issued_by || "—"] as [string, string]] : []),
                ["Reference", selected.payment_reference || "N/A"],
                ["Paid At", fmtDate(selected.paid_at)],
              ].map(([k, v]) => (
                <div key={k}>
                  <p className="text-xs" style={{ color: "#64748b" }}>{k}</p>
                  <p className="text-sm font-medium mt-0.5 truncate" style={{ color: "#f1f5f9" }}>{v}</p>
                </div>
              ))}
            </div>

            <div className="flex gap-2 pt-2">
              {access.root && selected.status === "pending" && (
                <button onClick={() => handleAction(selected.id, "confirm")}
                  className="flex-1 py-2.5 rounded-xl text-sm font-bold" style={{ background: "#10b981", color: "#fff" }}>
                  Confirm Payment
                </button>
              )}
              {access.root && (selected.status === "paid" || selected.status === "completed") && (
                <button onClick={() => handleAction(selected.id, "refund")}
                  className="flex-1 py-2.5 rounded-xl text-sm font-bold" style={{ background: "rgba(139,92,246,0.2)", color: "#a78bfa" }}>
                  Request refund
                </button>
              )}
              {access.has("order_cancel") && selected.status === "pending" && (<button onClick={() => handleAction(selected.id, "cancel")}
                className="flex-1 py-2.5 rounded-xl text-sm font-bold" style={{ background: "rgba(239,68,68,0.15)", color: "#f87171" }}>
                Cancel
              </button>)}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
