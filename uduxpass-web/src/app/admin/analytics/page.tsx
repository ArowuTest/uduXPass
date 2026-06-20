"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Admin Analytics Page — ported from frontend/src/pages/admin/AdminAnalyticsPage.tsx
 * All features: 4-tab layout, overview stats, top events, sales analytics, user analytics
 */
import { useState, useEffect } from "react";
import { TrendingUp, Users, Calendar, ShoppingCart, DollarSign, Download, RefreshCw, Activity, Target } from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";

// FE-014: fully-typed analytics shapes
interface TopEvent { id: string; name: string; tickets_sold: number; revenue: number; }
interface RecentOrder { id: string; code: string; event_name: string; total_amount: number; status: string; created_at: string; }
interface DashboardStats {
  total_events?: number; active_events?: number; total_orders?: number; orders_this_month?: number;
  total_revenue?: number; revenue_this_month?: number; total_tickets_sold?: number; total_tickets_scanned?: number;
  top_events?: TopEvent[];
  recent_orders?: RecentOrder[];
}

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const fmt = (n: number) => new Intl.NumberFormat().format(n || 0);
const fmtMoney = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);

export default function AdminAnalyticsPage() {
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState("overview");

  const fetchData = async () => {
    setLoading(true); setError(null);
    try {
      const res = await adminFetch("/api/v1/admin/analytics/dashboard");
      if (res.ok) {
        const result = await res.json();
        // Backend returns { success, data: { total_events, total_revenue, ... } } — flat under data
        const actual = result?.data || null;
        setStats(actual);
      } else {
        setError(`API error ${res.status}`);
      }
    } catch { setError("Failed to load analytics data"); }
    finally { setLoading(false); }
  };

  useEffect(() => { fetchData(); }, []);

  const handleExport = async () => {
    try {
      const res = await adminFetch("/api/v1/admin/export/events");
      if (res.ok) {
        const blob = await res.blob();
        const url = window.URL.createObjectURL(blob);
        const a = document.createElement("a"); a.href = url;
        a.download = `analytics-${new Date().toISOString().split("T")[0]}.csv`; a.click();
        window.URL.revokeObjectURL(url);
      }
    } catch (e: any) { console.error("Export error", e); }
  };

  const TABS = ["overview", "events", "sales", "users"];

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Insights</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Analytics</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Platform performance and insights</p>
        </div>
        <div className="flex gap-2">
          <button onClick={fetchData} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <RefreshCw size={14} /> Refresh
          </button>
          <button onClick={handleExport} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <Download size={14} /> Export
          </button>
        </div>
      </div>

      {/* Tabs */}
      <div className="flex gap-1 p-1 rounded-xl w-fit" style={{ background: "#141e35" }}>
        {TABS.map(t => (
          <button key={t} onClick={() => setTab(t)}
            className="px-4 py-2 rounded-lg text-sm font-medium capitalize transition-all"
            style={{ background: tab === t ? "#F59E0B" : "transparent", color: tab === t ? "#0f1729" : "#64748b" }}>
            {t}
          </button>
        ))}
      </div>

      {loading && (
        <div className="flex justify-center py-16">
          <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
        </div>
      )}

      {error && (
        <div className="p-4 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>
          {error}
          <button onClick={fetchData} className="ml-3 underline">Try Again</button>
        </div>
      )}

      {!loading && !error && stats && (
        <>
          {tab === "overview" && (
            <div className="space-y-6">
              {/* Key Metrics */}
              <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
                {[
                  { icon: DollarSign,   label: "Total Revenue",  value: fmtMoney(stats.total_revenue || 0), sub: `${fmtMoney(stats.revenue_this_month || 0)} this month`, color: "#10b981" },
                  { icon: ShoppingCart, label: "Total Orders",   value: fmt(stats.total_orders || 0),       sub: `${fmt(stats.orders_this_month || 0)} this month`, color: "#3b82f6" },
                  { icon: Calendar,     label: "Events",         value: fmt(stats.total_events || 0),       sub: `${fmt(stats.active_events || 0)} active`, color: "#F59E0B" },
                  { icon: Activity,     label: "Tickets Sold",   value: fmt(stats.total_tickets_sold || 0), sub: `${fmt(stats.total_tickets_scanned || 0)} scanned`, color: "#a78bfa" },
                ].map(s => (
                  <div key={s.label} style={{ ...card, padding: 20 }}>
                    <s.icon size={20} className="mb-3" style={{ color: s.color }} />
                    <p className="text-xl font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
                    <p className="text-xs font-medium mt-0.5" style={{ color: "#64748b" }}>{s.label}</p>
                    <p className="text-xs mt-0.5" style={{ color: "#475569" }}>{s.sub}</p>
                  </div>
                ))}
              </div>

              {/* Top Events */}
              <div style={{ ...card, padding: 24 }}>
                <div className="flex items-center gap-2 mb-5">
                  <TrendingUp size={18} style={{ color: "#F59E0B" }} />
                  <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Top Performing Events</h3>
                </div>
                {stats.top_events?.length ? (
                  <div className="space-y-3">
                    {stats.top_events.map((ev, i) => (
                      <div key={ev.id} className="flex items-center gap-4 p-3 rounded-xl"
                        style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(255,255,255,0.06)" }}>
                        <div className="w-8 h-8 rounded-xl flex items-center justify-center text-xs font-bold flex-shrink-0"
                          style={{ background: i === 0 ? "rgba(245,158,11,0.2)" : "rgba(255,255,255,0.06)", color: i === 0 ? "#F59E0B" : "#64748b" }}>
                          #{i + 1}
                        </div>
                        <div className="flex-1 min-w-0">
                          <p className="text-sm font-semibold truncate" style={{ color: "#f1f5f9" }}>{ev.name}</p>
                          <p className="text-xs" style={{ color: "#64748b" }}>{fmt(ev.tickets_sold || 0)} tickets sold</p>
                        </div>
                        <p className="text-sm font-bold flex-shrink-0" style={{ color: "#F59E0B" }}>{fmtMoney(ev.revenue || 0)}</p>
                      </div>
                    ))}
                  </div>
                ) : (
                  <p className="text-sm text-center py-8" style={{ color: "#64748b" }}>No event data available</p>
                )}
              </div>
            </div>
          )}

          {tab === "events" && (
            <div style={{ ...card, padding: 24 }}>
              <div className="flex items-center gap-2 mb-5">
                <Calendar size={18} style={{ color: "#F59E0B" }} />
                <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Event Analytics</h3>
              </div>
              {stats.top_events?.length ? (
                <div className="space-y-3">
                  {stats.top_events.map(ev => (
                    <div key={ev.id} className="p-4 rounded-xl" style={{ background: "rgba(255,255,255,0.03)", border: "1px solid rgba(255,255,255,0.06)" }}>
                      <p className="text-sm font-semibold mb-2" style={{ color: "#f1f5f9" }}>{ev.name}</p>
                      <div className="grid grid-cols-2 md:grid-cols-4 gap-3 text-sm">
                        {[["Revenue", fmtMoney(ev.revenue || 0)], ["Tickets Sold", fmt(ev.tickets_sold || 0)]].map(([k, v]) => (
                          <div key={k}><p className="text-xs" style={{ color: "#64748b" }}>{k}</p><p className="font-semibold" style={{ color: "#f1f5f9" }}>{v}</p></div>
                        ))}
                      </div>
                    </div>
                  ))}
                </div>
              ) : <p className="text-sm text-center py-8" style={{ color: "#64748b" }}>No event data available</p>}
            </div>
          )}

          {tab === "sales" && (
            <div style={{ ...card, padding: 24 }}>
              <div className="flex items-center gap-2 mb-5">
                <Target size={18} style={{ color: "#F59E0B" }} />
                <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Sales Analytics</h3>
              </div>
              <div className="grid grid-cols-1 md:grid-cols-3 gap-6">
                {[
                  { label: "Total Revenue", value: fmtMoney(stats.total_revenue || 0), color: "#10b981" },
                  { label: "Average Order Value", value: fmtMoney(stats.total_orders ? (stats.total_revenue || 0) / stats.total_orders : 0), color: "#3b82f6" },
                  { label: "Tickets Sold", value: fmt(stats.total_tickets_sold || 0), color: "#a78bfa" },
                ].map(s => (
                  <div key={s.label} className="text-center p-6 rounded-xl" style={{ background: "rgba(255,255,255,0.03)" }}>
                    <p className="text-2xl font-bold" style={{ color: s.color }}>{s.value}</p>
                    <p className="text-sm mt-1" style={{ color: "#64748b" }}>{s.label}</p>
                  </div>
                ))}
              </div>
            </div>
          )}

          {tab === "users" && (
            <div style={{ ...card, padding: 24 }}>
              <div className="flex items-center gap-2 mb-5">
                <Users size={18} style={{ color: "#F59E0B" }} />
                <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>User Analytics</h3>
              </div>
              <p className="text-sm text-center py-8" style={{ color: "#64748b" }}>
                User analytics data will be shown here once the analytics service returns user-specific metrics.
              </p>
            </div>
          )}
        </>
      )}
    </div>
  );
}
