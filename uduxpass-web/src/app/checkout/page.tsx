"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useEffect, useRef, useState, Suspense } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { motion } from "framer-motion";
import { Clock, Smartphone, CreditCard } from "lucide-react";
import { Button, Card, ErrorMessage, Spinner } from "@/components/ui";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, eventsApi, ordersApi, paymentsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

type PaymentMethod = "card" | "momo";

// Countdown driven from the server's order.expires_at (hold created when the order is
// created on checkout entry, so the timer is honest and cannot be stalled by lingering).
function useCountdown(expiresAt: number | null) {
  const calcRemaining = () => (expiresAt ? Math.max(0, Math.floor((expiresAt - Date.now()) / 1000)) : 0);
  const [remaining, setRemaining] = useState(calcRemaining);
  const ref = useRef<ReturnType<typeof setInterval> | null>(null);

  useEffect(() => {
    setRemaining(calcRemaining());
    ref.current = setInterval(() => setRemaining(calcRemaining), 1000);
    return () => { if (ref.current) clearInterval(ref.current); };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [expiresAt]);

  const mm = String(Math.floor(remaining / 60)).padStart(2, "0");
  const ss = String(remaining % 60).padStart(2, "0");
  // Derive "expired" straight from the timestamp, not from `remaining`. When a fresh
  // hold sets `expiresAt` to a future time, `remaining` is still its stale 0 for one
  // render before the effect recomputes it — keying off it would briefly (and wrongly)
  // report the brand-new hold as expired and bounce the buyer out.
  const expired = expiresAt != null && expiresAt - Date.now() <= 0;
  return { remaining, formatted: `${mm}:${ss}`, expired };
}

function CheckoutPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { accessToken, setAccessToken } = useAuthStore();

  const eventId = searchParams.get("event_id") ?? "";
  const itemsParam = searchParams.get("items") ?? "";

  const [method, setMethod] = useState<PaymentMethod>("card");
  const [phone, setPhone] = useState("");
  const [paying, setPaying] = useState(false);
  const [processing, setProcessing] = useState(false);
  const [authReady, setAuthReady] = useState(false);
  const [error, setError] = useState("");
  const [eventData, setEventData] = useState<any>(null);
  const [orderId, setOrderId] = useState<string | null>(null);
  const [orderTotal, setOrderTotal] = useState<number | null>(null);
  const [orderFee, setOrderFee] = useState<number>(0);
  const [orderExpiresAt, setOrderExpiresAt] = useState<number | null>(null);
  const [momoDiscountPercent, setMomoDiscountPercent] = useState<number>(0);
  const [checkingMomoEligibility, setCheckingMomoEligibility] = useState(false);
  const creatingRef = useRef(false);
  const { remaining, formatted, expired } = useCountdown(orderExpiresAt);

  // Restore memory-only access token from the HttpOnly refresh cookie before checkout.
  useEffect(() => {
    let cancelled = false;
    const checkoutQuery = searchParams.toString();
    const checkoutPath = `${ROUTES.CHECKOUT}${checkoutQuery ? `?${checkoutQuery}` : ""}`;
    async function ensureCheckoutSession() {
      if (accessToken) { setAuthReady(true); return; }
      try {
        const res = await authApi.refresh();
        const authPayload = res.data?.data ?? res.data;
        if (!authPayload?.access_token) throw new Error("no access token");
        if (!cancelled) {
          setAccessToken(authPayload.access_token);
          const maxAge = 24 * 60 * 60;
          document.cookie = `access_token=${authPayload.access_token}; path=/; max-age=${maxAge}; SameSite=Lax${location.protocol === 'https:' ? '; Secure' : ''}`;
          setAuthReady(true);
        }
      } catch {
        if (!cancelled) router.replace(`${ROUTES.LOGIN}?redirect=${encodeURIComponent(checkoutPath)}`);
      }
    }
    void ensureCheckoutSession();
    return () => { cancelled = true; };
  }, [accessToken, router, searchParams, setAccessToken]);

  // Parse items from URL: "tier_id:qty,tier_id:qty"
  const items = itemsParam.split(",").filter(Boolean).map(part => {
    const [tier_id, qty] = part.split(":");
    return { tier_id, quantity: parseInt(qty ?? "1", 10) };
  });

  // Fetch event details, then default the payment method to whichever rail is enabled.
  useEffect(() => {
    if (!eventId) return;
    eventsApi.get(eventId).then(res => {
      const data = res.data.data;
      setEventData(data);
      if (data?.enable_paystack === false && data?.enable_momo === true) setMethod("momo");
    }).catch(() => {});
  }, [eventId]);

  // Live MoMo-discount eligibility check, debounced as the buyer types their
  // number. Advisory only — the backend re-verifies and applies the discount
  // authoritatively at payment-initiate time regardless of what this shows.
  useEffect(() => {
    setMomoDiscountPercent(0);
    if (method !== "momo" || !eventData?.momo_discount_enabled) return;
    const digits = phone.replace(/\D/g, "");
    if (digits.length < 10) return;
    setCheckingMomoEligibility(true);
    const t = setTimeout(() => {
      paymentsApi.checkMomoEligibility(eventId, phone.trim())
        .then(res => setMomoDiscountPercent(res.data.data?.eligible ? (res.data.data.discount_percent ?? 0) : 0))
        .catch(() => setMomoDiscountPercent(0))
        .finally(() => setCheckingMomoEligibility(false));
    }, 500);
    return () => { clearTimeout(t); setCheckingMomoEligibility(false); };
  }, [method, phone, eventId, eventData?.momo_discount_enabled]);

  const totalAmount = items.reduce((sum, item) => {
    const tier = eventData?.tiers?.find((t: any) => t.id === item.tier_id);
    return sum + (tier?.price ?? 0) * item.quantity;
  }, 0);

  // Create the order (and the inventory hold) as soon as the buyer reaches checkout.
  // This starts the hold countdown honestly at reservation time — it cannot be stalled
  // by sitting on the page — and collapses the old two-step "continue then pay" into one.
  const reserveTickets = async () => {
    if (!eventId || items.length === 0 || creatingRef.current) return;
    creatingRef.current = true;
    setError("");
    try {
      const res = await ordersApi.create({ event_id: eventId, items });
      const o = res.data.data;
      setOrderId(o.id);
      const srvTotal = o.total_amount ?? o.order?.total_amount ?? null;
      const srvFee = o.order?.booking_fee ?? o.booking_fee ?? (srvTotal != null ? srvTotal - totalAmount : 0);
      if (srvTotal != null) setOrderTotal(srvTotal);
      if (srvFee != null) setOrderFee(srvFee);
      setOrderExpiresAt(o.expires_at ? new Date(o.expires_at).getTime() : Date.now() + 600_000);
    } catch (err: any) {
      const resp = err?.response;
      if (resp?.status === 403 && resp?.data?.code === "QUEUE_REQUIRED") {
        const back = typeof window !== "undefined" ? window.location.pathname + window.location.search : "/checkout";
        router.push(`/queue/${eventId}?redirect=${encodeURIComponent(back)}`);
        return;
      }
      setError(resp?.data?.error ?? resp?.data?.message ?? "We couldn't reserve your tickets. Please try again.");
      creatingRef.current = false; // allow retry
    }
  };

  useEffect(() => {
    if (!authReady || orderId) return;
    void reserveTickets();
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [authReady, eventId, itemsParam, orderId]);

  // Hold expired → tell the buyer and send them back.
  useEffect(() => {
    if (expired && !processing) {
      toast.error("Your ticket hold has expired. Please start over.");
      router.push(eventId ? ROUTES.eventDetail(eventData?.slug ?? eventId) : ROUTES.EVENTS);
    }
  }, [expired, processing, router, eventId, eventData]);

  const handlePay = async () => {
    if (!orderId) return;
    if (method === "momo" && !phone.trim()) { setError("Enter your MoMo number"); return; }
    setError("");
    setPaying(true);
    setProcessing(true);
    try {
      const res = await paymentsApi.initiate({
        order_id: orderId,
        method,
        phone: method === "momo" ? phone : undefined,
        callback_url: `${window.location.origin}${ROUTES.orderConfirmation(orderId)}`,
      });
      const paymentUrl = res.data.data.authorization_url ?? res.data.data.payment_url;
      if (paymentUrl) {
        window.location.href = paymentUrl;
      } else {
        toast.info("Check your phone for the payment prompt");
        setTimeout(() => router.push(ROUTES.orderConfirmation(orderId)), 8000);
      }
    } catch (err: any) {
      setError(err?.response?.data?.error ?? err?.response?.data?.message ?? "Payment could not be started. Please try again.");
      setProcessing(false);
    } finally {
      setPaying(false);
    }
  };

  const preDiscountAmountDue = orderTotal ?? totalAmount;
  const momoDiscountAmount = momoDiscountPercent > 0 ? preDiscountAmountDue * (momoDiscountPercent / 100) : 0;
  const amountDue = preDiscountAmountDue - momoDiscountAmount;
  const bothMethods = eventData?.enable_paystack !== false && eventData?.enable_momo === true;
  const noMethods = eventData && eventData.enable_paystack === false && !eventData.enable_momo;

  // Processing state (redirecting to gateway / awaiting MoMo prompt)
  if (processing) {
    return (
      <div className="min-h-screen flex items-center justify-center px-4">
        <Card className="text-center py-12 max-w-md w-full">
          <Spinner className="w-12 h-12 mx-auto mb-5" />
          <h2 className="text-xl font-black mb-2">Processing payment</h2>
          <p className="text-[var(--color-text-muted)] text-sm">
            {method === "momo"
              ? "Check your phone for the MTN MoMo prompt and approve it to complete."
              : "Redirecting you to the secure payment page…"}
          </p>
        </Card>
      </div>
    );
  }

  return (
    <div className="min-h-screen py-12 px-4">
      <div className="max-w-lg mx-auto">
        {/* Hold countdown — only once tickets are actually reserved */}
        {orderExpiresAt && (
          <motion.div variants={staggerItem} initial="hidden" animate="visible"
            className={`flex items-center justify-between mb-6 px-4 py-3 rounded-xl border text-sm font-medium transition-colors ${
              remaining < 120 ? "bg-red-500/15 border-red-500/30 text-red-500"
                              : "bg-[var(--color-brand-50)] border-[var(--color-brand-200)] text-[var(--color-brand-700)]"
            }`}>
            <div className="flex items-center gap-2"><Clock className="w-4 h-4" /> Tickets reserved for</div>
            <div className="font-mono font-bold text-base">{formatted}</div>
          </motion.div>
        )}

        <motion.div variants={staggerContainer} initial="hidden" animate="visible">
          <Card>
            <h1 className="text-xl font-black mb-4">Review &amp; Pay</h1>

            {eventData && (
              <div className="mb-4 pb-4 border-b border-[var(--color-border)]">
                <div className="font-bold">{eventData.name}</div>
                <div className="text-sm text-[var(--color-text-muted)] mt-0.5">{eventData.venue_name}, {eventData.city}</div>
              </div>
            )}

            {/* Line items + totals */}
            <div className="space-y-2.5 mb-5">
              {items.map(item => {
                const tier = eventData?.tiers?.find((t: any) => t.id === item.tier_id);
                return (
                  <div key={item.tier_id} className="flex justify-between text-sm">
                    <span className="text-[var(--color-text-muted)]">{tier?.name ?? "Ticket"} ×{item.quantity}</span>
                    <span className="font-medium">{formatCurrency((tier?.price ?? 0) * item.quantity)}</span>
                  </div>
                );
              })}
              <div className="flex justify-between text-sm text-[var(--color-text-muted)]">
                <span>Subtotal</span><span>{formatCurrency(totalAmount)}</span>
              </div>
              {orderFee > 0 && (
                <div className="flex justify-between text-sm text-[var(--color-text-muted)]">
                  <span>Booking fee</span><span>{formatCurrency(orderFee)}</span>
                </div>
              )}
              {momoDiscountAmount > 0 && (
                <div className="flex justify-between text-sm text-emerald-600 font-medium">
                  <span>MoMo discount ({momoDiscountPercent}%)</span><span>−{formatCurrency(momoDiscountAmount)}</span>
                </div>
              )}
              <div className="border-t border-[var(--color-border)] pt-3 flex justify-between items-center">
                <span className="font-black">Total</span>
                <span className="font-black text-[var(--color-primary)] text-lg">{formatCurrency(amountDue)}</span>
              </div>
            </div>

            {noMethods && (
              <div className="text-center py-4 text-[var(--color-text-muted)]">
                <p className="font-semibold">No payment methods available for this event.</p>
                <p className="text-sm mt-1">Please contact the organizer.</p>
              </div>
            )}

            {/* Payment rail — only shown when the buyer actually has a choice */}
            {!noMethods && bothMethods && (
              <div className="mb-4">
                <p className="text-sm font-medium mb-2">Pay with</p>
                <div className="grid grid-cols-2 gap-2">
                  <button onClick={() => setMethod("card")}
                    className={`flex items-center justify-center gap-2 py-2.5 rounded-xl border text-sm font-semibold transition-all ${
                      method === "card" ? "border-[var(--color-primary)] bg-[var(--color-primary)]/10 text-[var(--color-primary)]"
                                        : "border-[var(--color-border)] text-[var(--color-text-muted)] hover:border-[var(--color-border-strong)]"}`}>
                    <CreditCard className="w-4 h-4" /> Card / Bank
                  </button>
                  <button onClick={() => setMethod("momo")}
                    className={`flex items-center justify-center gap-2 py-2.5 rounded-xl border text-sm font-semibold transition-all ${
                      method === "momo" ? "border-[var(--color-primary)] bg-[var(--color-primary)]/10 text-[var(--color-primary)]"
                                        : "border-[var(--color-border)] text-[var(--color-text-muted)] hover:border-[var(--color-border-strong)]"}`}>
                    <Smartphone className="w-4 h-4" /> MTN MoMo
                  </button>
                </div>
              </div>
            )}

            {!noMethods && method === "momo" && (
              <div className="mb-4">
                <label className="block text-sm font-medium mb-1.5">MTN MoMo number</label>
                <input type="tel" value={phone} onChange={e => setPhone(e.target.value)} placeholder="08012345678"
                  className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm focus:border-[var(--color-primary)] focus:outline-none" />
                {checkingMomoEligibility && (
                  <p className="text-xs text-[var(--color-text-muted)] mt-1.5">Checking for a MoMo discount…</p>
                )}
                {!checkingMomoEligibility && momoDiscountAmount > 0 && (
                  <p className="text-xs text-emerald-600 font-medium mt-1.5">🎉 {momoDiscountPercent}% MoMo discount applied</p>
                )}
              </div>
            )}

            {error && <ErrorMessage message={error} />}

            {/* Reservation failed before an order exists → let the buyer retry or go back. */}
            {!orderId && error ? (
              <div className="flex gap-2 mt-1">
                <Button variant="outline" className="flex-1" onClick={() => router.push(eventId ? ROUTES.eventDetail(eventData?.slug ?? eventId) : ROUTES.EVENTS)}>
                  Back to event
                </Button>
                <Button variant="primary" className="flex-1" onClick={() => { creatingRef.current = false; void reserveTickets(); }}>
                  Try again
                </Button>
              </div>
            ) : !noMethods && (
              <Button variant="primary" className="w-full mt-1" loading={paying || !orderId} disabled={!orderId || paying}
                data-testid="pay-now-button" onClick={handlePay}>
                {orderId ? `Pay ${formatCurrency(amountDue)}` : "Reserving tickets…"}
              </Button>
            )}
            <p className="mt-3 text-center text-xs text-[var(--color-text-tertiary)]">
              Secured by Paystack &amp; MTN MoMo · your tickets arrive instantly after payment
            </p>
          </Card>
        </motion.div>
      </div>
    </div>
  );
}

export default function CheckoutPage() {
  return (
    <Suspense fallback={<div className="min-h-screen flex items-center justify-center bg-[var(--color-bg-primary)]"><Spinner className="w-8 h-8" /></div>}>
      <CheckoutPageInner />
    </Suspense>
  );
}
