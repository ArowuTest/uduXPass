"use client";
/**
 * Organizer Dashboard — high-level stats scoped to the caller's own events only
 * (backend enforces this; nothing here trusts client-supplied filtering).
 */
import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { Calendar, Ticket, ShoppingCart, DollarSign, Plus, Sparkles } from "lucide-react";
import { organizerFetch } from "@/lib/organizerFetch";
import { Button } from "@/components/ui";

interface DashboardStats {
  total_events?: number;
  active_events?: number;
  total_orders?: number;
  total_revenue?: number;
  total_tickets_sold?: number;
}

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 20 };
const fmt = (n: number) => new Intl.NumberFormat().format(n || 0);
const fmtMoney = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);

export default function OrganizerDashboardPage() {
  const router = useRouter();
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    organizerFetch("/api/v1/organizer/dashboard")
      .then(r => r.json())
      .then(d => setStats(d?.data ?? null))
      .catch(() => setStats(null))
      .finally(() => setLoading(false));
  }, []);

  const KPIS = [
    { icon: Calendar, label: "Total Events", value: fmt(stats?.total_events || 0), sub: `${fmt(stats?.active_events || 0)} live`, color: "#F59E0B" },
    { icon: Ticket, label: "Tickets Sold", value: fmt(stats?.total_tickets_sold || 0), color: "#a78bfa" },
    { icon: ShoppingCart, label: "Orders", value: fmt(stats?.total_orders || 0), color: "#3b82f6" },
    { icon: DollarSign, label: "Revenue", value: fmtMoney(stats?.total_revenue || 0), color: "#10b981" },
  ];

  const isNewOrganizer = !loading && (stats?.total_events || 0) === 0;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Overview</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Dashboard</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Your events at a glance</p>
        </div>
        {!isNewOrganizer && (
          <Button variant="primary" onClick={() => router.push("/organizer/events/new")}>
            <Plus className="w-4 h-4 mr-1.5" /> New Event
          </Button>
        )}
      </div>

      {loading ? (
        <div className="flex justify-center py-16">
          <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
        </div>
      ) : isNewOrganizer ? (
        // First-time / zero-events state — replace the (all-zero, uninformative) KPI grid
        // with an onboarding card so a brand-new organizer immediately knows what to do.
        <div style={{ ...card, padding: 32 }} className="text-center">
          <div className="w-14 h-14 rounded-2xl flex items-center justify-center mx-auto mb-4" style={{ background: "rgba(245,158,11,0.12)" }}>
            <Sparkles size={26} style={{ color: "#F59E0B" }} />
          </div>
          <h2 className="text-lg font-bold mb-1.5" style={{ color: "#f1f5f9" }}>Welcome! Let&apos;s get your first event live</h2>
          <p className="text-sm mb-6 max-w-md mx-auto" style={{ color: "#94a3b8" }}>
            It only takes three steps to go from nothing to a ticket page buyers can purchase from.
          </p>
          <div className="max-w-sm mx-auto text-left space-y-3 mb-7">
            {[
              { n: 1, label: "Create your event", detail: "Name, date, venue — the basics." },
              { n: 2, label: "Add ticket tiers", detail: "At least one tier (e.g. \"Regular\") with a price and quantity." },
              { n: 3, label: "Wait for admin review", detail: "A uduXPass admin publishes it — no separate \"submit\" step needed." },
            ].map(step => (
              <div key={step.n} className="flex items-start gap-3">
                <div className="w-6 h-6 rounded-full flex items-center justify-center text-xs font-bold flex-shrink-0 mt-0.5"
                  style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
                  {step.n}
                </div>
                <div>
                  <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>{step.label}</p>
                  <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{step.detail}</p>
                </div>
              </div>
            ))}
          </div>
          <Button variant="primary" onClick={() => router.push("/organizer/events/new")}>
            <Plus className="w-4 h-4 mr-1.5" /> Create your first event
          </Button>
        </div>
      ) : (
        <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
          {KPIS.map(s => (
            <div key={s.label} style={card}>
              <div className="w-9 h-9 rounded-xl flex items-center justify-center mb-3" style={{ background: `${s.color}22` }}>
                <s.icon size={18} style={{ color: s.color }} />
              </div>
              <p className="text-xl font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
              <p className="text-xs font-medium mt-0.5" style={{ color: "#94a3b8" }}>{s.label}</p>
              {s.sub && <p className="text-xs mt-0.5" style={{ color: "#475569" }}>{s.sub}</p>}
            </div>
          ))}
        </div>
      )}

      {!isNewOrganizer && (
        <div style={{ ...card, padding: 24 }}>
          <p className="text-sm" style={{ color: "#94a3b8" }}>
            New events you create start as <strong style={{ color: "#f1f5f9" }}>drafts</strong> and are only visible to buyers once a uduXPass
            admin reviews and publishes them. You can keep editing a draft freely — once it&apos;s live, further changes need an admin.
          </p>
        </div>
      )}
    </div>
  );
}
