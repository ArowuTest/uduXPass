"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

/**
 * Admin Scanner Management — SRS FR-4.x
 *
 * Features:
 * 1. List all scanner accounts with status/activity info
 * 2. Create new scanner account (username + password + name)
 * 3. Edit scanner (name, status)
 * 4. Reset password
 * 5. Assign/unassign events to scanner
 * 6. Disable/enable account
 * 7. Delete account
 */

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { motion, AnimatePresence } from "framer-motion";
import {
  Plus, Search, Edit2, Trash2, KeyRound, Power,
  Ticket, X, ChevronDown, Calendar,
  CheckCircle2, Users, LayoutDashboard,
  CalendarDays, LogOut, Settings, ScanLine
} from "lucide-react";
import { Button, Input, Card, Badge, Spinner, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { adminApi } from "@/api";
import { toast } from "sonner";
import { useAuthStore } from "@/store/auth";

// ── Types ─────────────────────────────────────────────────────────────────

interface ScannerUser {
  id: string;
  username: string;
  name: string;
  email: string;
  role: "scanner_operator" | "lead_scanner" | "scanner_supervisor" | string;
  status: "active" | "inactive" | "locked" | "suspended" | string;
  must_change_password?: boolean;
  last_login?: string;
  assigned_events?: AssignedEvent[];
}

interface AssignedEvent {
  id?: string;
  event_id?: string;
  name?: string;
  event_name?: string;
  starts_at?: string;
  event_date?: string;
  venue_name: string;
  city?: string;
  venue_city?: string;
}

interface AvailableEvent {
  id: string;
  name: string;
  starts_at?: string;
  event_date?: string;
  venue_name?: string;
  city?: string;
  status: string;
}

type ModalType = "create" | "edit" | "reset-pw" | "assign-events" | "delete" | "scans" | null;

interface ScanRecord {
  id: string;
  validation_result: string;
  validation_timestamp: string;
  is_offline?: boolean;
  ticket_id?: string | null;
  notes?: string | null;
}

// ── Nav items (same as dashboard) ─────────────────────────────────────────

const navItems = [
  { icon: LayoutDashboard, label: "Dashboard",  href: ROUTES.ADMIN_DASHBOARD, active: false },
  { icon: CalendarDays,    label: "Events",     href: ROUTES.ADMIN_EVENTS,    active: false },
  { icon: Ticket,          label: "Orders",     href: ROUTES.ADMIN_ORDERS,    active: false },
  { icon: Users,           label: "Scanners",   href: "/admin/scanners",       active: true  },
  { icon: Settings,        label: "Settings",   href: "/admin/settings",       active: false },
];

function normalizeScanner(raw: any): ScannerUser {
  const name = raw.name || [raw.first_name, raw.last_name].filter(Boolean).join(" ").trim() || raw.username || "Scanner";
  const status = raw.status || (raw.is_active === false ? "inactive" : "active");
  return {
    ...raw,
    id: raw.id,
    username: raw.username,
    name,
    email: raw.email || "",
    role: raw.role || "scanner_operator",
    status,
    last_login: raw.last_login || raw.last_login_at,
    assigned_events: Array.isArray(raw.assigned_events) ? raw.assigned_events : [],
  };
}

function eventIdOf(event: AssignedEvent): string {
  return event.event_id || event.id || "";
}

function eventNameOf(event: AssignedEvent): string {
  return event.event_name || event.name || "Untitled event";
}

function eventVenueOf(event: AssignedEvent | AvailableEvent): string {
  return [event.venue_name, "venue_city" in event ? event.venue_city : event.city].filter(Boolean).join(", ");
}

function initials(name: string) {
  return name.split(/\s+/).filter(Boolean).slice(0, 2).map(part => part[0]?.toUpperCase()).join("") || "SC";
}

// ── Main Component ─────────────────────────────────────────────────────────

export default function AdminScannersPage() {
  const router = useRouter();

  const [scanners, setScanners]       = useState<ScannerUser[]>([]);
  const [loading, setLoading]         = useState(true);
  const [search, setSearch]           = useState("");
  const [expandedId, setExpandedId]   = useState<string | null>(null);
  const [modal, setModal]             = useState<ModalType>(null);
  const [selected, setSelected]       = useState<ScannerUser | null>(null);
  const [scanRecords, setScanRecords] = useState<ScanRecord[]>([]);
  const [scanLoading, setScanLoading] = useState(false);
  const [modalLoading, setModalLoading] = useState(false);
  const [modalError, setModalError]   = useState("");

  // Create/Edit form fields
  const [form, setForm] = useState({
    username: "", password: "", name: "", email: "", role: "scanner_operator",
  });

  // Reset password
  const [newPw, setNewPw]   = useState("");

  // Assign events
  const [availableEvents, setAvailableEvents]   = useState<AvailableEvent[]>([]);
  const [assignedEventIds, setAssignedEventIds] = useState<Set<string>>(new Set());
  const [eventSearch, setEventSearch]           = useState("");

  const { adminToken } = useAuthStore();

  // ── Data loading ────────────────────────────────────────────────────────

  useEffect(() => {
    if (!adminToken) { router.replace(ROUTES.ADMIN_LOGIN); return; }
    loadScanners();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const loadScanners = async () => {
    setLoading(true);
    try {
      const res = await adminApi.getScannerUsers();
      const items = res.data?.data?.scannerUsers ?? res.data?.data?.scanners ?? res.data?.data ?? [];
      setScanners(Array.isArray(items) ? items.map(normalizeScanner) : []);
    } catch {
      toast.error("Failed to load scanners");
      setScanners([]);
    } finally {
      setLoading(false);
    }
  };

  const loadAssignedEvents = async (scannerId: string) => {
    try {
      const [assignedRes, eventsRes] = await Promise.allSettled([
        adminApi.getScannerEvents(scannerId),
        adminApi.getEvents({ limit: 100 }),
      ]);
      const assigned: AssignedEvent[] = assignedRes.status === "fulfilled"
        ? assignedRes.value.data?.data ?? []
        : [];
      const available: AvailableEvent[] = eventsRes.status === "fulfilled"
        ? eventsRes.value.data?.data?.events ?? []
        : [];
      setAssignedEventIds(new Set(assigned.map(eventIdOf).filter(Boolean)));
      setAvailableEvents(available);
    } catch {
      setAvailableEvents([]);
    }
  };

  // ── Modal helpers ────────────────────────────────────────────────────────

  const loadScans = async (scannerId: string) => {
    setScanLoading(true);
    setScanRecords([]);
    try {
      const res = await adminApi.getScannerValidations(scannerId, { limit: 100 });
      const items = res.data?.data ?? [];
      setScanRecords(Array.isArray(items) ? items : []);
    } catch {
      setScanRecords([]);
    } finally { setScanLoading(false); }
  };

  const openModal = async (type: ModalType, scanner?: ScannerUser) => {
    setModalError("");
    setSelected(scanner ?? null);
    if (type === "scans" && scanner) { void loadScans(scanner.id); }
    if (type === "edit" && scanner) {
      setForm({
        username: scanner.username,
        password: "",
        name: scanner.name,
        email: scanner.email,
        role: scanner.role || "scanner_operator",
      });
    } else if (type === "create") {
      setForm({ username: "", password: "", name: "", email: "", role: "scanner_operator" });
    } else if (type === "assign-events" && scanner) {
      await loadAssignedEvents(scanner.id);
    } else if (type === "reset-pw") {
      setNewPw("");
    }
    setModal(type);
  };

  const closeModal = () => { setModal(null); setModalError(""); };

  const setFormField = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm(f => ({ ...f, [k]: e.target.value }));

  // ── Actions ──────────────────────────────────────────────────────────────

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.username || !form.password || !form.name || !form.email) {
      setModalError("Username, password, name and email are required");
      return;
    }
    setModalLoading(true);
    try {
      await adminApi.createScannerUser({
        username: form.username,
        password: form.password,
        name: form.name,
        email: form.email,
        role: form.role,
      });
      toast.success(`Scanner @${form.username} created`);
      closeModal();
      loadScanners();
    } catch (err: any) {
      setModalError(err?.response?.data?.message ?? "Failed to create scanner");
    } finally { setModalLoading(false); }
  };

  const handleEdit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    setModalLoading(true);
    try {
      await adminApi.updateScannerUser(selected.id, {
        name: form.name,
        email: form.email,
        role: form.role,
      });
      toast.success("Scanner updated");
      closeModal();
      loadScanners();
    } catch (err: any) {
      setModalError(err?.response?.data?.message ?? "Update failed");
    } finally { setModalLoading(false); }
  };

  const handleResetPassword = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected || !newPw) return;
    if (newPw.length < 8) { setModalError("Password must be at least 8 characters"); return; }
    setModalLoading(true);
    try {
      await adminApi.resetScannerPassword(selected.id, newPw);
      toast.success("Password reset successfully");
      closeModal();
    } catch (err: any) {
      setModalError(err?.response?.data?.message ?? "Failed to reset password");
    } finally { setModalLoading(false); }
  };

  const handleToggleStatus = async (scanner: ScannerUser) => {
    const nextStatus = scanner.status === "active" ? "inactive" : "active";
    // Optimistic update: flip status in local state immediately so the table row
    // stays visible and the badge updates without a full reload flash.
    setScanners(prev => prev.map(s => s.id === scanner.id ? { ...s, status: nextStatus } : s));
    try {
      await adminApi.updateScannerStatus(scanner.id, nextStatus);
      toast.success(`Scanner ${nextStatus === "inactive" ? "disabled" : "enabled"}`);
      // Background refresh to sync server state — no loading flash.
      adminApi.getScannerUsers().then(res => {
        const items = res.data?.data?.scannerUsers ?? res.data?.data?.scanners ?? res.data?.data ?? [];
        if (Array.isArray(items)) setScanners(items.map(normalizeScanner));
      }).catch(() => undefined);
    } catch {
      // Revert optimistic update on failure.
      setScanners(prev => prev.map(s => s.id === scanner.id ? { ...s, status: scanner.status } : s));
      toast.error("Status update failed");
    }
  };

  const handleDelete = async () => {
    if (!selected) return;
    setModalLoading(true);
    try {
      await adminApi.deleteScannerUser(selected.id);
      toast.success("Scanner deleted");
      closeModal();
      loadScanners();
    } catch (err: any) {
      setModalError(err?.response?.data?.message ?? "Delete failed");
    } finally { setModalLoading(false); }
  };

  const handleToggleEventAssignment = async (eventId: string) => {
    if (!selected) return;
    const isAssigned = assignedEventIds.has(eventId);
    try {
      if (isAssigned) {
        await adminApi.unassignEventFromScanner(selected.id, eventId);
        setAssignedEventIds(prev => { const s = new Set(prev); s.delete(eventId); return s; });
        toast.success("Event removed");
      } else {
        await adminApi.assignEventToScanner(selected.id, eventId);
        setAssignedEventIds(prev => new Set([...prev, eventId]));
        toast.success("Event assigned");
      }
    } catch (err: any) {
      toast.error(err?.response?.data?.message ?? "Assignment failed");
    }
  };

  // ── Filter ────────────────────────────────────────────────────────────────

  const filtered = scanners.filter(s =>
    s.username.toLowerCase().includes(search.toLowerCase()) ||
    s.name.toLowerCase().includes(search.toLowerCase()) ||
    s.email.toLowerCase().includes(search.toLowerCase())
  );

  const filteredEvents = availableEvents.filter(e =>
    e.name.toLowerCase().includes(eventSearch.toLowerCase()) ||
    (e.city ?? "").toLowerCase().includes(eventSearch.toLowerCase())
  );

  // ── Render ─────────────────────────────────────────────────────────────

  return (
    <div className="min-h-screen flex">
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
            <a key={item.label} href={item.href}
              className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm transition-colors ${item.active ? "bg-[var(--color-primary)]/15 text-[var(--color-primary)] font-medium" : "text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)]"}`}>
              <item.icon className="w-4 h-4" />{item.label}
            </a>
          ))}
        </nav>
        <div className="p-3 border-t border-[var(--color-border)]">
          <button onClick={() => { useAuthStore.getState().clearAdmin(); if (typeof document !== "undefined") { document.cookie = "admin_access_token=; path=/; expires=Thu, 01 Jan 1970 00:00:00 GMT; SameSite=Strict; Secure"; } router.push(ROUTES.ADMIN_LOGIN); }}
            className="w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] transition-colors">
            <LogOut className="w-4 h-4" /> Sign Out
          </button>
        </div>
      </aside>

      {/* Main */}
      <main className="ml-56 flex-1 p-8">
        <motion.div initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }}>
          {/* Header */}
          <div className="flex items-center justify-between mb-8">
            <div>
              <h1 className="text-2xl font-black">Scanner Accounts</h1>
              <p className="text-sm text-[var(--color-text-muted)]">
                {scanners.length} scanner{scanners.length !== 1 ? "s" : ""} registered
              </p>
            </div>
            <Button variant="primary" onClick={() => openModal("create")} disabled={loading}>
              <Plus className="w-4 h-4 mr-1.5" /> New Scanner
            </Button>
          </div>

          {/* Search */}
          <div className="mb-5">
            <Input
              placeholder="Search by name or username..."
              value={search}
              onChange={e => setSearch(e.target.value)}
              leftIcon={<Search className="w-4 h-4" />}
              className="max-w-xs"
            />
          </div>

          {/* Table */}
          {loading ? (
            <div className="flex items-center justify-center py-20"><Spinner className="w-8 h-8" /></div>
          ) : (
            <Card className="p-0 overflow-hidden">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-[var(--color-border)] text-xs text-[var(--color-text-muted)]">
                    {["Scanner", "Username", "Status", "Events", "Last Active", "Actions"].map(h => (
                      <th key={h} className={`px-4 py-3 font-medium text-left ${h === "Actions" ? "text-right" : ""}`}>{h}</th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--color-border)]/40">
                  {filtered.map(scanner => (
                    <>
                      <tr key={scanner.id} className="hover:bg-[var(--color-surface-2)]/40 transition-colors">
                        {/* Name */}
                        <td className="px-4 py-3">
                          <div className="flex items-center gap-2.5">
                            <div className={`w-8 h-8 rounded-full flex items-center justify-center text-xs font-bold ${scanner.status === "active" ? "bg-[var(--color-primary)]/20 text-[var(--color-primary)]" : "bg-[var(--color-surface-3)] text-[var(--color-text-muted)]"}`}>
                              {initials(scanner.name)}
                            </div>
                            <div>
                              <div className="font-medium">{scanner.name}</div>
                              {scanner.email && <div className="text-xs text-[var(--color-text-muted)]">{scanner.email}</div>}
                            </div>
                          </div>
                        </td>
                        {/* Username */}
                        <td className="px-4 py-3 font-mono text-xs text-[var(--color-primary)]">@{scanner.username}</td>
                        {/* Status */}
                        <td className="px-4 py-3">
                          <Badge variant={scanner.status === "active" ? "success" : "default"}>
                            {scanner.status === "active" ? "Active" : scanner.status}
                          </Badge>
                        </td>
                        {/* Events */}
                        <td className="px-4 py-3">
                          <button onClick={() => setExpandedId(expandedId === scanner.id ? null : scanner.id)}
                            className="flex items-center gap-1 text-xs text-[var(--color-text-muted)] hover:text-[var(--color-text)] transition-colors">
                            <Calendar className="w-3.5 h-3.5" />
                            {scanner.assigned_events?.length ?? 0} events
                            <ChevronDown className={`w-3 h-3 transition-transform ${expandedId === scanner.id ? "rotate-180" : ""}`} />
                          </button>
                        </td>
                        {/* Last active */}
                        <td className="px-4 py-3 text-xs text-[var(--color-text-muted)]">
                          {scanner.last_login
                            ? new Date(scanner.last_login).toLocaleDateString()
                            : "Never"}
                        </td>
                        {/* Actions */}
                        <td className="px-4 py-3">
                          <div className="flex items-center justify-end gap-1">
                            <button title="Scan records" onClick={() => openModal("scans", scanner)}
                              className="p-1.5 rounded-lg text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] transition-colors">
                              <ScanLine className="w-3.5 h-3.5" />
                            </button>
                            <button title="Assign events" onClick={() => openModal("assign-events", scanner)}
                              className="p-1.5 rounded-lg text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] transition-colors">
                              <Calendar className="w-3.5 h-3.5" />
                            </button>
                            <button title="Edit" onClick={() => openModal("edit", scanner)}
                              className="p-1.5 rounded-lg text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] transition-colors">
                              <Edit2 className="w-3.5 h-3.5" />
                            </button>
                            <button title="Reset password" onClick={() => openModal("reset-pw", scanner)}
                              className="p-1.5 rounded-lg text-[var(--color-text-muted)] hover:text-[var(--color-text)] hover:bg-[var(--color-surface-2)] transition-colors">
                              <KeyRound className="w-3.5 h-3.5" />
                            </button>
                            <button title={scanner.status === "active" ? "Disable" : "Enable"} onClick={() => handleToggleStatus(scanner)}
                              className={`p-1.5 rounded-lg transition-colors ${scanner.status === "active" ? "text-red-400 hover:bg-red-400/10" : "text-green-400 hover:bg-green-400/10"}`}>
                              <Power className="w-3.5 h-3.5" />
                            </button>
                            <button title="Delete" onClick={() => openModal("delete", scanner)}
                              className="p-1.5 rounded-lg text-[var(--color-text-muted)] hover:text-red-400 hover:bg-red-400/10 transition-colors">
                              <Trash2 className="w-3.5 h-3.5" />
                            </button>
                          </div>
                        </td>
                      </tr>

                      {/* Expanded events row */}
                      {expandedId === scanner.id && scanner.assigned_events && (
                        <tr key={`${scanner.id}-expanded`}>
                          <td colSpan={6} className="px-4 pb-3 bg-[var(--color-surface-2)]/30">
                            <div className="flex flex-wrap gap-2 pt-1">
                              {scanner.assigned_events.length === 0 ? (
                                <span className="text-xs text-[var(--color-text-muted)] italic">No events assigned</span>
                              ) : scanner.assigned_events.map(ev => (
                                <span key={ev.id} className="inline-flex items-center gap-1 bg-[var(--color-primary)]/10 border border-[var(--color-primary)]/20 text-[var(--color-primary)] rounded-full px-2.5 py-0.5 text-xs">
                                  <Ticket className="w-2.5 h-2.5" /> {eventNameOf(ev)}
                                </span>
                              ))}
                            </div>
                          </td>
                        </tr>
                      )}
                    </>
                  ))}
                </tbody>
              </table>
              {filtered.length === 0 && (
                <div className="py-16 text-center">
                  <Users className="w-12 h-12 text-[var(--color-border)] mx-auto mb-3" />
                  <p className="text-[var(--color-text-muted)]">No scanners found</p>
                </div>
              )}
            </Card>
          )}
        </motion.div>
      </main>

      {/* ── Modals ── */}
      <AnimatePresence>
        {modal && (
          <motion.div
            initial={{ opacity: 0 }} animate={{ opacity: 1 }} exit={{ opacity: 0 }}
            className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-black/60 backdrop-blur-sm"
            onClick={e => { if (e.target === e.currentTarget) closeModal(); }}
          >
            <motion.div
              initial={{ scale: 0.95, opacity: 0 }} animate={{ scale: 1, opacity: 1 }} exit={{ scale: 0.95, opacity: 0 }}
              className="bg-[var(--color-surface-1)] border border-[var(--color-border)] rounded-2xl shadow-2xl w-full max-w-md max-h-[90vh] overflow-y-auto"
            >
              {/* Create Scanner */}
              {modal === "create" && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-5">
                    <h2 className="text-lg font-black">New Scanner Account</h2>
                    <button onClick={closeModal}><X className="w-5 h-5 text-[var(--color-text-muted)]" /></button>
                  </div>
                  <form onSubmit={handleCreate} className="space-y-3">
                    <Input label="Full Name" value={form.name} onChange={setFormField("name")} required />
                    <Input label="Username" value={form.username} onChange={setFormField("username")} placeholder="e.g. scanner01" required />
                    <Input label="Password" type="password" value={form.password} onChange={setFormField("password")} placeholder="Min 8 characters" required />
                    <Input label="Email" type="email" value={form.email} onChange={setFormField("email")} required />
                    <label className="block text-xs font-semibold text-[var(--color-text-muted)]">
                      Role
                      <select
                        value={form.role}
                        onChange={e => setForm(f => ({ ...f, role: e.target.value }))}
                        className="mt-1 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2 text-sm text-[var(--color-text)] outline-none"
                      >
                        <option value="scanner_operator">Scanner Operator</option>
                        <option value="lead_scanner">Lead Scanner</option>
                        <option value="scanner_supervisor">Supervisor</option>
                      </select>
                    </label>
                    {modalError && <ErrorMessage message={modalError} />}
                    <div className="flex gap-2 pt-2">
                      <Button type="button" variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                      <Button type="submit" variant="primary" className="flex-1" loading={modalLoading}>Create</Button>
                    </div>
                  </form>
                </div>
              )}

              {/* Edit Scanner */}
              {modal === "edit" && selected && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-5">
                    <h2 className="text-lg font-black">Edit @{selected.username}</h2>
                    <button onClick={closeModal}><X className="w-5 h-5 text-[var(--color-text-muted)]" /></button>
                  </div>
                  <form onSubmit={handleEdit} className="space-y-3">
                    <Input label="Full Name" value={form.name} onChange={setFormField("name")} required />
                    <Input label="Email" type="email" value={form.email} onChange={setFormField("email")} required />
                    <label className="block text-xs font-semibold text-[var(--color-text-muted)]">
                      Role
                      <select
                        value={form.role}
                        onChange={e => setForm(f => ({ ...f, role: e.target.value }))}
                        className="mt-1 w-full rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] px-3 py-2 text-sm text-[var(--color-text)] outline-none"
                      >
                        <option value="scanner_operator">Scanner Operator</option>
                        <option value="lead_scanner">Lead Scanner</option>
                        <option value="scanner_supervisor">Supervisor</option>
                      </select>
                    </label>
                    {modalError && <ErrorMessage message={modalError} />}
                    <div className="flex gap-2 pt-2">
                      <Button type="button" variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                      <Button type="submit" variant="primary" className="flex-1" loading={modalLoading}>Save</Button>
                    </div>
                  </form>
                </div>
              )}

              {/* Reset Password */}
              {modal === "reset-pw" && selected && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-5">
                    <h2 className="text-lg font-black">Reset Password</h2>
                    <button onClick={closeModal}><X className="w-5 h-5 text-[var(--color-text-muted)]" /></button>
                  </div>
                  <p className="text-sm text-[var(--color-text-muted)] mb-4">
                    Set a new password for <strong>@{selected.username}</strong>.
                    The scanner will need to use this to log in next time.
                  </p>
                  <form onSubmit={handleResetPassword} className="space-y-3">
                    <Input label="New Password" type="password" value={newPw}
                      onChange={e => setNewPw(e.target.value)} placeholder="Min 8 characters" required />
                    {modalError && <ErrorMessage message={modalError} />}
                    <div className="flex gap-2 pt-2">
                      <Button type="button" variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                      <Button type="submit" variant="primary" className="flex-1" loading={modalLoading}>Reset</Button>
                    </div>
                  </form>
                </div>
              )}

              {/* Scan Records */}
              {modal === "scans" && selected && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-2">
                    <h2 className="text-lg font-black">Scan Records</h2>
                    <button onClick={closeModal}><X className="w-5 h-5 text-[var(--color-text-muted)]" /></button>
                  </div>
                  <p className="text-sm text-[var(--color-text-muted)] mb-4">Tickets scanned by <strong>@{selected.username}</strong></p>
                  <div className="grid grid-cols-3 gap-2 mb-4">
                    {(() => {
                      const total = scanRecords.length;
                      const valid = scanRecords.filter(r => r.validation_result === "valid").length;
                      return [
                        { label: "Total", value: total, color: "var(--color-text-primary)" },
                        { label: "Valid", value: valid, color: "var(--color-success-fg)" },
                        { label: "Rejected", value: total - valid, color: "var(--color-error-fg)" },
                      ].map(s => (
                        <div key={s.label} className="rounded-xl border border-[var(--color-border)] p-3 text-center">
                          <div className="text-lg font-black" style={{ color: s.color }}>{s.value}</div>
                          <div className="text-xs text-[var(--color-text-muted)]">{s.label}</div>
                        </div>
                      ));
                    })()}
                  </div>
                  <div className="space-y-2 max-h-80 overflow-y-auto pr-1">
                    {scanLoading ? (
                      <p className="text-sm text-[var(--color-text-muted)] text-center py-6">Loading…</p>
                    ) : scanRecords.length === 0 ? (
                      <p className="text-sm text-[var(--color-text-muted)] text-center py-6">No scans recorded yet for this scanner.</p>
                    ) : scanRecords.map(r => {
                      const ok = r.validation_result === "valid";
                      const dup = r.validation_result === "already_redeemed";
                      const color = ok ? "var(--color-success-fg)" : dup ? "var(--color-warning-fg)" : "var(--color-error-fg)";
                      return (
                        <div key={r.id} className="flex items-center justify-between gap-3 p-3 rounded-xl border border-[var(--color-border)]">
                          <div className="min-w-0">
                            <p className="text-sm font-semibold capitalize" style={{ color }}>{r.validation_result.replace(/_/g, " ")}</p>
                            <p className="text-xs text-[var(--color-text-muted)]">
                              {new Date(r.validation_timestamp).toLocaleString()}{r.is_offline ? " · offline" : ""}
                            </p>
                          </div>
                          {r.ticket_id && <span className="text-[10px] font-mono text-[var(--color-text-muted)] flex-shrink-0">{r.ticket_id.slice(0, 8)}</span>}
                        </div>
                      );
                    })}
                  </div>
                  <div className="pt-4">
                    <Button type="button" variant="outline" className="w-full" onClick={closeModal}>Close</Button>
                  </div>
                </div>
              )}

              {/* Assign Events */}
              {modal === "assign-events" && selected && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-2">
                    <h2 className="text-lg font-black">Assign Events</h2>
                    <button onClick={closeModal}><X className="w-5 h-5 text-[var(--color-text-muted)]" /></button>
                  </div>
                  <p className="text-sm text-[var(--color-text-muted)] mb-4">
                    @{selected.username} — toggle events to assign/remove
                  </p>
                  <Input
                    placeholder="Search events..."
                    value={eventSearch}
                    onChange={e => setEventSearch(e.target.value)}
                    leftIcon={<Search className="w-3.5 h-3.5" />}
                    className="mb-3"
                  />
                  <div className="space-y-2 max-h-80 overflow-y-auto pr-1">
                    {filteredEvents.length === 0 ? (
                      <p className="text-sm text-[var(--color-text-muted)] text-center py-4">No events found</p>
                    ) : filteredEvents.map(ev => {
                      const isAssigned = assignedEventIds.has(ev.id);
                      return (
                        <button key={ev.id} onClick={() => handleToggleEventAssignment(ev.id)}
                          className={`w-full flex items-center gap-3 p-3 rounded-xl border text-left transition-all ${isAssigned ? "border-[var(--color-primary)]/50 bg-[var(--color-primary)]/10" : "border-[var(--color-border)] hover:border-[var(--color-border-strong)]"}`}>
                          <div className={`w-5 h-5 rounded-full border-2 flex items-center justify-center flex-shrink-0 ${isAssigned ? "border-[var(--color-primary)] bg-[var(--color-primary)]" : "border-[var(--color-border)]"}`}>
                            {isAssigned && <CheckCircle2 className="w-3 h-3 text-[var(--color-primary-fg)]" />}
                          </div>
                          <div className="flex-1 min-w-0">
                            <div className="text-sm font-medium truncate">{ev.name}</div>
                            <div className="text-xs text-[var(--color-text-muted)]">{eventVenueOf(ev) || ev.status}</div>
                          </div>
                          <Badge variant={isAssigned ? "success" : "default"} className="flex-shrink-0 text-[10px]">
                            {isAssigned ? "Assigned" : "Add"}
                          </Badge>
                        </button>
                      );
                    })}
                  </div>
                  <Button variant="primary" className="w-full mt-4" onClick={closeModal}>Done</Button>
                </div>
              )}

              {/* Delete Confirm */}
              {modal === "delete" && selected && (
                <div className="p-6 text-center" data-testid="delete-confirm-modal">
                  <div className="w-14 h-14 rounded-full bg-red-500/15 border border-red-500/30 flex items-center justify-center mx-auto mb-4">
                    <Trash2 className="w-7 h-7 text-red-400" />
                  </div>
                  <h2 className="text-lg font-black mb-2">Delete Scanner?</h2>
                  <p className="text-sm text-[var(--color-text-muted)] mb-5">
                    This will permanently delete <strong>@{selected.username}</strong>.
                    All session history will be preserved but the account cannot be restored.
                  </p>
                  {modalError && <ErrorMessage message={modalError} />}
                  <div className="flex gap-3">
                    <Button variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                    <Button variant="destructive" className="flex-1" loading={modalLoading} onClick={handleDelete}>
                      Delete
                    </Button>
                  </div>
                </div>
              )}
            </motion.div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
