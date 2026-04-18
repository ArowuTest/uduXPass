"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import Image from "next/image";
import { motion } from "framer-motion";
import { Calendar, MapPin, Clock, Minus, Plus, ShoppingCart, AlertCircle } from "lucide-react";
import { Button, Badge, Card, Spinner } from "@/components/ui";
import { ROUTES, formatCurrency, formatDate } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { eventsApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

// ── Types ────────────────────────────────────────────────────────────────────
interface TicketTier {
  id: string;
  name: string;
  description: string;
  price: number;
  available: number;
  capacity: number;
  min_purchase: number;
  max_purchase: number;
  sort_order: number;
}

interface Event {
  id: string;
  slug: string;
  name: string;
  description: string;
  venue_name: string;
  city: string;
  country: string;
  starts_at: string;
  ends_at: string;
  banner_url: string;
  status: string;
  tiers: TicketTier[];
}

// ── Mock ─────────────────────────────────────────────────────────────────────
const MOCK_EVENT: Event = {
  id: "evt_01",
  slug: "davido-lagos-2026",
  name: "Davido: 5IVE THE CONCERT — Lagos",
  description: "The most anticipated concert of the decade. Davido brings his iconic 5IVE album to life in an explosive live spectacle across 5 Nigerian cities. Lagos, you're first. Don't miss history.",
  venue_name: "Eko Convention Centre",
  city: "Lagos",
  country: "Nigeria",
  starts_at: "2026-07-18T20:00:00Z",
  ends_at: "2026-07-18T23:59:00Z",
  banner_url: "",
  status: "on_sale",
  tiers: [
    { id: "tier_1", name: "Regular Standing", description: "General admission standing area", price: 10000, available: 800, capacity: 2000, min_purchase: 1, max_purchase: 6, sort_order: 1 },
    { id: "tier_2", name: "VIP Seated", description: "Reserved seating with premium view + welcome drink", price: 25000, available: 320, capacity: 500, min_purchase: 1, max_purchase: 4, sort_order: 2 },
    { id: "tier_3", name: "VVIP Experience", description: "Front-row seating, meet & greet access, exclusive merch pack", price: 75000, available: 40, capacity: 100, min_purchase: 1, max_purchase: 2, sort_order: 3 },
    { id: "tier_4", name: "Table Package (×10)", description: "Private table for 10, dedicated server, premium bar package", price: 500000, available: 8, capacity: 20, min_purchase: 1, max_purchase: 2, sort_order: 4 },
  ],
};

// ── Component ────────────────────────────────────────────────────────────────
export default function EventDetailClient({ slug, initialEvent }: { slug: string; initialEvent: Event | null }) {
  const router = useRouter();
  const { isAuthenticated } = useAuthStore();
  const [event, setEvent] = useState<Event | null>(initialEvent ?? MOCK_EVENT);
  const [loading, setLoading] = useState(false);
  const [quantities, setQuantities] = useState<Record<string, number>>({});

  useEffect(() => {
    if (initialEvent) return; // already loaded server-side
    setLoading(true);
    eventsApi.get(slug)
      .then(res => setEvent(res.data.data ?? MOCK_EVENT))
      .catch(() => setEvent(MOCK_EVENT))
      .finally(() => setLoading(false));
  }, [slug, initialEvent]);

  const setQty = (tierId: string, delta: number, tier: TicketTier) => {
    setQuantities(prev => {
      const cur = prev[tierId] ?? 0;
      const next = Math.max(0, Math.min(cur + delta, tier.max_purchase, tier.available));
      return { ...prev, [tierId]: next };
    });
  };

  const totalTickets = Object.values(quantities).reduce((a, b) => a + b, 0);
  const totalPrice = event?.tiers.reduce((sum, t) => sum + (quantities[t.id] ?? 0) * t.price, 0) ?? 0;

  const handleCheckout = () => {
    if (!isAuthenticated) {
      toast.info("Please sign in to purchase tickets");
      router.push(`${ROUTES.LOGIN}?redirect=${encodeURIComponent(ROUTES.eventDetail(slug))}`);
      return;
    }
    // Build cart query params
    const cartItems = event!.tiers
      .filter(t => (quantities[t.id] ?? 0) > 0)
      .map(t => `${t.id}:${quantities[t.id]}`)
      .join(",");
    router.push(`${ROUTES.CHECKOUT}?event_id=${event!.id}&items=${cartItems}`);
  };

  if (loading) {
    return (
      <div className="min-h-screen flex items-center justify-center">
        <Spinner className="w-10 h-10" />
      </div>
    );
  }

  if (!event) return null;

  const availabilityPct = (tier: TicketTier) =>
    Math.round(((tier.capacity - tier.available) / tier.capacity) * 100);

  return (
    <motion.div
      variants={staggerContainer}
      initial="hidden"
      animate="visible"
    >
      {/* Hero Banner */}
      <motion.div variants={staggerItem} className="relative h-72 sm:h-96 w-full overflow-hidden">
        <div className="absolute inset-0 bg-gradient-to-br from-[var(--color-primary)]/30 via-[var(--color-bg-deep)]/60 to-[var(--color-bg-deep)]" />
        {event.banner_url ? (
          <Image src={event.banner_url} alt={event.name} fill className="object-cover -z-10" />
        ) : (
          <div className="absolute inset-0 -z-10 bg-gradient-to-br from-amber-900/30 via-neutral-900 to-[var(--color-bg-deep)]" />
        )}
        <div className="absolute inset-0 flex flex-col justify-end p-6 sm:p-10 max-w-7xl mx-auto">
          <Badge variant="success" className="mb-3 self-start uppercase tracking-wider text-[10px]">
            🎫 On Sale Now
          </Badge>
          <h1 className="text-3xl sm:text-5xl font-black leading-tight mb-2 text-white max-w-2xl">
            {event.name}
          </h1>
          <div className="flex flex-wrap items-center gap-4 text-sm text-white/70 mt-2">
            <span className="flex items-center gap-1.5"><Calendar className="w-4 h-4" />{formatDate(event.starts_at)}</span>
            <span className="flex items-center gap-1.5"><MapPin className="w-4 h-4" />{event.venue_name}, {event.city}</span>
          </div>
        </div>
      </motion.div>

      <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-10">
        <div className="grid lg:grid-cols-3 gap-8">
          {/* Left — info + tiers */}
          <div className="lg:col-span-2 space-y-6">
            {/* About */}
            <motion.div variants={staggerItem}>
              <Card>
                <h2 className="font-bold text-lg mb-3">About This Event</h2>
                <p className="text-[var(--color-text-muted)] leading-relaxed">{event.description}</p>
                <div className="mt-4 grid grid-cols-2 gap-4 text-sm">
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">Venue</div>
                    <div className="font-medium">{event.venue_name}</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">City</div>
                    <div className="font-medium">{event.city}, {event.country}</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">Doors Open</div>
                    <div className="font-medium flex items-center gap-1.5"><Clock className="w-3.5 h-3.5" />6:00 PM</div>
                  </div>
                  <div>
                    <div className="text-xs text-[var(--color-text-muted)] mb-0.5">Show Starts</div>
                    <div className="font-medium flex items-center gap-1.5"><Clock className="w-3.5 h-3.5" />8:00 PM</div>
                  </div>
                </div>
              </Card>
            </motion.div>

            {/* Ticket Tiers */}
            <motion.div variants={staggerItem}>
              <h2 className="font-bold text-lg mb-4">Select Tickets</h2>
              <div className="space-y-4">
                {event.tiers.map(tier => {
                  const qty = quantities[tier.id] ?? 0;
                  const soldOut = tier.available === 0;
                  const almostGone = !soldOut && tier.available < 20;
                  const pct = availabilityPct(tier);

                  return (
                    <Card
                      key={tier.id}
                      className={`transition-all duration-200 ${qty > 0 ? "border-[var(--color-primary)]/50 shadow-md shadow-[var(--color-primary)]/10" : ""} ${soldOut ? "opacity-50" : ""}`}
                    >
                      <div className="flex items-start justify-between gap-4">
                        <div className="flex-1">
                          <div className="flex items-center gap-2 mb-1">
                            <h3 className="font-bold">{tier.name}</h3>
                            {almostGone && <Badge variant="warning" className="text-[10px]">Almost Gone</Badge>}
                            {soldOut && <Badge variant="error" className="text-[10px]">Sold Out</Badge>}
                          </div>
                          <p className="text-sm text-[var(--color-text-muted)] mb-2">{tier.description}</p>
                          <div className="text-xl font-black text-[var(--color-primary)]">
                            {formatCurrency(tier.price)}
                          </div>
                          {!soldOut && (
                            <div className="mt-2 text-xs text-[var(--color-text-muted)]">
                              {tier.available.toLocaleString()} of {tier.capacity.toLocaleString()} remaining
                            </div>
                          )}
                          {/* Thin availability bar */}
                          <div className="mt-1.5 w-full h-1 rounded-full bg-[var(--color-border)]">
                            <div
                              className={`h-1 rounded-full transition-all ${pct > 80 ? "bg-red-500" : pct > 50 ? "bg-amber-400" : "bg-[var(--color-primary)]"}`}
                              style={{ width: `${pct}%` }}
                            />
                          </div>
                        </div>

                        {/* Quantity stepper */}
                        {!soldOut && (
                          <div className="flex items-center gap-2 mt-1">
                            <button
                              onClick={() => setQty(tier.id, -1, tier)}
                              disabled={qty === 0}
                              className="w-8 h-8 rounded-lg border border-[var(--color-border)] flex items-center justify-center text-[var(--color-text-muted)] hover:border-[var(--color-primary)]/50 disabled:opacity-30 transition-colors"
                            >
                              <Minus className="w-3 h-3" />
                            </button>
                            <span className="w-6 text-center font-bold text-sm">{qty}</span>
                            <button
                              onClick={() => setQty(tier.id, 1, tier)}
                              disabled={qty >= tier.max_purchase || qty >= tier.available}
                              className="w-8 h-8 rounded-lg border border-[var(--color-border)] flex items-center justify-center text-[var(--color-text-muted)] hover:border-[var(--color-primary)]/50 disabled:opacity-30 transition-colors"
                            >
                              <Plus className="w-3 h-3" />
                            </button>
                          </div>
                        )}
                      </div>
                    </Card>
                  );
                })}
              </div>
            </motion.div>
          </div>

          {/* Right — sticky order summary */}
          <motion.div variants={staggerItem} className="lg:sticky lg:top-24 space-y-4 h-fit">
            <Card glow>
              <h2 className="font-bold mb-4">Order Summary</h2>
              {totalTickets === 0 ? (
                <p className="text-sm text-[var(--color-text-muted)] text-center py-4">
                  Select tickets above to continue
                </p>
              ) : (
                <div className="space-y-3 mb-5">
                  {event.tiers.filter(t => (quantities[t.id] ?? 0) > 0).map(t => (
                    <div key={t.id} className="flex justify-between text-sm">
                      <span className="text-[var(--color-text-muted)]">{t.name} ×{quantities[t.id]}</span>
                      <span className="font-medium">{formatCurrency(t.price * (quantities[t.id] ?? 0))}</span>
                    </div>
                  ))}
                  <div className="border-t border-[var(--color-border)] pt-3 flex justify-between font-black">
                    <span>Total</span>
                    <span className="text-[var(--color-primary)]">{formatCurrency(totalPrice)}</span>
                  </div>
                </div>
              )}

              <Button
                variant="primary"
                className="w-full"
                disabled={totalTickets === 0}
                onClick={handleCheckout}
              >
                <ShoppingCart className="w-4 h-4 mr-2" />
                {totalTickets === 0 ? "Select Tickets" : `Checkout — ${formatCurrency(totalPrice)}`}
              </Button>

              <div className="mt-4 flex items-start gap-2 text-xs text-[var(--color-text-muted)] bg-[var(--color-surface-2)] rounded-xl p-3">
                <AlertCircle className="w-3.5 h-3.5 mt-0.5 flex-shrink-0 text-amber-400" />
                You have 10 minutes to complete payment after checkout.
              </div>
            </Card>
          </motion.div>
        </div>
      </div>
    </motion.div>
  );
}
