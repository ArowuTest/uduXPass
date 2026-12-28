"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useRouter, useSearchParams } from "next/navigation";
import { motion } from "framer-motion";
import { Clock, Smartphone, CreditCard } from "lucide-react";
import { Button, Card, ErrorMessage, Spinner } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, eventsApi, ordersApi, paymentsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import {
  checkoutFingerprint,
  checkoutQuote,
  formatCurrency,
  checkoutBeneficiaryFingerprint,
  type CheckoutBeneficiaryLine,
  clearPendingCheckout,
  normalizeCheckoutItems,
  orderMatchesCheckout,
  parseResumableOrder,
  readPendingCheckout,
  buyerTokenActor,
  reservationStorageKey,
  readReservationAttempt,
  writeReservationAttempt,
  clearReservationAttempt,
  reservationMatches,
  type CheckoutItem,
  type ResumableOrderSnapshot,
  type ReservedPrice,
  sameReservedPrice,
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
  const selectedQuote = searchParams.get("quote");
  const quote = useMemo(() => checkoutQuote(items, eventData?.tiers ?? [], eventData?.currency), [items, eventData]);
  const [priceAction, setPriceAction] = useState<"review" | "reload" | null>(null);
  const [orderId, setOrderId] = useState<string | null>(null);
  const [heldPrice, setHeldPrice] = useState<ReservedPrice | null>(null);
  const [orderExpiresAt, setOrderExpiresAt] = useState<number | null>(null);
  const [momoDiscountPercent, setMomoDiscountPercent] = useState<number>(0);
  const [offerRevision, setOfferRevision] = useState(0);
  const [checkingMomoEligibility, setCheckingMomoEligibility] = useState(false);
  const creatingRef = useRef(false);
  const [reserving, setReserving] = useState(false);
  const [closedAttempt, setClosedAttempt] = useState<{ actor: string; key: string; orderId: string } | null>(null);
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
    let active = true;
    setCheckingMomoEligibility(true);
    const timer = setTimeout(() => {
      paymentsApi.checkMomoEligibility(eventId, phone.trim())
        .then((res) => active && setMomoDiscountPercent(res.data.data?.eligible ? (res.data.data.discount_percent ?? 0) : 0))
        .catch(() => active && setMomoDiscountPercent(0))
        .finally(() => { if (active) setCheckingMomoEligibility(false); });
    }, 500);
    return () => { active = false; clearTimeout(timer); setCheckingMomoEligibility(false); };
  }, [offerRevision, method, phone, eventId, eventData?.momo_discount_enabled, eventData?.enable_momo]);

  const totalAmount = useMemo(() => items.reduce((sum, item) => {
    const tier = eventData?.tiers?.find((candidate: any) => candidate.id === item.tier_id);
    return sum + Number(tier?.price ?? 0) * item.quantity;
  }, 0), [eventData, items]);

  const hydrateOrder = useCallback((order: ResumableOrderSnapshot) => {
    if (!order.price) throw new Error("RESERVATION_PRICE_INVALID");
    setOrderId(order.id);
    setHeldPrice(order.price);
    setOrderExpiresAt(order.expiresAt);
  }, []);

  const reserveOrResumeTickets = useCallback(async (accepted = false) => {
    if (!eventId || items.length === 0 || !recipientsReady || creatingRef.current) return;
    const actor = buyerTokenActor(useAuthStore.getState().accessToken);
    if (!actor) { setError("Sign in again to recover your reservation."); return; }
    creatingRef.current = true;
    setReserving(true);
    setPriceAction(null);
    setError("");
    setClosedAttempt(null);
    try {
      const expectedFingerprint = await checkoutBeneficiaryFingerprint(beneficiaryLines);
      const storage = window.localStorage;
      // Serialize custody across tabs, not just across clicks in this component.
      // Without this browser primitive, do not create an unprotected hold.
      if (!navigator.locks) throw new Error("RESERVATION_LOCK_UNAVAILABLE");
      await navigator.locks.request(reservationStorageKey(actor, fingerprint), async () => {
        if (buyerTokenActor(useAuthStore.getState().accessToken) !== actor) throw new Error("RESERVATION_ACCOUNT_CHANGED");
        let attempt = readReservationAttempt(storage, actor, fingerprint);
        if (!attempt) {
          // Compatibility with holds created by older web releases.
          const legacy = readPendingCheckout(storage, eventId, items);
          if (legacy) {
            let snapshot: ResumableOrderSnapshot | null = null;
            try {
              const res = await ordersApi.get(legacy.orderId, actor);
              snapshot = parseResumableOrder(res.data?.data);
              if (!snapshot) throw new Error("RESERVATION_RESPONSE_INVALID");
            } catch (err: any) {
              if (err?.response?.status !== 403 && err?.response?.status !== 404) throw err;
              clearPendingCheckout(storage, eventId, items);
            }
            if (snapshot) {
              if (!reservationMatches(snapshot, eventId, items, expectedFingerprint)) throw new Error("RESERVATION_ATTENDEES_CHANGED");
              attempt = { version: 1, key: crypto.randomUUID(), beneficiaryFingerprint: expectedFingerprint, orderId: snapshot.id };
              writeReservationAttempt(storage, actor, fingerprint, attempt);
              clearPendingCheckout(storage, eventId, items);
            }
          }
        }
        // Recover an existing order even when its catalogue price changed.
        // Before any new POST, including a retry with uncertain custody, require
        // the buyer to accept the current prices if their original quote differs.
        if (!attempt?.orderId) {
          if (!quote) throw new Error("RESERVATION_PRICE_INVALID");
          if (!accepted && selectedQuote !== quote.token) {
            setPriceAction("review");
            setError(selectedQuote
              ? "Ticket prices changed. Review the current prices shown before reserving."
              : "Review the current ticket prices before reserving.");
            return;
          }
        }
        const fresh = !attempt;
        if (!attempt) {
          attempt = { version: 1, key: crypto.randomUUID(), beneficiaryFingerprint: expectedFingerprint };
          // Persist BEFORE the first POST. If storage fails, no POST is sent.
          writeReservationAttempt(storage, actor, fingerprint, attempt);
        }
        if (!attempt.orderId && attempt.beneficiaryFingerprint !== expectedFingerprint) throw new Error("RESERVATION_ATTENDEES_CHANGED");
        let snapshot: ResumableOrderSnapshot | null;
        if (attempt.orderId) {
          const res = await ordersApi.get(attempt.orderId, actor);
          snapshot = parseResumableOrder(res.data?.data);
          if (snapshot?.id !== attempt.orderId) throw new Error("RESERVATION_RESPONSE_INVALID");
        } else {
          try {
            const res = await ordersApi.create({ event_id: eventId, items: beneficiaryLines, expected_prices: quote!.expected }, { key: attempt.key, actor });
            snapshot = parseResumableOrder(res.data?.data);
          } catch (err: any) {
            // Only a first, definitively rejected validation request can release
            // custody. A retry after ambiguity never discards the original key.
            if (fresh && [400, 422].includes(err?.response?.status)) {
              clearReservationAttempt(storage, actor, fingerprint, attempt.key);
            }
            throw err;
          }
        }
        if (!snapshot || !reservationMatches(snapshot, eventId, items, attempt.beneficiaryFingerprint)) throw new Error("RESERVATION_RESPONSE_INVALID");
        if (buyerTokenActor(useAuthStore.getState().accessToken) !== actor) throw new Error("RESERVATION_ACCOUNT_CHANGED");
        writeReservationAttempt(storage, actor, fingerprint, { ...attempt, orderId: snapshot.id });
        if (["paid", "confirmed", "refunded", "expired", "cancelled"].includes(snapshot.status)) {
          const detail = await ordersApi.get(snapshot.id, actor);
          if (!Array.isArray(detail.data?.data?.payment_recovery)) throw new Error("RESERVATION_RESPONSE_INVALID");
          if (detail.data.data.payment_recovery.length > 0) {
            router.replace(ROUTES.orderConfirmation(snapshot.id));
            return;
          }
          setClosedAttempt({ actor, key: attempt.key, orderId: snapshot.id });
          setError("Your previous reservation has ended. View that order or explicitly start a new reservation.");
          return;
        }
        if (attempt.beneficiaryFingerprint !== expectedFingerprint) throw new Error("RESERVATION_ATTENDEES_CHANGED");
        if (!orderMatchesCheckout(snapshot, eventId, items, Date.now(), expectedFingerprint)) {
          throw new Error("RESERVATION_NOT_PAYABLE");
        }
        hydrateOrder(snapshot);
      });
    } catch (err: any) {
      const response = err?.response;
      if (response?.status === 409 && response?.data?.code === "PRICE_CHANGED") {
        setPriceAction("reload");
        setError("Ticket prices changed during reservation. Reload to review the latest prices.");
        return;
      }
      if (response?.status === 403 && response?.data?.code === "QUEUE_REQUIRED") {
        const back = window.location.pathname + window.location.search;
        router.push(`/queue/${eventId}?redirect=${encodeURIComponent(back)}`);
        return;
      }
      const messages: Record<string, string> = {
        RESERVATION_PRICE_INVALID: "We could not verify your reserved prices and fee. Retry to check the same order.",
        RESERVATION_RESPONSE_INVALID: "We couldn't verify your reservation response. Verify again to recover the original request.",
        RESERVATION_ATTENDEES_CHANGED: "An earlier reservation has different attendees. Restore the original attendees or check My Orders before trying again.",
        RESERVATION_CUSTODY_INVALID: "Your saved reservation cannot be verified. Check My Orders before making another booking.",
        RESERVATION_ACCOUNT_CHANGED: "Your account changed. Sign in again to recover your reservation.",
        RESERVATION_LOCK_UNAVAILABLE: "This browser cannot safely reserve tickets. Use a current browser.",
        RESERVATION_NOT_PAYABLE: "Your previous reservation is not currently payable. Check My Orders or verify again.",
      };
      setError(messages[err?.message] ?? response?.data?.error ?? response?.data?.message ??
        "We couldn't verify your reservation. Verify again to recover the original request.");
    } finally {
      creatingRef.current = false;
      setReserving(false);
    }
  }, [eventId, fingerprint, hydrateOrder, items, router, recipientsReady, beneficiaryLines, quote, selectedQuote]);

  const startNewReservation = async () => {
    if (!closedAttempt || creatingRef.current) return;
    const { actor, key } = closedAttempt;
    if (buyerTokenActor(useAuthStore.getState().accessToken) !== actor) return;
    try {
      await navigator.locks.request(reservationStorageKey(actor, fingerprint), () => {
        clearReservationAttempt(window.localStorage, actor, fingerprint, key);
      });
      setClosedAttempt(null);
      await reserveOrResumeTickets();
    } catch {
      setError("We couldn't safely start a new reservation. Please verify again.");
    }
  };

  useEffect(() => {
    if (!authReady || !eventReady || orderId || !recipientsReady) return;
    void reserveOrResumeTickets();
  }, [authReady, eventReady, orderId, recipientsReady, reserveOrResumeTickets]);

  useEffect(() => {
    if (expired && !processing) {
      // Retain custody until the server confirms a terminal order state.
      toast.error("Your ticket hold has expired. Please start over.");
      router.push(eventId ? ROUTES.eventDetail(eventData?.slug ?? eventId) : ROUTES.EVENTS);
    }
  }, [expired, processing, router, eventId, eventData, items]);

  const paystackEnabled = eventData?.enable_paystack !== false;
  const momoEnabled = eventData?.enable_momo === true;
  const bothMethods = paystackEnabled && momoEnabled;
  const noMethods = eventData && !paystackEnabled && !momoEnabled;

  const handlePay = async () => {
    if (checkingMomoEligibility || paying) return;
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
      const actor = buyerTokenActor(useAuthStore.getState().accessToken);
      if (!actor) throw new Error("Sign in again to continue.");
      const detail = await ordersApi.get(orderId, actor);
      if (!Array.isArray(detail.data?.data?.payment_recovery)) throw new Error("Unable to verify existing payment state.");
      if (detail.data.data.payment_recovery.length > 0) {
        router.replace(ROUTES.orderConfirmation(orderId));
        return;
      }
      const latest = parseResumableOrder(detail.data.data);
      const expected = await checkoutBeneficiaryFingerprint(beneficiaryLines);
      if (!heldPrice || !latest?.price || latest.id !== orderId ||
          !orderMatchesCheckout(latest, eventId, items, Date.now(), expected) ||
          buyerTokenActor(useAuthStore.getState().accessToken) !== actor) {
        setProcessing(false);
        setError("This reservation could not be verified. Reload checkout before paying.");
        return;
      }
      if (!sameReservedPrice(heldPrice, latest.price)) {
        hydrateOrder(latest);
        setProcessing(false);
        setError("Your reservation price changed. Review the updated breakdown before paying.");
        return;
      }
      const res = await paymentsApi.initiate({
        order_id: orderId,
        expected_payment: { currency: heldPrice.currency, amount_minor: amountMinor },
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
      if (err?.response?.data?.code === "payment_in_progress" || !err?.response || err.response.status >= 500) {
        // The provider may have received the request even when the browser did
        // not receive its response. Recover the same order, not a new charge.
        router.replace(ROUTES.orderConfirmation(orderId));
        return;
      }
      if (err?.response?.data?.code === "payment_offer_changed") {
        setOfferRevision(value => value + 1);
      }
      setPayerEmailRequired(err?.response?.data?.code === "payer_email_verification_required");
      setError(err?.response?.data?.error ?? err?.response?.data?.message ?? "Payment could not be started. Please try again.");
      setProcessing(false);
    } finally {
      setPaying(false);
    }
  };

  const currency = heldPrice?.currency ?? eventData?.currency;
  const subtotal = heldPrice?.subtotal ?? totalAmount;
  const preDiscountAmountDue = heldPrice?.total ?? totalAmount;
  const computedFee = heldPrice?.fee ?? 0;
  // Match the service's single rounding step on the final payable amount.
  const discount = method === "momo" ? momoDiscountPercent : 0;
  const amountMinor = Math.round(preDiscountAmountDue * (100 - discount));
  const amountDue = amountMinor / 100;
  const momoDiscountAmount = (Math.round(preDiscountAmountDue * 100) - amountMinor) / 100;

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
                const lineAmount = heldPrice
                  ? (heldPrice.tierTotals.get(item.tier_id) ?? 0) / 100
                  : Number(tier?.price ?? 0) * item.quantity;
                return (
                  <div key={item.tier_id} className="flex justify-between text-sm">
                    <span className="text-[var(--color-text-muted)]">{tier?.name ?? "Ticket"} ×{item.quantity}</span>
                    <span className="font-medium">{formatCurrency(lineAmount, currency)}</span>
                  </div>
                );
              })}
              <div className="flex justify-between text-sm text-[var(--color-text-muted)]">
                <span>Subtotal</span><span>{formatCurrency(subtotal, currency)}</span>
              </div>
              {computedFee > 0 && (
                <div className="flex justify-between text-sm text-[var(--color-text-muted)]">
                  <span>Booking fee</span><span>{formatCurrency(computedFee, currency)}</span>
                </div>
              )}
              {momoDiscountAmount > 0 && (
                <div className="flex justify-between text-sm text-emerald-600 font-medium">
                  <span>MoMo discount ({momoDiscountPercent}%)</span><span>−{formatCurrency(momoDiscountAmount, currency)}</span>
                </div>
              )}
              <div className="border-t border-[var(--color-border)] pt-3 flex justify-between items-center">
                <span className="font-black">Total</span>
                <span className="font-black text-[var(--color-primary)] text-lg">{formatCurrency(amountDue, currency)}</span>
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
                  <button type="button" disabled={paying} onClick={() => setMethod("card")}
                    className={`flex items-center justify-center gap-2 py-2.5 rounded-xl border text-sm font-semibold transition-all ${
                      method === "card" ? "border-[var(--color-primary)] bg-[var(--color-primary)]/10 text-[var(--color-primary)]"
                                        : "border-[var(--color-border)] text-[var(--color-text-muted)] hover:border-[var(--color-border-strong)]"}`}>
                    <CreditCard className="w-4 h-4" /> Card / Bank
                  </button>
                  <button type="button" disabled={paying} onClick={() => setMethod("momo")}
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
                <input type="tel" disabled={paying} value={phone} onChange={(event) => setPhone(event.target.value)} placeholder="e.g. +233 24 000 0000"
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
            {closedAttempt && (
              <a href={ROUTES.orderConfirmation(closedAttempt.orderId)} className="block text-sm underline mt-2">View previous order</a>
            )}
            {payerEmailRequired && (
              <a href="/dashboard" className="block text-sm underline mt-2">Open your dashboard and select Profile to verify your email</a>
            )}

            {!orderId && error ? (
              <div className="flex gap-2 mt-1">
                <Button variant="outline" className="flex-1" onClick={() => router.push(eventId ? ROUTES.eventDetail(eventData?.slug ?? eventId) : ROUTES.EVENTS)}>
                  Back to event
                </Button>
                {eventReady && priceAction === "review" ? (
                  <Button variant="primary" disabled={reserving} onClick={() => void reserveOrResumeTickets(true)}>
                    Accept prices and reserve
                  </Button>
                ) : eventReady && priceAction === "reload" ? (
                  <Button variant="primary" onClick={() => window.location.reload()}>Reload prices</Button>
                ) : eventReady && (
                  <Button variant="primary" className="flex-1" disabled={reserving} onClick={() => { void (closedAttempt ? startNewReservation() : reserveOrResumeTickets()); }}>
                    {closedAttempt ? "Start new reservation" : "Verify again"}
                  </Button>
                )}
              </div>
            ) : !noMethods && (
              <Button variant="primary" className="w-full mt-1"
                loading={paying || (!orderId && recipientsReady)}
                disabled={!orderId || paying || checkingMomoEligibility || !eventReady}
                data-testid="pay-now-button" onClick={handlePay}>
                {orderId ? `Pay ${formatCurrency(amountDue, currency)}` :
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
