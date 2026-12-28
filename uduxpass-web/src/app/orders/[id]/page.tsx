"use client";

import { eventTime } from "@/lib/eventTime";
import { useEffect, useState, Suspense } from "react";
import { useRouter, useSearchParams, useParams } from "next/navigation";
import Link from "next/link";
import axios from "axios";
import { motion } from "framer-motion";
import { CheckCircle2, Download, Share2, Ticket, ChevronRight, QrCode, Sparkles, Users } from "lucide-react";
import { Button, Card, Spinner } from "@/components/ui";
import Navbar from "@/components/layout/Navbar";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, ordersApi, paymentsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

interface TicketItem { id: string; serial_number: string; tier_name: string; seat_label?: string; price: number; }
interface OrderData {
  id: string; code: string; event_name: string; event_date: string; doors_open?: string | null; venue_country?: string | null;
  event_venue: string; total_amount: number; tickets: TicketItem[];
  payment_method: string; paid_at: string;
  issuance: { quantity: number; complete: boolean };
  order_lines: { quantity: number }[];
  status?: string;
  order?: { status?: string };
  payment_recovery?: { payment_id: string; status: string; resolution_required: boolean; overdue: boolean }[];
}

type LoadFailure = {
  kind: "session" | "pending" | "not_found" | "temporary";
  message: string;
};

const wait = (milliseconds: number) => new Promise((resolve) => setTimeout(resolve, milliseconds));

function statusOf(error: unknown): number | undefined {
  return axios.isAxiosError(error) ? error.response?.status : undefined;
}

function OrderConfirmationInner() {
  const router = useRouter();
  const params = useParams<{ id: string }>();
  const searchParams = useSearchParams();
  const { accessToken, setAccessToken } = useAuthStore();
  const routeOrderId = params.id;
  const orderId = searchParams.get("order_id") ?? routeOrderId;
  const paymentReference = searchParams.get("reference") ?? searchParams.get("trxref");
  const [order, setOrder] = useState<OrderData | null>(null);
  const [loading, setLoading] = useState(true);
  const [authReady, setAuthReady] = useState(false);
  const [failure, setFailure] = useState<LoadFailure | null>(null);

  useEffect(() => {
    let cancelled = false;
    async function ensureSession() {
      if (accessToken) {
        setAuthReady(true);
        return;
      }
      try {
        const res = await authApi.refresh();
        const authPayload = res.data?.data ?? res.data;
        if (!authPayload?.access_token) throw new Error("missing access token");
        if (!cancelled) {
          // Access tokens remain memory-only. The backend-managed HttpOnly refresh
          // cookie is the durable credential across the Paystack navigation.
          setAccessToken(authPayload.access_token);
          setAuthReady(true);
        }
      } catch (error: unknown) {
        if (cancelled) return;
        const status = statusOf(error);
        setLoading(false);
        setFailure(status === 401 || status === 403
          ? {
              kind: "session",
              message: "Your payment return could not restore your session. Sign in again to confirm this same order — do not make another payment.",
            }
          : {
              kind: "temporary",
              message: "Payment confirmation is temporarily unavailable. Your order has been kept; do not pay again. Retry when the service is available.",
            });
      }
    }
    void ensureSession();
    return () => { cancelled = true; };
  }, [accessToken, setAccessToken]);

  useEffect(() => {
    if (!authReady) return;
    let cancelled = false;

    const fetchOrder = async () => {
      if (!orderId) {
        setFailure({ kind: "not_found", message: "This payment return did not contain a valid order reference." });
        setLoading(false);
        return;
      }

      try {
        let confirmedOrderId = orderId;

        // Paystack can redirect before its webhook is delivered. Verify for a short,
        // bounded period so the buyer normally sees an immediate ticket without
        // creating a second order or charge when settlement is still propagating.
        if (paymentReference) {
          for (let attempt = 0; attempt < 6; attempt += 1) {
            const verifyRes = await paymentsApi.verify(paymentReference);
            const verification = verifyRes.data?.data;
            if (verification?.order_id !== orderId) throw new Error("Payment does not match this order");
            confirmedOrderId = orderId;
            const verificationStatus = String(verification?.order_status ?? verification?.status ?? "").toLowerCase();
            if (verificationStatus === "paid" || verificationStatus === "confirmed" || verificationStatus === "completed") break;
            if (attempt < 5) await wait(2_000);
          }
        }

        let res = await ordersApi.getById(confirmedOrderId);
        if (cancelled) return;
        let data = res.data?.data as OrderData;
        // A lost initiation response or MoMo return may have no callback
        // reference. Recover using the buyer-owned payment IDs from the server.
        if (!paymentReference && Array.isArray(data.payment_recovery)) {
          for (const payment of data.payment_recovery) {
            if (cancelled) return;
            if (payment.status === "pending" && !payment.resolution_required) {
              const verified = await paymentsApi.verify(payment.payment_id);
              if (verified.data?.data?.order_id !== orderId) throw new Error("Payment does not match this order");
            }
          }
          res = await ordersApi.getById(confirmedOrderId);
          if (cancelled) return;
          data = res.data?.data as OrderData;
        }
        if (data.payment_recovery?.some(p => p.resolution_required || p.overdue)) {
          setFailure({kind:"pending", message:"An earlier payment requires investigation. Do not pay again. Contact support with your order reference."});
          return;
        }
        const authoritativeStatus = String(data?.order?.status ?? data?.status ?? "").toLowerCase();
        const paid = authoritativeStatus === "paid" || authoritativeStatus === "confirmed" || authoritativeStatus === "completed";

        // The server verifies every order line before filtering the ticket
        // list to this viewer. An empty personal wallet can be a complete gift.
        const lines = data?.order_lines;
        const expected = Array.isArray(lines) && lines.every(line => Number.isSafeInteger(line.quantity) && line.quantity > 0)
          ? lines.reduce((total, line) => total + line.quantity, 0)
          : 0;
        if (!paid || data?.id !== confirmedOrderId || !expected || !Array.isArray(data.tickets) ||
            data.tickets.length > expected || data.issuance?.complete !== true || data.issuance.quantity !== expected) {
          setFailure({
            kind: "pending",
            message: "Your payment return was received, but ticket confirmation is still processing. Do not pay again. Retry this page shortly or check My Orders.",
          });
          return;
        }
        setOrder(data);
      } catch (error: unknown) {
        if (cancelled) return;
        const status = statusOf(error);
        if (status === 401 || status === 403) {
          setFailure({
            kind: "session",
            message: "Your session expired while confirming payment. Sign in again to continue with this same order — do not make another payment.",
          });
        } else if (status === 404) {
          setFailure({
            kind: "not_found",
            message: "We could not match this payment return to an order. Check My Orders before trying anything again.",
          });
        } else {
          setFailure({
            kind: "temporary",
            message: "Payment confirmation is temporarily unavailable. Your order has been kept; do not pay again. Retry when the service is available.",
          });
        }
      } finally {
        if (!cancelled) setLoading(false);
      }
    };

    void fetchOrder();
    return () => { cancelled = true; };
  }, [authReady, orderId, paymentReference]);

  const handleShare = async () => {
    if (!order) return;
    try {
      if (navigator.share) await navigator.share({ title: order.event_name, text: `Order ${order.code}` });
      else { await navigator.clipboard.writeText("Order " + order.code); toast.success("Order reference copied"); }
    } catch { toast.error("Share failed"); }
  };

  const signInAndReturn = () => {
    const returnPath = `${window.location.pathname}${window.location.search}`;
    router.push(`${ROUTES.LOGIN}?redirect=${encodeURIComponent(returnPath)}`);
  };

  if (loading) return <div className="min-h-screen flex items-center justify-center"><Spinner className="w-10 h-10" /></div>;
  if (failure || !order) return (
    <div className="min-h-screen flex flex-col items-center justify-center gap-4 text-center px-4">
      <h1 className="text-xl font-black">Payment confirmation not complete</h1>
      <p className="max-w-lg text-[var(--color-text-muted)]">{failure?.message ?? "The order could not be loaded."}</p>
      <div className="flex flex-wrap justify-center gap-3">
        {failure?.kind === "session" ? (
          <Button variant="primary" onClick={signInAndReturn}>Sign in and continue</Button>
        ) : (
          <Button variant="primary" onClick={() => window.location.reload()}>Retry confirmation</Button>
        )}
        <Button variant="outline" onClick={() => router.push(ROUTES.DASHBOARD)}>Open My Orders</Button>
      </div>
    </div>
  );

  const personal = order.tickets.length;
  const others = order.issuance.quantity - personal;

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)] pt-16 pb-12 px-4">
      <Navbar />
      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="max-w-lg mx-auto pt-6">
        <motion.div variants={staggerItem} className="text-center mb-10">
          <motion.div
            initial={{ scale: 0, opacity: 0 }} animate={{ scale: 1, opacity: 1 }}
            transition={{ type: "spring", stiffness: 400, damping: 20, delay: 0.15 }}
            className="w-20 h-20 rounded-full bg-[var(--color-primary)]/15 border border-[var(--color-primary)]/30 flex items-center justify-center mx-auto mb-5"
          >
            <CheckCircle2 className="w-10 h-10 text-[var(--color-primary)]" />
          </motion.div>
          <h1 className="text-3xl font-black mb-2">{personal ? "You're In!" : "Booking confirmed"}</h1>
          <p className="text-[var(--color-text-muted)]">
            {order.issuance.quantity} {order.issuance.quantity === 1 ? "ticket" : "tickets"} issued
          </p>
        </motion.div>

        <motion.div variants={staggerItem}
          className="mb-8 flex items-start gap-3 rounded-2xl border border-[var(--color-accent-500)]/30 bg-[var(--color-accent-500)]/10 p-4 text-sm">
          <Users className="w-5 h-5 flex-shrink-0 text-[var(--color-accent-400)] mt-0.5" />
          <div className="text-[var(--color-text-muted)] leading-relaxed space-y-2">
            {personal > 0 && <p>Open your {personal === 1 ? "ticket" : "tickets"} below or find them in My Tickets.</p>}
            {others > 0 && (
              <p>{others} {others === 1 ? "ticket is" : "tickets are"} assigned to other attendees.
                {" "}Each attendee can sign in with the account used for their ticket and open My Tickets for their QR code.</p>
            )}
          </div>
        </motion.div>

        <motion.div variants={staggerItem}>
          <Card glow className="p-0 overflow-hidden">
            <div className="bg-gradient-to-br from-[var(--color-primary)]/20 via-[var(--color-primary)]/5 to-transparent p-6 border-b border-[var(--color-border)]">
              <div className="flex items-center gap-2 mb-1 flex-wrap">
                <div className="text-xs font-semibold text-[var(--color-primary)] uppercase tracking-widest">Booking Confirmed</div>
                {order.total_amount === 0 && (
                  <span className="text-[10px] font-bold px-2 py-0.5 rounded-full bg-[var(--color-success-bg)] text-[var(--color-success-fg)] uppercase tracking-wide">🎟️ Free Ticket</span>
                )}
              </div>
              <h2 className="text-xl font-black mb-1">{order.event_name}</h2>
              <p className="text-sm text-[var(--color-text-muted)]">{eventTime(order.venue_country, order.event_date)}</p>
              {order.doors_open && <p className="text-sm text-[var(--color-text-muted)]">Doors open {eventTime(order.venue_country, order.doors_open)}</p>}
              <p className="text-xs text-[var(--color-text-muted)] mt-0.5">{order.event_venue}</p>
            </div>

            {personal > 0 && (
            <div className="p-6 space-y-3 border-b border-[var(--color-border)]">
              <div className="flex items-center gap-2 text-sm font-semibold mb-2">
                <Ticket className="w-4 h-4 text-[var(--color-primary)]" /> Your Tickets ({order.tickets.length})
              </div>
              {order.tickets.map(t => (
                <Link key={t.id} href={`/tickets/${t.id}`}
                  className="flex items-center justify-between p-3 rounded-xl bg-[var(--color-surface-2)] hover:bg-[var(--color-surface-3)] transition-colors group">
                  <div>
                    <div className="text-sm font-medium">{t.tier_name}{t.seat_label ? ` · Seat ${t.seat_label}` : ""}</div>
                    <div className="text-xs text-[var(--color-text-muted)] font-mono">{t.serial_number}</div>
                  </div>
                  <div className="flex items-center gap-2 text-[var(--color-text-muted)]">
                    <QrCode className="w-4 h-4" /><ChevronRight className="w-4 h-4 group-hover:text-[var(--color-text)] transition-colors" />
                  </div>
                </Link>
              ))}
            </div>
            )}

            <div className="p-6 space-y-2 text-sm">
              <div className="flex justify-between"><span className="text-[var(--color-text-muted)]">Reference</span><span className="font-mono text-[var(--color-primary)] font-semibold">{order.code}</span></div>
              <div className="flex justify-between"><span className="text-[var(--color-text-muted)]">{order.total_amount === 0 ? "Total" : "Total Paid"}</span><span className="font-bold">{order.total_amount === 0 ? <span className="text-[var(--color-success-fg)]">Free</span> : formatCurrency(order.total_amount)}</span></div>
              <div className="flex justify-between"><span className="text-[var(--color-text-muted)]">Payment</span><span className="capitalize">{order.payment_method}</span></div>
            </div>
          </Card>
        </motion.div>

        <motion.div variants={staggerItem} className="space-y-3 mt-6">
          <Button variant="primary" className="w-full" onClick={() => router.push(ROUTES.DASHBOARD)}>
            <Ticket className="w-4 h-4 mr-2" /> {personal ? "View My Tickets" : "Open dashboard"}
          </Button>
          <div className="grid grid-cols-2 gap-3">
            <Button variant="outline" onClick={handleShare}><Share2 className="w-4 h-4 mr-2" />Share</Button>
            <Button variant="outline" onClick={() => window.print()}><Download className="w-4 h-4 mr-2" />PDF</Button>
          </div>
          <Link href={ROUTES.EVENTS}
            className="flex items-center justify-center gap-1.5 text-sm font-medium text-[var(--color-text-secondary)] hover:text-[var(--color-brand-700)] pt-1 transition-colors">
            <Sparkles className="w-4 h-4" /> Browse more events
          </Link>
        </motion.div>
      </motion.div>
    </main>
  );
}

export default function OrderConfirmationPage() {
  return (
    <Suspense fallback={<div className="min-h-screen flex items-center justify-center"><Spinner className="w-10 h-10" /></div>}>
      <OrderConfirmationInner />
    </Suspense>
  );
}
