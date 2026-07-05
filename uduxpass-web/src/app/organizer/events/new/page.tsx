"use client";
import { useState } from "react";
import { useRouter } from "next/navigation";
import { ArrowLeft, Save } from "lucide-react";
import { organizerFetch } from "@/lib/organizerFetch";
import { toast } from "sonner";

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 24 };
const inpS: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const inpC = "w-full rounded-xl border px-3 py-2.5 text-sm outline-none";
const lbl = "block text-xs font-medium mb-1.5 text-slate-300";

export default function NewOrganizerEventPage() {
  const router = useRouter();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [form, setForm] = useState({
    name: "", description: "", eventDate: "", eventEndDate: "", venueName: "", venueAddress: "",
    venueCity: "", venueState: "", venueCountry: "Nigeria", venueCapacity: "",
    eventImageUrl: "", promoVideoUrl: "",
  });

  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
    setForm(f => ({ ...f, [k]: e.target.value }));

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    if (!form.name || !form.eventDate || !form.venueName || !form.venueAddress || !form.venueCity || !form.venueCountry) {
      setError("Name, date, and full venue details are required");
      return;
    }
    setSaving(true);
    try {
      const body: Record<string, unknown> = {
        name: form.name,
        description: form.description || undefined,
        event_date: new Date(form.eventDate).toISOString(),
        event_end_date: form.eventEndDate ? new Date(form.eventEndDate).toISOString() : undefined,
        venue_name: form.venueName,
        venue_address: form.venueAddress,
        venue_city: form.venueCity,
        venue_state: form.venueState || undefined,
        venue_country: form.venueCountry,
        venue_capacity: form.venueCapacity ? parseInt(form.venueCapacity, 10) : undefined,
        event_image_url: form.eventImageUrl || undefined,
        promo_video_url: form.promoVideoUrl || undefined,
      };
      const res = await organizerFetch("/api/v1/organizer/events", {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body),
      });
      if (res.ok) {
        const d = await res.json();
        toast.success("Step 1 done! Now add a ticket tier so buyers can actually purchase.");
        // Go straight to the Tickets tab, not Overview — this is the step people miss.
        router.push(`/organizer/events/${d.data.id}?tab=tickets`);
      } else {
        const d = await res.json().catch(() => ({}));
        setError(d?.error || "Failed to create event");
      }
    } catch {
      setError("Failed to create event");
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-6 max-w-2xl">
      <div className="flex items-center gap-3">
        <button onClick={() => router.push("/organizer/events")} className="p-2 rounded-xl" style={{ color: "#94a3b8" }}>
          <ArrowLeft size={18} />
        </button>
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>My Events</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>New Event</h1>
        </div>
      </div>

      <div className="p-3 rounded-xl text-sm" style={{ background: "rgba(245,158,11,0.08)", color: "#F59E0B" }}>
        <strong>Step 1 of 2.</strong> This creates the event as a <strong>draft</strong> (invisible to buyers). Next you&apos;ll add at
        least one ticket tier — after that, it&apos;s automatically ready for a uduXPass admin to review and publish.
      </div>

      <form onSubmit={handleSubmit} style={card} className="space-y-4">
        <div>
          <label className={lbl}>Event Name</label>
          <input className={inpC} style={inpS} value={form.name} onChange={set("name")} placeholder="e.g. Summer Music Festival" required />
        </div>
        <div>
          <label className={lbl}>Description (optional)</label>
          <textarea className={inpC} style={inpS} rows={3} value={form.description} onChange={set("description")} />
        </div>
        <div>
          <label className={lbl}>Event Date & Time</label>
          <input type="datetime-local" className={inpC} style={inpS} value={form.eventDate} onChange={set("eventDate")} required />
        </div>
        <div>
          <label className={lbl}>End Date & Time (optional — for multi-day events)</label>
          <input type="datetime-local" className={inpC} style={inpS} value={form.eventEndDate} onChange={set("eventEndDate")} />
          <p className="text-[11px] mt-1" style={{ color: "#475569" }}>Leave blank for a single-day event. Set this if your event runs across multiple days (e.g. a 3-day festival).</p>
        </div>
        <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
          <div>
            <label className={lbl}>Venue Name</label>
            <input className={inpC} style={inpS} value={form.venueName} onChange={set("venueName")} placeholder="e.g. Eko Convention Centre" required />
          </div>
          <div>
            <label className={lbl}>Capacity (optional)</label>
            <input type="number" min="1" className={inpC} style={inpS} value={form.venueCapacity} onChange={set("venueCapacity")} placeholder="e.g. 500" />
            <p className="text-[11px] mt-1" style={{ color: "#475569" }}>Just for reference on your dashboard — not a hard ticket limit.</p>
          </div>
          <div className="sm:col-span-2">
            <label className={lbl}>Venue Address</label>
            <input className={inpC} style={inpS} value={form.venueAddress} onChange={set("venueAddress")} placeholder="e.g. 4 Ahmadu Bello Way" required />
          </div>
          <div>
            <label className={lbl}>City</label>
            <input className={inpC} style={inpS} value={form.venueCity} onChange={set("venueCity")} placeholder="e.g. Lagos" required />
          </div>
          <div>
            <label className={lbl}>State (optional)</label>
            <input className={inpC} style={inpS} value={form.venueState} onChange={set("venueState")} placeholder="e.g. Lagos State" />
          </div>
          <div>
            <label className={lbl}>Country</label>
            <input className={inpC} style={inpS} value={form.venueCountry} onChange={set("venueCountry")} required />
          </div>
        </div>
        <div>
          <label className={lbl}>Event Image URL (optional)</label>
          <input className={inpC} style={inpS} value={form.eventImageUrl} onChange={set("eventImageUrl")} placeholder="https://…" />
          <p className="text-[11px] mt-1" style={{ color: "#475569" }}>The cover photo buyers see on your event page. You can add this later.</p>
        </div>
        <div>
          <label className={lbl}>Promo Video URL (optional)</label>
          <input className={inpC} style={inpS} value={form.promoVideoUrl} onChange={set("promoVideoUrl")} placeholder="YouTube / Vimeo / direct MP4" />
        </div>

        {error && <div className="p-3 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>{error}</div>}

        <div className="flex justify-end pt-2">
          <button type="submit" disabled={saving}
            className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
            style={{ background: "#F59E0B", color: "#0f1729" }}>
            <Save size={14} />{saving ? "Creating..." : "Continue to Ticket Setup"}
          </button>
        </div>
      </form>
    </div>
  );
}
