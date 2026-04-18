"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { Ticket, User, LogOut, ChevronRight, CheckCircle2, Clock, XCircle, CalendarDays, Settings, TrendingUp } from "lucide-react";
import { Button, Card, Badge, Spinner } from "@/components/ui";
import { ROUTES, formatCurrency, formatDate } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { ordersApi, userApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

type Tab = "tickets" | "orders" | "profile";

interface Order {
  id: string; code: string; event_name: string; event_date: string;
  total_amount: number; status: "pending" | "paid" | "cancelled" | "expired"; ticket_count: number;
}
interface Profile { first_name: string; last_name: string; email: string; phone?: string; is_verified: boolean; }

const MOCK_ORDERS: Order[] = [
  { id: "ord_1", code: "UDUX-7A3F", event_name: "Davido: 5IVE (Lagos)", event_date: "2026-07-18T20:00:00Z", total_amount: 80000, status: "paid", ticket_count: 2 },
  { id: "ord_2", code: "UDUX-8B4G", event_name: "Davido: 5IVE (Abuja)", event_date: "2026-07-25T20:00:00Z", total_amount: 30000, status: "pending", ticket_count: 1 },
];

const statusConfig = {
  paid:      { icon: CheckCircle2, variant: "success" as const, label: "Paid" },
  pending:   { icon: Clock, variant: "warning" as const, label: "Pending" },
  cancelled: { icon: XCircle, variant: "error" as const, label: "Cancelled" },
  expired:   { icon: XCircle, variant: "default" as const, label: "Expired" },
};

export default function DashboardPage() {
  const router = useRouter();
  const { isAuthenticated, clearTokens } = useAuthStore();
  const [tab, setTab] = useState<Tab>("tickets");
  const [orders, setOrders] = useState<Order[]>([]);
  const [profile, setProfile] = useState<Profile | null>(null);
  const [loading, setLoading] = useState(true);
  const [editMode, setEditMode] = useState(false);
  const [editFirst, setEditFirst] = useState("");
  const [editLast, setEditLast] = useState("");
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    if (!isAuthenticated) { router.replace(ROUTES.LOGIN); return; }
    const load = async () => {
      try {
        const [ordersRes, profileRes] = await Promise.all([ordersApi.getMyOrders(), userApi.getProfile()]);
        setOrders(ordersRes.data.data ?? MOCK_ORDERS);
        setProfile(profileRes.data.data);
      } catch {
        setOrders(MOCK_ORDERS);
        setProfile({ first_name: "Ada", last_name: "Obi", email: "ada@gmail.com", is_verified: true });
      } finally { setLoading(false); }
    };
    load();
  }, [isAuthenticated, router]);

  const handleLogout = () => { clearTokens(); router.push(ROUTES.HOME); };

  const handleSaveProfile = async () => {
    setSaving(true);
    try {
      await userApi.updateProfile({ first_name: editFirst, last_name: editLast });
      setProfile(p => p ? { ...p, first_name: editFirst, last_name: editLast } : p);
      setEditMode(false);
      toast.success("Profile updated");
    } catch { toast.error("Update failed"); }
    finally { setSaving(false); }
  };

  const paidOrders = orders.filter(o => o.status === "paid");
  const totalSpent = paidOrders.reduce((s, o) => s + o.total_amount, 0);

  if (loading) return <div className="min-h-screen flex items-center justify-center"><Spinner className="w-10 h-10" /></div>;

  return (
    <div className="min-h-screen pb-20">
      {/* Sticky header */}
      <div className="sticky top-0 z-30 bg-[var(--color-background)]/95 backdrop-blur-sm border-b border-[var(--color-border)] px-4 py-3">
        <div className="max-w-2xl mx-auto flex items-center justify-between">
          <div className="flex items-center gap-2.5">
            <div className="w-9 h-9 rounded-full bg-[var(--color-primary)]/20 border border-[var(--color-primary)]/30 flex items-center justify-center">
              <span className="text-sm font-bold text-[var(--color-primary)]">{profile?.first_name?.[0] ?? "U"}</span>
            </div>
            <div>
              <div className="text-sm font-semibold">{profile?.first_name} {profile?.last_name}</div>
              <div className="text-xs text-[var(--color-text-muted)]">{profile?.email}</div>
            </div>
          </div>
          <button onClick={handleLogout} className="p-2 text-[var(--color-text-muted)] hover:text-[var(--color-text)]">
            <LogOut className="w-4 h-4" />
          </button>
        </div>
      </div>

      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="max-w-2xl mx-auto px-4 py-6">
        {/* Stats */}
        <motion.div variants={staggerItem} className="grid grid-cols-3 gap-3 mb-6">
          {[
            { label: "Tickets", value: paidOrders.reduce((s, o) => s + o.ticket_count, 0) },
            { label: "Spent", value: formatCurrency(totalSpent) },
            { label: "Events", value: paidOrders.length },
          ].map(s => (
            <Card key={s.label} className="p-3 text-center">
              <div className="text-xl font-black">{s.value}</div>
              <div className="text-xs text-[var(--color-text-muted)] mt-0.5">{s.label}</div>
            </Card>
          ))}
        </motion.div>

        {/* Tab nav */}
        <motion.div variants={staggerItem} className="flex gap-1 bg-[var(--color-surface-2)] p-1 rounded-xl mb-5">
          {([["tickets", "Tickets", Ticket], ["orders", "Orders", CalendarDays], ["profile", "Profile", User]] as const).map(([id, label, Icon]) => (
            <button key={id} onClick={() => setTab(id)}
              className={`flex-1 flex items-center justify-center gap-1.5 py-2 px-3 rounded-lg text-sm font-medium transition-colors ${tab === id ? "bg-[var(--color-surface-1)] text-[var(--color-text)] shadow-sm" : "text-[var(--color-text-muted)] hover:text-[var(--color-text)]"}`}>
              <Icon className="w-3.5 h-3.5" />{label}
            </button>
          ))}
        </motion.div>

        {/* Tickets tab */}
        {tab === "tickets" && (
          <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="space-y-3">
            {paidOrders.length === 0 ? (
              <div className="py-12 text-center">
                <Ticket className="w-12 h-12 text-[var(--color-border)] mx-auto mb-3" />
                <p className="text-[var(--color-text-muted)]">No tickets yet</p>
                <Button variant="primary" className="mt-4" onClick={() => router.push(ROUTES.EVENTS)}>Browse Events</Button>
              </div>
            ) : paidOrders.map(order => (
              <motion.div variants={staggerItem} key={order.id}>
                <Link href={`/orders/${order.id}`}
                  className="flex items-center justify-between p-4 bg-[var(--color-surface-1)] border border-[var(--color-border)] rounded-xl hover:border-[var(--color-primary)]/40 transition-colors group">
                  <div>
                    <div className="font-semibold text-sm">{order.event_name}</div>
                    <div className="text-xs text-[var(--color-text-muted)] mt-0.5">{formatDate(order.event_date)}</div>
                    <div className="text-xs text-[var(--color-primary)] font-medium mt-1">{order.ticket_count} ticket{order.ticket_count !== 1 ? "s" : ""}</div>
                  </div>
                  <ChevronRight className="w-4 h-4 text-[var(--color-text-muted)] group-hover:text-[var(--color-text)] transition-colors" />
                </Link>
              </motion.div>
            ))}
          </motion.div>
        )}

        {/* Orders tab */}
        {tab === "orders" && (
          <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="space-y-3">
            {orders.map(order => {
              const cfg = statusConfig[order.status];
              return (
                <motion.div variants={staggerItem} key={order.id}>
                  <Card className="p-4">
                    <div className="flex items-start justify-between gap-3">
                      <div>
                        <div className="font-semibold text-sm">{order.event_name}</div>
                        <div className="font-mono text-xs text-[var(--color-primary)] mt-0.5">{order.code}</div>
                        <div className="text-xs text-[var(--color-text-muted)] mt-0.5">{formatDate(order.event_date)}</div>
                      </div>
                      <div className="flex flex-col items-end gap-1.5">
                        <Badge variant={cfg.variant}>{cfg.label}</Badge>
                        <span className="text-sm font-bold">{formatCurrency(order.total_amount)}</span>
                      </div>
                    </div>
                  </Card>
                </motion.div>
              );
            })}
          </motion.div>
        )}

        {/* Profile tab */}
        {tab === "profile" && profile && (
          <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="space-y-4">
            <Card>
              <div className="flex items-center justify-between mb-4">
                <h3 className="font-bold">Account Details</h3>
                <button onClick={() => { if (editMode) { handleSaveProfile(); } else { setEditFirst(profile.first_name); setEditLast(profile.last_name); setEditMode(true); } }}
                  className="text-xs text-[var(--color-primary)] hover:underline font-medium">
                  {editMode ? (saving ? "Saving..." : "Save") : "Edit"}
                </button>
              </div>
              <div className="space-y-3">
                {[
                  { label: "First Name", value: editMode ? editFirst : profile.first_name, editable: true, setter: setEditFirst },
                  { label: "Last Name", value: editMode ? editLast : profile.last_name, editable: true, setter: setEditLast },
                  { label: "Email", value: profile.email, editable: false, setter: () => {} },
                  { label: "Phone", value: profile.phone ?? "Not set", editable: false, setter: () => {} },
                ].map(f => (
                  <div key={f.label}>
                    <div className="text-xs text-[var(--color-text-muted)] mb-1">{f.label}</div>
                    {editMode && f.editable ? (
                      <input value={f.value} onChange={e => f.setter(e.target.value)}
                        className="w-full bg-[var(--color-surface-2)] border border-[var(--color-border)] rounded-lg px-3 py-2 text-sm focus:border-[var(--color-primary)] focus:outline-none" />
                    ) : (
                      <div className="text-sm font-medium">{f.value}</div>
                    )}
                  </div>
                ))}
              </div>
              {profile.is_verified && (
                <div className="flex items-center gap-1.5 mt-4 text-xs text-[var(--color-primary)]">
                  <CheckCircle2 className="w-3.5 h-3.5" />Email verified
                </div>
              )}
            </Card>
            <Button variant="destructive" className="w-full" onClick={handleLogout}>
              <LogOut className="w-4 h-4 mr-2" /> Sign Out
            </Button>
          </motion.div>
        )}
      </motion.div>
    </div>
  );
}
