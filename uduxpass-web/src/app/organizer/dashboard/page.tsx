"use client";
/**
 * Organizer Dashboard — high-level stats scoped to the caller's own events only
 * (backend enforces this; nothing here trusts client-supplied filtering).
 */
import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { Calendar, Ticket, ShoppingCart, DollarSign, Plus } from "lucide-react";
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

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Overview</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Dashboard</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Your events at a glance</p>
        </div>
        <Button variant="primary" onClick={() => router.push("/organizer/events/new")}>
          <Plus className="w-4 h-4 mr-1.5" /> New Event
        </Button>
      </div>

      {loading ? (
        <div className="flex justify-center py-16">
          <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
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

      <div style={{ ...card, padding: 24 }}>
        <p className="text-sm" style={{ color: "#94a3b8" }}>
          New events you create start as <strong style={{ color: "#f1f5f9" }}>drafts</strong> and are only visible to buyers once a uduXPass
          admin reviews and publishes them. You can keep editing a draft freely — once it&apos;s live, further changes need an admin.
        </p>
      </div>
    </div>
  );
}
