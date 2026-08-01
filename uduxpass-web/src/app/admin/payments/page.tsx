"use client";
/**
 * Admin Payments Page — ported from frontend/src/pages/admin/AdminPaymentsPage.tsx
 */
import { useState, useEffect } from "react";
import { CreditCard, Search, RefreshCw, CheckCircle, Clock, TrendingUp, DollarSign } from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";
import AdminPagination, { usePagination } from "@/components/admin/AdminPagination";

interface Payment {
  id: string; code: string; customer_email: string;
  customer_first_name: string; customer_last_name: string;
  customer_phone?: string; phone?: string;
  event_title: string; total_amount: number; currency: string;
  status: string; payment_method: string; payment_reference: string; created_at: string;
  meta_info?: { comp?: boolean; comp_note?: string } | null;
}

// Comp/complimentary transaction: flagged, or zero-total with no payment method.
const isComp = (p: Payment) =>
  p.meta_info?.comp === true || (p.total_amount === 0 && !p.payment_method);

const fmt = (n: number, cur = "NGN") => new Intl.NumberFormat("en-NG", { style: "currency", currency: cur, minimumFractionDigits: 0 }).format(n || 0);
const fmtDate = (s: string) => new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };

export default function AdminPaymentsPage() {
  const [payments, setPayments] = useState<Payment[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<"all" | "paid" | "pending">("all");

  const fetchPayments = async () => {
    setLoading(true); setError(null);
    try {
      const res = await adminFetch("/api/v1/admin/orders?limit=100&pagination=cursor");
      if (res.ok) { const r = await res.json(); setPayments(r.data?.orders || []); }
      else setError("Failed to load payment data");
    } catch { setError("Network error while loading payments"); }
    finally { setLoading(false); }
  };

  useEffect(() => { fetchPayments(); }, []);

  const filtered = payments.filter(p => {
    const lower = search.toLowerCase();
    const matchSearch = !search ||
      p.code.toLowerCase().includes(lower) ||
      p.customer_email.toLowerCase().includes(lower) ||
      (p.payment_reference || "").toLowerCase().includes(lower);
    const matchStatus = statusFilter === "all" || p.status === statusFilter;
    return matchSearch && matchStatus;
  });
  const pg = usePagination(filtered, 15);

  const paid = payments.filter(p => p.status === "paid");
  const pending = payments.filter(p => p.status === "pending");
  const totalRevenue = paid.reduce((s, p) => s + (p.total_amount || 0), 0);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Finance</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Payment Transactions</h1>
        </div>
        <button onClick={fetchPayments} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
          style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
          <RefreshCw size={14} /> Refresh
        </button>
      </div>

      <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
        {[
          { icon: CreditCard, label: "Total", value: payments.length, color: "#3b82f6" },
          { icon: CheckCircle, label: "Paid", value: paid.length, color: "#10b981" },
          { icon: Clock, label: "Pending", value: pending.length, color: "#F59E0B" },
          { icon: TrendingUp, label: "Revenue", value: fmt(totalRevenue), color: "#a78bfa" },
        ].map(s => (
          <div key={s.label} style={{ ...card, padding: 16 }}>
            <s.icon size={18} className="mb-2" style={{ color: s.color }} />
            <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
            <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border"
            style={{ background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9", outline: "none" }}
            placeholder="Search transactions..." value={search} onChange={e => setSearch(e.target.value)} />
        </div>
        <div className="flex gap-1">
          {(["all", "paid", "pending"] as const).map(s => (
            <button key={s} onClick={() => setStatusFilter(s)}
              className="px-3 py-2 rounded-xl text-sm font-medium capitalize"
              style={{ background: statusFilter === s ? "#F59E0B" : "rgba(255,255,255,0.05)", color: statusFilter === s ? "#0f1729" : "#94a3b8" }}>
              {s}
            </button>
          ))}
        </div>
      </div>

      {error && <div className="p-3 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>{error}</div>}

      <div style={{ ...card, overflow: "hidden" }}>
        <div className="px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Transactions ({filtered.length})</p>
        </div>
        {loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : filtered.length === 0 ? (
          <div className="text-center py-12">
            <DollarSign size={32} className="mx-auto mb-2" style={{ color: "#334155" }} />
            <p className="text-sm" style={{ color: "#64748b" }}>No transactions found</p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                  {["Order", "Customer", "Event", "Amount", "Status", "Method", "Date"].map(h => (
                    <th key={h} className="text-left px-5 py-3 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {pg.pageItems.map(p => (
                  <tr key={p.id} className="border-b hover:bg-white/[0.02] transition-colors" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                    <td className="px-5 py-3 font-mono text-xs font-medium" style={{ color: "#f1f5f9" }}>{p.code.substring(0, 12)}{p.code.length > 12 ? "…" : ""}</td>
                    <td className="px-5 py-3">
                      <p className="text-xs font-medium" style={{ color: "#f1f5f9" }}>
                        {`${p.customer_first_name || ""} ${p.customer_last_name || ""}`.trim() || p.customer_email || (isComp(p) ? "Complimentary recipient" : "—")}
                      </p>
                      <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{p.customer_email || p.customer_phone || p.phone || (isComp(p) ? "Free ticket" : "")}</p>
                    </td>
                    <td className="px-5 py-3 text-xs max-w-[160px] truncate" style={{ color: "#94a3b8" }}>{p.event_title || "N/A"}</td>
                    <td className="px-5 py-3 text-xs font-bold" style={{ color: "#F59E0B" }}>
                      {isComp(p) ? <span style={{ color: "#10b981" }}>Free</span> : fmt(p.total_amount, p.currency)}
                    </td>
                    <td className="px-5 py-3">
                      <div className="flex items-center gap-1.5">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full"
                          style={{ background: p.status === "paid" ? "rgba(16,185,129,0.15)" : "rgba(245,158,11,0.15)", color: p.status === "paid" ? "#10b981" : "#F59E0B" }}>
                          {p.status === "paid" ? "Paid" : "Pending"}
                        </span>
                        {isComp(p) && <span className="text-[10px] font-bold px-1.5 py-0.5 rounded-full" style={{ background: "rgba(16,185,129,0.15)", color: "#10b981" }}>COMP</span>}
                      </div>
                    </td>
                    <td className="px-5 py-3 text-xs capitalize" style={{ color: "#64748b" }}>{isComp(p) ? "Complimentary" : (p.payment_method || "—")}</td>
                    <td className="px-5 py-3 text-xs whitespace-nowrap" style={{ color: "#64748b" }}>{fmtDate(p.created_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            <AdminPagination page={pg.page} totalPages={pg.totalPages} total={pg.total} pageSize={pg.pageSize} onPage={pg.setPage} />
          </div>
        )}
      </div>
    </div>
  );
}
