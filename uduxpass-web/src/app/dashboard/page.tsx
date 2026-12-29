"use client";

import { eventTime } from "@/lib/eventTime";
import { useEffect, useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { Ticket, User, LogOut, ChevronRight, CheckCircle2, Clock, XCircle, CalendarDays, MapPin, ArrowRight, Sparkles } from "lucide-react";
import { Button, Card, Badge, Spinner } from "@/components/ui";
import Navbar from "@/components/layout/Navbar";
import { ROUTES, formatCurrency } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi, ordersApi, ticketsApi, userApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";
import { profileNameSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

type Tab = "tickets" | "orders" | "profile";

// DASH-02: individual ticket summary (not order summary)
interface TicketSummary {
  id: string;
  serial_number: string;
  status: "active" | "redeemed" | "cancelled" | "voided";
  event_name?: string;
  event_date?: string; doors_open?: string | null; venue_country?: string | null;
  venue_name?: string;
  venue_city?: string;
  tier_name?: string;
  tier_price?: number;
  redeemed_at?: string;
}

interface Order {
  // Backend serializes the order entity with event_title / event_event_date;
  // event_name / event_date are older aliases some responses carry. Read all.
  id: string; code: string;
  event_name?: string; event_date?: string; doors_open?: string | null; venue_country?: string | null;
  event_title?: string; event_event_date?: string;
  total_amount: number;
  status: "pending" | "paid" | "confirmed" | "cancelled" | "expired" | "refunded";
  ticket_count: number;
}
interface Profile { first_name: string; last_name: string; email?: string; phone?: string; email_verified?: boolean; phone_verified?: boolean; }

const ticketStatusMap = {
  active:    { label: "Valid",      variant: "success" as const,  Icon: CheckCircle2 },
  redeemed:  { label: "Redeemed",   variant: "default" as const,  Icon: CheckCircle2 },
  cancelled: { label: "Cancelled",  variant: "error"   as const,  Icon: XCircle       },
  voided:    { label: "Voided",     variant: "default" as const,  Icon: XCircle       },
};

const orderStatusConfig = {
  paid:      { icon: CheckCircle2, variant: "success" as const, label: "Paid" },
  confirmed: { icon: CheckCircle2, variant: "success" as const, label: "Confirmed" },
  pending:   { icon: Clock,        variant: "warning" as const, label: "Pending" },
  cancelled: { icon: XCircle,      variant: "error"   as const, label: "Cancelled" },
  expired:   { icon: XCircle,      variant: "default" as const, label: "Expired" },
  refunded:  { icon: XCircle,      variant: "default" as const, label: "Refunded" },
};

export default function DashboardPage() {
  const router = useRouter();
  const { accessToken, setAccessToken, clearTokens } = useAuthStore();
  const [tab, setTab] = useState<Tab>("tickets");

  // DASH-02: separate state for individual tickets vs. orders
  const [tickets, setTickets]   = useState<TicketSummary[]>([]);
  const [orders,  setOrders]    = useState<Order[]>([]);
  const [profile, setProfile]   = useState<Profile | null>(null);
  const [loading, setLoading]   = useState(true);
  const [authReady, setAuthReady] = useState(false);

  const [editMode,  setEditMode]  = useState(false);
  const [editFirst, setEditFirst] = useState("");
  const [editLast,  setEditLast]  = useState("");
  const [saving,    setSaving]    = useState(false);

  useEffect(() => {
    let cancelled = false;
    async function ensureSession() {
      if (accessToken) {
        setAuthReady(true);
        return;
      }
      try {
        const res = await authApi.refresh();
        const authPayload = res.data?.data ?? res.data;
        if (!authPayload?.access_token) throw new Error("missing access token");
        if (!cancelled) {
          // Access token is held in memory only (ISSUE-026). It is NOT written to a
          // JS-readable cookie: no Edge Middleware gates on it (proxy.ts only sets
          // CSP), so the cookie added only XSS exposure for no functional benefit.
          setAccessToken(authPayload.access_token);
          setAuthReady(true);
        }
      } catch {
        if (!cancelled) router.replace(ROUTES.LOGIN);
      }
    }
    void ensureSession();
    return () => { cancelled = true; };
  }, [accessToken, router, setAccessToken]);

  useEffect(() => {
    if (!authReady) return;
    const load = async () => {
      try {
        const [ticketsRes, ordersRes, profileRes] = await Promise.all([
          ticketsApi.getMyTickets(),
          ordersApi.getMyOrders(),
          userApi.getProfile(),
        ]);
        setTickets((ticketsRes.data.data?.items as TicketSummary[]) ?? []);
        setOrders(ordersRes.data.data?.orders ?? []);
        setProfile(profileRes.data.data);
      } catch {
        setTickets([]);
        setOrders([]);
        setProfile({ first_name: "User", last_name: "", email: "" });
      } finally { setLoading(false); }
    };
    load();
  }, [authReady]);

  const handleLogout = async () => {
    // Revoke server-side FIRST so the HttpOnly refresh cookie is cleared before anything can
    // silently re-refresh the session (previously this only cleared the local cookie, so the
    // refresh token survived and the user couldn't actually log out).
    try { await authApi.logout(); } catch {}
    clearTokens();
    // Clear the access_token cookie so the middleware stops granting access to protected routes.
    document.cookie = "access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Lax; Secure";
    // Hard navigation to fully reset in-memory state (no lingering effect can re-refresh).
    window.location.assign(ROUTES.HOME);
  };

  const handleSaveProfile = async () => {
    const parsed = profileNameSchema.safeParse({ firstName: editFirst, lastName: editLast });
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setSaving(true);
    try {
      await userApi.updateProfile({ first_name: parsed.data!.firstName, last_name: parsed.data!.lastName });
      setProfile(p => p ? { ...p, first_name: parsed.data!.firstName, last_name: parsed.data!.lastName } : p);
      setEditMode(false);
      toast.success("Profile updated");
    } catch { toast.error("Update failed"); }
    finally { setSaving(false); }
  };

  // OTP-verified email/phone change. The change only applies after a code sent to the
  // NEW contact is confirmed — so a hijacked session can't silently rebind the account.
  const [contactFlow, setContactFlow] = useState<null | "email" | "phone">(null);
  const [contactStep, setContactStep] = useState<"input" | "code">("input");
  const [contactValue, setContactValue] = useState("");
  const [contactCode, setContactCode] = useState("");
  const [contactBusy, setContactBusy] = useState(false);
  const [contactError, setContactError] = useState("");

  const openContactFlow = (kind: "email" | "phone") => {
    setContactFlow(kind);
    setContactStep("input");
    setContactValue("");
    setContactCode("");
    setContactError("");
  };
  const closeContactFlow = () => { setContactFlow(null); setContactBusy(false); };

  const errMsg = (e: unknown, fallback: string) => {
    const r = (e as { response?: { data?: { error?: string; message?: string } } })?.response;
    return r?.data?.error ?? r?.data?.message ?? fallback;
  };

  const sendContactCode = async () => {
    if (!contactFlow) return;
    const val = contactValue.trim();
    if (!val) { setContactError(contactFlow === "email" ? "Enter an email address" : "Enter a phone number"); return; }
    setContactBusy(true); setContactError("");
    try {
      if (contactFlow === "email") await userApi.requestEmailChange(val);
      else await userApi.requestPhoneChange(val);
      setContactStep("code");
      toast.success("Verification code sent");
    } catch (e) { setContactError(errMsg(e, "Couldn't send the code. Try again.")); }
    finally { setContactBusy(false); }
  };

  const verifyContactCode = async () => {
    if (!contactFlow) return;
    const val = contactValue.trim();
    const code = contactCode.trim();
    if (code.length < 4) { setContactError("Enter the code we sent"); return; }
    setContactBusy(true); setContactError("");
    try {
      if (contactFlow === "email") {
        await userApi.confirmEmailChange(val, code);
        setProfile(p => p ? { ...p, email: val, email_verified: true } : p);
      } else {
        await userApi.confirmPhoneChange(val, code);
        setProfile(p => p ? { ...p, phone: val, phone_verified: true } : p);
      }
      toast.success(contactFlow === "email" ? "Email updated and verified" : "Phone updated and verified");
      closeContactFlow();
    } catch (e) { setContactError(errMsg(e, "That code didn't work. Try again.")); }
    finally { setContactBusy(false); }
  };

  const activeTickets = tickets.filter(t => t.status === "active");
  const paidOrders    = orders.filter(o => o.status === "paid");
  const totalSpent    = paidOrders.reduce((s, o) => s + o.total_amount, 0);
  // The soonest upcoming active ticket — highlighted at the top so the dashboard feels personal.
  const nextTicket = activeTickets
    .filter(t => t.event_date && new Date(t.event_date).getTime() >= Date.now() - 12 * 3600 * 1000)
    .sort((a, b) => new Date(a.event_date!).getTime() - new Date(b.event_date!).getTime())[0];
  const firstName = profile?.first_name?.trim() ?? "";

  // One reusable contact row (email or phone) with an inline send-code → verify flow.
  const renderContactRow = (kind: "email" | "phone", label: string, current: string | undefined, verified: boolean) => {
    const open = contactFlow === kind;
    const fieldCls = "w-full bg-[var(--color-bg-primary)] border border-[var(--color-border)] rounded-lg px-3 py-2 text-sm focus:border-[var(--color-primary)] focus:outline-none";
    return (
      <div className="py-3 border-t border-[var(--color-border-secondary)] first:border-t-0 first:pt-0">
        <div className="flex items-center justify-between gap-3">
          <div className="min-w-0">
            <div className="text-xs text-[var(--color-text-muted)] mb-0.5">{label}</div>
            <div className="text-sm font-medium flex items-center gap-2 flex-wrap">
              {current ? <span className="truncate">{current}</span> : <span className="text-[var(--color-text-muted)]">Not set</span>}
              {current && verified && (
                <span className="inline-flex items-center gap-1 text-[10px] font-semibold text-emerald-600"><CheckCircle2 className="w-3 h-3" />Verified</span>
              )}
              {current && !verified && (
                <span className="text-[10px] font-semibold text-amber-600">Unverified</span>
              )}
            </div>
          </div>
          {!open && (
            <button onClick={() => openContactFlow(kind)} className="shrink-0 text-xs font-semibold text-[var(--color-primary)] hover:underline">
              {current ? "Change" : `Add ${kind}`}
            </button>
          )}
        </div>

        {open && (
          <div className="mt-3 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] p-3 space-y-2">
            {contactStep === "input" ? (
              <>
                <input type={kind === "email" ? "email" : "tel"} value={contactValue} autoFocus
                  onChange={e => setContactValue(e.target.value)}
                  placeholder={kind === "email" ? "you@example.com" : "08012345678"} className={fieldCls} />
                {contactError && <p className="text-xs text-red-600">{contactError}</p>}
                <div className="flex gap-2">
                  <Button size="sm" onClick={sendContactCode} loading={contactBusy} disabled={contactBusy}>Send code</Button>
                  <Button size="sm" variant="ghost" onClick={closeContactFlow} disabled={contactBusy}>Cancel</Button>
                </div>
              </>
            ) : (
              <>
                <p className="text-xs text-[var(--color-text-muted)]">Enter the code sent to <span className="font-medium text-[var(--color-text)]">{contactValue}</span>.</p>
                <input inputMode="numeric" maxLength={6} value={contactCode} autoFocus
                  onChange={e => setContactCode(e.target.value.replace(/\D/g, ""))}
                  placeholder="••••••" className={`${fieldCls} text-center tracking-[0.5em]`} />
                {contactError && <p className="text-xs text-red-600">{contactError}</p>}
                <div className="flex gap-2 flex-wrap">
                  <Button size="sm" onClick={verifyContactCode} loading={contactBusy} disabled={contactBusy}>Verify</Button>
                  <Button size="sm" variant="ghost" onClick={sendContactCode} disabled={contactBusy}>Resend</Button>
                  <Button size="sm" variant="ghost" onClick={closeContactFlow} disabled={contactBusy}>Cancel</Button>
                </div>
              </>
            )}
          </div>
        )}
      </div>
    );
  };

  if (loading) return <div className="min-h-screen flex items-center justify-center"><Spinner className="w-10 h-10" /></div>;

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)] pb-20">
      <Navbar />

      {/* Personal welcome hero */}
      <section className="relative overflow-hidden border-b border-[var(--color-border-secondary)] pt-16">
        <div className="absolute inset-0 bg-hero-gradient opacity-70 pointer-events-none" aria-hidden />
        <div className="relative max-w-3xl mx-auto px-4 py-8 sm:py-10">
          <div className="flex items-center gap-3">
            <div className="w-12 h-12 rounded-2xl bg-[image:var(--gradient-brand)] flex items-center justify-center text-lg font-black text-[var(--color-bg-primary)] shadow-[var(--shadow-brand)]">
              {(profile?.first_name?.[0] ?? "U").toUpperCase()}
            </div>
            <div className="min-w-0">
              <h1 className="text-2xl sm:text-3xl font-black tracking-tight truncate">Welcome back{firstName ? `, ${firstName}` : ""} 👋</h1>
              <p className="text-sm text-[var(--color-text-secondary)] truncate">{profile?.email || profile?.phone}</p>
            </div>
          </div>

          <div className="mt-5 flex flex-wrap gap-3">
            <Link href={ROUTES.EVENTS}
              className="inline-flex items-center gap-2 px-5 py-2.5 rounded-xl bg-[var(--color-brand-500)] hover:bg-[var(--color-brand-600)] text-[var(--color-text-on-brand)] font-bold text-sm transition-colors shadow-[var(--shadow-brand)]">
              <Sparkles className="w-4 h-4" /> Discover events
            </Link>
            {nextTicket && (
              <Link href={`/tickets/${nextTicket.id}`}
                className="inline-flex items-center gap-2 px-5 py-2.5 rounded-xl border border-[var(--color-border-primary)] text-[var(--color-text-secondary)] hover:text-[var(--color-text-primary)] hover:border-[var(--color-border-brand)] font-medium text-sm transition-colors">
                <Ticket className="w-4 h-4" /> View next ticket
              </Link>
            )}
          </div>
        </div>
      </section>

      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="max-w-3xl mx-auto px-4 py-6">
        {/* Next event highlight */}
        {nextTicket && (
          <motion.div variants={staggerItem} className="mb-6">
            <Link href={`/tickets/${nextTicket.id}`}
              className="block rounded-2xl overflow-hidden border border-[var(--color-border-brand)] bg-[image:var(--gradient-surface)] card-glow-hover">
              <div className="relative p-5">
                <div className="absolute -right-8 -top-8 w-32 h-32 rounded-full bg-[var(--color-brand-500)]/15 blur-3xl pointer-events-none" />
                <div className="relative flex items-center justify-between gap-4">
                  <div className="min-w-0">
                    <p className="text-xs font-semibold uppercase tracking-widest text-[var(--color-brand-700)] mb-1">Your next event</p>
                    <h2 className="text-lg font-black leading-tight truncate">{nextTicket.event_name}</h2>
                    <p className="text-sm text-[var(--color-text-secondary)] mt-1 flex flex-wrap items-center gap-x-3 gap-y-0.5">
                      {nextTicket.event_date && <span className="inline-flex items-center gap-1"><CalendarDays className="w-3.5 h-3.5" />{eventTime(nextTicket.venue_country, nextTicket.event_date)}</span>}
                      {nextTicket.venue_name && <span className="inline-flex items-center gap-1"><MapPin className="w-3.5 h-3.5" />{nextTicket.venue_name}{nextTicket.venue_city ? `, ${nextTicket.venue_city}` : ""}</span>}
                    </p>
                    <div className="mt-2 flex items-center gap-2">
                      {nextTicket.tier_name && <span className="text-xs font-semibold text-[var(--color-brand-700)]">{nextTicket.tier_name}</span>}
                      <span className="font-mono text-xs text-[var(--color-text-tertiary)]">{nextTicket.serial_number}</span>
                    </div>
                  </div>
                  <div className="shrink-0 flex flex-col items-center gap-1 text-[var(--color-brand-600)]">
                    <Ticket className="w-7 h-7" />
                    <span className="text-[11px] font-semibold">Show QR</span>
                  </div>
                </div>
              </div>
            </Link>
          </motion.div>
        )}

        {/* Stats */}
        <motion.div variants={staggerItem} className="grid grid-cols-3 gap-3 mb-6">
          {[
            { label: "My Tickets", value: tickets.length },
            { label: "Spent",      value: formatCurrency(totalSpent) },
            { label: "Events",     value: paidOrders.length },
          ].map(s => (
            <Card key={s.label} elevated className="p-3 text-center">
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

        {/* DASH-02 FIX: Tickets tab — individual ticket cards linking to /tickets/:id */}
        {tab === "tickets" && (
          <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="space-y-3">
            {tickets.length === 0 ? (
              <Card elevated className="py-12 text-center">
                <div className="w-14 h-14 rounded-2xl bg-[var(--color-brand-50)] border border-[var(--color-brand-200)] flex items-center justify-center mx-auto mb-4">
                  <Ticket className="w-7 h-7 text-[var(--color-brand-600)]" />
                </div>
                <p className="font-bold">No tickets yet</p>
                <p className="text-sm text-[var(--color-text-muted)] mt-1 mb-5">Find your next concert, festival or show and grab your tickets in seconds.</p>
                <Button variant="primary" onClick={() => router.push(ROUTES.EVENTS)}>
                  Browse Events <ArrowRight className="w-4 h-4 ml-1.5" />
                </Button>
              </Card>
            ) : tickets.map(ticket => {
              const cfg = ticketStatusMap[ticket.status] ?? ticketStatusMap.active;
              return (
                <motion.div variants={staggerItem} key={ticket.id}>
                  <Link href={`/tickets/${ticket.id}`}
                    className="flex items-center justify-between p-4 bg-[var(--color-surface-1)] border border-[var(--color-border)] rounded-xl hover:border-[var(--color-primary)]/40 transition-colors group">
                    <div className="min-w-0">
                      <div className="font-semibold text-sm truncate">{ticket.event_name ?? "Ticket"}</div>
                      {ticket.event_date && (
                        <div className="text-xs text-[var(--color-text-muted)] mt-0.5">{eventTime(ticket.venue_country, ticket.event_date)}</div>
                      )}
                      <div className="flex items-center gap-2 mt-1">
                        {ticket.tier_name && (
                          <span className="text-xs text-[var(--color-primary)] font-medium">{ticket.tier_name}</span>
                        )}
                        <span className="font-mono text-xs text-[var(--color-text-muted)]">{ticket.serial_number}</span>
                      </div>
                    </div>
                    <div className="flex items-center gap-2 shrink-0">
                      <Badge variant={cfg.variant}>{cfg.label}</Badge>
                      <ChevronRight className="w-4 h-4 text-[var(--color-text-muted)] group-hover:text-[var(--color-text)] transition-colors" />
                    </div>
                  </Link>
                </motion.div>
              );
            })}

            {/* Quick link to show active tickets only if there are also redeemed ones */}
            {tickets.length > 0 && activeTickets.length < tickets.length && (
              <p className="text-center text-xs text-[var(--color-text-muted)] pt-2">
                {activeTickets.length} active · {tickets.length - activeTickets.length} used
              </p>
            )}
          </motion.div>
        )}

        {/* Orders tab */}
        {tab === "orders" && (
          <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="space-y-3">
            {orders.length === 0 ? (
              <div className="py-12 text-center">
                <CalendarDays className="w-12 h-12 text-[var(--color-border)] mx-auto mb-3" />
                <p className="text-[var(--color-text-muted)]">No orders yet</p>
              </div>
            ) : orders.map(order => {
              const cfg = orderStatusConfig[order.status] ?? orderStatusConfig.pending;
              return (
                <motion.div variants={staggerItem} key={order.id}>
                  <Card className="p-4">
                    <div className="flex items-start justify-between gap-3">
                      <div>
                        <div className="font-semibold text-sm">{order.event_title || order.event_name || "Event"}</div>
                        <div className="font-mono text-xs text-[var(--color-primary)] mt-0.5">{order.code}</div>
                        {(() => { const d = order.event_event_date || order.event_date; return d ? <div className="text-xs text-[var(--color-text-muted)] mt-0.5">{eventTime(order.venue_country, d)}</div> : null; })()}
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
                <h3 className="font-bold">Your details</h3>
                <button onClick={() => { if (editMode) { handleSaveProfile(); } else { setEditFirst(profile.first_name ?? ""); setEditLast(profile.last_name ?? ""); setEditMode(true); } }}
                  className="text-xs text-[var(--color-primary)] hover:underline font-medium">
                  {editMode ? (saving ? "Saving..." : "Save") : "Edit"}
                </button>
              </div>
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3">
                <div>
                  <div className="text-xs text-[var(--color-text-muted)] mb-1">First Name</div>
                  {editMode ? (
                    <input value={editFirst} onChange={e => setEditFirst(e.target.value)}
                      className="w-full bg-[var(--color-surface-2)] border border-[var(--color-border)] rounded-lg px-3 py-2 text-sm focus:border-[var(--color-primary)] focus:outline-none" />
                  ) : <div className="text-sm font-medium">{profile.first_name || "—"}</div>}
                </div>
                <div>
                  <div className="text-xs text-[var(--color-text-muted)] mb-1">Last Name</div>
                  {editMode ? (
                    <input value={editLast} onChange={e => setEditLast(e.target.value)}
                      className="w-full bg-[var(--color-surface-2)] border border-[var(--color-border)] rounded-lg px-3 py-2 text-sm focus:border-[var(--color-primary)] focus:outline-none" />
                  ) : <div className="text-sm font-medium">{profile.last_name || "—"}</div>}
                </div>
              </div>
            </Card>

            <Card>
              <h3 className="font-bold mb-1">Contact &amp; sign-in</h3>
              <p className="text-xs text-[var(--color-text-muted)] mb-3">For your security, changing your email or phone requires a verification code sent to the new one.</p>
              {renderContactRow("email", "Email", profile.email, !!profile.email_verified)}
              {renderContactRow("phone", "Phone", profile.phone, !!profile.phone_verified)}
            </Card>
            <Button variant="destructive" className="w-full" onClick={handleLogout}>
              <LogOut className="w-4 h-4 mr-2" /> Sign Out
            </Button>
          </motion.div>
        )}
      </motion.div>
    </main>
  );
}
