"use client";
import { useState, useEffect, useCallback, useRef } from "react";
import { useParams, useRouter } from "next/navigation";
import { ArrowLeft, Save, Lock, Plus, Trash2, Ticket as TicketIcon, Send } from "lucide-react";
import { organizerFetch } from "@/lib/organizerFetch";
import { toast } from "sonner";
import { eventDraftSchema, ticketTierSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 24 };
const inpS: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const inpC = "w-full rounded-xl border px-3 py-2.5 text-sm outline-none disabled:opacity-50";
const lbl = "block text-xs font-medium mb-1.5 text-slate-300";

interface EventDetail {
  id: string; name: string; description?: string | null;
  event_date: string; event_end_date?: string | null; venue_name: string; venue_address: string; venue_city: string;
  venue_state?: string | null; venue_country?: string | null; venue_capacity?: number | null;
  event_image_url?: string | null; promo_video_url?: string | null;
  status: string; created_by_role?: string; submitted_for_review_at?: string | null;
}
interface Tier { id: string; name: string; description?: string | null; price: number; quota: number; sold: number; }

const STATUS_COLORS: Record<string, { bg: string; text: string }> = {
  published: { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  on_sale:   { bg: "rgba(16,185,129,0.15)", text: "#10b981" },
  draft:     { bg: "rgba(100,116,139,0.15)", text: "#94a3b8" },
  cancelled: { bg: "rgba(239,68,68,0.15)", text: "#f87171" },
  completed: { bg: "rgba(139,92,246,0.15)", text: "#a78bfa" },
};

function toLocalInput(iso?: string): string {
  if (!iso) return "";
  const d = new Date(iso);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}
const fmtMoney = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);

export default function OrganizerEventDetailPage() {
  const { id } = useParams<{ id: string }>();
  const router = useRouter();
  // Supports ?tab=tickets so the create-event flow can land directly on ticket setup
  // (the step people otherwise miss) instead of defaulting to Overview. Read directly
  // from window.location rather than useSearchParams() to avoid the Suspense-boundary
  // requirement that hook imposes (matches the pattern used elsewhere in this app).
  const [tab, setTab] = useState<"overview" | "tickets">(() => {
    if (typeof window === "undefined") return "overview";
    return new URLSearchParams(window.location.search).get("tab") === "tickets" ? "tickets" : "overview";
  });
  const [event, setEvent] = useState<EventDetail | null>(null);
  const [tiers, setTiers] = useState<Tier[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [form, setForm] = useState({
    name: "", description: "", eventDate: "", eventEndDate: "", venueName: "", venueAddress: "",
    venueCity: "", venueState: "", venueCountry: "", venueCapacity: "", eventImageUrl: "", promoVideoUrl: "",
  });
  const [newTier, setNewTier] = useState({ name: "", description: "", price: "", quota: "" });
  const [tierBusy, setTierBusy] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const arrivedOnTicketsTab = useRef(tab === "tickets");

  const editable = event?.status === "draft" && !event?.submitted_for_review_at;
  const isSubmitted = !!event?.submitted_for_review_at && event?.status === "draft";

  useEffect(() => {
    if (arrivedOnTicketsTab.current) {
      toast("Step 2: add at least one ticket tier below, then submit for review.");
      arrivedOnTicketsTab.current = false;
    }
  }, []);

  const load = useCallback(() => {
    if (!id) return;
    organizerFetch(`/api/v1/organizer/events/${id}`)
      .then(r => r.json())
      .then(d => {
        const ev = d?.data?.event;
        if (ev) {
          setEvent(ev);
          setTiers(d?.data?.ticket_tiers ?? []);
          setForm({
            name: ev.name || "", description: ev.description || "", eventDate: toLocalInput(ev.event_date),
            eventEndDate: toLocalInput(ev.event_end_date || undefined),
            venueName: ev.venue_name || "", venueAddress: ev.venue_address || "", venueCity: ev.venue_city || "",
            venueState: ev.venue_state || "", venueCountry: ev.venue_country || "", venueCapacity: String(ev.venue_capacity ?? ""),
            eventImageUrl: ev.event_image_url || "", promoVideoUrl: ev.promo_video_url || "",
          });
        }
      })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, [id]);

  useEffect(() => { load(); }, [load]);

  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
    setForm(f => ({ ...f, [k]: e.target.value }));

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    const parsed = eventDraftSchema.safeParse(form);
    const validationError = firstValidationError(parsed);
    if (validationError) { setError(validationError); return; }
    const data = parsed.data!;
    setSaving(true);
    try {
      const body: Record<string, unknown> = {
        name: data.name, description: data.description || undefined,
        event_date: new Date(data.eventDate).toISOString(),
        event_end_date: data.eventEndDate ? new Date(data.eventEndDate).toISOString() : undefined,
        venue_name: data.venueName, venue_address: data.venueAddress, venue_city: data.venueCity,
        venue_state: data.venueState || undefined, venue_country: data.venueCountry,
        venue_capacity: data.venueCapacity ? parseInt(data.venueCapacity, 10) : undefined,
        event_image_url: data.eventImageUrl || undefined, promo_video_url: data.promoVideoUrl || undefined,
      };
      const res = await organizerFetch(`/api/v1/organizer/events/${id}`, {
        method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
      });
      if (res.ok) { toast.success("Event updated"); load(); }
      else { const d = await res.json().catch(() => ({})); setError(d?.error || "Failed to save"); }
    } catch { setError("Failed to save"); }
    finally { setSaving(false); }
  };

  const handleAddTier = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = ticketTierSchema.safeParse({ ...newTier, quantity: newTier.quota, maxPerOrder: 10 });
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setTierBusy(true);
    try {
      const res = await organizerFetch(`/api/v1/organizer/events/${id}/ticket-tiers`, {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: parsed.data!.name, description: newTier.description.trim() || undefined,
          price: parsed.data!.price, quota: parsed.data!.quantity,
        }),
      });
      if (res.ok) { toast.success("Ticket tier added"); setNewTier({ name: "", description: "", price: "", quota: "" }); load(); }
      else { const d = await res.json().catch(() => ({})); toast.error(d?.error || "Failed to add tier"); }
    } catch { toast.error("Failed to add tier"); }
    finally { setTierBusy(false); }
  };

  const handleSubmitForReview = async () => {
    setSubmitting(true);
    try {
      const res = await organizerFetch(`/api/v1/organizer/events/${id}/submit`, { method: "POST" });
      const d = await res.json().catch(() => ({}));
      if (res.ok) { toast.success("Submitted for admin review"); load(); }
      else toast.error(d?.error || "Failed to submit for review");
    } catch { toast.error("Failed to submit for review"); }
    finally { setSubmitting(false); }
  };

  const handleDeleteTier = async (tierId: string) => {
    if (!window.confirm("Delete this ticket tier?")) return;
    try {
      const res = await organizerFetch(`/api/v1/organizer/events/${id}/ticket-tiers/${tierId}`, { method: "DELETE" });
      const d = await res.json().catch(() => ({}));
      if (res.ok) { toast.success(d?.message || "Ticket tier removed"); load(); }
      else toast.error(d?.error || "Failed to remove tier");
    } catch { toast.error("Failed to remove tier"); }
  };

  if (loading) {
    return (
      <div className="flex justify-center py-16">
        <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
      </div>
    );
  }
  if (!event) {
    return <div className="text-center py-16 text-sm" style={{ color: "#64748b" }}>Event not found, or it doesn&apos;t belong to your account.</div>;
  }

  const statusStyle = STATUS_COLORS[event.status] || { bg: "rgba(255,255,255,0.1)", text: "#94a3b8" };

  return (
    <div className="space-y-6 max-w-2xl">
      <div className="flex items-center gap-3">
        <button onClick={() => router.push("/organizer/events")} className="p-2 rounded-xl" style={{ color: "#94a3b8" }}>
          <ArrowLeft size={18} />
        </button>
        <div className="flex-1 min-w-0">
          <div className="flex items-center gap-2">
            <h1 className="text-xl font-bold truncate" style={{ color: "#f1f5f9" }}>{event.name}</h1>
            <span className="text-xs font-semibold px-2 py-0.5 rounded-full flex-shrink-0" style={{ background: statusStyle.bg, color: statusStyle.text }}>
              {event.status}
            </span>
          </div>
          {event.status === "draft" && (
            <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>
              {isSubmitted
                ? "Submitted — waiting on a uduXPass admin to review and publish"
                : tiers.length === 0
                  ? "Needs at least one ticket tier before you can submit for review"
                  : "Ready to submit for review"}
            </p>
          )}
        </div>
      </div>

      {!editable && (
        <div className="flex items-start gap-2 p-3 rounded-xl text-sm" style={{ background: "rgba(245,158,11,0.08)", color: "#F59E0B" }}>
          <Lock size={15} className="mt-0.5 flex-shrink-0" />
          <span>
            {isSubmitted
              ? "Submitted for review — its details and ticket tiers are locked until a uduXPass admin publishes it. Contact an admin if you need changes before then."
              : "This event is live — its details and ticket tiers are locked. Contact a uduXPass admin if you need to make changes."}
          </span>
        </div>
      )}

      <div className="flex gap-1 p-1 rounded-xl w-fit" style={{ background: "#141e35" }}>
        {(["overview", "tickets"] as const).map(t => (
          <button key={t} onClick={() => setTab(t)}
            className="px-4 py-2 rounded-lg text-sm font-medium capitalize transition-all"
            style={{ background: tab === t ? "#F59E0B" : "transparent", color: tab === t ? "#0f1729" : "#64748b" }}>
            {t}
          </button>
        ))}
      </div>

      {tab === "overview" && (
        <form id="event-overview-form" onSubmit={handleSave} style={card} className="space-y-4">
          <div>
            <label className={lbl}>Event Name</label>
            <input className={inpC} style={inpS} value={form.name} onChange={set("name")} disabled={!editable} required />
          </div>
          <div>
            <label className={lbl}>Description</label>
            <textarea className={inpC} style={inpS} rows={3} value={form.description} onChange={set("description")} disabled={!editable} />
          </div>
          <div>
            <label className={lbl}>Event Date & Time</label>
            <input type="datetime-local" className={inpC} style={inpS} value={form.eventDate} onChange={set("eventDate")} disabled={!editable} />
          </div>
          <div>
            <label className={lbl}>End Date & Time (optional — for multi-day events)</label>
            <input type="datetime-local" className={inpC} style={inpS} value={form.eventEndDate} onChange={set("eventEndDate")} disabled={!editable} />
          </div>
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div><label className={lbl}>Venue Name</label><input className={inpC} style={inpS} value={form.venueName} onChange={set("venueName")} disabled={!editable} /></div>
            <div><label className={lbl}>Capacity</label><input type="number" min="1" className={inpC} style={inpS} value={form.venueCapacity} onChange={set("venueCapacity")} disabled={!editable} /></div>
            <div className="sm:col-span-2"><label className={lbl}>Venue Address</label><input className={inpC} style={inpS} value={form.venueAddress} onChange={set("venueAddress")} disabled={!editable} /></div>
            <div><label className={lbl}>City</label><input className={inpC} style={inpS} value={form.venueCity} onChange={set("venueCity")} disabled={!editable} /></div>
            <div><label className={lbl}>State</label><input className={inpC} style={inpS} value={form.venueState} onChange={set("venueState")} disabled={!editable} /></div>
            <div><label className={lbl}>Country</label><input className={inpC} style={inpS} value={form.venueCountry} onChange={set("venueCountry")} disabled={!editable} /></div>
          </div>
          <div><label className={lbl}>Event Image URL</label><input className={inpC} style={inpS} value={form.eventImageUrl} onChange={set("eventImageUrl")} disabled={!editable} /></div>
          <div><label className={lbl}>Promo Video URL</label><input className={inpC} style={inpS} value={form.promoVideoUrl} onChange={set("promoVideoUrl")} disabled={!editable} /></div>

          {error && <div className="p-3 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>{error}</div>}
        </form>
      )}

      {tab === "tickets" && (
        <div className="space-y-4">
          {editable && tiers.length === 0 && (
            <div className="flex items-start gap-3 p-4 rounded-xl" style={{ background: "rgba(245,158,11,0.08)", border: "1px solid rgba(245,158,11,0.2)" }}>
              <TicketIcon size={18} className="mt-0.5 flex-shrink-0" style={{ color: "#F59E0B" }} />
              <div>
                <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Almost there — add your first ticket tier below</p>
                <p className="text-xs mt-0.5" style={{ color: "#94a3b8" }}>
                  Without at least one tier, buyers have nothing to purchase. Once you&apos;ve added one, submit the event for admin review below.
                </p>
              </div>
            </div>
          )}
          {editable && tiers.length > 0 && (
            <div className="flex items-start justify-between gap-3 p-4 rounded-xl" style={{ background: "rgba(16,185,129,0.08)", border: "1px solid rgba(16,185,129,0.2)" }}>
              <div>
                <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Ready to submit</p>
                <p className="text-xs mt-0.5" style={{ color: "#94a3b8" }}>
                  You can keep adding or editing tiers until you submit. Once submitted, everything locks until a uduXPass admin reviews it.
                </p>
              </div>
              <button onClick={handleSubmitForReview} disabled={submitting}
                className="flex-shrink-0 flex items-center gap-2 px-4 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                style={{ background: "#10b981", color: "#0f1729" }}>
                <Send size={14} />{submitting ? "Submitting..." : "Submit for Review"}
              </button>
            </div>
          )}
          <div style={card}>
            <h3 className="font-semibold text-sm mb-4" style={{ color: "#f1f5f9" }}>Ticket Tiers ({tiers.length})</h3>
            <div className="space-y-3">
              {tiers.length === 0 && <p className="text-sm" style={{ color: "#64748b" }}>No ticket tiers yet{editable ? " — add one below." : "."}</p>}
              {tiers.map(tier => (
                <div key={tier.id} className="flex items-center justify-between gap-3 p-3 rounded-xl" style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(255,255,255,0.07)" }}>
                  <div className="min-w-0">
                    <p className="text-sm font-semibold truncate" style={{ color: "#f1f5f9" }}>{tier.name}</p>
                    <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>
                      {fmtMoney(tier.price)} · {tier.quota} total · {tier.sold} sold
                    </p>
                    {tier.description && <p className="text-xs mt-0.5 truncate" style={{ color: "#475569" }}>{tier.description}</p>}
                  </div>
                  {editable && (
                    <button onClick={() => handleDeleteTier(tier.id)}
                      className="flex-shrink-0 p-2 rounded-lg" style={{ color: "#f87171" }}>
                      <Trash2 size={15} />
                    </button>
                  )}
                </div>
              ))}
            </div>
          </div>

          {editable && (
            <form onSubmit={handleAddTier} style={card} className="space-y-4">
              <h3 className="font-semibold text-sm" style={{ color: "#f1f5f9" }}>Add Ticket Tier</h3>
              <div className="grid grid-cols-1 sm:grid-cols-3 gap-4">
                <div>
                  <label className={lbl}>Tier Name</label>
                  <input className={inpC} style={inpS} placeholder="e.g. Regular" value={newTier.name} onChange={e => setNewTier(t => ({ ...t, name: e.target.value }))} />
                </div>
                <div>
                  <label className={lbl}>Price (₦)</label>
                  <input type="number" min="0" className={inpC} style={inpS} placeholder="0" value={newTier.price} onChange={e => setNewTier(t => ({ ...t, price: e.target.value }))} />
                </div>
                <div>
                  <label className={lbl}>Quantity</label>
                  <input type="number" min="1" className={inpC} style={inpS} placeholder="100" value={newTier.quota} onChange={e => setNewTier(t => ({ ...t, quota: e.target.value }))} />
                </div>
              </div>
              <div>
                <label className={lbl}>Description (optional)</label>
                <textarea className={inpC} style={inpS} rows={2} placeholder="What's included — e.g. seating area, perks, access level"
                  value={newTier.description} onChange={e => setNewTier(t => ({ ...t, description: e.target.value }))} />
              </div>
              <div className="flex justify-end">
                <button type="submit" disabled={tierBusy}
                  className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                  style={{ background: "#F59E0B", color: "#0f1729" }}>
                  <Plus size={14} />{tierBusy ? "Adding..." : "Add Tier"}
                </button>
              </div>
            </form>
          )}
        </div>
      )}

      {/* Persistent so Overview edits can be saved without switching back from the
          Tickets tab — the visible fields live in the Overview form above (id
          "event-overview-form"), this bar just supplies a reachable submit button. */}
      {editable && (
        <div className="flex items-center justify-between gap-3 sticky bottom-4 p-4 rounded-xl" style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}>
          <p className="text-xs" style={{ color: "#64748b" }}>Save your Overview changes</p>
          <button form="event-overview-form" type="submit" disabled={saving}
            className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
            style={{ background: "#F59E0B", color: "#0f1729" }}>
            <Save size={14} />{saving ? "Saving..." : "Save Changes"}
          </button>
        </div>
      )}
    </div>
  );
}
