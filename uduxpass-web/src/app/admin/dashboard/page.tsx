"use client";

import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { LayoutDashboard, CalendarDays, Ticket, Users, Settings, LogOut, Download, Search, TrendingUp, RefreshCw } from "lucide-react";
import { Button, Input, Card, Badge } from "@/components/ui";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { AreaChart, Area, XAxis, YAxis, Tooltip, ResponsiveContainer } from "recharts";
import { toast } from "sonner";
import { adminFetch } from "@/lib/adminFetch";

// Backend GET /api/v1/admin/analytics/dashboard response shape
interface DashboardStats {
  total_events?: number;
  active_events?: number;
  total_orders?: number;
  orders_this_month?: number;
  paid_orders?: number;
  total_revenue?: number;
  revenue_this_month?: number;
  total_tickets_sold?: number;
  total_tickets_scanned?: number;
  top_events?: { id: string; name: string; tickets_sold: number; revenue: number; event_date?: string; venue_city?: string; status?: string }[];
  recent_orders?: { id: string; code: string; customer_email?: string; total_amount: number; currency?: string; status: string; created_at: string }[];
}

const statusBadge: Record<string, "success" | "warning" | "error" | "default"> = {
  paid: "success", completed: "success", pending: "warning", failed: "error", cancelled: "error", refunded: "default",
};

const navItems = [
  { icon: LayoutDashboard, label: "Dashboard", active: true },
  { icon: CalendarDays, label: "Events" },
  { icon: Ticket, label: "Orders" },
  { icon: Users, label: "Users" },
  { icon: Settings, label: "Settings" },
];

const fmt = (n?: number) => new Intl.NumberFormat().format(n || 0);
const fmtMoney = (n?: number) => new Intl.NumberFormat("en-NG", { style: "currency", currency: "NGN", minimumFractionDigits: 0 }).format(n || 0);
const fmtDate = (s?: string) => !s ? "" : new Date(s).toLocaleString("en-NG", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" });

export default function AdminDashboardPage() {
  const router = useRouter();
  const [search, setSearch] = useState("");
  const [stats, setStats] = useState<DashboardStats | null>(null);
  const [loading, setLoading] = useState(true);

  const fetchStats = async () => {
    setLoading(true);
    try {
      const res = await adminFetch("/api/v1/admin/analytics/dashboard");
      if (res.ok) {
        const result = await res.json();
        // Backend returns { success, data: { total_events, total_revenue, ... } } — flat under data
        setStats(result?.data || null);
      }
    } catch {
      toast.error("Failed to load dashboard data");
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => { fetchStats(); }, []);

  const handleLogout = () => {
    // Fix #8: clear Zustand memory + cookie (no localStorage)
    import("@/store/auth").then(({ useAuthStore }) => useAuthStore.getState().clearAdmin());
    if (typeof document !== "undefined") {
      document.cookie = "admin_access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict; Secure";
    }
    router.push(ROUTES.ADMIN_LOGIN);
  };

  const statCards = [
    { label: "Total Revenue", value: fmtMoney(stats?.total_revenue), change: `${fmtMoney(stats?.revenue_this_month)} this month`, icon: TrendingUp },
    { label: "Tickets Sold", value: fmt(stats?.total_tickets_sold), change: `${fmt(stats?.total_tickets_scanned)} scanned`, icon: Ticket },
    { label: "Active Events", value: fmt(stats?.active_events), change: `${fmt(stats?.total_events)} total`, icon: CalendarDays },
    { label: "Total Orders", value: fmt(stats?.total_orders), change: `${fmt(stats?.orders_this_month)} this month`, icon: Users },
  ];

  const filteredOrders = (stats?.recent_orders || []).filter(o =>
    !search ||
    o.code.toLowerCase().includes(search.toLowerCase()) ||
    (o.customer_email || "").toLowerCase().includes(search.toLowerCase())
  );

  return (
    <div className="min-h-screen bg-[var(--color-background)] flex">
      {/* Sidebar */}
      <aside className="fixed left-0 top-0 bottom-0 w-56 bg-[var(--color-surface-1)] border-r border-[var(--color-border)] z-40 flex flex-col">
        <div className="p-4 border-b border-[var(--color-border)]">
          <div className="flex items-center gap-2">
            <div className="w-7 h-7 rounded-lg bg-[var(--color-primary)] flex items-center justify-center">
              <Ticket className="w-3.5 h-3.5 text-[var(--color-primary-fg)]" />
            </div>
            <span className="font-bold text-sm">uduXPass <span className="text-[var(--color-primary)]">Admin</span></span>
          </div>
        </div>
        <nav className="flex-1 p-3 space-y-0.5">
          {navItems.map(item => (
            <button key={item.label}
              className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm transition-colors ${item.active ? "bg-[var(--color-primary)]/15 text-[var(--color-primary)] font-medium" : "text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)]"}`}>
              <item.icon className="w-4 h-4" />{item.label}
            </button>
          ))}
        </nav>
        <div className="p-3 border-t border-[var(--color-border)]">
          <button onClick={handleLogout}
            className="w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] transition-colors">
            <LogOut className="w-4 h-4" /> Sign Out
          </button>
        </div>
      </aside>

      {/* Main content */}
      <main className="ml-56 flex-1 p-8">
        <motion.div variants={staggerContainer} initial="hidden" animate="visible">
          {/* Header */}
          <motion.div variants={staggerItem} className="flex items-center justify-between mb-8">
            <div>
              <h1 className="text-2xl font-black">Command Centre</h1>
              <p className="text-sm text-[var(--color-text-muted)]">Platform Events 2026</p>
            </div>
            <div className="flex gap-2">
              <Button variant="outline" size="sm" onClick={fetchStats} disabled={loading}>
                <RefreshCw className={`w-3.5 h-3.5 mr-1.5 ${loading ? "animate-spin" : ""}`} />Refresh
              </Button>
              <Button variant="outline" size="sm" onClick={() => toast.info("Export available in the Analytics page")}>
                <Download className="w-3.5 h-3.5 mr-1.5" />Export CSV
              </Button>
            </div>
          </motion.div>

          {/* Stats */}
          <motion.div variants={staggerItem} className="grid grid-cols-2 lg:grid-cols-4 gap-4 mb-8">
            {statCards.map(s => (
              <Card key={s.label} className="p-5">
                <div className="flex items-center justify-between mb-3">
                  <span className="text-xs text-[var(--color-text-muted)]">{s.label}</span>
                  <s.icon className="w-4 h-4 text-[var(--color-primary)]" />
                </div>
                <div className="text-2xl font-black mb-1">
                  {loading ? <span className="inline-block w-16 h-6 rounded bg-[var(--color-border)] animate-pulse" /> : s.value}
                </div>
                {s.change && <div className="text-xs text-[var(--color-text-muted)]">{s.change}</div>}
              </Card>
            ))}
          </motion.div>

          <div className="grid lg:grid-cols-3 gap-6 mb-8">
            {/* Top events chart */}
            <motion.div variants={staggerItem} className="lg:col-span-2">
              <Card>
                <h2 className="font-bold mb-4">Top Events by Revenue</h2>
                {loading ? (
                  <div className="h-48 flex items-center justify-center">
                    <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin border-[var(--color-primary)]" />
                  </div>
                ) : stats?.top_events?.length ? (
                  <ResponsiveContainer width="100%" height={200}>
                    <AreaChart data={stats.top_events.slice(0, 7).map(ev => ({ name: ev.name.slice(0, 12), revenue: ev.revenue }))}>
                      <defs>
                        <linearGradient id="grad" x1="0" y1="0" x2="0" y2="1">
                          <stop offset="5%" stopColor="oklch(0.75 0.20 45)" stopOpacity={0.3} />
                          <stop offset="95%" stopColor="oklch(0.75 0.20 45)" stopOpacity={0} />
                        </linearGradient>
                      </defs>
                      <XAxis dataKey="name" tick={{ fontSize: 10, fill: "oklch(0.65 0.04 270)" }} axisLine={false} tickLine={false} />
                      <YAxis hide />
                      <Tooltip formatter={(v) => [fmtMoney(Number(v ?? 0)), "Revenue"]}
                        contentStyle={{ background: "oklch(0.12 0.015 270)", border: "1px solid oklch(0.22 0.025 270)", borderRadius: 8, fontSize: 12 }} />
                      <Area type="monotone" dataKey="revenue" stroke="oklch(0.75 0.20 45)" strokeWidth={2} fill="url(#grad)" />
                    </AreaChart>
                  </ResponsiveContainer>
                ) : (
                  <div className="h-48 flex items-center justify-center text-sm text-[var(--color-text-muted)]">No event data yet</div>
                )}
              </Card>
            </motion.div>

            {/* Top events list */}
            <motion.div variants={staggerItem}>
              <Card>
                <h2 className="font-bold mb-4">Top Events</h2>
                <div className="space-y-4">
                  {loading ? (
                    [1,2,3].map(i => <div key={i} className="h-10 rounded bg-[var(--color-border)] animate-pulse" />)
                  ) : stats?.top_events?.slice(0, 5).map(ev => {
                    const capacity = ev.tickets_sold || 0;
                    return (
                      <div key={ev.id}>
                        <div className="flex justify-between text-xs mb-1.5">
                          <span className="font-medium truncate max-w-[120px]">{ev.name}</span>
                          <span className="text-[var(--color-primary)] font-mono">{fmt(ev.tickets_sold)}</span>
                        </div>
                        <div className="text-xs text-[var(--color-text-muted)]">{fmtMoney(ev.revenue)}</div>
                      </div>
                    );
                  }) || <p className="text-sm text-[var(--color-text-muted)]">No events yet</p>}
                </div>
              </Card>
            </motion.div>
          </div>

          {/* Recent orders */}
          <motion.div variants={staggerItem}>
            <Card>
              <div className="flex items-center justify-between mb-4">
                <h2 className="font-bold">Recent Orders</h2>
                <Input placeholder="Search orders..." value={search} onChange={e => setSearch(e.target.value)}
                  leftIcon={<Search className="w-3.5 h-3.5" />} className="w-52 h-8 text-xs py-1.5" />
              </div>
              {loading ? (
                <div className="space-y-2">
                  {[1,2,3,4].map(i => <div key={i} className="h-12 rounded bg-[var(--color-border)] animate-pulse" />)}
                </div>
              ) : (
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="text-xs text-[var(--color-text-muted)] border-b border-[var(--color-border)]">
                        {["Order", "Customer", "Amount", "Status", "Date"].map(h => (
                          <th key={h} className={`pb-2 font-medium ${h === "Amount" || h === "Status" || h === "Date" ? "text-right" : "text-left"}`}>{h}</th>
                        ))}
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-[var(--color-border)]/40">
                      {filteredOrders.length ? filteredOrders.map(o => (
                        <tr key={o.id} className="hover:bg-[var(--color-surface-2)]/50 transition-colors">
                          <td className="py-3 font-mono text-xs text-[var(--color-primary)]">{o.code}</td>
                          <td className="py-3 text-xs text-[var(--color-text-muted)]">{o.customer_email || "—"}</td>
                          <td className="py-3 text-right text-xs font-medium">{formatCurrency(o.total_amount)}</td>
                          <td className="py-3 text-right"><Badge variant={statusBadge[o.status] ?? "default"} className="text-xs">{o.status}</Badge></td>
                          <td className="py-3 text-right text-xs text-[var(--color-text-muted)]">{fmtDate(o.created_at)}</td>
                        </tr>
                      )) : (
                        <tr><td colSpan={5} className="py-8 text-center text-sm text-[var(--color-text-muted)]">No recent orders</td></tr>
                      )}
                    </tbody>
                  </table>
                </div>
              )}
            </Card>
          </motion.div>
        </motion.div>
      </main>
    </div>
  );
}
