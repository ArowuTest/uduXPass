"use client";
/**
 * Admin Payment Resolution queue.
 *
 * Surfaces payments the provider confirmed AFTER the order expired (funds captured
 * but no ticket issued). The reconciliation worker parks these for a human decision
 * rather than auto-minting (which could oversell). An admin either re-grants the
 * tickets (capacity-checked server-side; refused if sold out) or refunds the buyer.
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect } from "react";
import { RefreshCw, AlertTriangle, TicketCheck, RotateCcw } from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";

interface ParkedPayment {
  id: string;
  order_id: string;
  amount: number;
  currency: string;
  provider: string;
  status: string;
  resolution_note?: string;
  reconciled_at?: string;
  created_at: string;
}

const fmt = (n: number, cur = "NGN") =>
  new Intl.NumberFormat("en-NG", { style: "currency", currency: cur || "NGN", minimumFractionDigits: 2 }).format(n || 0);
const fmtDate = (s?: string) => (s ? new Date(s).toLocaleString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "—");
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };

interface OverduePayment {
  id: string;
  order_id: string;
  provider: string;
  provider_reference?: string;
  amount: number;
  currency: string;
  created_at: string;
  reconciled_at?: string;
  reconcile_attempts: number;
}

function OverdueInvestigationQueue() {
  const [items, setItems] = useState<OverduePayment[]>([]);
  const [offset, setOffset] = useState(0);
  const [more, setMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [refresh, setRefresh] = useState(0);
  const [age, setAge] = useState<number | null>(null);
  const [workerEnabled, setWorkerEnabled] = useState<boolean | null>(null);
  const pageSize = 50;
  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError(null);
    void (async () => {
      try {
        const response = await adminFetch(`/api/v1/admin/payments/overdue?limit=${pageSize}&offset=${offset}`);
        if (!response.ok) throw new Error("Unable to load investigation queue");
        const payload = (await response.json()).data;
        if (!Array.isArray(payload?.payments) || typeof payload.has_more !== "boolean") throw new Error("Invalid investigation response");
        if (!cancelled) {
          setItems(payload.payments);
          setMore(payload.has_more);
          setAge(payload.escalation_age_seconds);
          setWorkerEnabled(payload.reconciliation_enabled === true);
        }
      } catch {
        if (!cancelled) { setItems([]); setMore(false); setError("Unable to load investigation queue. Retry before relying on this view."); }
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [offset, refresh]);

  return (
    <section style={card} className="p-5 space-y-4" aria-labelledby="overdue-heading">
      <div className="flex flex-wrap justify-between items-start gap-3">
        <div>
          <h2 id="overdue-heading" className="text-lg font-bold text-slate-100">Unconfirmed provider payments</h2>
          <p className="text-sm text-slate-400 mt-1">Investigation only. These payments have no confirmed outcome. Do not refund, re-grant or request another payment based on age alone.</p>
          {age !== null && <p className="text-xs text-slate-400 mt-1">Escalation threshold: {Math.round(age / 60)} minutes. {workerEnabled ? "Automatic reconciliation is enabled." : "Automatic reconciliation is disabled or unavailable. Escalate to operations."}</p>}
        </div>
        <button disabled={loading} onClick={() => setRefresh(n => n + 1)} className="text-sm border border-slate-600 rounded-lg px-3 py-2 text-slate-200 disabled:opacity-50">Refresh queue</button>
      </div>
      {loading ? <p className="text-sm text-slate-400">Loading investigation queue...</p> :
       error ? <p role="alert" className="text-sm text-red-300">{error}</p> :
       items.length === 0 ? <p className="text-sm text-slate-400">No overdue payments on this page.</p> :
       <div className="overflow-x-auto">
         <table className="w-full text-sm text-left text-slate-300">
           <thead><tr className="border-b border-slate-700">{["Payment / order","Provider reference","Amount","Created","Last checked / attempts"].map(h => <th key={h} className="p-2 font-medium">{h}</th>)}</tr></thead>
           <tbody>{items.map(p => <tr key={p.id} className="border-b border-slate-800">
             <td className="p-2 break-all"><span className="block font-mono text-xs">{p.id}</span><span className="block text-xs text-slate-400">Order {p.order_id}</span></td>
             <td className="p-2 break-all"><span className="uppercase">{p.provider}</span><span className="block font-mono text-xs">{p.provider_reference || "Not recorded"}</span></td>
             <td className="p-2 whitespace-nowrap">{fmt(p.amount,p.currency)}</td>
             <td className="p-2">{fmtDate(p.created_at)}</td>
             <td className="p-2">{p.reconciled_at ? fmtDate(p.reconciled_at) : "Not checked"}<span className="block text-xs">{p.reconcile_attempts} attempts</span></td>
           </tr>)}</tbody>
         </table>
       </div>}
      <div className="flex items-center justify-between text-sm text-slate-400">
        <button disabled={loading || offset === 0} onClick={() => setOffset(n => Math.max(0,n-pageSize))} className="px-3 py-2 border border-slate-600 rounded-lg disabled:opacity-40">Previous</button>
        <span>Page {offset / pageSize + 1}</span>
        <button disabled={loading || !more} onClick={() => setOffset(n => n+pageSize)} className="px-3 py-2 border border-slate-600 rounded-lg disabled:opacity-40">Next</button>
      </div>
    </section>
  );
}

export default function AdminPaymentResolutionPage() {
  const access = useStaffAccess();
  const [items, setItems] = useState<ParkedPayment[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [toast, setToast] = useState<{ kind: "ok" | "err" | "pending"; msg: string } | null>(null);

  const load = async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await adminFetch("/api/v1/admin/payments/resolution");
      if (res.ok) {
        const r = await res.json();
        setItems(Array.isArray(r.data) ? r.data : r.data?.payments ?? []);
      } else {
        setError("Failed to load the resolution queue");
      }
    } catch {
      setError("Network error while loading the resolution queue");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  const flash = (kind: "ok" | "err" | "pending", msg: string) => {
    setToast({ kind, msg });
    setTimeout(() => setToast(null), 4000);
  };

  const resolve = async (p: ParkedPayment, action: "regrant" | "refund") => {
    const verb = action === "regrant" ? "re-grant tickets for" : p.provider === "momo" ? "request externally verified manual payout for" : "refund";
    if (!window.confirm(`Are you sure you want to ${verb} this payment (${fmt(p.amount, p.currency)})? This cannot be undone.`)) return;
    let reason = "";
    if (action === "refund") {
      reason = window.prompt("Reason for refund:")?.trim() ?? "";
      if (!reason) return;
    }
    setBusy(p.id);
    try {
      const res = await adminFetch(`/api/v1/admin/payments/${p.id}/resolve`, {
        method: "POST",
        body: JSON.stringify({ action, reason }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.status === 202 && (data.status === "manual_payout_pending" || data.status === "refund_processing")) {
        flash("pending", data.message || "Refund initiated but provider settlement has not been verified.");
        void load();
      } else if (res.ok && data.success === true) {
        flash("ok", action === "regrant" ? "Tickets re-granted" : "Provider refund completed");
        setItems((prev) => prev.filter((x) => x.id !== p.id));
      } else {
        flash("err", data.error || data.message || "Action failed");
      }
    } catch {
      flash("err", "Network error");
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Finance</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Payment Resolutions</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>
            Captured-funds exceptions and pending external payouts. A manual payout request is not a completed refund.
          </p>
        </div>
        <button onClick={load} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
          style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
          <RefreshCw size={14} /> Refresh
        </button>
      </div>

      {toast && (
        <div className="px-4 py-3 rounded-xl text-sm" style={{
          background: toast.kind === "ok" ? "rgba(16,185,129,0.15)" : toast.kind === "pending" ? "rgba(245,158,11,0.15)" : "rgba(239,68,68,0.15)",
          color: toast.kind === "ok" ? "#34d399" : toast.kind === "pending" ? "#fbbf24" : "#f87171",
        }}>{toast.msg}</div>
      )}

      {error && (
        <div className="px-4 py-3 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.12)", color: "#f87171" }}>{error}</div>
      )}

      <OverdueInvestigationQueue />
      <div style={card} className="p-5">
        <h2 className="text-lg font-bold text-slate-100 mb-3">Confirmed captured-funds exceptions</h2>
        {loading ? (
          <p className="text-sm text-center py-10" style={{ color: "#64748b" }}>Loading…</p>
        ) : items.length === 0 ? (
          <div className="text-center py-12">
            <TicketCheck size={28} style={{ color: "#34d399", margin: "0 auto 10px" }} />
            <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>Nothing to resolve</p>
            <p className="text-xs mt-1" style={{ color: "#64748b" }}>No captured-funds exceptions or manual payouts are awaiting action.</p>
          </div>
        ) : (
          <div className="space-y-3">
            {items.map((p) => (
              <div key={p.id} className="rounded-xl p-4" style={{ background: "#0f1729", border: "1px solid rgba(245,158,11,0.25)" }}>
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="flex items-start gap-3">
                    <AlertTriangle size={18} style={{ color: "#F59E0B", marginTop: 2 }} />
                    <div>
                      <p className="text-sm font-bold" style={{ color: "#f1f5f9" }}>{fmt(p.amount, p.currency)} <span className="uppercase text-xs font-medium" style={{ color: "#94a3b8" }}>· {p.provider}</span></p>
                      <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>Order {p.order_id}</p>
                      <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>Confirmed {fmtDate(p.reconciled_at || p.created_at)}</p>
                      {p.resolution_note && (
                        <p className="text-xs mt-1.5" style={{ color: "#cbd5e1" }}>{p.resolution_note}</p>
                      )}
                    </div>
                  </div>
                  <div className="flex gap-2">
                    {p.resolution_note?.startsWith("MANUAL_MOMO_PAYOUT_REQUIRED")
                      ? <span className="text-xs font-medium px-3 py-2 rounded-lg border border-amber-500/30 text-amber-300">
                          External payout unverified — Finance review required
                        </span>
                      : <>
                    {access.root && (<button disabled={busy === p.id} onClick={() => resolve(p, "regrant")}
                      className="flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-bold disabled:opacity-50"
                      style={{ background: "#10b981", color: "#fff" }}>
                      <TicketCheck size={13} /> Re-grant tickets
                    </button>)}
                    {access.root && (<button disabled={busy === p.id} onClick={() => resolve(p, "refund")}
                      className="flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-bold disabled:opacity-50"
                      style={{ background: "rgba(139,92,246,0.2)", color: "#a78bfa" }}>
                      <RotateCcw size={13} /> {p.provider === "momo" ? "Request manual payout" : "Refund"}
                    </button>)}
                    </>}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
