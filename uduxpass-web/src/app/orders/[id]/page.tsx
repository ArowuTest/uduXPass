"use client";

import { useEffect, useState, Suspense } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { useParams } from "next/navigation";
import Link from "next/link";
import { motion } from "framer-motion";
import { CheckCircle2, Download, Share2, Ticket, ChevronRight, QrCode, Sparkles, Mail } from "lucide-react";
import { Button, Card, Spinner } from "@/components/ui";
import Navbar from "@/components/layout/Navbar";
import { ROUTES, formatCurrency, formatDate } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, ordersApi, paymentsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

interface TicketItem { id: string; serial_number: string; tier_name: string; seat_label?: string; price: number; }
interface OrderData {
  id: string; code: string; event_name: string; event_date: string;
  event_venue: string; total_amount: number; tickets: TicketItem[];
  payment_method: string; paid_at: string;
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
  const [error, setError] = useState(false);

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
          setAccessToken(authPayload.access_token);
          // Keep the access_token cookie in sync so Edge Middleware continues to allow access.
          const maxAge = 24 * 60 * 60;
          document.cookie = `access_token=${authPayload.access_token}; path=/; max-age=${maxAge}; SameSite=Lax${location.protocol === 'https:' ? '; Secure' : ''}`;
          setAuthReady(true);
        }
      } catch {
        if (!cancelled) {
          setAuthReady(true);
        }
      }
    }
    void ensureSession();
    return () => { cancelled = true; };
  }, [accessToken, setAccessToken]);

  useEffect(() => {
    if (!authReady) return;
    const fetchOrder = async () => {
      if (!orderId) { setError(true); setLoading(false); return; }
      try {
        let confirmedOrderId = orderId;
        if (paymentReference) {
          const verifyRes = await paymentsApi.verify(paymentReference);
          confirmedOrderId = verifyRes.data?.data?.order_id ?? confirmedOrderId;
        }
        const res = await ordersApi.getById(confirmedOrderId);
        setOrder(res.data.data);
      } catch {
        setError(true);
      }
      finally { setLoading(false); }
    };
    fetchOrder();
  }, [authReady, orderId, paymentReference]);

  const handleShare = async () => {
    if (!order) return;
    try {
      if (navigator.share) await navigator.share({ title: order.event_name, text: `Order ${order.code}` });
      else { await navigator.clipboard.writeText(window.location.href); toast.success("Link copied!"); }
    } catch { toast.error("Share failed"); }
  };

  if (loading) return <div className="min-h-screen flex items-center justify-center"><Spinner className="w-10 h-10" /></div>;
  if (error || !order) return (
    <div className="min-h-screen flex flex-col items-center justify-center gap-4 text-center px-4">
      <p className="text-[var(--color-text-muted)]">Order not found or could not be loaded.</p>
      <Button variant="outline" onClick={() => router.push(ROUTES.DASHBOARD)}>Back to Dashboard</Button>
    </div>
  );

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)] pt-16 pb-12 px-4">
      <Navbar />
      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="max-w-lg mx-auto pt-6">
        {/* Success banner */}
        <motion.div variants={staggerItem} className="text-center mb-10">
          <motion.div
            initial={{ scale: 0, opacity: 0 }} animate={{ scale: 1, opacity: 1 }}
            transition={{ type: "spring", stiffness: 400, damping: 20, delay: 0.15 }}
            className="w-20 h-20 rounded-full bg-[var(--color-primary)]/15 border border-[var(--color-primary)]/30 flex items-center justify-center mx-auto mb-5"
          >
            <CheckCircle2 className="w-10 h-10 text-[var(--color-primary)]" />
          </motion.div>
          <h1 className="text-3xl font-black mb-2">You&apos;re In! 🎉</h1>
          <p className="text-[var(--color-text-muted)]">Tickets confirmed. Check your email for a copy.</p>
        </motion.div>

        {/* Email-delivery notice — signups aren't force email-verified, so remind the
            buyer their tickets live in the dashboard and to verify email for delivery.
            Phone accounts are secured via OTP login and don't need this. */}
        <motion.div variants={staggerItem}
          className="mb-8 flex items-start gap-3 rounded-2xl border border-[var(--color-accent-500)]/30 bg-[var(--color-accent-500)]/10 p-4 text-sm">
          <Mail className="w-5 h-5 flex-shrink-0 text-[var(--color-accent-400)] mt-0.5" />
          <div className="text-[var(--color-text-muted)] leading-relaxed">
            <span className="font-semibold text-[var(--color-text)]">Your tickets are saved to your Dashboard</span> and a
            copy has been emailed to you. If you signed up with an email address, please{" "}
            <Link href={ROUTES.DASHBOARD} className="text-[var(--color-primary)] font-semibold hover:underline">verify your email</Link>{" "}
            so your tickets always reach your inbox. (Phone accounts are secured via OTP login.)
          </div>
        </motion.div>

        {/* Order Card */}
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
              <p className="text-sm text-[var(--color-text-muted)]">{formatDate(order.event_date)}</p>
              <p className="text-xs text-[var(--color-text-muted)] mt-0.5">{order.event_venue}</p>
            </div>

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

            <div className="p-6 space-y-2 text-sm">
              <div className="flex justify-between"><span className="text-[var(--color-text-muted)]">Reference</span><span className="font-mono text-[var(--color-primary)] font-semibold">{order.code}</span></div>
              <div className="flex justify-between"><span className="text-[var(--color-text-muted)]">{order.total_amount === 0 ? "Total" : "Total Paid"}</span><span className="font-bold">{order.total_amount === 0 ? <span className="text-[var(--color-success-fg)]">Free</span> : formatCurrency(order.total_amount)}</span></div>
              <div className="flex justify-between"><span className="text-[var(--color-text-muted)]">Payment</span><span className="capitalize">{order.payment_method}</span></div>
            </div>
          </Card>
        </motion.div>

        {/* Actions */}
        <motion.div variants={staggerItem} className="space-y-3 mt-6">
          <Button variant="primary" className="w-full" onClick={() => router.push(ROUTES.DASHBOARD)}>
            <Ticket className="w-4 h-4 mr-2" /> View My Tickets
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
