"use client";
/**
 * Admin Create Event Page — ported from frontend/src/pages/admin/AdminEventCreatePage.tsx
 * All features: media upload, gallery, ticket tiers, payment toggles, organizer/category fetch
 */
import { useState, useEffect, useRef } from "react";
import { useRouter } from "next/navigation";
import { Plus, Trash2, ArrowLeft, Calendar, MapPin, Ticket, CreditCard, Image as ImageIcon, Radio } from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";
import { eventDraftSchema, ticketTierSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

interface Category { id: string; name: string; slug: string }
interface Organizer { id: string; name: string; email: string; is_active: boolean }
interface TicketTier {
  name: string; description: string; price: string;
  quantity: string; maxPerOrder: number; imageUrl: string;
  // Assigned seating (optional). seatingType: "general_admission" (default) | "assigned".
  seatingType?: string; sectionLabel?: string; rowCount?: string; seatsPerRow?: string; flatCount?: string;
}

const iS: React.CSSProperties = {
  background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9",
};
const iC = "w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none transition-colors focus:border-amber-500";
const lC = "block text-sm font-medium mb-1.5 text-slate-300";
const sC: React.CSSProperties = {
  background: "#141e35", border: "1px solid rgba(255,255,255,0.07)",
  borderRadius: 16, padding: 24, marginBottom: 0,
};

function getDateTime(daysFromNow: number, hour = 20) {
  const d = new Date();
  d.setDate(d.getDate() + daysFromNow);
  d.setHours(hour, 0, 0, 0);
  return d.toISOString().slice(0, 16);
}

export default function AdminEventCreatePage() {
  const router = useRouter();
  const [categories, setCategories] = useState<Category[]>([]);
  const [organizers, setOrganizers] = useState<Organizer[]>([]);
  const [selectedOrganizerId, setSelectedOrganizerId] = useState("");
  const [loadingCats, setLoadingCats] = useState(true);
  const [loadingOrgs, setLoadingOrgs] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState("");
  // Stable for retries after an ambiguous HTTP ACK. Neither the client nor
  // the API may silently generate a second Event for the same form action.
  const createKeyRef = useRef<string | null>(null);
  const createNonceRef = useRef<string | null>(null);
  const [pendingOperationId, setPendingOperationId] = useState<string | null>(null);
  const [recoverableRequest, setRecoverableRequest] = useState(false);

  const [eventData, setEventData] = useState({
    title: "", description: "", category: "",
    startDate: getDateTime(30), endDate: getDateTime(31, 0),
    venueName: "", venueAddress: "", venueCity: "", venueState: "", venueCountry: "Nigeria", venueCapacity: "",
    eventImageUrl: "", galleryImages: [] as string[], promoVideoUrl: "",
    ticketTiers: [{ name: "", description: "", price: "", quantity: "", maxPerOrder: 10, imageUrl: "", seatingType: "general_admission" }] as TicketTier[],
    seatingChartUrl: "",
    enableMomo: true, enablePaystack: true,
    hasLivestream: false, livestreamUrl: "",
    momoDiscountEnabled: false, momoDiscountPercent: "",
  });

  useEffect(() => {
    const pending = window.sessionStorage.getItem("uduxpass_admin_pending_event_creation");
    if (pending) setPendingOperationId(pending);
    setRecoverableRequest(Boolean(window.sessionStorage.getItem("uduxpass_pending_event_request")));
    adminFetch("/api/v1/categories").then(r => r.json()).then(d => {
      if (d.success && d.data) setCategories(d.data);
    }).catch(console.error).finally(() => setLoadingCats(false));
    adminFetch("/api/v1/admin/organizers")
      .then(r => r.json()).then(d => {
        if (d.success && d.data?.length > 0) {
          setOrganizers(d.data);
          setSelectedOrganizerId(d.data[0].id);
        }
      }).catch(console.error).finally(() => setLoadingOrgs(false));
  }, []);

  const setField = (field: string, value: string | number | boolean) => {
    setEventData(prev => {
      const u = { ...prev, [field]: value };
      if (field === "startDate") {
        try {
          const s = new Date(value as string);
          s.setDate(s.getDate() + 1);
          s.setHours(0, 0, 0, 0);
          u.endDate = s.toISOString().slice(0, 16);
        } catch {}
      }
      return u;
    });
  };

  const addTier = () => setEventData(p => ({
    ...p,
    ticketTiers: [...p.ticketTiers, { name: "", description: "", price: "", quantity: "", maxPerOrder: 10, imageUrl: "", seatingType: "general_admission" }],
  }));

  const removeTier = (i: number) => {
    if (eventData.ticketTiers.length > 1)
      setEventData(p => ({ ...p, ticketTiers: p.ticketTiers.filter((_, j) => j !== i) }));
  };

  const setTier = (i: number, f: string, v: string | number) =>
    setEventData(p => ({ ...p, ticketTiers: p.ticketTiers.map((t, j) => j === i ? { ...t, [f]: v } : t) }));

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitError("");
    const eventValidation = eventDraftSchema.safeParse({
      name: eventData.title, description: eventData.description, eventDate: eventData.startDate,
      eventEndDate: eventData.endDate, venueName: eventData.venueName,
      venueAddress: eventData.venueAddress || eventData.venueName, venueCity: eventData.venueCity,
      venueState: eventData.venueState, venueCountry: eventData.venueCountry,
      venueCapacity: eventData.venueCapacity, eventImageUrl: eventData.eventImageUrl,
      promoVideoUrl: eventData.promoVideoUrl,
    });
    const eventError = firstValidationError(eventValidation);
    if (eventError) { setSubmitError(eventError); return; }
    if (!eventData.category) { setSubmitError("Please select a category"); return; }
    if (!selectedOrganizerId) { setSubmitError("No organizer available — create one first."); return; }
    const parsedTiers = eventData.ticketTiers.map(t => ticketTierSchema.safeParse(t));
    const tierError = parsedTiers.find(result => !result.success);
    if (tierError) { setSubmitError(firstValidationError(tierError) || "Ticket tier is invalid"); return; }
    const validTiers = eventData.ticketTiers;
    setSubmitting(true);
    try {
      const body: Record<string, unknown> = {
        organizer_id: selectedOrganizerId,
        name: eventData.title,
        slug: eventData.title.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "") +
          "-" + (createNonceRef.current ??= Date.now().toString(36)),
        description: eventData.description || undefined,
        event_date: new Date(eventData.startDate).toISOString(),
        // Was captured in form state but never actually sent — silently discarded
        // on every submit until now.
        event_end_date: eventData.endDate ? new Date(eventData.endDate).toISOString() : undefined,
        venue_name: eventData.venueName,
        venue_address: eventData.venueAddress || eventData.venueName,
        venue_city: eventData.venueCity,
        venue_state: eventData.venueState || undefined,
        venue_country: eventData.venueCountry || "Nigeria",
        venue_capacity: parseInt(eventData.venueCapacity) || undefined,
        ticket_tiers: validTiers.map((t, i) => {
          const tier: Record<string, unknown> = {
            name: t.name.trim(), price: parseFloat(t.price), quota: parseInt(t.quantity) || 100,
            max_per_order: t.maxPerOrder || 10, description: t.description || undefined,
            sort_order: i + 1, image_url: t.imageUrl || undefined,
          };
          // Assigned seating: send the layout so the backend generates seats and derives
          // the quota from the seat count. GA tiers omit this entirely (unchanged).
          if (t.seatingType === "assigned") {
            tier.seating_type = "assigned";
            const flat = parseInt(t.flatCount || "") || 0;
            tier.seat_layout = flat > 0
              ? { section_label: t.sectionLabel || t.name.trim(), flat_count: flat }
              : {
                  section_label: t.sectionLabel || t.name.trim(),
                  row_count: parseInt(t.rowCount || "") || 0,
                  seats_per_row: parseInt(t.seatsPerRow || "") || 0,
                };
          }
          return tier;
        }),
        enable_momo: eventData.enableMomo,
        enable_paystack: eventData.enablePaystack,
        has_livestream: eventData.hasLivestream,
        momo_discount_enabled: eventData.momoDiscountEnabled,
        momo_discount_percent: eventData.momoDiscountEnabled ? (parseFloat(eventData.momoDiscountPercent) || 0) : 0,
      };
      if (eventData.eventImageUrl) body.event_image_url = eventData.eventImageUrl;
      if (eventData.promoVideoUrl) body.promo_video_url = eventData.promoVideoUrl;
      if (eventData.galleryImages.length) body.gallery_images = eventData.galleryImages;
      if (eventData.hasLivestream && eventData.livestreamUrl) body.livestream_url = eventData.livestreamUrl;
      if (eventData.seatingChartUrl) body.seating_chart_url = eventData.seatingChartUrl;

      const assigned = validTiers.some(t => t.seatingType === "assigned");
      const serializedBody = JSON.stringify(body);
      if (assigned) {
        const saved = window.sessionStorage.getItem("uduxpass_pending_event_request");
        if (saved) {
          try {
            const previous = JSON.parse(saved) as { key: string; payload: string };
            if (previous.payload !== serializedBody) {
              setSubmitError("Another assigned-seat Event request is unresolved. Recover its status before submitting a changed Event.");
              return;
            }
            createKeyRef.current = previous.key;
          } catch {
            setSubmitError("A previous Event request is corrupted in this session. Ask an administrator to verify it before resubmitting.");
            return;
          }
        }
        if (!createKeyRef.current) {
          if (!window.crypto?.randomUUID) {
            setSubmitError("Secure browser identity unavailable. Assigned-seat creation cannot be submitted safely.");
            return;
          }
          createKeyRef.current = window.crypto.randomUUID();
        }
        // Persist *before* POST so a lost acknowledgement and browser reload
        // can recover the same key and exact payload without duplicating seats.
        window.sessionStorage.setItem("uduxpass_pending_event_request",
          JSON.stringify({ key: createKeyRef.current, payload: serializedBody }));
        setRecoverableRequest(true);
      }
      const res = await adminFetch("/api/v1/admin/events", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          ...(assigned ? { "Idempotency-Key": createKeyRef.current! } : {}),
        },
        body: serializedBody,
      });
      const result = await res.json().catch(() => ({}));
      if (res.status === 202 && result.success && typeof result.data?.operation?.id === "string") {
        const id = result.data.operation.id as string;
        window.sessionStorage.setItem("uduxpass_admin_pending_event_creation", id);
        setPendingOperationId(id);
        router.push(`/admin/events/creation-operations/${id}`);
      } else if (res.status === 201 && result.success) {
        router.push("/admin/events");
      } else {
        if (assigned && res.status === 400) {
          // An authoritative validation error never enqueued an operation.
          window.sessionStorage.removeItem("uduxpass_pending_event_request");
          createKeyRef.current = null;
          setRecoverableRequest(false);
        }
        setSubmitError(result.message || result.error ||
          "Event creation was not confirmed. Retry this unchanged request to recover the same operation.");
      }
    } catch {
      setSubmitError("Network acknowledgement unavailable. Retrying this form will use the same Event idempotency key.");
    } finally {
      setSubmitting(false);
    }
  };

  // Lookup uses the actor+key source, not the Event slug. This handles the
  // worst case: an HTTP202 acknowledgement was lost before the client learned
  // the generated operation ID. No fresh key or Event identity is invented.
  const recoverSubmittedEvent = async () => {
    const raw = window.sessionStorage.getItem("uduxpass_pending_event_request");
    if (!raw) return;
    setSubmitError("");
    try {
      const stored = JSON.parse(raw) as { key: string; payload: string };
      if (!stored.key || !stored.payload) throw new Error("Stored request is incomplete.");
      const lookup = await adminFetch(
        `/api/v1/admin/events/creation-operations/by-key/${encodeURIComponent(stored.key)}`);
      if (lookup.ok) {
        const response = await lookup.json();
        const id = response.data?.id;
        if (typeof id !== "string") throw new Error("Stored operation identity is unavailable.");
        window.sessionStorage.setItem("uduxpass_admin_pending_event_creation", id);
        router.push(`/admin/events/creation-operations/${id}`);
        return;
      }
      if (lookup.status !== 404) throw new Error("The creation operation could not be verified.");
      if (!window.confirm(
        "No existing operation was found under the current Admin. Re-submit the exact saved request using its original idempotency key?"
      )) return;
      const retry = await adminFetch("/api/v1/admin/events", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Idempotency-Key": stored.key },
        body: stored.payload,
      });
      const response = await retry.json().catch(() => ({}));
      if (retry.status !== 202 || typeof response.data?.operation?.id !== "string") {
        throw new Error(response.message || response.error || "Creation acknowledgement remains unconfirmed.");
      }
      const id = response.data.operation.id as string;
      window.sessionStorage.setItem("uduxpass_admin_pending_event_creation", id);
      router.push(`/admin/events/creation-operations/${id}`);
    } catch {
      setSubmitError("Previous creation cannot be verified. Preserve this browser session and contact an authorised administrator.");
    }
  };

  const amberAccent = "#F59E0B";
  const surfaceBorder: React.CSSProperties = { ...sC };

  return (
    <div className="max-w-4xl mx-auto space-y-6">
      {/* Header */}
      <div>
        <button onClick={() => router.push("/admin/events")} className="flex items-center gap-2 text-sm mb-4 transition-colors"
          style={{ color: "#64748b" }}>
          <ArrowLeft size={15} /> Back to Events
        </button>
        <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Create New Event</h1>
        <p className="text-sm mt-1" style={{ color: "#64748b" }}>Set up your event with media, venue details, and ticket tiers</p>
        {pendingOperationId && (
          <button type="button" onClick={() => router.push(`/admin/events/creation-operations/${pendingOperationId}`)}
            className="mt-3 text-sm underline text-amber-300">
            View your previously submitted Event creation
          </button>
        )}
        {recoverableRequest && (
          <button type="button" onClick={() => void recoverSubmittedEvent()}
            className="mt-3 ml-4 text-sm underline text-amber-300">
            Recover an unconfirmed Event submission
          </button>
        )}
      </div>

      <form onSubmit={handleSubmit} className="space-y-6">
        {/* Event Details */}
        <div style={surfaceBorder}>
          <div className="flex items-center gap-2 mb-5">
            <Calendar size={18} style={{ color: amberAccent }} />
            <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>Event Details</h2>
          </div>
          <div className="space-y-4">
            <div>
              <label className={lC}>Event Title *</label>
              <input type="text" className={iC} style={iS} placeholder="e.g. Wizkid Live in Lagos" value={eventData.title}
                onChange={e => setField("title", e.target.value)} required />
            </div>
            <div className="grid grid-cols-2 gap-4">
              <div>
                <label className={lC}>Category *</label>
                {loadingCats ? (
                  <div className="h-10 rounded-xl animate-pulse" style={{ background: "rgba(255,255,255,0.05)" }} />
                ) : (
                  <select className={iC} style={iS} value={eventData.category}
                    onChange={e => setField("category", e.target.value)} required>
                    <option value="">Select category</option>
                    {/* Categories come from the admin-managed categories table (GET /v1/categories).
                        No hardcoded fallback — that produced duplicates and let admins pick
                        categories that don't exist in the database. */}
                    {categories.map(c => <option key={c.id} value={c.name}>{c.name}</option>)}
                  </select>
                )}
              </div>
              <div>
                <label className={lC}>Organizer *</label>
                {loadingOrgs ? (
                  <div className="h-10 rounded-xl animate-pulse" style={{ background: "rgba(255,255,255,0.05)" }} />
                ) : organizers.length > 0 ? (
                  <select className={iC} style={iS} value={selectedOrganizerId}
                    onChange={e => setSelectedOrganizerId(e.target.value)} required>
                    {organizers.map(o => <option key={o.id} value={o.id}>{o.name}</option>)}
                  </select>
                ) : (
                  <div className="rounded-xl px-3 py-2.5 text-sm border" style={{ ...iS, color: "#f87171" }}>
                    No organizers — create one first
                  </div>
                )}
              </div>
            </div>
            <div>
              <label className={lC}>Description</label>
              <textarea className={iC} style={iS} rows={4} placeholder="Describe the event..." value={eventData.description}
                onChange={e => setField("description", e.target.value)} />
            </div>
            <div className="grid grid-cols-2 gap-4">
              <div>
                <label className={lC}>Start Date &amp; Time *</label>
                <input type="datetime-local" className={iC} style={iS} value={eventData.startDate}
                  onChange={e => setField("startDate", e.target.value)} required />
              </div>
              <div>
                <label className={lC}>End Date &amp; Time</label>
                <input type="datetime-local" className={iC} style={iS} value={eventData.endDate}
                  onChange={e => setField("endDate", e.target.value)} />
              </div>
            </div>
          </div>
        </div>

        {/* Media */}
        <div style={surfaceBorder}>
          <div className="flex items-center gap-2 mb-5">
            <ImageIcon size={18} style={{ color: amberAccent }} />
            <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>Event Media</h2>
          </div>
          <div className="space-y-4">
            <div>
              <label className={lC}>Hero / Banner Image URL</label>
              <input type="url" className={iC} style={iS}
                placeholder="https://storage.googleapis.com/bucket/event-banner.jpg"
                value={eventData.eventImageUrl} onChange={e => setField("eventImageUrl", e.target.value)} />
              <p className="text-xs mt-1" style={{ color: "#475569" }}>Recommended: 1920×1080px (16:9)</p>
            </div>
            <div>
              <label className={lC}>Promo Video URL</label>
              <input type="url" className={iC} style={iS}
                placeholder="https://youtube.com/watch?v=... or direct MP4 URL"
                value={eventData.promoVideoUrl} onChange={e => setField("promoVideoUrl", e.target.value)} />
            </div>
          </div>
        </div>

        {/* Venue */}
        <div style={surfaceBorder}>
          <div className="flex items-center gap-2 mb-5">
            <MapPin size={18} style={{ color: amberAccent }} />
            <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>Venue Details</h2>
          </div>
          <div className="space-y-4">
            <div className="grid grid-cols-2 gap-4">
              <div>
                <label className={lC}>Venue Name *</label>
                <input type="text" className={iC} style={iS} placeholder="e.g. Eko Atlantic City"
                  value={eventData.venueName} onChange={e => setField("venueName", e.target.value)} required />
              </div>
              <div>
                <label className={lC}>Capacity</label>
                <input type="number" className={iC} style={iS} placeholder="e.g. 50000"
                  value={eventData.venueCapacity} onChange={e => setField("venueCapacity", e.target.value)} />
              </div>
            </div>
            <div>
              <label className={lC}>Street Address</label>
              <input type="text" className={iC} style={iS} value={eventData.venueAddress}
                onChange={e => setField("venueAddress", e.target.value)} />
            </div>
            <div className="grid grid-cols-3 gap-4">
              <div>
                <label className={lC}>City *</label>
                <input type="text" className={iC} style={iS} placeholder="Lagos"
                  value={eventData.venueCity} onChange={e => setField("venueCity", e.target.value)} required />
              </div>
              <div>
                <label className={lC}>State</label>
                <input type="text" className={iC} style={iS} placeholder="Lagos"
                  value={eventData.venueState} onChange={e => setField("venueState", e.target.value)} />
              </div>
              <div>
                <label className={lC}>Country</label>
                <input type="text" className={iC} style={iS} value={eventData.venueCountry}
                  onChange={e => setField("venueCountry", e.target.value)} />
              </div>
            </div>
          </div>
        </div>

        {/* Ticket Tiers */}
        <div style={surfaceBorder}>
          <div className="flex items-center justify-between mb-5">
            <div className="flex items-center gap-2">
              <Ticket size={18} style={{ color: amberAccent }} />
              <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>Ticket Tiers</h2>
            </div>
            <button type="button" onClick={addTier}
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-xl text-xs font-semibold"
              style={{ background: "rgba(245,158,11,0.15)", color: amberAccent }}>
              <Plus size={13} /> Add Tier
            </button>
          </div>
          <div className="space-y-4">
            {eventData.ticketTiers.map((tier, i) => (
              <div key={i} className="rounded-xl p-4 space-y-4" style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(255,255,255,0.07)" }}>
                <div className="flex items-center justify-between">
                  <span className="text-sm font-semibold" style={{ color: amberAccent }}>Tier {i + 1}</span>
                  {eventData.ticketTiers.length > 1 && (
                    <button type="button" onClick={() => removeTier(i)} style={{ color: "#f87171" }}>
                      <Trash2 size={14} />
                    </button>
                  )}
                </div>
                <div className="grid grid-cols-2 gap-4">
                  <div>
                    <label className={lC}>Tier Name *</label>
                    <input type="text" className={iC} style={iS} placeholder="e.g. VIP Diamond"
                      value={tier.name} onChange={e => setTier(i, "name", e.target.value)} />
                  </div>
                  <div>
                    <label className={lC}>Price (₦) *</label>
                    <input type="number" className={iC} style={iS} placeholder="e.g. 75000"
                      value={tier.price} onChange={e => setTier(i, "price", e.target.value)} />
                  </div>
                </div>
                <div>
                  <label className={lC}>Description</label>
                  <textarea className={iC} style={iS} rows={2} placeholder="What's included..."
                    value={tier.description} onChange={e => setTier(i, "description", e.target.value)} />
                </div>
                <div className="grid grid-cols-3 gap-4">
                  <div>
                    <label className={lC}>Quantity</label>
                    <input type="number" className={iC} style={iS} placeholder="100"
                      value={tier.quantity} onChange={e => setTier(i, "quantity", e.target.value)} />
                  </div>
                  <div>
                    <label className={lC}>Max Per Order</label>
                    <input type="number" className={iC} style={iS} placeholder="10"
                      value={tier.maxPerOrder} onChange={e => setTier(i, "maxPerOrder", parseInt(e.target.value) || 10)} />
                  </div>
                  <div>
                    <label className={lC}>Artwork URL</label>
                    <input type="url" className={iC} style={iS} placeholder="https://..."
                      value={tier.imageUrl} onChange={e => setTier(i, "imageUrl", e.target.value)} />
                  </div>
                </div>

                {/* Seating type */}
                <div>
                  <label className={lC}>Seating</label>
                  <select className={iC} style={iS}
                    value={tier.seatingType || "general_admission"}
                    onChange={e => setTier(i, "seatingType", e.target.value)}>
                    <option value="general_admission">General Admission (no seats)</option>
                    <option value="assigned">Assigned Seating (auto-allocated)</option>
                  </select>
                </div>

                {/* Assigned-seating layout — quota is derived from the seats generated here */}
                {tier.seatingType === "assigned" && (
                  <div className="rounded-xl p-3 space-y-3" style={{ background: "rgba(245,158,11,0.06)", border: "1px solid rgba(245,158,11,0.2)" }}>
                    <p className="text-xs" style={{ color: "#fbbf24" }}>
                      Define the seat block. The tier quantity is set automatically from the number of seats.
                      Use rows × seats, or a flat count for an unrowed block.
                    </p>
                    <div className="grid grid-cols-2 gap-4">
                      <div>
                        <label className={lC}>Section label</label>
                        <input type="text" className={iC} style={iS} placeholder={tier.name || "e.g. VIP"}
                          value={tier.sectionLabel || ""} onChange={e => setTier(i, "sectionLabel", e.target.value)} />
                      </div>
                      <div>
                        <label className={lC}>Flat count (optional)</label>
                        <input type="number" className={iC} style={iS} placeholder="e.g. 200"
                          value={tier.flatCount || ""} onChange={e => setTier(i, "flatCount", e.target.value)} />
                      </div>
                      <div>
                        <label className={lC}>Rows</label>
                        <input type="number" className={iC} style={iS} placeholder="e.g. 10"
                          value={tier.rowCount || ""} onChange={e => setTier(i, "rowCount", e.target.value)} />
                      </div>
                      <div>
                        <label className={lC}>Seats per row</label>
                        <input type="number" className={iC} style={iS} placeholder="e.g. 20"
                          value={tier.seatsPerRow || ""} onChange={e => setTier(i, "seatsPerRow", e.target.value)} />
                      </div>
                    </div>
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>

        {/* Payment Methods */}
        <div style={surfaceBorder}>
          <div className="flex items-center gap-2 mb-5">
            <CreditCard size={18} style={{ color: amberAccent }} />
            <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>Payment Methods</h2>
          </div>
          <div className="space-y-3">
            {(["enableMomo", "enablePaystack"] as const).map(field => {
              const label = field === "enableMomo" ? "MoMo PSB Payment" : "Paystack Payment";
              const desc = field === "enableMomo" ? "Enable mobile money payments via MoMo PSB" : "Enable card and bank payments via Paystack";
              const checked = eventData[field];
              return (
                <div key={field} className="flex items-center justify-between p-4 rounded-xl border"
                  style={{ borderColor: checked ? "rgba(245,158,11,0.3)" : "rgba(255,255,255,0.07)", background: checked ? "rgba(245,158,11,0.05)" : "rgba(255,255,255,0.02)" }}>
                  <div>
                    <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>{label}</p>
                    <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{desc}</p>
                  </div>
                  <label className="relative inline-flex items-center cursor-pointer">
                    <input type="checkbox" className="sr-only" checked={checked} onChange={e => setField(field, e.target.checked)} />
                    <div className="w-11 h-6 rounded-full relative transition-colors"
                      style={{ background: checked ? amberAccent : "rgba(255,255,255,0.1)" }}>
                      <div className="absolute top-0.5 left-0.5 w-5 h-5 rounded-full transition-transform"
                        style={{ background: "#fff", transform: checked ? "translateX(20px)" : "translateX(0)" }} />
                    </div>
                  </label>
                </div>
              );
            })}
          </div>
        </div>

        {/* Livestream */}
        <div style={surfaceBorder}>
          <div className="flex items-center gap-2 mb-5">
            <Radio size={18} style={{ color: amberAccent }} />
            <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>Livestream</h2>
          </div>
          <div className="space-y-3">
            <div className="flex items-center justify-between p-4 rounded-xl border"
              style={{ borderColor: eventData.hasLivestream ? "rgba(245,158,11,0.3)" : "rgba(255,255,255,0.07)", background: eventData.hasLivestream ? "rgba(245,158,11,0.05)" : "rgba(255,255,255,0.02)" }}>
              <div>
                <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>This event has a livestream</p>
                <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>Show a &quot;Livestream&quot; badge on the event card and a watch-online CTA on uduXConcerts</p>
              </div>
              <label className="relative inline-flex items-center cursor-pointer">
                <input type="checkbox" className="sr-only" checked={eventData.hasLivestream} onChange={e => setField("hasLivestream", e.target.checked)} />
                <div className="w-11 h-6 rounded-full relative transition-colors"
                  style={{ background: eventData.hasLivestream ? amberAccent : "rgba(255,255,255,0.1)" }}>
                  <div className="absolute top-0.5 left-0.5 w-5 h-5 rounded-full transition-transform"
                    style={{ background: "#fff", transform: eventData.hasLivestream ? "translateX(20px)" : "translateX(0)" }} />
                </div>
              </label>
            </div>
            {eventData.hasLivestream && (
              <div>
                <label className={lC}>Livestream URL (uduXConcerts.com)</label>
                <input type="url" className={iC} style={iS} placeholder="https://uduxconcerts.com/watch/your-event"
                  value={eventData.livestreamUrl} onChange={e => setField("livestreamUrl", e.target.value)} />
              </div>
            )}
            <div>
              <label className={lC}>Seating chart image URL (optional)</label>
              <input type="url" className={iC} style={iS} placeholder="https://… venue seating map (shown to buyers for orientation)"
                value={eventData.seatingChartUrl} onChange={e => setField("seatingChartUrl", e.target.value)} />
            </div>
          </div>
        </div>

        {/* MoMo Discount */}
        <div style={surfaceBorder}>
          <div className="flex items-center gap-2 mb-5">
            <CreditCard size={18} style={{ color: amberAccent }} />
            <h2 className="text-base font-semibold" style={{ color: "#f1f5f9" }}>MoMo Discount</h2>
          </div>
          <div className="space-y-3">
            <div className="flex items-center justify-between p-4 rounded-xl border"
              style={{ borderColor: eventData.momoDiscountEnabled ? "rgba(245,158,11,0.3)" : "rgba(255,255,255,0.07)", background: eventData.momoDiscountEnabled ? "rgba(245,158,11,0.05)" : "rgba(255,255,255,0.02)" }}>
              <div>
                <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>Offer a MoMo discount</p>
                <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>A percentage off the total for buyers who pay with MTN MoMo (only applied if their number has an active MoMo wallet)</p>
              </div>
              <label className="relative inline-flex items-center cursor-pointer">
                <input type="checkbox" className="sr-only" checked={eventData.momoDiscountEnabled} onChange={e => setField("momoDiscountEnabled", e.target.checked)} />
                <div className="w-11 h-6 rounded-full relative transition-colors"
                  style={{ background: eventData.momoDiscountEnabled ? amberAccent : "rgba(255,255,255,0.1)" }}>
                  <div className="absolute top-0.5 left-0.5 w-5 h-5 rounded-full transition-transform"
                    style={{ background: "#fff", transform: eventData.momoDiscountEnabled ? "translateX(20px)" : "translateX(0)" }} />
                </div>
              </label>
            </div>
            {eventData.momoDiscountEnabled && (
              <div>
                <label className={lC}>Discount percentage</label>
                <input type="number" min="0" max="100" step="0.5" className={iC} style={iS} placeholder="e.g. 5"
                  value={eventData.momoDiscountPercent} onChange={e => setField("momoDiscountPercent", e.target.value)} />
              </div>
            )}
          </div>
        </div>

        {submitError && (
          <div className="p-4 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171", border: "1px solid rgba(239,68,68,0.2)" }}>
            {submitError}
          </div>
        )}

        <div className="flex justify-end gap-3 pb-8">
          <button type="button" onClick={() => router.push("/admin/events")}
            className="px-6 py-2.5 rounded-xl text-sm font-medium border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#64748b", background: "transparent" }}>
            Cancel
          </button>
          <button type="submit" disabled={submitting}
            className="px-8 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
            style={{ background: amberAccent, color: "#0f1729" }}>
            {submitting ? "Creating..." : "Create Event"}
          </button>
        </div>
      </form>
    </div>
  );
}
