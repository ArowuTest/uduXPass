"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { LayoutDashboard, CalendarDays, Ticket, Users, Settings, LogOut, Download, Search, TrendingUp } from "lucide-react";
import { Button, Input, Card, Badge, Spinner } from "@/components/ui";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { adminApi } from "@/api";
import { AreaChart, Area, XAxis, YAxis, Tooltip, ResponsiveContainer } from "recharts";
import { toast } from "sonner";

const STATS = [
  { label: "Total Revenue", value: "₦42.6M", change: "+18%", icon: TrendingUp },
  { label: "Tickets Sold", value: "3,847", change: "+12%", icon: Ticket },
  { label: "Active Events", value: "3", change: "", icon: CalendarDays },
  { label: "Total Users", value: "5,291", change: "+24%", icon: Users },
];

const SALES_DATA = [
  { day: "Mon", sales: 145000 }, { day: "Tue", sales: 380000 }, { day: "Wed", sales: 210000 },
  { day: "Thu", sales: 520000 }, { day: "Fri", sales: 890000 }, { day: "Sat", sales: 1200000 }, { day: "Sun", sales: 640000 },
];

const EVENTS = [
  { name: "Lagos", sold: 3847, quota: 6000 },
  { name: "Abuja", sold: 1280, quota: 4000 },
  { name: "Port Harcourt", sold: 420, quota: 3000 },
];

const RECENT_ORDERS = [
  { id: "UDUX-7A3F", user: "Ada Obi", email: "ada@gmail.com", event: "Lagos", amount: 80000, status: "paid", time: "2 min ago" },
  { id: "UDUX-8B4G", user: "Chidi Eze", email: "chidi@gmail.com", event: "Abuja", amount: 15000, status: "paid", time: "5 min ago" },
  { id: "UDUX-9C5H", user: "Kemi Addo", email: "kemi@gmail.com", event: "Lagos", amount: 150000, status: "pending", time: "8 min ago" },
  { id: "UDUX-1D6I", user: "Emeka Nwodi", email: "emeka@gmail.com", event: "PH", amount: 10000, status: "failed", time: "12 min ago" },
];

const statusBadge: Record<string, "success" | "warning" | "error"> = {
  paid: "success", pending: "warning", failed: "error",
};

const navItems = [
  { icon: LayoutDashboard, label: "Dashboard", active: true },
  { icon: CalendarDays, label: "Events" },
  { icon: Ticket, label: "Orders" },
  { icon: Users, label: "Users" },
  { icon: Settings, label: "Settings" },
];

export default function AdminDashboardPage() {
  const router = useRouter();
  const [search, setSearch] = useState("");

  const filtered = RECENT_ORDERS.filter(o =>
    o.id.toLowerCase().includes(search.toLowerCase()) ||
    o.user.toLowerCase().includes(search.toLowerCase())
  );

  const handleLogout = () => {
    localStorage.removeItem("admin_token");
    router.push(ROUTES.ADMIN_LOGIN);
  };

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
              <p className="text-sm text-[var(--color-text-muted)]">Davido 5-City Tour 2026</p>
            </div>
            <Button variant="outline" size="sm" onClick={() => toast.success("Export started")}><Download className="w-3.5 h-3.5 mr-1.5" />Export CSV</Button>
          </motion.div>

          {/* Stats */}
          <motion.div variants={staggerItem} className="grid grid-cols-2 lg:grid-cols-4 gap-4 mb-8">
            {STATS.map(s => (
              <Card key={s.label} className="p-5">
                <div className="flex items-center justify-between mb-3">
                  <span className="text-xs text-[var(--color-text-muted)]">{s.label}</span>
                  <s.icon className="w-4 h-4 text-[var(--color-primary)]" />
                </div>
                <div className="text-2xl font-black mb-1">{s.value}</div>
                {s.change && <div className="text-xs text-[var(--color-primary)]">{s.change} this week</div>}
              </Card>
            ))}
          </motion.div>

          <div className="grid lg:grid-cols-3 gap-6 mb-8">
            {/* Sales chart */}
            <motion.div variants={staggerItem} className="lg:col-span-2">
              <Card>
                <h2 className="font-bold mb-4">Sales This Week</h2>
                <ResponsiveContainer width="100%" height={200}>
                  <AreaChart data={SALES_DATA}>
                    <defs>
                      <linearGradient id="grad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="5%" stopColor="oklch(0.75 0.20 45)" stopOpacity={0.3} />
                        <stop offset="95%" stopColor="oklch(0.75 0.20 45)" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <XAxis dataKey="day" tick={{ fontSize: 11, fill: "oklch(0.65 0.04 270)" }} axisLine={false} tickLine={false} />
                    <YAxis hide />
                    <Tooltip formatter={(v) => [formatCurrency(Number(v ?? 0)), "Revenue"]}
                      contentStyle={{ background: "oklch(0.12 0.015 270)", border: "1px solid oklch(0.22 0.025 270)", borderRadius: 8, fontSize: 12 }} />
                    <Area type="monotone" dataKey="sales" stroke="oklch(0.75 0.20 45)" strokeWidth={2} fill="url(#grad)" />
                  </AreaChart>
                </ResponsiveContainer>
              </Card>
            </motion.div>

            {/* Event capacity */}
            <motion.div variants={staggerItem}>
              <Card>
                <h2 className="font-bold mb-4">Event Capacity</h2>
                <div className="space-y-5">
                  {EVENTS.map(ev => {
                    const pct = Math.round((ev.sold / ev.quota) * 100);
                    return (
                      <div key={ev.name}>
                        <div className="flex justify-between text-xs mb-1.5">
                          <span className="font-medium">{ev.name}</span>
                          <span className="text-[var(--color-text-muted)] font-mono">{pct}%</span>
                        </div>
                        <div className="w-full h-1.5 rounded-full bg-[var(--color-border)]">
                          <div className="h-1.5 rounded-full bg-[var(--color-primary)] transition-all" style={{ width: `${pct}%` }} />
                        </div>
                        <div className="flex justify-between text-xs text-[var(--color-text-muted)] mt-1">
                          <span>{ev.sold.toLocaleString()} sold</span><span>{ev.quota.toLocaleString()} cap</span>
                        </div>
                      </div>
                    );
                  })}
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
              <div className="overflow-x-auto">
                <table className="w-full text-sm">
                  <thead>
                    <tr className="text-xs text-[var(--color-text-muted)] border-b border-[var(--color-border)]">
                      {["Order", "Customer", "Event", "Amount", "Status", "Time"].map(h => (
                        <th key={h} className={`pb-2 font-medium ${h === "Amount" || h === "Status" || h === "Time" ? "text-right" : "text-left"}`}>{h}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-[var(--color-border)]/40">
                    {filtered.map(o => (
                      <tr key={o.id} className="hover:bg-[var(--color-surface-2)]/50 transition-colors">
                        <td className="py-3 font-mono text-xs text-[var(--color-primary)]">{o.id}</td>
                        <td className="py-3"><div className="text-xs font-medium">{o.user}</div><div className="text-xs text-[var(--color-text-muted)]">{o.email}</div></td>
                        <td className="py-3 text-xs text-[var(--color-text-muted)]">{o.event}</td>
                        <td className="py-3 text-right text-xs font-medium">{formatCurrency(o.amount)}</td>
                        <td className="py-3 text-right"><Badge variant={statusBadge[o.status] ?? "default"} className="text-xs">{o.status}</Badge></td>
                        <td className="py-3 text-right text-xs text-[var(--color-text-muted)]">{o.time}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </Card>
          </motion.div>
        </motion.div>
      </main>
    </div>
  );
}
