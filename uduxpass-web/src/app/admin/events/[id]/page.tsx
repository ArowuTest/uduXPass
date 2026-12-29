"use client";
/**
 * Admin Event Detail Page — ported from frontend/src/pages/admin/AdminEventDetailPage.tsx
 * All features: stats cards, tabs (overview, payments, tickets, settings), publish, save payment settings
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect, useCallback } from "react";
import { useRouter, useParams } from "next/navigation";
import { ArrowLeft, Calendar, MapPin, Users, DollarSign, Globe, Save } from "lucide-react";
import { toast } from "sonner";
import { adminFetch } from "@/lib/adminFetch";
import { adminEventUpdateSchema, discountSchema, livestreamSchema, ticketTierSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

interface Event {
  id: string; name: string; description: string; startDate: string;
  venue: { name: string; city: string; address: string };
  status: string; ticketsSold: number; revenue: number; capacity: number;
  ticketTiers: { name: string; price: number; quantity: number; sold: number }[];
}

// FE-014: raw API tier shape (before mapping to local Event.ticketTiers)
interface RawTier { name: string; price: number; quota?: number; available?: number; sold?: number; }

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 20 };
const inpC = "w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none";
const inpS: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const lbl = "block text-xs font-medium mb-1.5 text-slate-300";

function Toggle({ label, desc, checked, onChange }: { label: string; desc: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="flex items-center justify-between py-3 border-b" style={{ borderColor: "rgba(255,255,255,0.06)" }}>
      <div>
        <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>{label}</p>
        <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{desc}</p>
      </div>
      <label className="relative inline-flex items-center cursor-pointer">
        <input type="checkbox" className="sr-only" checked={checked} onChange={e => onChange(e.target.checked)} />
        <div className="w-11 h-6 rounded-full relative transition-colors" style={{ background: checked ? "#F59E0B" : "rgba(255,255,255,0.1)" }}>
          <div className="absolute top-0.5 left-0.5 w-5 h-5 rounded-full transition-transform"
            style={{ background: "#fff", transform: checked ? "translateX(20px)" : "translateX(0)" }} />
        </div>
      </label>
    </div>
  );
}

export default function AdminEventDetailPage() {
  const access = useStaffAccess();
  const router = useRouter();
  const params = useParams();
  const id = params?.id as string;
  const [event, setEvent] = useState<Event | null>(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [publishing, setPublishing] = useState(false);
  const [tab, setTab] = useState("overview");
  const [paySettings, setPaySettings] = useState({ mobileMoney: true, paystackEnabled: true });
  const [livestream, setLivestream] = useState({ hasLivestream: false, livestreamUrl: "" });
  const [savingLivestream, setSavingLivestream] = useState(false);
  const [momoDiscount, setMomoDiscount] = useState({ enabled: false, percent: "" });
  const [savingMomoDiscount, setSavingMomoDiscount] = useState(false);
  // Editable core event details (the overview tab was previously read-only).
  const [details, setDetails] = useState({
    name: "", description: "", eventDate: "", eventEndDate: "", venueName: "", venueCity: "", venueAddress: "",
    capacity: "", categoryId: "", imageUrl: "", promoVideoUrl: "",
  });
  const [savingDetails, setSavingDetails] = useState(false);
  const [categories, setCategories] = useState<{ id: string; name: string }[]>([]);
  // Ticket-tier management (the Tickets tab was previously read-only).
  const [tiers, setTiers] = useState<{ id: string; name: string; price: number; quota?: number; available?: number; sold?: number; sale_status?: string }[]>([]);
  const [newTier, setNewTier] = useState({ name: "", price: "", quota: "", maxPerOrder: "" });
  const [tierBusy, setTierBusy] = useState(false);
  const [editingTierId, setEditingTierId] = useState<string | null>(null);
  const [editTier, setEditTier] = useState({ name: "", price: "", quota: "", maxPerOrder: "" });

  // Categories for the dropdown (admin-managed table).
  useEffect(() => {
    adminFetch("/api/v1/categories")
      .then(r => r.json())
      .then(d => setCategories((d?.data || []).map((c: { id: string; name: string }) => ({ id: c.id, name: c.name }))))
      .catch(() => undefined);
  }, []);

  // Converts an ISO timestamp to the value a <input type="datetime-local"> expects.
  const toLocalInput = (iso?: string) => {
    if (!iso) return "";
    const d = new Date(iso);
    const pad = (n: number) => String(n).padStart(2, "0");
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
  };

  // Loads the event + its tiers. Reusable so tier add/delete can refresh in place.
  const loadEvent = useCallback(() => {
    if (!id) return;
    // Admin GET /api/v1/admin/events/:id returns { success, data: EventWithTiers }
    // — EventInfo fields flat, plus ticket_tiers[] and stats at the top level.
    adminFetch(`/api/v1/admin/events/${id}`)
      .then(r => r.json()).then(d => {
        const raw = d?.data || null;
        const rawTiers = raw?.ticket_tiers || [];
        const stats = raw?.stats || null;
        if (raw) {
          setEvent({
            id: raw.id, name: raw.name, description: raw.description || "",
            startDate: raw.event_date,
            venue: { name: raw.venue_name || "", city: raw.venue_city || "", address: raw.venue_address || "" },
            status: raw.status,
            ticketsSold: stats?.sold_tickets || raw.tickets_sold || 0,
            revenue: stats?.confirmed_revenue || raw.revenue || 0,
            capacity: raw.venue_capacity || raw.capacity || 0,
            ticketTiers: (rawTiers || []).map((t: RawTier) => ({
              name: t.name, price: t.price, quantity: t.quota || t.available || 0, sold: t.sold || 0,
            })),
          });
          setTiers(rawTiers);
          setLivestream({ hasLivestream: !!raw.has_livestream, livestreamUrl: raw.livestream_url || "" });
          setMomoDiscount({
            enabled: !!raw.momo_discount_enabled,
            percent: raw.momo_discount_percent ? String(raw.momo_discount_percent) : "",
          });
          // Reflect the event's real, persisted payment-method flags (was hardcoded).
          setPaySettings({
            mobileMoney: raw.enable_momo !== false,
            paystackEnabled: raw.enable_paystack !== false,
          });
          setDetails({
            name: raw.name || "",
            description: raw.description || "",
            eventDate: toLocalInput(raw.event_date),
            eventEndDate: toLocalInput(raw.event_end_date),
            venueName: raw.venue_name || "",
            venueCity: raw.venue_city || "",
            venueAddress: raw.venue_address || "",
            capacity: String(raw.venue_capacity ?? raw.capacity ?? ""),
            categoryId: raw.category_id || "",
            imageUrl: raw.event_image_url || "",
            promoVideoUrl: raw.promo_video_url || "",
          });
        }
      }).catch(console.error).finally(() => setLoading(false));
  }, [id]);

  useEffect(() => { loadEvent(); }, [loadEvent]);

  const handleAddTier = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!event) return;
    const parsed = ticketTierSchema.safeParse({ name: newTier.name, price: newTier.price, quantity: newTier.quota, maxPerOrder: newTier.maxPerOrder || 10 });
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setTierBusy(true);
    try {
      const body: Record<string, unknown> = {
        name: parsed.data!.name,
        price: parsed.data!.price,
        quota: parsed.data!.quantity,
      };
      if (newTier.maxPerOrder) body.max_per_order = parseInt(newTier.maxPerOrder, 10);
      const res = await adminFetch(`/api/v1/admin/events/${event.id}/ticket-tiers`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
      });
      if (res.ok) { toast.success("Ticket tier added"); setNewTier({ name: "", price: "", quota: "", maxPerOrder: "" }); loadEvent(); }
      else { const d = await res.json().catch(() => ({})); toast.error(d?.error || "Failed to add tier"); }
    } catch { toast.error("Failed to add tier"); }
    finally { setTierBusy(false); }
  };

  const startEditTier = (tier: { id: string; name: string; price: number; quota?: number; available?: number; sold?: number }) => {
    setEditingTierId(tier.id);
    // Prefer the raw quota; fall back to available+sold if the API only returned those.
    const quota = tier.quota ?? ((tier.available ?? 0) + (tier.sold ?? 0));
    setEditTier({ name: tier.name, price: String(tier.price ?? ""), quota: String(quota), maxPerOrder: "" });
  };

  const handleUpdateTier = async (tierId: string) => {
    if (!event) return;
    const parsed = ticketTierSchema.safeParse({ name: editTier.name, price: editTier.price, quantity: editTier.quota, maxPerOrder: editTier.maxPerOrder || 10 });
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setTierBusy(true);
    try {
      const body: Record<string, unknown> = {
        name: parsed.data!.name,
        price: parsed.data!.price,
        quota: parsed.data!.quantity,
      };
      if (editTier.maxPerOrder) body.max_per_order = parseInt(editTier.maxPerOrder, 10);
      const res = await adminFetch(`/api/v1/admin/events/${event.id}/ticket-tiers/${tierId}`, {
        method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
      });
      if (res.ok) { toast.success("Ticket tier updated"); setEditingTierId(null); loadEvent(); }
      else { const d = await res.json().catch(() => ({})); toast.error(d?.error || d?.message || "Failed to update tier"); }
    } catch { toast.error("Failed to update tier"); }
    finally { setTierBusy(false); }
  };

  const handleDeleteTier = async (tierId: string, sold: number) => {
    if (!event) return;
    const msg = sold > 0
      ? `This tier has ${sold} sold ticket(s), so it can't be permanently deleted — it will be deactivated (hidden from buyers) instead. Continue?`
      : "Delete this ticket tier? This can't be undone.";
    if (!window.confirm(msg)) return;
    try {
      const res = await adminFetch(`/api/v1/admin/events/${event.id}/ticket-tiers/${tierId}`, { method: "DELETE" });
      const d = await res.json().catch(() => ({}));
      if (res.ok) { toast.success(d?.message || "Ticket tier deleted"); loadEvent(); }
      else { toast.error(d?.error || "Failed to delete tier"); }
    } catch { toast.error("Failed to delete tier"); }
  };

  const handlePublish = async () => {
    if (!event) return;
    setPublishing(true);
    try {
      const res = await adminFetch(`/api/v1/admin/events/${event.id}/publish`, {
        method: "POST",
      });
      const result = await res.json().catch(() => ({}));
      if (res.ok && result.success === true) {
        await loadEvent();
        toast.success("Event published!");
      } else toast.error(result.error || result.message || "Event publication was rejected");
    } catch { toast.error("Failed to publish event"); }
    finally { setPublishing(false); }
  };

  const handleStartSale = async () => {
    if (!event) return;
    setPublishing(true);
    try {
      const res = await adminFetch(`/api/v1/admin/events/${event.id}/start-sale`, { method: "POST" });
      const result = await res.json().catch(() => ({}));
      if (res.ok && result.success === true) {
        await loadEvent();
        toast.success("Event is now marked on-sale.");
      } else toast.error(result.error || result.message || "Event is not eligible to start sales");
    } catch { toast.error("Failed to start ticket sales"); }
    finally { setPublishing(false); }
  };

  const handleSaveDetails = async () => {
    if (!event) return;
    const parsed = adminEventUpdateSchema.safeParse(details);
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    const data = parsed.data!;
    setSavingDetails(true);
    try {
      const body: Record<string, unknown> = {
        name: data.name,
        description: data.description,
        venue_name: data.venueName,
        venue_city: data.venueCity,
        venue_address: data.venueAddress,
        event_image_url: data.imageUrl,
        promo_video_url: data.promoVideoUrl,
      };
      if (details.eventDate) body.event_date = new Date(details.eventDate).toISOString();
      body.event_end_date = details.eventEndDate ? new Date(details.eventEndDate).toISOString() : null;
      if (details.capacity !== "") body.venue_capacity = parseInt(details.capacity, 10) || 0;
      if (details.categoryId) body.category_id = details.categoryId;
      const res = await adminFetch(`/api/v1/admin/events/${event.id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (res.ok) {
        toast.success("Event details saved");
        setEvent({ ...event, name: details.name, description: details.description });
      } else {
        toast.error("Failed to save details");
      }
    } catch { toast.error("Failed to save"); }
    finally { setSavingDetails(false); }
  };

  const handleSavePayment = async () => {
    if (!event) return;
    setSaving(true);
    try {
      await adminFetch(`/api/v1/admin/events/${event.id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enable_momo: paySettings.mobileMoney, enable_paystack: paySettings.paystackEnabled }),
      });
      toast.success("Payment settings saved!");
    } catch { toast.error("Failed to save"); }
    finally { setSaving(false); }
  };

  const handleSaveLivestream = async () => {
    if (!event) return;
    const parsed = livestreamSchema.safeParse(livestream);
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setSavingLivestream(true);
    try {
      await adminFetch(`/api/v1/admin/events/${event.id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          has_livestream: parsed.data!.hasLivestream,
          livestream_url: parsed.data!.hasLivestream ? parsed.data!.livestreamUrl : "",
        }),
      });
      toast.success("Livestream settings saved!");
    } catch { toast.error("Failed to save"); }
    finally { setSavingLivestream(false); }
  };

  const handleSaveMomoDiscount = async () => {
    if (!event) return;
    const parsed = discountSchema.safeParse({ enabled: momoDiscount.enabled, percent: momoDiscount.percent || 0 });
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setSavingMomoDiscount(true);
    try {
      await adminFetch(`/api/v1/admin/events/${event.id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          momo_discount_enabled: parsed.data!.enabled,
          momo_discount_percent: parsed.data!.enabled ? parsed.data!.percent : 0,
        }),
      });
      toast.success("MoMo discount settings saved!");
    } catch { toast.error("Failed to save"); }
    finally { setSavingMomoDiscount(false); }
  };

  const fmt = (n: number) => new Intl.NumberFormat().format(n || 0);
  const fmtMoney = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);
  const fmtDate = (s?: string) => s ? new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "long", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "TBD";

  if (loading) return (
    <div className="flex justify-center py-16">
      <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
    </div>
  );
  if (!event) return (
    <div className="text-center py-16">
      <p className="text-sm mb-4" style={{ color: "#64748b" }}>Event not found</p>
      <button onClick={() => router.push("/admin/events")} className="px-4 py-2 rounded-xl text-sm font-semibold" style={{ background: "#F59E0B", color: "#0f1729" }}>Back to Events</button>
    </div>
  );

  const TABS = access.has("event_edit") ? ["overview", "payments", "tickets", "settings"] : ["overview", "tickets"];

  return (
    <div className="max-w-5xl mx-auto space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <button onClick={() => router.push("/admin/events")} className="flex items-center gap-1.5 text-sm mb-3" style={{ color: "#64748b" }}>
            <ArrowLeft size={14} /> Back to Events
          </button>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>{event.name}</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Event management and configuration</p>
        </div>
        <div className="flex items-center gap-3">
          <span className="text-xs font-semibold px-3 py-1.5 rounded-full"
            style={{ background: event.status === "published" ? "rgba(16,185,129,0.15)" : "rgba(245,158,11,0.15)", color: event.status === "published" ? "#10b981" : "#F59E0B" }}>
            {event.status}
          </span>
          {event.status === "draft" && (
            (access.has("event_publish") && (<button onClick={handlePublish} disabled={publishing} className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-bold"
              style={{ background: "#10b981", color: "#fff" }}>
              <Globe size={14} />{publishing ? "Publishing..." : "Publish Event"}
            </button>))
          )}
          {(event.status === "published" || event.status === "sold_out") && (
            (access.has("event_publish") && (<button onClick={handleStartSale} disabled={publishing} className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-bold"
              style={{ background: "#10b981", color: "#fff" }}>
              <Globe size={14} />{publishing ? "Checking capacity..." : event.status === "sold_out" ? "Reopen Ticket Sales" : "Mark On Sale"}
            </button>))
          )}
        </div>
      </div>

      {/* Stats row */}
      <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
        {[
          { icon: Users, label: "Tickets Sold", value: `${fmt(event.ticketsSold)} / ${fmt(event.capacity)}`, color: "#3b82f6" },
          { icon: DollarSign, label: "Revenue", value: fmtMoney(event.revenue), color: "#10b981" },
          { icon: Calendar, label: "Event Date", value: fmtDate(event.startDate), color: "#a78bfa" },
          { icon: MapPin, label: "Venue", value: event.venue.name || "TBD", color: "#F59E0B" },
        ].map(s => (
          <div key={s.label} style={card}>
            <s.icon size={18} className="mb-2" style={{ color: s.color }} />
            <p className="text-sm font-bold truncate" style={{ color: "#f1f5f9" }}>{s.value}</p>
            <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      {/* Tabs */}
      <div className="flex gap-1 p-1 rounded-xl w-fit" style={{ background: "#141e35" }}>
        {TABS.map(t => (
          <button key={t} onClick={() => setTab(t)}
            className="px-4 py-2 rounded-lg text-sm font-medium capitalize transition-all"
            style={{
              background: tab === t ? "#F59E0B" : "transparent",
              color: tab === t ? "#0f1729" : "#64748b",
            }}>
            {t}
          </button>
        ))}
      </div>

      {/* Tab content */}
      {tab === "overview" && (
        <fieldset disabled={!access.has("event_edit")} style={card} className="space-y-4">
          <h3 className="font-semibold text-sm" style={{ color: "#f1f5f9" }}>Edit Event Details</h3>

          <div>
            <label className={lbl}>Event Name</label>
            <input className={inpC} style={inpS} value={details.name} onChange={e => setDetails(d => ({ ...d, name: e.target.value }))} />
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div>
              <label className={lbl}>Category</label>
              <select className={inpC} style={inpS} value={details.categoryId} onChange={e => setDetails(d => ({ ...d, categoryId: e.target.value }))}>
                <option value="">Select category</option>
                {categories.map(c => <option key={c.id} value={c.id}>{c.name}</option>)}
              </select>
            </div>
            <div>
              <label className={lbl}>Event Date &amp; Time</label>
              <input type="datetime-local" className={inpC} style={inpS} value={details.eventDate} onChange={e => setDetails(d => ({ ...d, eventDate: e.target.value }))} />
            </div>
            <div>
              <label className={lbl}>End Date &amp; Time</label>
              <input type="datetime-local" className={inpC} style={inpS} value={details.eventEndDate} onChange={e => setDetails(d => ({ ...d, eventEndDate: e.target.value }))} />
              <p className="text-[11px] mt-1" style={{ color: "#475569" }}>Set this for multi-day events — used to decide when the event moves from &quot;Live&quot; to &quot;Completed&quot; in buyer listings.</p>
            </div>
          </div>

          <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
            <div>
              <label className={lbl}>Venue Name</label>
              <input className={inpC} style={inpS} value={details.venueName} onChange={e => setDetails(d => ({ ...d, venueName: e.target.value }))} />
            </div>
            <div>
              <label className={lbl}>City</label>
              <input className={inpC} style={inpS} value={details.venueCity} onChange={e => setDetails(d => ({ ...d, venueCity: e.target.value }))} />
            </div>
            <div>
              <label className={lbl}>Capacity</label>
              <input type="number" className={inpC} style={inpS} value={details.capacity} onChange={e => setDetails(d => ({ ...d, capacity: e.target.value }))} />
            </div>
          </div>

          <div>
            <label className={lbl}>Venue Address</label>
            <input className={inpC} style={inpS} value={details.venueAddress} onChange={e => setDetails(d => ({ ...d, venueAddress: e.target.value }))} />
          </div>

          <div>
            <label className={lbl}>Event Image URL</label>
            <input className={inpC} style={inpS} placeholder="https://res.cloudinary.com/…" value={details.imageUrl} onChange={e => setDetails(d => ({ ...d, imageUrl: e.target.value }))} />
          </div>

          <div>
            <label className={lbl}>Promo Video URL <span style={{ color: "#64748b" }}>(YouTube, Vimeo, or MP4 — shows on the public event page)</span></label>
            <input className={inpC} style={inpS} placeholder="https://youtube.com/watch?v=…" value={details.promoVideoUrl} onChange={e => setDetails(d => ({ ...d, promoVideoUrl: e.target.value }))} />
          </div>

          <div>
            <label className={lbl}>Description</label>
            <textarea rows={4} className={inpC} style={inpS} value={details.description} onChange={e => setDetails(d => ({ ...d, description: e.target.value }))} />
          </div>

          <div className="flex justify-end">
            {access.has("event_edit") && (<button onClick={handleSaveDetails} disabled={savingDetails}
              className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
              style={{ background: "#F59E0B", color: "#0f1729" }}>
              <Save size={14} />{savingDetails ? "Saving..." : "Save Details"}
            </button>)}
          </div>
        </fieldset>
      )}

      {tab === "payments" && (
        <div className="space-y-4">
          <div style={card}>
            <h3 className="font-semibold text-sm mb-4" style={{ color: "#f1f5f9" }}>Payment Methods</h3>
            <Toggle label="Paystack (card)" desc="Card payments via Paystack" checked={paySettings.paystackEnabled} onChange={v => setPaySettings(p => ({ ...p, paystackEnabled: v }))} />
            <Toggle label="MTN Mobile Money" desc="MTN MoMo wallet payments" checked={paySettings.mobileMoney} onChange={v => setPaySettings(p => ({ ...p, mobileMoney: v }))} />
          </div>
          <div className="flex justify-end">
            {access.has("event_edit") && (<button onClick={handleSavePayment} disabled={saving}
              className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
              style={{ background: "#F59E0B", color: "#0f1729" }}>
              <Save size={14} />{saving ? "Saving..." : "Save Payment Settings"}
            </button>)}
          </div>
        </div>
      )}

      {tab === "tickets" && (
        <div className="space-y-4">
          <div style={card}>
            <h3 className="font-semibold text-sm mb-4" style={{ color: "#f1f5f9" }}>Ticket Tiers ({tiers.length})</h3>
            <div className="space-y-3">
              {tiers.length === 0 && <p className="text-sm" style={{ color: "#64748b" }}>No ticket tiers yet — add one below.</p>}
              {tiers.map(tier => (
                editingTierId === tier.id ? (
                  <div key={tier.id} className="p-3 rounded-xl space-y-3" style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(245,158,11,0.3)" }}>
                    <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                      <div>
                        <label className={lbl}>Tier Name</label>
                        <input className={inpC} style={inpS} value={editTier.name} onChange={e => setEditTier(t => ({ ...t, name: e.target.value }))} />
                      </div>
                      <div>
                        <label className={lbl}>Price (₦)</label>
                        <input type="number" min="0" className={inpC} style={inpS} value={editTier.price} onChange={e => setEditTier(t => ({ ...t, price: e.target.value }))} />
                      </div>
                      <div>
                        <label className={lbl}>Total quantity{tier.sold ? ` (min ${tier.sold} — already sold)` : ""}</label>
                        <input type="number" min={tier.sold || 0} className={inpC} style={inpS} value={editTier.quota} onChange={e => setEditTier(t => ({ ...t, quota: e.target.value }))} />
                      </div>
                      <div>
                        <label className={lbl}>Max per order (optional)</label>
                        <input type="number" min="1" className={inpC} style={inpS} placeholder="leave blank to keep" value={editTier.maxPerOrder} onChange={e => setEditTier(t => ({ ...t, maxPerOrder: e.target.value }))} />
                      </div>
                    </div>
                    <div className="flex justify-end gap-2">
                      <button onClick={() => setEditingTierId(null)} className="px-3 py-1.5 rounded-lg text-xs font-semibold" style={{ background: "rgba(255,255,255,0.06)", color: "#94a3b8" }}>Cancel</button>
                      <button onClick={() => handleUpdateTier(tier.id)} disabled={tierBusy} className="px-4 py-1.5 rounded-lg text-xs font-bold disabled:opacity-60" style={{ background: "#F59E0B", color: "#0f1729" }}>
                        {tierBusy ? "Saving..." : "Save changes"}
                      </button>
                    </div>
                  </div>
                ) : (
                  <div key={tier.id} className="flex items-center justify-between gap-3 p-3 rounded-xl" style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(255,255,255,0.07)" }}>
                    <div className="min-w-0">
                      <p className="text-sm font-semibold truncate" style={{ color: "#f1f5f9" }}>{tier.name}</p>
                      <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>
                        {fmtMoney(tier.price)}
                        {typeof tier.available === "number" && <> · {fmt(tier.available)} available</>}
                        {typeof tier.sold === "number" && <> · {fmt(tier.sold)} sold</>}
                        {tier.sale_status && <> · {tier.sale_status}</>}
                      </p>
                    </div>
                    <div className="flex-shrink-0 flex items-center gap-2">
                      {access.has("event_edit") && (<button onClick={() => startEditTier(tier)}
                        className="px-3 py-1.5 rounded-lg text-xs font-semibold"
                        style={{ background: "rgba(245,158,11,0.1)", color: "#F59E0B", border: "1px solid rgba(245,158,11,0.2)" }}>
                        Edit
                      </button>)}
                      {access.has("event_delete") && (<button onClick={() => handleDeleteTier(tier.id, tier.sold || 0)}
                        className="px-3 py-1.5 rounded-lg text-xs font-semibold"
                        style={{ background: "rgba(239,68,68,0.1)", color: "#f87171", border: "1px solid rgba(239,68,68,0.2)" }}>
                        Delete
                      </button>)}
                    </div>
                  </div>
                )
              ))}
            </div>
          </div>

          {/* Add a new tier */}
          {access.has("event_edit") && (<form onSubmit={handleAddTier} style={card} className="space-y-4">
            <h3 className="font-semibold text-sm" style={{ color: "#f1f5f9" }}>Add Ticket Tier</h3>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
              <div>
                <label className={lbl}>Tier Name</label>
                <input className={inpC} style={inpS} placeholder="e.g. VIP" value={newTier.name} onChange={e => setNewTier(t => ({ ...t, name: e.target.value }))} />
              </div>
              <div>
                <label className={lbl}>Price (₦)</label>
                <input type="number" min="0" className={inpC} style={inpS} placeholder="0" value={newTier.price} onChange={e => setNewTier(t => ({ ...t, price: e.target.value }))} />
              </div>
              <div>
                <label className={lbl}>Quantity</label>
                <input type="number" min="1" className={inpC} style={inpS} placeholder="100" value={newTier.quota} onChange={e => setNewTier(t => ({ ...t, quota: e.target.value }))} />
              </div>
              <div>
                <label className={lbl}>Max per order (optional)</label>
                <input type="number" min="1" className={inpC} style={inpS} placeholder="10" value={newTier.maxPerOrder} onChange={e => setNewTier(t => ({ ...t, maxPerOrder: e.target.value }))} />
              </div>
            </div>
            <div className="flex justify-end">
              <button type="submit" disabled={tierBusy}
                className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                style={{ background: "#F59E0B", color: "#0f1729" }}>
                <Save size={14} />{tierBusy ? "Adding..." : "Add Tier"}
              </button>
            </div>
          </form>)}
        </div>
      )}

      {tab === "settings" && (
        <div className="space-y-4">
          <div style={card}>
            <h3 className="font-semibold text-sm mb-4" style={{ color: "#f1f5f9" }}>Livestream</h3>
            <Toggle label="Has Livestream" desc="Show a livestream badge + watch-online CTA pointing to uduXConcerts"
              checked={livestream.hasLivestream} onChange={v => setLivestream(p => ({ ...p, hasLivestream: v }))} />
            {livestream.hasLivestream && (
              <div className="pt-3">
                <label className="block text-sm font-medium mb-1.5" style={{ color: "#cbd5e1" }}>Livestream URL (uduXConcerts.com)</label>
                <input type="url" placeholder="https://uduxconcerts.com/watch/your-event"
                  value={livestream.livestreamUrl}
                  onChange={e => setLivestream(p => ({ ...p, livestreamUrl: e.target.value }))}
                  className="w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none"
                  style={{ background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" }} />
              </div>
            )}
            <div className="flex justify-end mt-4">
              {access.has("event_edit") && (<button onClick={handleSaveLivestream} disabled={savingLivestream}
                className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                style={{ background: "#F59E0B", color: "#0f1729" }}>
                <Save size={14} />{savingLivestream ? "Saving..." : "Save Livestream Settings"}
              </button>)}
            </div>
          </div>

          <div style={card}>
            <h3 className="font-semibold text-sm mb-4" style={{ color: "#f1f5f9" }}>MoMo Discount</h3>
            <Toggle label="MoMo Discount" desc="Offer a percentage discount to buyers who pay with MTN MoMo (only applied if their number has an active MoMo wallet)"
              checked={momoDiscount.enabled} onChange={v => setMomoDiscount(p => ({ ...p, enabled: v }))} />
            {momoDiscount.enabled && (
              <div className="pt-3">
                <label className="block text-sm font-medium mb-1.5" style={{ color: "#cbd5e1" }}>Discount percentage</label>
                <input type="number" min="0" max="100" step="0.5" placeholder="e.g. 5"
                  value={momoDiscount.percent}
                  onChange={e => setMomoDiscount(p => ({ ...p, percent: e.target.value }))}
                  className="w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none"
                  style={{ background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" }} />
              </div>
            )}
            <div className="flex justify-end mt-4">
              {access.has("event_edit") && (<button onClick={handleSaveMomoDiscount} disabled={savingMomoDiscount}
                className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                style={{ background: "#F59E0B", color: "#0f1729" }}>
                <Save size={14} />{savingMomoDiscount ? "Saving..." : "Save MoMo Discount Settings"}
              </button>)}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
