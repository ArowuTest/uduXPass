"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Admin Analytics — best-in-class dashboard.
 * KPI row + revenue/orders trend (ComposedChart) with range selector +
 * check-in donut + top-events bar + recent-orders table.
 * Data: GET /admin/analytics/dashboard (totals, top_events, recent_orders)
 *     + GET /admin/analytics/sales?start_date&end_date (daily series)
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect, useCallback, useMemo } from "react";
import {
  TrendingUp, Users, Calendar, ShoppingCart, DollarSign,
  Download, RefreshCw, Activity, Ticket, ScanLine,
} from "lucide-react";
import {
  ResponsiveContainer, ComposedChart, Area, Bar, BarChart, XAxis, YAxis,
  CartesianGrid, Tooltip, PieChart, Pie, Cell,
} from "recharts";
import { adminFetch } from "@/lib/adminFetch";

// ---- shapes ----------------------------------------------------------------
interface TopEvent { id: string; name: string; tickets_sold: number; revenue: number; }
interface RecentOrder { id: string; code: string; event_name: string; total_amount: number; status: string; created_at: string; }
interface DashboardStats {
  total_events?: number; active_events?: number; total_orders?: number; orders_this_month?: number;
  total_revenue?: number; revenue_this_month?: number; total_tickets_sold?: number; total_tickets_scanned?: number;
  top_events?: TopEvent[]; recent_orders?: RecentOrder[];
}
interface SalesRow { date: string; order_count: number; total_revenue: number; }

// ---- theming ---------------------------------------------------------------
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const AMBER = "#F59E0B", GREEN = "#10b981", BLUE = "#3b82f6", VIOLET = "#a78bfa";
const axis = { stroke: "#475569", fontSize: 11 };
const tooltipStyle: React.CSSProperties = {
  background: "#0f1729", border: "1px solid rgba(255,255,255,0.1)", borderRadius: 12,
  color: "#f1f5f9", fontSize: 12, padding: "8px 12px",
};

const fmt = (n: number) => new Intl.NumberFormat().format(Math.round(n || 0));
const fmtMoney = (n: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);
const fmtMoneyK = (n: number) => (n >= 1000 ? `₦${Math.round(n / 1000)}k` : `₦${Math.round(n || 0)}`);
const shortDate = (s: string) => { const d = new Date(s); return isNaN(+d) ? s : d.toLocaleDateString("en-NG", { month: "short", day: "numeric" }); };
const isoDaysAgo = (days: number) => new Date(Date.now() - days * 864e5).toISOString().split("T")[0];
const today = () => new Date().toISOString().split("T")[0];

const RANGES = [
  { label: "7D", days: 7 },
  { label: "30D", days: 30 },
  { label: "90D", days: 90 },
];

export default function AdminAnalyticsPage() {
  const access = useStaffAccess();
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [sales, setSales] = useState<SalesRow[]>([]);
  const [range, setRange] = useState(30);
  const [loading, setLoading] = useState(true);
  const [salesLoading, setSalesLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const fetchDashboard = useCallback(async () => {
    setLoading(true); setError(null);
    try {
      const res = await adminFetch("/api/v1/admin/analytics/dashboard");
      if (res.ok) { const r = await res.json(); setStats(r?.data || null); }
      else setError(`API error ${res.status}`);
    } catch { setError("Failed to load analytics data"); }
    finally { setLoading(false); }
  }, []);

  const fetchSales = useCallback(async (days: number) => {
    setSalesLoading(true);
    try {
      const res = await adminFetch(`/api/v1/admin/analytics/sales?start_date=${isoDaysAgo(days)}&end_date=${today()}`);
      if (res.ok) { const r = await res.json(); setSales(r?.data?.daily_sales || []); }
    } catch { /* keep prior series on transient error */ }
    finally { setSalesLoading(false); }
  }, []);

  useEffect(() => { fetchDashboard(); }, [fetchDashboard]);
  useEffect(() => { fetchSales(range); }, [range, fetchSales]);

  const handleExport = async () => {
    try {
      const res = await adminFetch("/api/v1/admin/export/events");
      if (res.ok) {
        const blob = await res.blob();
        const url = window.URL.createObjectURL(blob);
        const a = document.createElement("a"); a.href = url;
        a.download = `analytics-${today()}.csv`; a.click();
        window.URL.revokeObjectURL(url);
      }
    } catch (e: any) { console.error("Export error", e); }
  };

  // ---- derived -------------------------------------------------------------
  const sold = stats?.total_tickets_sold || 0;
  const scanned = stats?.total_tickets_scanned || 0;
  const scanPct = sold ? Math.round((scanned / sold) * 100) : 0;
  const aov = stats?.total_orders ? (stats.total_revenue || 0) / stats.total_orders : 0;

  const salesChart = useMemo(
    () => sales.map(s => ({ date: shortDate(s.date), revenue: s.total_revenue || 0, orders: s.order_count || 0 })),
    [sales]
  );
  const rangeRevenue = useMemo(() => sales.reduce((a, s) => a + (s.total_revenue || 0), 0), [sales]);
  const rangeOrders = useMemo(() => sales.reduce((a, s) => a + (s.order_count || 0), 0), [sales]);

  const topBars = useMemo(
    () => (stats?.top_events || []).slice(0, 6).map(e => ({
      name: e.name.length > 20 ? e.name.slice(0, 19) + "…" : e.name,
      revenue: e.revenue || 0, tickets: e.tickets_sold || 0,
    })),
    [stats]
  );
  const checkin = useMemo(
    () => [{ name: "Scanned", value: scanned }, { name: "Not scanned", value: Math.max(sold - scanned, 0) }],
    [sold, scanned]
  );

  const KPIS = stats ? [
    { icon: DollarSign,   label: "Total Revenue", value: fmtMoney(stats.total_revenue || 0), sub: `${fmtMoney(stats.revenue_this_month || 0)} this month`, color: GREEN },
    { icon: Ticket,       label: "Tickets Sold",  value: fmt(sold),                          sub: `${scanPct}% checked in`, color: VIOLET },
    { icon: ShoppingCart, label: "Orders",        value: fmt(stats.total_orders || 0),       sub: `${fmt(stats.orders_this_month || 0)} this month`, color: BLUE },
    { icon: Calendar,     label: "Events",        value: fmt(stats.total_events || 0),       sub: `${fmt(stats.active_events || 0)} active`, color: AMBER },
  ] : [];

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: AMBER }}>Insights</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Analytics</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Platform performance at a glance</p>
        </div>
        <div className="flex gap-2">
          <button onClick={() => { fetchDashboard(); fetchSales(range); }} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <RefreshCw size={14} /> Refresh
          </button>
          {access.has("reports_export") && (<button onClick={handleExport} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <Download size={14} /> Export
          </button>)}
        </div>
      </div>

      {loading && (
        <div className="flex justify-center py-16">
          <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: AMBER, borderTopColor: "transparent" }} />
        </div>
      )}

      {error && !loading && (
        <div className="p-4 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>
          {error}
          <button onClick={fetchDashboard} className="ml-3 underline">Try Again</button>
        </div>
      )}

      {!loading && !error && stats && (
        <>
          {/* KPI row */}
          <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
            {KPIS.map(s => (
              <div key={s.label} style={{ ...card, padding: 20 }}>
                <div className="w-9 h-9 rounded-xl flex items-center justify-center mb-3"
                  style={{ background: `${s.color}22` }}>
                  <s.icon size={18} style={{ color: s.color }} />
                </div>
                <p className="text-xl font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
                <p className="text-xs font-medium mt-0.5" style={{ color: "#94a3b8" }}>{s.label}</p>
                <p className="text-xs mt-0.5" style={{ color: "#475569" }}>{s.sub}</p>
              </div>
            ))}
          </div>

          {/* Revenue & orders trend */}
          <div style={{ ...card, padding: 24 }}>
            <div className="flex flex-wrap items-center justify-between gap-3 mb-1">
              <div className="flex items-center gap-2">
                <TrendingUp size={18} style={{ color: AMBER }} />
                <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Revenue &amp; Orders</h3>
              </div>
              <div className="flex gap-1 p-1 rounded-xl" style={{ background: "rgba(255,255,255,0.04)" }}>
                {RANGES.map(r => (
                  <button key={r.days} onClick={() => setRange(r.days)}
                    className="px-3 py-1 rounded-lg text-xs font-semibold transition-all"
                    style={{ background: range === r.days ? AMBER : "transparent", color: range === r.days ? "#0f1729" : "#64748b" }}>
                    {r.label}
                  </button>
                ))}
              </div>
            </div>
            <div className="flex flex-wrap gap-6 mb-4">
              <div><span className="text-lg font-bold" style={{ color: GREEN }}>{fmtMoney(rangeRevenue)}</span><span className="text-xs ml-2" style={{ color: "#64748b" }}>revenue</span></div>
              <div><span className="text-lg font-bold" style={{ color: BLUE }}>{fmt(rangeOrders)}</span><span className="text-xs ml-2" style={{ color: "#64748b" }}>orders</span></div>
            </div>
            <div style={{ width: "100%", height: 300, position: "relative" }}>
              {salesLoading && (
                <div className="absolute inset-0 flex items-center justify-center z-10">
                  <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: AMBER, borderTopColor: "transparent" }} />
                </div>
              )}
              {salesChart.length === 0 ? (
                <div className="flex items-center justify-center h-full text-sm" style={{ color: "#64748b" }}>No sales in this period</div>
              ) : (
                <ResponsiveContainer>
                  <ComposedChart data={salesChart} margin={{ top: 8, right: 8, bottom: 0, left: 8 }}>
                    <defs>
                      <linearGradient id="revFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor={GREEN} stopOpacity={0.35} />
                        <stop offset="100%" stopColor={GREEN} stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.06)" vertical={false} />
                    <XAxis dataKey="date" tick={axis} tickLine={false} axisLine={false} />
                    <YAxis yAxisId="rev" tick={axis} tickLine={false} axisLine={false} tickFormatter={fmtMoneyK} width={48} />
                    <YAxis yAxisId="ord" orientation="right" tick={axis} tickLine={false} axisLine={false} allowDecimals={false} width={28} />
                    <Tooltip
                      contentStyle={tooltipStyle} cursor={{ fill: "rgba(255,255,255,0.04)" }}
                      formatter={(v: any, n: any) => n === "revenue" ? [fmtMoney(v), "Revenue"] : [fmt(v), "Orders"]}
                    />
                    <Bar yAxisId="ord" dataKey="orders" fill={BLUE} radius={[4, 4, 0, 0]} maxBarSize={26} opacity={0.85} />
                    <Area yAxisId="rev" type="monotone" dataKey="revenue" stroke={GREEN} strokeWidth={2} fill="url(#revFill)" />
                  </ComposedChart>
                </ResponsiveContainer>
              )}
            </div>
          </div>

          {/* Check-in + secondary KPIs */}
          <div className="grid grid-cols-1 lg:grid-cols-3 gap-4">
            <div style={{ ...card, padding: 24 }}>
              <div className="flex items-center gap-2 mb-4">
                <ScanLine size={18} style={{ color: AMBER }} />
                <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Check-in Rate</h3>
              </div>
              <div style={{ width: "100%", height: 180, position: "relative" }}>
                <ResponsiveContainer>
                  <PieChart>
                    <Pie data={checkin} dataKey="value" nameKey="name" cx="50%" cy="50%" innerRadius={58} outerRadius={80} paddingAngle={2} stroke="none">
                      <Cell fill={GREEN} />
                      <Cell fill="rgba(255,255,255,0.08)" />
                    </Pie>
                    <Tooltip contentStyle={tooltipStyle} formatter={(v: any, n: any) => [fmt(v), n]} />
                  </PieChart>
                </ResponsiveContainer>
                <div className="absolute inset-0 flex flex-col items-center justify-center pointer-events-none">
                  <span className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>{scanPct}%</span>
                  <span className="text-xs" style={{ color: "#64748b" }}>scanned</span>
                </div>
              </div>
              <div className="flex justify-center gap-5 mt-2 text-xs">
                <span style={{ color: "#94a3b8" }}><span className="inline-block w-2 h-2 rounded-full mr-1.5" style={{ background: GREEN }} />{fmt(scanned)} in</span>
                <span style={{ color: "#94a3b8" }}><span className="inline-block w-2 h-2 rounded-full mr-1.5" style={{ background: "rgba(255,255,255,0.2)" }} />{fmt(Math.max(sold - scanned, 0))} pending</span>
              </div>
            </div>

            {/* Top events bar */}
            <div style={{ ...card, padding: 24 }} className="lg:col-span-2">
              <div className="flex items-center gap-2 mb-4">
                <Activity size={18} style={{ color: AMBER }} />
                <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Top Events by Revenue</h3>
              </div>
              {topBars.length ? (
                <div style={{ width: "100%", height: 220 }}>
                  <ResponsiveContainer>
                    <BarChart data={topBars} layout="vertical" margin={{ top: 0, right: 16, bottom: 0, left: 8 }}>
                      <CartesianGrid strokeDasharray="3 3" stroke="rgba(255,255,255,0.06)" horizontal={false} />
                      <XAxis type="number" tick={axis} tickLine={false} axisLine={false} tickFormatter={fmtMoneyK} />
                      <YAxis type="category" dataKey="name" tick={axis} tickLine={false} axisLine={false} width={130} />
                      <Tooltip contentStyle={tooltipStyle} cursor={{ fill: "rgba(255,255,255,0.04)" }}
                        formatter={(v: any, n: any) => n === "revenue" ? [fmtMoney(v), "Revenue"] : [fmt(v), "Tickets"]} />
                      <Bar dataKey="revenue" fill={AMBER} radius={[0, 4, 4, 0]} maxBarSize={22} />
                    </BarChart>
                  </ResponsiveContainer>
                </div>
              ) : (
                <p className="text-sm text-center py-12" style={{ color: "#64748b" }}>No event data available</p>
              )}
            </div>
          </div>

          {/* Secondary metric strip */}
          <div className="grid grid-cols-2 md:grid-cols-4 gap-4">
            {[
              { label: "Avg. Order Value", value: fmtMoney(aov), color: BLUE },
              { label: "Tickets Scanned", value: fmt(scanned), color: GREEN },
              { label: "Revenue This Month", value: fmtMoney(stats.revenue_this_month || 0), color: VIOLET },
              { label: "Active Events", value: fmt(stats.active_events || 0), color: AMBER },
            ].map(s => (
              <div key={s.label} style={{ ...card, padding: 16 }}>
                <p className="text-lg font-bold" style={{ color: s.color }}>{s.value}</p>
                <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{s.label}</p>
              </div>
            ))}
          </div>

          {/* Recent orders */}
          <div style={{ ...card, overflow: "hidden" }}>
            <div className="flex items-center gap-2 px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
              <ShoppingCart size={16} style={{ color: AMBER }} />
              <h3 className="text-sm font-bold" style={{ color: "#f1f5f9" }}>Recent Orders</h3>
            </div>
            {stats.recent_orders?.length ? (
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                      {["Order", "Event", "Amount", "Status", "Date"].map(h => (
                        <th key={h} className="text-left px-5 py-3 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {stats.recent_orders.slice(0, 8).map(o => (
                      <tr key={o.id} className="border-b hover:bg-white/[0.02] transition-colors" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                        <td className="px-5 py-3 font-mono text-xs font-medium" style={{ color: "#f1f5f9" }}>{o.code}</td>
                        <td className="px-5 py-3 text-xs max-w-[180px] truncate" style={{ color: "#94a3b8" }}>{o.event_name || "—"}</td>
                        <td className="px-5 py-3 text-xs font-bold" style={{ color: AMBER }}>
                          {o.total_amount === 0 ? <span style={{ color: GREEN }}>Free</span> : fmtMoney(o.total_amount)}
                        </td>
                        <td className="px-5 py-3">
                          <span className="text-xs font-semibold px-2 py-0.5 rounded-full"
                            style={{ background: o.status === "paid" ? "rgba(16,185,129,0.15)" : "rgba(245,158,11,0.15)", color: o.status === "paid" ? GREEN : AMBER }}>
                            {o.status === "paid" ? "Paid" : (o.status || "—")}
                          </span>
                        </td>
                        <td className="px-5 py-3 text-xs whitespace-nowrap" style={{ color: "#64748b" }}>
                          {o.created_at ? new Date(o.created_at).toLocaleDateString("en-NG", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" }) : "—"}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <div className="text-center py-12">
                <Users size={28} className="mx-auto mb-2" style={{ color: "#334155" }} />
                <p className="text-sm" style={{ color: "#64748b" }}>No recent orders</p>
              </div>
            )}
          </div>
        </>
      )}
    </div>
  );
}
