"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { motion } from "framer-motion";
import { Clock, Smartphone, CreditCard } from "lucide-react";
import { Button, Card, ErrorMessage, Spinner } from "@/components/ui";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, eventsApi, ordersApi, paymentsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import {
  checkoutFingerprint,
  checkoutBeneficiaryFingerprint,
  type CheckoutBeneficiaryLine,
  clearPendingCheckout,
  normalizeCheckoutItems,
  orderMatchesCheckout,
  parseResumableOrder,
  readPendingCheckout,
  writePendingCheckout,
  type CheckoutItem,
  type ResumableOrderSnapshot,
} from "@/lib/pendingCheckout";
import { toast } from "sonner";

type PaymentMethod = "card" | "momo";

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
  const expired = expiresAt != null && expiresAt - Date.now() <= 0;
  return { remaining, formatted: `${mm}:${ss}`, expired };
}

function CheckoutPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { accessToken, setAccessToken } = useAuthStore();

  const eventId = searchParams.get("event_id")?.trim() ?? "";
  const itemsParam = searchParams.get("items") ?? "";
  const items = useMemo<CheckoutItem[]>(() => normalizeCheckoutItems(
    itemsParam.split(",").filter(Boolean).map((part) => {
      const [tier_id, qty] = part.split(":");
      return { tier_id: tier_id ?? "", quantity: Number(qty ?? 1) };
    }),
  ), [itemsParam]);
  const fingerprint = useMemo(() => checkoutFingerprint(eventId, items), [eventId, items]);
  const totalTicketCount = useMemo(() => items.reduce((sum,item) => sum+item.quantity,0), [items]);
  const [attendeeMode, setAttendeeMode] = useState<"all-mine" | "registered" | null>(null);
  const [attendeesConfirmed, setAttendeesConfirmed] = useState(false);
  const [attendeeEmails, setAttendeeEmails] = useState<Record<string,string>>({});
  const [attendeeSelf, setAttendeeSelf] = useState<Record<string,boolean>>({});
  const beneficiaryLines = useMemo<CheckoutBeneficiaryLine[]>(() => items.map(item => ({
    ...item,
    beneficiaries: Array.from({ length: item.quantity },(_,index) => {
      const key=`${item.tier_id}:${index}`;
      return attendeeMode === "registered" && !attendeeSelf[key]
        ? { self: false, email: (attendeeEmails[key] ?? "").trim() }
        : { self: true };
    }),
  })),[items,attendeeMode,attendeeEmails,attendeeSelf]);
  const emailRecipientsValid = attendeeMode === "registered" &&
    beneficiaryLines.every(line => line.beneficiaries.every(b =>
      b.self || Boolean(b.email && /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(b.email))
    ));
  const recipientsReady = totalTicketCount > 0 &&
    (totalTicketCount === 1 || (attendeesConfirmed &&
      (attendeeMode === "all-mine" || emailRecipientsValid)));

  const [method, setMethod] = useState<PaymentMethod>("card");
  const [phone, setPhone] = useState("");
  const [paying, setPaying] = useState(false);
  const [processing, setProcessing] = useState(false);
  const [authReady, setAuthReady] = useState(false);
  const [eventReady, setEventReady] = useState(false);
  const [error, setError] = useState("");
  const [payerEmailRequired, setPayerEmailRequired] = useState(false);
  const [eventData, setEventData] = useState<any>(null);
  const [orderId, setOrderId] = useState<string | null>(null);
  const [orderTotal, setOrderTotal] = useState<number | null>(null);
  const [orderFee, setOrderFee] = useState<number>(0);
  const [orderExpiresAt, setOrderExpiresAt] = useState<number | null>(null);
  const [momoDiscountPercent, setMomoDiscountPercent] = useState<number>(0);
  const [checkingMomoEligibility, setCheckingMomoEligibility] = useState(false);
  const creatingRef = useRef(false);
  const { remaining, formatted, expired } = useCountdown(orderExpiresAt);

  useEffect(() => {
    setAttendeeMode(totalTicketCount === 1 ? "all-mine" : null);
    setAttendeeEmails({});
    setAttendeeSelf({});
    setAttendeesConfirmed(false);
  }, [fingerprint, totalTicketCount]);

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
        if (!authPayload?.access_token) throw new Error("no access token");
        if (!cancelled) {
          // Access tokens remain in memory. The refresh credential is the
          // backend-managed HttpOnly cookie; do not mirror the bearer token into
          // a JavaScript-readable cookie merely to survive a page refresh.
          setAccessToken(authPayload.access_token);
          setAuthReady(true);
        }
      } catch {
        if (!cancelled) router.replace(`${ROUTES.LOGIN}?redirect=${encodeURIComponent(checkoutPath)}`);
      }
    }

    void ensureCheckoutSession();
    return () => { cancelled = true; };
  }, [accessToken, router, searchParams, setAccessToken]);

  useEffect(() => {
    let cancelled = false;
    setEventReady(false);
    setEventData(null);

    if (!eventId || items.length === 0) {
      setError("This checkout link is incomplete or invalid.");
      return;
    }

    eventsApi.get(eventId)
      .then((res) => {
        if (cancelled) return;
        const data = res.data?.data;
        const tiers = data?.tiers ?? data?.ticket_tiers ?? [];
        const allTiersExist = items.every((item) => tiers.some((tier: any) => tier.id === item.tier_id));
        if (!data || !allTiersExist) {
          setError("One or more selected ticket tiers are no longer available.");
          return;
        }
        setEventData({ ...data, tiers });
        if (data.enable_paystack === false && data.enable_momo === true) setMethod("momo");
        if (data.enable_paystack !== false) setMethod("card");
        setEventReady(true);
      })
      .catch(() => {
        if (!cancelled) setError("We couldn't verify this event or its ticket inventory. Please retry from the event page.");
      });

    return () => { cancelled = true; };
  }, [eventId, items]);

  useEffect(() => {
    setMomoDiscountPercent(0);
    if (method !== "momo" || !eventData?.momo_discount_enabled || eventData?.enable_momo !== true) return;
    const digits = phone.replace(/\D/g, "");
    if (digits.length < 10) return;
    setCheckingMomoEligibility(true);
    const timer = setTimeout(() => {
      paymentsApi.checkMomoEligibility(eventId, phone.trim())
        .then((res) => setMomoDiscountPercent(res.data.data?.eligible ? (res.data.data.discount_percent ?? 0) : 0))
        .catch(() => setMomoDiscountPercent(0))
        .finally(() => setCheckingMomoEligibility(false));
    }, 500);
    return () => { clearTimeout(timer); setCheckingMomoEligibility(false); };
  }, [method, phone, eventId, eventData?.momo_discount_enabled, eventData?.enable_momo]);

  const totalAmount = useMemo(() => items.reduce((sum, item) => {
    const tier = eventData?.tiers?.find((candidate: any) => candidate.id === item.tier_id);
    return sum + Number(tier?.price ?? 0) * item.quantity;
  }, 0), [eventData, items]);

  const hydrateOrder = useCallback((order: ResumableOrderSnapshot) => {
    setOrderId(order.id);
    setOrderTotal(order.totalAmount);
    setOrderFee(order.bookingFee);
    setOrderExpiresAt(order.expiresAt);
  }, []);

  const createFreshOrder = useCallback(async () => {
    if (!recipientsReady) throw new Error("ATTENDEES_REQUIRED");
    const expectedFingerprint = await checkoutBeneficiaryFingerprint(beneficiaryLines);
    const res = await ordersApi.create({ event_id: eventId, items: beneficiaryLines });
    const snapshot = parseResumableOrder(res.data?.data);
    if (!snapshot || !orderMatchesCheckout(snapshot, eventId, items, Date.now(), expectedFingerprint)) {
      // The server may already have created a hold. Never blindly retry and
      // create another one when its response cannot be safely interpreted.
      throw new Error("RESERVATION_RESPONSE_INVALID");
    }

    hydrateOrder(snapshot);
    writePendingCheckout(window.localStorage, {
      orderId: snapshot.id,
      eventId,
      fingerprint,
      expiresAt: snapshot.expiresAt,
    });
  }, [eventId, fingerprint, hydrateOrder, items, beneficiaryLines, recipientsReady]);

  const reserveOrResumeTickets = useCallback(async () => {
    if (!eventId || items.length === 0 || !recipientsReady || creatingRef.current) return;
    creatingRef.current = true;
    setError("");

    try {
      const expectedFingerprint = await checkoutBeneficiaryFingerprint(beneficiaryLines);
      const pending = readPendingCheckout(window.localStorage, eventId, items);
      if (pending) {
        try {
          const res = await ordersApi.get(pending.orderId);
          const snapshot = parseResumableOrder(res.data?.data);
          if (!snapshot) {
            setError("We found an existing reservation but couldn't verify it safely. Please retry; no new hold was created.");
            creatingRef.current = false;
            return;
          }
          if (orderMatchesCheckout(snapshot, eventId, items, Date.now(), expectedFingerprint)) {
            hydrateOrder(snapshot);
            writePendingCheckout(window.localStorage, {
              orderId: snapshot.id,
              eventId,
              fingerprint,
              expiresAt: snapshot.expiresAt,
            });
            return;
          }

          if (orderMatchesCheckout(snapshot, eventId, items) &&
              snapshot.beneficiaryFingerprint !== expectedFingerprint) {
            setError("An active reservation for these tickets belongs to a different set of attendees. Cancel or complete that reservation before creating another.");
            creatingRef.current = false;
            return;
          }
          clearPendingCheckout(window.localStorage, eventId, items);
          if (snapshot.status === "paid" || snapshot.status === "confirmed") {
            router.replace(ROUTES.orderConfirmation(snapshot.id));
            return;
          }
          await createFreshOrder();
          return;
        } catch (resumeError: any) {
          const status = resumeError?.response?.status;
          if (status === 403 || status === 404 || status === 410) {
            // Stale browser state from another signed-in user or a deleted/expired
            // order is safe to discard before creating a new reservation.
            clearPendingCheckout(window.localStorage, eventId, items);
            await createFreshOrder();
            return;
          }
          setError("We couldn't verify your existing reservation. Please retry; no additional hold was created.");
          creatingRef.current = false;
          return;
        }
      }

      await createFreshOrder();
    } catch (err: any) {
      const response = err?.response;
      if (response?.status === 403 && response?.data?.code === "QUEUE_REQUIRED") {
        const back = window.location.pathname + window.location.search;
        router.push(`/queue/${eventId}?redirect=${encodeURIComponent(back)}`);
        return;
      }
      if (err?.message === "RESERVATION_RESPONSE_INVALID") {
        setError("Your reservation may have been created, but its details could not be verified. Open My Orders before trying again so inventory is not held twice.");
        return;
      }
      setError(response?.data?.error ?? response?.data?.message ?? "We couldn't reserve your tickets. Please try again.");
      creatingRef.current = false;
    }
  }, [createFreshOrder, eventId, fingerprint, hydrateOrder, items, router, recipientsReady, beneficiaryLines]);

  useEffect(() => {
    if (!authReady || !eventReady || orderId || !recipientsReady) return;
    void reserveOrResumeTickets();
  }, [authReady, eventReady, orderId, recipientsReady, reserveOrResumeTickets]);

  useEffect(() => {
    if (expired && !processing) {
      clearPendingCheckout(window.localStorage, eventId, items);
      toast.error("Your ticket hold has expired. Please start over.");
      router.push(eventId ? ROUTES.eventDetail(eventData?.slug ?? eventId) : ROUTES.EVENTS);
    }
  }, [expired, processing, router, eventId, eventData, items]);

  const paystackEnabled = eventData?.enable_paystack !== false;
  const momoEnabled = eventData?.enable_momo === true;
  const bothMethods = paystackEnabled && momoEnabled;
  const noMethods = eventData && !paystackEnabled && !momoEnabled;

  const handlePay = async () => {
    if (!orderId) return;
    if (method === "card" && !paystackEnabled) {
      setError("Card payment is not enabled for this event.");
      return;
    }
    if (method === "momo" && !momoEnabled) {
      setError("MTN MoMo is not enabled for this event.");
      return;
    }
    if (method === "momo" && !phone.trim()) {
      setError("Enter your MoMo number");
      return;
    }

    setError("");
    setPayerEmailRequired(false);
    setPaying(true);
    setProcessing(true);
    try {
      const res = await paymentsApi.initiate({
        order_id: orderId,
        method,
        phone: method === "momo" ? phone.trim() : undefined,
        callback_url: `${window.location.origin}${ROUTES.orderConfirmation(orderId)}`,
      });
      const paymentUrl = res.data.data.authorization_url ?? res.data.data.payment_url;
      // Keep the pending record until the authoritative order becomes paid,
      // cancelled or expired. A buyer returning from an abandoned gateway can
      // therefore resume this same order instead of creating another hold.
      if (paymentUrl) {
        window.location.href = paymentUrl;
      } else {
        toast.info("Check your phone for the payment prompt");
        setTimeout(() => router.push(ROUTES.orderConfirmation(orderId)), 8000);
      }
    } catch (err: any) {
      setPayerEmailRequired(err?.response?.data?.code === "payer_email_verification_required");
      setError(err?.response?.data?.error ?? err?.response?.data?.message ?? "Payment could not be started. Please try again.");
      setProcessing(false);
    } finally {
      setPaying(false);
    }
  };

  const preDiscountAmountDue = orderTotal ?? totalAmount;
  const computedFee = orderFee > 0 ? orderFee : Math.max(0, preDiscountAmountDue - totalAmount);
  const momoDiscountAmount = momoDiscountPercent > 0 ? preDiscountAmountDue * (momoDiscountPercent / 100) : 0;
  const amountDue = preDiscountAmountDue - momoDiscountAmount;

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

            {totalTicketCount > 1 && !orderId && (
              <section className="rounded-xl border border-[var(--color-border)] p-4 mb-5 space-y-3"
                aria-labelledby="attendee-choice-heading">
                <h2 id="attendee-choice-heading" className="font-bold">Who will attend?</h2>
                <p className="text-sm text-[var(--color-text-muted)]">
                  Each ticket must belong to a verified uduXPass account before reservation.
                  The purchaser and attendee can be different people.
                </p>
                <div className="space-y-2" role="radiogroup" aria-label="Ticket recipient option">
                  <label className="flex items-start gap-2 cursor-pointer text-sm">
                    <input type="radio" name="attendee-mode"
                      checked={attendeeMode === "all-mine"}
                      onChange={() => { setAttendeeMode("all-mine"); setAttendeesConfirmed(false); }} />
                    <span>All {totalTicketCount} tickets belong to my verified account</span>
                  </label>
                  <label className="flex items-start gap-2 cursor-pointer text-sm">
                    <input type="radio" name="attendee-mode"
                      checked={attendeeMode === "registered"}
                      onChange={() => { setAttendeeMode("registered"); setAttendeesConfirmed(false); }} />
                    <span>Assign tickets to other registered, email-verified accounts</span>
                  </label>
                </div>
                {attendeeMode === "registered" && (
                  <div className="space-y-4">
                    {items.map(item => {
                      const tier = eventData?.tiers?.find((candidate: any) =>
                        candidate.id === item.tier_id);
                      return (
                        <div key={item.tier_id} className="space-y-2">
                          <h3 className="text-sm font-semibold">
                            {tier?.name ?? "Ticket tier"} — {item.quantity} tickets
                          </h3>
                          {Array.from({ length: item.quantity }, (_,index) => {
                            const entryKey = `${item.tier_id}:${index}`;
                            return (
                              <label key={entryKey} className="block text-sm">
                                <span className="block mb-1">Ticket {index+1} — intended attendee</span>
                                <span className="flex items-center gap-2 mb-2 text-xs">
                                  <input type="checkbox" checked={Boolean(attendeeSelf[entryKey])}
                                    onChange={event => {
                                      setAttendeeSelf(previous => ({
                                        ...previous, [entryKey]: event.target.checked,
                                      }));
                                      setAttendeesConfirmed(false);
                                    }} />
                                  This ticket is for my verified account
                                </span>
                                {!attendeeSelf[entryKey] && (
                                  <input type="email" autoComplete="off"
                                    required value={attendeeEmails[entryKey] ?? ""}
                                    onChange={event => {
                                      setAttendeeEmails(previous => ({
                                        ...previous, [entryKey]: event.target.value,
                                      }));
                                      setAttendeesConfirmed(false);
                                    }}
                                    placeholder="Verified attendee email"
                                    className="w-full rounded-lg border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm focus:outline-none focus:border-[var(--color-primary)]" />
                                )}
                              </label>
                            );
                          })}
                        </div>
                      );
                    })}
                    <p className="text-xs text-[var(--color-text-muted)]">
                      The attendee must already control a verified email on uduXPass.
                      Unregistered or unverified addresses cannot receive admission tickets.
                    </p>
                  </div>
                )}
                {attendeeMode && (
                  <Button type="button" variant="primary"
                    disabled={attendeesConfirmed ||
                      (attendeeMode === "registered" && !emailRecipientsValid)}
                    onClick={() => { setAttendeesConfirmed(true); }}>
                    {attendeesConfirmed ? "Attendees confirmed — reserving" : "Confirm attendees & reserve tickets"}
                  </Button>
                )}
              </section>
            )}

            {eventData && (
              <div className="mb-4 pb-4 border-b border-[var(--color-border)]">
                <div className="font-bold">{eventData.name}</div>
                <div className="text-sm text-[var(--color-text-muted)] mt-0.5">{eventData.venue_name}, {eventData.city ?? eventData.venue_city}</div>
              </div>
            )}

            <div className="space-y-2.5 mb-5">
              {items.map((item) => {
                const tier = eventData?.tiers?.find((candidate: any) => candidate.id === item.tier_id);
                return (
                  <div key={item.tier_id} className="flex justify-between text-sm">
                    <span className="text-[var(--color-text-muted)]">{tier?.name ?? "Ticket"} ×{item.quantity}</span>
                    <span className="font-medium">{formatCurrency(Number(tier?.price ?? 0) * item.quantity, eventData?.currency)}</span>
                  </div>
                );
              })}
              <div className="flex justify-between text-sm text-[var(--color-text-muted)]">
                <span>Subtotal</span><span>{formatCurrency(totalAmount, eventData?.currency)}</span>
              </div>
              {computedFee > 0 && (
                <div className="flex justify-between text-sm text-[var(--color-text-muted)]">
                  <span>Booking fee</span><span>{formatCurrency(computedFee, eventData?.currency)}</span>
                </div>
              )}
              {momoDiscountAmount > 0 && (
                <div className="flex justify-between text-sm text-emerald-600 font-medium">
                  <span>MoMo discount ({momoDiscountPercent}%)</span><span>−{formatCurrency(momoDiscountAmount, eventData?.currency)}</span>
                </div>
              )}
              <div className="border-t border-[var(--color-border)] pt-3 flex justify-between items-center">
                <span className="font-black">Total</span>
                <span className="font-black text-[var(--color-primary)] text-lg">{formatCurrency(amountDue, eventData?.currency)}</span>
              </div>
            </div>

            {noMethods && (
              <div className="text-center py-4 text-[var(--color-text-muted)]">
                <p className="font-semibold">No payment methods available for this event.</p>
                <p className="text-sm mt-1">Please contact the organizer.</p>
              </div>
            )}

            {!noMethods && bothMethods && (
              <div className="mb-4">
                <p className="text-sm font-medium mb-2">Pay with</p>
                <div className="grid grid-cols-2 gap-2">
                  <button type="button" onClick={() => setMethod("card")}
                    className={`flex items-center justify-center gap-2 py-2.5 rounded-xl border text-sm font-semibold transition-all ${
                      method === "card" ? "border-[var(--color-primary)] bg-[var(--color-primary)]/10 text-[var(--color-primary)]"
                                        : "border-[var(--color-border)] text-[var(--color-text-muted)] hover:border-[var(--color-border-strong)]"}`}>
                    <CreditCard className="w-4 h-4" /> Card / Bank
                  </button>
                  <button type="button" onClick={() => setMethod("momo")}
                    className={`flex items-center justify-center gap-2 py-2.5 rounded-xl border text-sm font-semibold transition-all ${
                      method === "momo" ? "border-[var(--color-primary)] bg-[var(--color-primary)]/10 text-[var(--color-primary)]"
                                        : "border-[var(--color-border)] text-[var(--color-text-muted)] hover:border-[var(--color-border-strong)]"}`}>
                    <Smartphone className="w-4 h-4" /> MTN MoMo
                  </button>
                </div>
              </div>
            )}

            {!noMethods && method === "momo" && momoEnabled && (
              <div className="mb-4">
                <label className="block text-sm font-medium mb-1.5">MTN MoMo number</label>
                <input type="tel" value={phone} onChange={(event) => setPhone(event.target.value)} placeholder="e.g. +233 24 000 0000"
                  autoComplete="tel" maxLength={24}
                  className="w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2.5 text-sm focus:border-[var(--color-primary)] focus:outline-none" />
                {checkingMomoEligibility && (
                  <p className="text-xs text-[var(--color-text-muted)] mt-1.5">Checking for a MoMo discount…</p>
                )}
                {!checkingMomoEligibility && momoDiscountAmount > 0 && (
                  <p className="text-xs text-emerald-600 font-medium mt-1.5">{momoDiscountPercent}% MoMo discount applied</p>
                )}
              </div>
            )}

            {error && <ErrorMessage message={error} />}
            {payerEmailRequired && (
              <a href="/dashboard" className="block text-sm underline mt-2">Open your dashboard and select Profile to verify your email</a>
            )}

            {!orderId && error ? (
              <div className="flex gap-2 mt-1">
                <Button variant="outline" className="flex-1" onClick={() => router.push(eventId ? ROUTES.eventDetail(eventData?.slug ?? eventId) : ROUTES.EVENTS)}>
                  Back to event
                </Button>
                {eventReady && (
                  <Button variant="primary" className="flex-1" onClick={() => { creatingRef.current = false; void reserveOrResumeTickets(); }}>
                    Verify again
                  </Button>
                )}
              </div>
            ) : !noMethods && (
              <Button variant="primary" className="w-full mt-1"
                loading={paying || (!orderId && recipientsReady)}
                disabled={!orderId || paying || !eventReady}
                data-testid="pay-now-button" onClick={handlePay}>
                {orderId ? `Pay ${formatCurrency(amountDue, eventData?.currency)}` :
                  recipientsReady ? "Reserving tickets…" : "Confirm attendees before reservation"}
              </Button>
            )}
            <p className="mt-3 text-center text-xs text-[var(--color-text-tertiary)]">
              Payments are processed by Paystack or MTN MoMo. Tickets are issued after confirmed payment.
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
