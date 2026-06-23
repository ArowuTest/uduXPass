"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useEffect, useRef, useState, Suspense } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { motion, AnimatePresence } from "framer-motion";
import { Clock, CreditCard, Smartphone } from "lucide-react";
import { Button, Card, ErrorMessage, Spinner } from "@/components/ui";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, eventsApi, ordersApi, paymentsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

type PaymentMethod = "card" | "momo";
type CheckoutStep = "summary" | "payment" | "processing";

// FE-010: timer driven from server's expires_at when available (fallback 10 min)
const FALLBACK_HOLD = 600;

function useCountdown(expiresAt: number | null) {
  const calcRemaining = () => {
    if (expiresAt) return Math.max(0, Math.floor((expiresAt - Date.now()) / 1000));
    return FALLBACK_HOLD;
  };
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
  return { remaining, formatted: `${mm}:${ss}`, expired: remaining === 0 };
}

function CheckoutPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { accessToken, setAccessToken } = useAuthStore();

  const eventId = searchParams.get("event_id") ?? "";
  const itemsParam = searchParams.get("items") ?? "";

  const [step, setStep] = useState<CheckoutStep>("summary");
  const [method, setMethod] = useState<PaymentMethod>("card");
  const [phone, setPhone] = useState("");
  const [loading, setLoading] = useState(false);
  const [authReady, setAuthReady] = useState(false);
  const [error, setError] = useState("");
  const [eventData, setEventData] = useState<any>(null);
  const [orderId, setOrderId] = useState<string | null>(null);
  // Authoritative amounts from the backend once the order is created. The backend
  // adds the platform booking fee, so the charged total differs from the client
  // subtotal — surface it rather than quoting a lower number.
  const [orderTotal, setOrderTotal] = useState<number | null>(null);
  const [orderFee, setOrderFee] = useState<number>(0);
  // FE-010: hold server's expires_at (ms epoch) for accurate countdown
  const [orderExpiresAt, setOrderExpiresAt] = useState<number | null>(null);
  const { remaining, formatted, expired } = useCountdown(orderExpiresAt);

  // Restore memory-only access token from the HttpOnly refresh cookie before checkout actions.
  useEffect(() => {
    let cancelled = false;
    const checkoutQuery = searchParams.toString();
    const checkoutPath = `${ROUTES.CHECKOUT}${checkoutQuery ? `?${checkoutQuery}` : ""}`;

    async function ensureCheckoutSession() {
      if (accessToken) {
        setAuthReady(true);
        return;
      }

      try {
        const res = await authApi.refresh();
        const authPayload = res.data?.data ?? res.data;
        if (!authPayload?.access_token) {
          throw new Error("Refresh response did not include an access token");
        }
        if (!cancelled) {
          setAccessToken(authPayload.access_token);
          // Keep the access_token cookie in sync so Edge Middleware continues to allow access.
          const maxAge = 24 * 60 * 60;
          document.cookie = `access_token=${authPayload.access_token}; path=/; max-age=${maxAge}; SameSite=Strict${location.protocol === 'https:' ? '; Secure' : ''}`;
          setAuthReady(true);
        }
      } catch {
        if (!cancelled) {
          router.replace(`${ROUTES.LOGIN}?redirect=${encodeURIComponent(checkoutPath)}`);
        }
      }
    }

    void ensureCheckoutSession();
    return () => { cancelled = true; };
  }, [accessToken, router, searchParams, setAccessToken]);

  // Parse items from URL: "tier_id:qty,tier_id:qty"
  const items = itemsParam
    .split(",")
    .filter(Boolean)
    .map(part => {
      const [tier_id, qty] = part.split(":");
      return { tier_id, quantity: parseInt(qty ?? "1", 10) };
    });

  // Fetch event details for display
  useEffect(() => {
    if (!eventId) return;
    eventsApi.get(eventId).then(res => {
      const data = res.data.data;
      setEventData(data);
      // Auto-select default payment method based on event settings
      // If Paystack is disabled and MoMo is enabled → default to momo
      // If both enabled → keep default card
      if (data?.enable_paystack === false && data?.enable_momo === true) {
        setMethod("momo");
      }
    }).catch(() => {});
  }, [eventId]);

  // Auto-expire on countdown = 0
  useEffect(() => {
    if (expired && step !== "processing") {
      toast.error("Your hold has expired. Please start over.");
      router.back();
    }
  }, [expired, step, router]);

  const totalAmount = items.reduce((sum, item) => {
    const tier = eventData?.tiers?.find((t: any) => t.id === item.tier_id);
    return sum + (tier?.price ?? 0) * item.quantity;
  }, 0);

  const handleCreateOrder = async () => {
    if (!authReady) return;
    setError("");
    setLoading(true);
    try {
      const res = await ordersApi.create({ event_id: eventId, items });
      const orderData = res.data.data;
      setOrderId(orderData.id);
      // Capture authoritative total + booking fee from the created order.
      const srvTotal = orderData.total_amount ?? orderData.order?.total_amount ?? null;
      const srvFee = orderData.order?.booking_fee ?? orderData.booking_fee ?? (srvTotal != null ? srvTotal - totalAmount : 0);
      if (srvTotal != null) setOrderTotal(srvTotal);
      if (srvFee != null) setOrderFee(srvFee);
      // FE-010: use server expires_at if present, else fall back to 10-min from now
      if (orderData.expires_at) {
        setOrderExpiresAt(new Date(orderData.expires_at).getTime());
      } else {
        setOrderExpiresAt(Date.now() + 600_000);
      }
      setStep("payment");
    } catch (err: unknown) {
      const resp = (err as { response?: { status?: number; data?: { code?: string; message?: string } } })?.response;
      // High-demand event: backend requires a waiting-room pass. Send the buyer to the
      // queue, returning them to this exact checkout once admitted.
      if (resp?.status === 403 && resp?.data?.code === "QUEUE_REQUIRED") {
        const back = typeof window !== "undefined" ? window.location.pathname + window.location.search : "/checkout";
        router.push(`/queue/${eventId}?redirect=${encodeURIComponent(back)}`);
        return;
      }
      setError(resp?.data?.message ?? "Failed to create order");
    } finally {
      setLoading(false);
    }
  };

  const handlePay = async () => {
    if (!orderId) return;
    setError("");
    setLoading(true);
    setStep("processing");
    try {
      const res = await paymentsApi.initiate({
        order_id: orderId,
        method,
        phone: method === "momo" ? phone : undefined,
        callback_url: `${window.location.origin}${ROUTES.orderConfirmation(orderId)}`,
      });
      const paymentUrl = res.data.data.authorization_url;
      if (paymentUrl) {
        window.location.href = paymentUrl;
      } else {
        // MoMo USSD push — show waiting state
        toast.info("Check your phone for the payment prompt");
        setTimeout(() => router.push(ROUTES.orderConfirmation(orderId)), 8000);
      }
    } catch (err: unknown) {
      setError((err as {response?: {data?: {message?: string}}})?.response?.data?.message ?? "Payment initiation failed");
      setStep("payment");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen py-12 px-4">
      <div className="max-w-lg mx-auto">
        {/* Countdown header */}
        <motion.div variants={staggerItem} initial="hidden" animate="visible"
          className={`flex items-center justify-between mb-6 px-4 py-3 rounded-xl border text-sm font-medium transition-colors ${
            remaining < 120
              ? "bg-red-500/15 border-red-500/30 text-red-400"
              : "bg-amber-500/10 border-amber-500/25 text-amber-400"
          }`}
        >
          <div className="flex items-center gap-2">
            <Clock className="w-4 h-4" />
            Tickets held for
          </div>
          <div className="font-mono font-bold text-base">{formatted}</div>
        </motion.div>

        <motion.div
          variants={staggerContainer}
          initial="hidden"
          animate="visible"
          className="space-y-5"
        >
          <AnimatePresence mode="wait">
            {step === "summary" && (
              <motion.div key="summary" initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}>
                <Card>
                  <h1 className="text-xl font-black mb-4">Order Summary</h1>
                  {eventData && (
                    <div className="mb-4 pb-4 border-b border-[var(--color-border)]">
                      <div className="font-bold">{eventData.name}</div>
                      <div className="text-sm text-[var(--color-text-muted)] mt-0.5">{eventData.venue_name}, {eventData.city}</div>
                    </div>
                  )}
                  <div className="space-y-3 mb-5">
                    {items.map(item => {
                      const tier = eventData?.tiers?.find((t: any) => t.id === item.tier_id);
                      return (
                        <div key={item.tier_id} className="flex justify-between text-sm">
                          <span className="text-[var(--color-text-muted)]">{tier?.name ?? item.tier_id} ×{item.quantity}</span>
                          <span className="font-medium">{formatCurrency((tier?.price ?? 0) * item.quantity)}</span>
                        </div>
                      );
                    })}
                    <div className="border-t border-[var(--color-border)] pt-3 flex justify-between font-black">
                      <span>Total</span>
                      <span className="text-[var(--color-primary)]">{formatCurrency(totalAmount)}</span>
                    </div>
                  </div>
                  {error && <ErrorMessage message={error} />}
                  <Button variant="primary" className="w-full" loading={loading || !authReady} disabled={!authReady} onClick={handleCreateOrder}>
                    Continue to Payment
                  </Button>
                </Card>
              </motion.div>
            )}

            {step === "payment" && (
              <motion.div key="payment" initial={{ opacity: 0, x: 20 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0 }}>
                <Card>
                  <h1 className="text-xl font-black mb-5">Payment Method</h1>

                  {/* No payment methods enabled guard */}
                  {eventData && eventData.enable_paystack === false && !eventData.enable_momo && (
                    <div className="text-center py-6 text-[var(--color-text-muted)]">
                      <p className="font-semibold">No payment methods available for this event.</p>
                      <p className="text-sm mt-1">Please contact the organizer.</p>
                    </div>
                  )}

                  {/* Method selector — only show methods enabled for this event */}
                  <div className="grid grid-cols-2 gap-3 mb-5">
                    {[
                      { id: "card", label: "Debit Card", icon: CreditCard, sub: "Visa, Mastercard", enabled: eventData?.enable_paystack !== false },
                      { id: "momo", label: "MoMo / USSD", icon: Smartphone, sub: "MTN MoMo", enabled: eventData?.enable_momo === true },
                    ].filter(m => m.enabled).map(m => (
                      <button
                        key={m.id}
                        onClick={() => setMethod(m.id as PaymentMethod)}
                        className={`p-4 rounded-xl border text-left transition-all ${
                          method === m.id
                            ? "border-[var(--color-primary)] bg-[var(--color-primary)]/10"
                            : "border-[var(--color-border)] hover:border-[var(--color-border-strong)]"
                        }`}
                      >
                        <m.icon className={`w-5 h-5 mb-2 ${method === m.id ? "text-[var(--color-primary)]" : "text-[var(--color-text-muted)]"}`} />
                        <div className="font-semibold text-sm">{m.label}</div>
                        <div className="text-xs text-[var(--color-text-muted)]">{m.sub}</div>
                      </button>
                    ))}
                  </div>

                  {method === "momo" && (
                    <div className="mb-4">
                      <label className="block text-sm font-medium mb-1.5">MTN MoMo Number</label>
                      <input
                        type="tel"
                        value={phone}
                        onChange={e => setPhone(e.target.value)}
                        placeholder="08012345678"
                        className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm focus:border-[var(--color-primary)] focus:outline-none"
                      />
                    </div>
                  )}

                  <div className="space-y-1.5 mb-4 text-sm">
                    <div className="flex items-center justify-between text-[var(--color-text-muted)]">
                      <span>Subtotal</span>
                      <span>{formatCurrency(totalAmount)}</span>
                    </div>
                    {orderFee > 0 && (
                      <div className="flex items-center justify-between text-[var(--color-text-muted)]">
                        <span>Booking fee</span>
                        <span>{formatCurrency(orderFee)}</span>
                      </div>
                    )}
                    <div className="flex items-center justify-between pt-1.5 border-t border-[var(--color-border)] font-medium">
                      <span className="text-[var(--color-text-muted)]">Amount Due</span>
                      <span className="font-black text-[var(--color-primary)] text-lg">{formatCurrency(orderTotal ?? totalAmount)}</span>
                    </div>
                  </div>

                  {error && <ErrorMessage message={error} />}

                  <Button variant="primary" className="w-full" loading={loading} onClick={handlePay}
                    data-testid="pay-now-button"
                    disabled={method === "momo" && !phone}>
                    Pay {formatCurrency(orderTotal ?? totalAmount)}
                  </Button>
                </Card>
              </motion.div>
            )}

            {step === "processing" && (
              <motion.div key="processing" initial={{ opacity: 0 }} animate={{ opacity: 1 }}>
                <Card className="text-center py-12">
                  <Spinner className="w-12 h-12 mx-auto mb-5" />
                  <h2 className="text-xl font-black mb-2">Processing Payment</h2>
                  <p className="text-[var(--color-text-muted)] text-sm">
                    {method === "momo"
                      ? "Check your phone for the MTN MoMo prompt. Approve to complete."
                      : "Redirecting to secure payment page..."}
                  </p>
                </Card>
              </motion.div>
            )}
          </AnimatePresence>
        </motion.div>
      </div>
    </div>
  );
}

export default function CheckoutPage() {
  return (
    <Suspense fallback={<div className="min-h-screen flex items-center justify-center" style={{background:"#0a0a1a"}}><div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{borderColor:"#F59E0B",borderTopColor:"transparent"}} /></div>}>
      <CheckoutPageInner />
    </Suspense>
  );
}
