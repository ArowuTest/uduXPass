"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

/**
 * Admin Scanner Management — SRS FR-4.x
 *
 * Renders inside the shared admin layout (admin/layout.tsx provides the sidebar +
 * header + dark chrome) — this page renders content only. Dark inline palette matches
 * the Orders/Payments/Scan Ops pages.
 *
 * Features: list + search + status/role filters + pagination; create / edit /
 * reset-password / assign-events / scan-records / enable-disable / delete.
 */

import { AccountGrants, useStaffRoster, type GrantSummary } from "@/components/admin/StaffRoster";
import { useStaffAccess } from "@/lib/adminAccess";
import { useEffect, useState, Fragment } from "react";
import { useRouter } from "next/navigation";
import { motion, AnimatePresence } from "framer-motion";
import {
  Plus, Search, Edit2, Trash2, KeyRound, Power,
  Ticket, X, ChevronDown, Calendar, CheckCircle2, Users, ScanLine, ShieldCheck,
} from "lucide-react";
import { Button, Input, Badge, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { adminApi } from "@/api";
import { toast } from "sonner";
import { useAuthStore } from "@/store/auth";
import AdminPagination, { usePagination } from "@/components/admin/AdminPagination";
import ScannerDeviceApprovalPanel from "@/components/admin/ScannerDeviceApprovalPanel";
import { passwordResetSchema, scannerCreateSchema, scannerEditSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

// ── Types ─────────────────────────────────────────────────────────────────

interface ScannerUser extends GrantSummary {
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

type ModalType = "create" | "edit" | "reset-pw" | "assign-events" | "delete" | "scans" | "devices" | null;

interface ScanRecord {
  id: string;
  validation_result: string;
  validation_timestamp: string;
  is_offline?: boolean;
  ticket_id?: string | null;
  notes?: string | null;
}

// ── Dark admin palette (matches peers) ─────────────────────────────────────
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const inpS: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9", outline: "none" };

const ROLES: { value: string; label: string }[] = [
  { value: "scanner_operator", label: "Scanner Operator" },
  { value: "lead_scanner", label: "Lead Scanner" },
  { value: "scanner_supervisor", label: "Supervisor" },
];
const roleLabel = (r: string) => ROLES.find(x => x.value === r)?.label ?? r.replace(/_/g, " ");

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
  const access = useStaffAccess();
  const router = useRouter();



  const [search, setSearch]           = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const inactive = statusFilter === "inactive";
  const { rows: scanners, setRows: setScanners, loading, failed, reload: loadScanners } = useStaffRoster<ScannerUser>(async (page, limit) => {
    const res = await adminApi.getScannerUsers({ page, limit, ...(inactive ? { status: "inactive" } : {}) });
    const { scannerUsers, pagination } = res.data.data;
    const rows = scannerUsers.map(normalizeScanner);
    if (rows.some((row: ScannerUser) => (row.status === "inactive") !== inactive)) throw new Error("Incorrect status");
    return { rows, pagination };
  });
  const [roleFilter, setRoleFilter]   = useState("all");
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
    void loadScanners();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [inactive, adminToken, router]);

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
    const parsed = scannerCreateSchema.safeParse(form);
    const validationError = firstValidationError(parsed);
    if (validationError) { setModalError(validationError); return; }
    setModalLoading(true);
    try {
      await adminApi.createScannerUser({
        username: parsed.data!.username,
        password: parsed.data!.password,
        name: parsed.data!.name,
        email: parsed.data!.email,
        role: parsed.data!.role,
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
    const parsed = scannerEditSchema.safeParse(form);
    const validationError = firstValidationError(parsed);
    if (validationError) { setModalError(validationError); return; }
    setModalLoading(true);
    try {
      await adminApi.updateScannerUser(selected.id, {
        name: parsed.data!.name,
        email: parsed.data!.email,
        role: parsed.data!.role,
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
    if (!selected) return;
    const parsed = passwordResetSchema.safeParse({ password: newPw, confirmPassword: newPw });
    const validationError = firstValidationError(parsed);
    if (validationError) { setModalError(validationError); return; }
    setModalLoading(true);
    try {
      await adminApi.resetScannerPassword(selected.id, parsed.data!.password);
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
      await loadScanners();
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

  // ── Filter + paginate ──────────────────────────────────────────────────────

  const filtered = scanners.filter(s => {
    const q = search.toLowerCase();
    const matchSearch = !q ||
      s.username.toLowerCase().includes(q) ||
      s.name.toLowerCase().includes(q) ||
      s.email.toLowerCase().includes(q);
    const matchStatus = statusFilter === "all" ? s.status !== "inactive" : s.status === statusFilter;
    const matchRole = roleFilter === "all" || s.role === roleFilter;
    return matchSearch && matchStatus && matchRole;
  });
  const pg = usePagination(filtered, 15);

  const filteredEvents = availableEvents.filter(e =>
    e.name.toLowerCase().includes(eventSearch.toLowerCase()) ||
    (e.city ?? "").toLowerCase().includes(eventSearch.toLowerCase())
  );

  // ── Render (content only — shared admin layout provides chrome) ────────────

  return (
    <motion.div initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }} className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Access</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Scanner Accounts</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>
            {inactive ? "Read only. Inactive accounts include previously deleted scanners." : "Current accounts exclude inactive and deleted scanners."}
          </p>
        </div>
        {access.has("scanner_manage") && (<Button variant="primary" onClick={() => openModal("create")} disabled={loading}>
          <Plus className="w-4 h-4 mr-1.5" /> New Scanner
        </Button>)}
      </div>

      {/* Filter bar */}
      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border"
            style={inpS}
            placeholder="Search by name or username or email..." value={search} onChange={e => setSearch(e.target.value)} />
        </div>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
          value={statusFilter} onChange={e => setStatusFilter(e.target.value)}>
          <option value="all">Current accounts</option>
          <option value="active">Active</option>
          <option value="locked">Locked</option>
          <option value="suspended">Suspended</option>
          <option value="inactive">Inactive (review only)</option>
        </select>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
          value={roleFilter} onChange={e => setRoleFilter(e.target.value)}>
          <option value="all">All roles</option>
          {ROLES.map(r => <option key={r.value} value={r.value}>{r.label}</option>)}
        </select>
      </div>

      {/* Table */}
      <div style={{ ...card, overflow: "hidden" }}>
        <div className="px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Scanners {!failed && !loading && "(" + filtered.length + ")"}</p>
        </div>
        {failed ? <div role="alert" className="p-5 text-amber-300">Could not load the complete scanner list. <button className="underline" onClick={loadScanners}>Retry</button></div> : loading ? (
          <div className="flex justify-center py-16">
            <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : filtered.length === 0 ? (
          <div className="py-16 text-center">
            <Users className="w-10 h-10 mx-auto mb-3" style={{ color: "#334155" }} />
            <p className="text-sm" style={{ color: "#64748b" }}>No scanners match your filters</p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                  {["Scanner", "Username", "Role", "Status", "Events", "Last Active", "Actions"].map(h => (
                    <th key={h} className={`px-4 py-3 text-xs font-semibold ${h === "Actions" ? "text-right" : "text-left"}`} style={{ color: "#64748b" }}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {pg.pageItems.map(scanner => (
                  <Fragment key={scanner.id}>
                    <tr className="border-b hover:bg-white/[0.02] transition-colors" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                      {/* Name */}
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-2.5">
                          <div className="w-8 h-8 rounded-full flex items-center justify-center text-xs font-bold flex-shrink-0"
                            style={scanner.status === "active"
                              ? { background: "rgba(245,158,11,0.15)", color: "#F59E0B" }
                              : { background: "rgba(255,255,255,0.06)", color: "#64748b" }}>
                            {initials(scanner.name)}
                          </div>
                          <div className="min-w-0">
                            <div className="font-medium" style={{ color: "#f1f5f9" }}>{scanner.name}</div>
                            {scanner.email && <div className="text-xs" style={{ color: "#64748b" }}>{scanner.email}</div>}
                          </div>
                        </div>
                      </td>
                      {/* Username */}
                      <td className="px-4 py-3 font-mono text-xs" style={{ color: "#F59E0B" }}>@{scanner.username}</td>
                      {/* Role */}
                      <td className="px-4 py-3 text-xs capitalize" style={{ color: "#94a3b8" }}>{roleLabel(scanner.role)}</td>
                      {/* Status */}
                      <td className="px-4 py-3">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full"
                          style={scanner.status === "active"
                            ? { background: "rgba(16,185,129,0.15)", color: "#10b981" }
                            : { background: "rgba(255,255,255,0.06)", color: "#94a3b8" }}>
                          {scanner.status === "active" ? "Active" : scanner.status}
                        </span>
                      </td>
                      {/* Events */}
                      <td className="px-4 py-3">
                        <button aria-label={`Review access for ${scanner.username}`} aria-expanded={expandedId === scanner.id} onClick={() => setExpandedId(expandedId === scanner.id ? null : scanner.id)}
                          className="flex items-center gap-1 text-xs transition-colors" style={{ color: "#64748b" }}>
                          <Calendar className="w-3.5 h-3.5" />
                          {scanner.assigned_events?.length ?? 0} events / access
                          <ChevronDown className={`w-3 h-3 transition-transform ${expandedId === scanner.id ? "rotate-180" : ""}`} />
                        </button>
                      </td>
                      {/* Last active */}
                      <td className="px-4 py-3 text-xs" style={{ color: "#64748b" }}>
                        {scanner.last_login ? new Date(scanner.last_login).toLocaleDateString() : "Never"}
                      </td>
                      {/* Actions */}
                      <td className="px-4 py-3">
                        {inactive ? <span className="text-xs text-slate-400">Read only</span> : <div className="flex items-center justify-end gap-1">
                          <button title="Offline device approvals" aria-label={`Manage offline devices for ${scanner.username}`}
                            onClick={() => openModal("devices", scanner)}
                            className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                            <ShieldCheck className="w-3.5 h-3.5" />
                          </button>
                          <button title="Scan records" onClick={() => openModal("scans", scanner)}
                            className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                            <ScanLine className="w-3.5 h-3.5" />
                          </button>
                          {access.has("scanner_manage") && access.events && (<button title="Assign events" onClick={() => openModal("assign-events", scanner)}
                            className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                            <Calendar className="w-3.5 h-3.5" />
                          </button>)}
                          {access.has("scanner_manage") && (<button title="Edit" onClick={() => openModal("edit", scanner)}
                            className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                            <Edit2 className="w-3.5 h-3.5" />
                          </button>)}
                          {access.has("scanner_manage") && (<button title="Reset password" onClick={() => openModal("reset-pw", scanner)}
                            className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                            <KeyRound className="w-3.5 h-3.5" />
                          </button>)}
                          {access.has("scanner_manage") && (<button title={scanner.status === "active" ? "Disable" : "Enable"} onClick={() => handleToggleStatus(scanner)}
                            className="p-1.5 rounded-lg transition-colors"
                            style={{ color: scanner.status === "active" ? "#f87171" : "#10b981" }}>
                            <Power className="w-3.5 h-3.5" />
                          </button>)}
                          {access.has("scanner_manage") && (<button title="Delete" onClick={() => openModal("delete", scanner)}
                            className="p-1.5 rounded-lg transition-colors hover:bg-red-400/10" style={{ color: "#94a3b8" }}>
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>)}
                        </div>}
                      </td>
                    </tr>

                    {/* Expanded events row */}
                    {expandedId === scanner.id && scanner.assigned_events && (
                      <tr key={`${scanner.id}-expanded`}>
                        <td colSpan={7} className="px-4 pb-3" style={{ background: "rgba(255,255,255,0.02)" }}>
                          <AccountGrants account={scanner} />
                          <div className="flex flex-wrap gap-2 pt-1">
                            {scanner.assigned_events.length === 0 ? (
                              <span className="text-xs italic" style={{ color: "#64748b" }}>No events assigned</span>
                            ) : scanner.assigned_events.map(ev => (
                              <span key={eventIdOf(ev)} className="inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs"
                                style={{ background: "rgba(245,158,11,0.1)", border: "1px solid rgba(245,158,11,0.2)", color: "#F59E0B" }}>
                                <Ticket className="w-2.5 h-2.5" /> {eventNameOf(ev)}
                              </span>
                            ))}
                          </div>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                ))}
              </tbody>
            </table>
            <AdminPagination page={pg.page} totalPages={pg.totalPages} total={pg.total} pageSize={pg.pageSize} onPage={pg.setPage} />
          </div>
        )}
      </div>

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
              className="rounded-2xl shadow-2xl w-full max-w-md max-h-[90vh] overflow-y-auto"
              style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}
            >
              {/* Create Scanner */}
              {modal === "create" && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-5">
                    <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>New Scanner Account</h2>
                    <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                  </div>
                  <form onSubmit={handleCreate} className="space-y-3">
                    <Input label="Full Name" value={form.name} onChange={setFormField("name")} required />
                    <Input label="Username" value={form.username} onChange={setFormField("username")} placeholder="e.g. scanner01" required />
                    <Input label="Password" type="password" value={form.password} onChange={setFormField("password")} placeholder="Min 8 characters" required />
                    <Input label="Email" type="email" value={form.email} onChange={setFormField("email")} required />
                    <label className="block text-xs font-semibold" style={{ color: "#94a3b8" }}>
                      Role
                      <select
                        value={form.role}
                        onChange={e => setForm(f => ({ ...f, role: e.target.value }))}
                        className="mt-1 w-full rounded-xl border px-3 py-2 text-sm"
                        style={inpS}
                      >
                        {ROLES.map(r => <option key={r.value} value={r.value}>{r.label}</option>)}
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
                    <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>Edit @{selected.username}</h2>
                    <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                  </div>
                  <form onSubmit={handleEdit} className="space-y-3">
                    <Input label="Full Name" value={form.name} onChange={setFormField("name")} required />
                    <Input label="Email" type="email" value={form.email} onChange={setFormField("email")} required />
                    <label className="block text-xs font-semibold" style={{ color: "#94a3b8" }}>
                      Role
                      <select
                        value={form.role}
                        onChange={e => setForm(f => ({ ...f, role: e.target.value }))}
                        className="mt-1 w-full rounded-xl border px-3 py-2 text-sm"
                        style={inpS}
                      >
                        {ROLES.map(r => <option key={r.value} value={r.value}>{r.label}</option>)}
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
                    <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>Reset Password</h2>
                    <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                  </div>
                  <p className="text-sm mb-4" style={{ color: "#94a3b8" }}>
                    Set a new password for <strong style={{ color: "#f1f5f9" }}>@{selected.username}</strong>.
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

              {/* Scanner offline device approval and revocation */}
              {modal === "devices" && selected && (
                <ScannerDeviceApprovalPanel scannerId={selected.id} scannerUsername={selected.username} onClose={closeModal} />
              )}

              {/* Scan Records */}
              {modal === "scans" && selected && (
                <div className="p-6">
                  <div className="flex items-center justify-between mb-2">
                    <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>Scan Records</h2>
                    <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                  </div>
                  <p className="text-sm mb-4" style={{ color: "#94a3b8" }}>Tickets scanned by <strong style={{ color: "#f1f5f9" }}>@{selected.username}</strong></p>
                  <div className="grid grid-cols-3 gap-2 mb-4">
                    {(() => {
                      const total = scanRecords.length;
                      const valid = scanRecords.filter(r => r.validation_result === "valid").length;
                      return [
                        { label: "Total", value: total, color: "#f1f5f9" },
                        { label: "Valid", value: valid, color: "#10b981" },
                        { label: "Rejected", value: total - valid, color: "#f87171" },
                      ].map(s => (
                        <div key={s.label} className="rounded-xl border p-3 text-center" style={{ borderColor: "rgba(255,255,255,0.1)" }}>
                          <div className="text-lg font-black" style={{ color: s.color }}>{s.value}</div>
                          <div className="text-xs" style={{ color: "#64748b" }}>{s.label}</div>
                        </div>
                      ));
                    })()}
                  </div>
                  <div className="space-y-2 max-h-80 overflow-y-auto pr-1">
                    {scanLoading ? (
                      <p className="text-sm text-center py-6" style={{ color: "#64748b" }}>Loading…</p>
                    ) : scanRecords.length === 0 ? (
                      <p className="text-sm text-center py-6" style={{ color: "#64748b" }}>No scans recorded yet for this scanner.</p>
                    ) : scanRecords.map(r => {
                      const ok = r.validation_result === "valid";
                      const dup = r.validation_result === "already_redeemed";
                      const color = ok ? "#10b981" : dup ? "#F59E0B" : "#f87171";
                      return (
                        <div key={r.id} className="flex items-center justify-between gap-3 p-3 rounded-xl border" style={{ borderColor: "rgba(255,255,255,0.1)" }}>
                          <div className="min-w-0">
                            <p className="text-sm font-semibold capitalize" style={{ color }}>{r.validation_result.replace(/_/g, " ")}</p>
                            <p className="text-xs" style={{ color: "#64748b" }}>
                              {new Date(r.validation_timestamp).toLocaleString()}{r.is_offline ? " · offline" : ""}
                            </p>
                          </div>
                          {r.ticket_id && <span className="text-[10px] font-mono flex-shrink-0" style={{ color: "#64748b" }}>{r.ticket_id.slice(0, 8)}</span>}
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
                    <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>Assign Events</h2>
                    <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                  </div>
                  <p className="text-sm mb-4" style={{ color: "#94a3b8" }}>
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
                      <p className="text-sm text-center py-4" style={{ color: "#64748b" }}>No events found</p>
                    ) : filteredEvents.map(ev => {
                      const isAssigned = assignedEventIds.has(ev.id);
                      return (
                        <button key={ev.id} onClick={() => handleToggleEventAssignment(ev.id)}
                          className="w-full flex items-center gap-3 p-3 rounded-xl border text-left transition-all"
                          style={isAssigned
                            ? { borderColor: "rgba(245,158,11,0.5)", background: "rgba(245,158,11,0.1)" }
                            : { borderColor: "rgba(255,255,255,0.1)" }}>
                          <div className="w-5 h-5 rounded-full border-2 flex items-center justify-center flex-shrink-0"
                            style={isAssigned ? { borderColor: "#F59E0B", background: "#F59E0B" } : { borderColor: "rgba(255,255,255,0.2)" }}>
                            {isAssigned && <CheckCircle2 className="w-3 h-3" style={{ color: "#0f1729" }} />}
                          </div>
                          <div className="flex-1 min-w-0">
                            <div className="text-sm font-medium truncate" style={{ color: "#f1f5f9" }}>{ev.name}</div>
                            <div className="text-xs" style={{ color: "#64748b" }}>{eventVenueOf(ev) || ev.status}</div>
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
                  <div className="w-14 h-14 rounded-full flex items-center justify-center mx-auto mb-4"
                    style={{ background: "rgba(239,68,68,0.12)", border: "1px solid rgba(239,68,68,0.3)" }}>
                    <Trash2 className="w-7 h-7" style={{ color: "#f87171" }} />
                  </div>
                  <h2 className="text-lg font-black mb-2" style={{ color: "#f1f5f9" }}>Delete Scanner?</h2>
                  <p className="text-sm mb-5" style={{ color: "#94a3b8" }}>
                    This will permanently delete <strong style={{ color: "#f1f5f9" }}>@{selected.username}</strong>.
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
    </motion.div>
  );
}
