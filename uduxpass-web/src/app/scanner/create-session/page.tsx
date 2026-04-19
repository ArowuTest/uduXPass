"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */
import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { ArrowLeft, Play, Loader2, Calendar, MapPin } from "lucide-react";
import { toast } from "sonner";
import { scannerApiClient, ScannerEvent } from "@/lib/scanner/api";

export default function CreateSessionPage() {
  const router = useRouter();
  const [events, setEvents] = useState<ScannerEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [selectedEventId, setSelectedEventId] = useState("");
  const [location, setLocation] = useState("");
  const [notes, setNotes] = useState("");
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    scannerApiClient.getEvents()
      .then(e => { setEvents(e); if (e.length > 0) setSelectedEventId(e[0].id); })
      .catch(() => toast.error("Failed to load events"))
      .finally(() => setLoading(false));
  }, []);

  const handleStart = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedEventId) { toast.error("Please select an event"); return; }
    setSubmitting(true);
    try {
      await scannerApiClient.createSession({ event_id: selectedEventId, location, notes });
      toast.success("Session started!");
      router.push("/scanner/dashboard");
    } catch (err: any) {
      toast.error(err?.message || "Failed to start session");
    } finally {
      setSubmitting(false);
    }
  };

  const selectedEvent = events.find(e => e.id === selectedEventId);
  const iS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };

  return (
    <div className="min-h-screen" style={{ background: "#0a0a1a" }}>
      <div className="max-w-lg mx-auto px-4 pt-6 pb-12">
        <button onClick={() => router.push("/scanner/dashboard")} className="flex items-center gap-1.5 text-sm mb-6" style={{ color: "#64748b" }}>
          <ArrowLeft size={14} /> Back
        </button>
        <h1 className="text-xl font-bold mb-1" style={{ color: "#f1f5f9" }}>Start Scanning Session</h1>
        <p className="text-sm mb-6" style={{ color: "#64748b" }}>Select an event to begin scanning tickets</p>

        {loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : (
          <form onSubmit={handleStart} className="space-y-4">
            <div>
              <label className="block text-xs font-medium mb-1.5" style={{ color: "#94a3b8" }}>Select Event *</label>
              <select className="w-full rounded-xl px-3 py-3 text-sm border focus:outline-none" style={iS}
                value={selectedEventId} onChange={e => setSelectedEventId(e.target.value)} required>
                <option value="">Choose an event</option>
                {events.map(ev => <option key={ev.id} value={ev.id}>{ev.name}</option>)}
              </select>
            </div>

            {selectedEvent && (
              <div className="p-4 rounded-xl space-y-2" style={{ background: "rgba(245,158,11,0.05)", border: "1px solid rgba(245,158,11,0.2)" }}>
                <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>{selectedEvent.name}</p>
                {selectedEvent.start_time && (
                  <p className="text-xs flex items-center gap-1.5" style={{ color: "#64748b" }}>
                    <Calendar size={12} />{new Date(selectedEvent.start_time).toLocaleDateString("en-NG", { year: "numeric", month: "long", day: "numeric" })}
                  </p>
                )}
                {selectedEvent.location && (
                  <p className="text-xs flex items-center gap-1.5" style={{ color: "#64748b" }}>
                    <MapPin size={12} />{selectedEvent.location}
                  </p>
                )}
              </div>
            )}

            <div>
              <label className="block text-xs font-medium mb-1.5" style={{ color: "#94a3b8" }}>Location / Gate (optional)</label>
              <input className="w-full rounded-xl px-3 py-3 text-sm border focus:outline-none" style={iS}
                placeholder="e.g. Gate A, Main Entrance"
                value={location} onChange={e => setLocation(e.target.value)} />
            </div>

            <div>
              <label className="block text-xs font-medium mb-1.5" style={{ color: "#94a3b8" }}>Notes (optional)</label>
              <textarea className="w-full rounded-xl px-3 py-3 text-sm border focus:outline-none resize-none" style={iS}
                rows={3} placeholder="Any notes about this scanning session..."
                value={notes} onChange={e => setNotes(e.target.value)} />
            </div>

            <button type="submit" disabled={submitting || !selectedEventId}
              className="w-full h-12 rounded-2xl flex items-center justify-center gap-2 font-bold text-sm disabled:opacity-60 mt-2"
              style={{ background: "linear-gradient(135deg, #F59E0B, #D97706)", color: "#0f1729", fontFamily: "'Space Grotesk', sans-serif" }}>
              {submitting ? <><Loader2 size={18} className="animate-spin" /> Starting...</> : <><Play size={18} /> Start Session</>}
            </button>
          </form>
        )}
      </div>
    </div>
  );
}
