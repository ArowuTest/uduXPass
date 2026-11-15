"use client";
/**
 * Admin Payment Resolution queue.
 *
 * Surfaces payments the provider confirmed AFTER the order expired (funds captured
 * but no ticket issued). The reconciliation worker parks these for a human decision
 * rather than auto-minting (which could oversell). An admin either re-grants the
 * tickets (capacity-checked server-side; refused if sold out) or refunds the buyer.
 */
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
  new Intl.NumberFormat("en-NG", { style: "currency", currency: cur || "NGN", minimumFractionDigits: 0 }).format(n || 0);
const fmtDate = (s?: string) => (s ? new Date(s).toLocaleString("en-NG", { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "—");
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };

export default function AdminPaymentResolutionPage() {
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

      <div style={card} className="p-5">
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
                    <button disabled={busy === p.id} onClick={() => resolve(p, "regrant")}
                      className="flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-bold disabled:opacity-50"
                      style={{ background: "#10b981", color: "#fff" }}>
                      <TicketCheck size={13} /> Re-grant tickets
                    </button>
                    <button disabled={busy === p.id} onClick={() => resolve(p, "refund")}
                      className="flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-bold disabled:opacity-50"
                      style={{ background: "rgba(139,92,246,0.2)", color: "#a78bfa" }}>
                      <RotateCcw size={13} /> {p.provider === "momo" ? "Request manual payout" : "Refund"}
                    </button>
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
