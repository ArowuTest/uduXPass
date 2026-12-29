"use client";
/**
 * Admin Users Page — ported from frontend/src/pages/admin/AdminUserManagementPage.tsx
 * All features: search/filter, table, CRUD dialogs (create/edit/view), export, status management
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect } from "react";
import { Users, Search, Plus, Eye, RefreshCw, Mail, Phone, Shield, Crown, UserCheck, X, Pencil, Power, KeyRound } from "lucide-react";
import { toast } from "sonner";
import { adminFetch } from "@/lib/adminFetch";
import AdminPagination, { usePagination } from "@/components/admin/AdminPagination";
import { adminUserCreateSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

import { AccountGrants, useStaffRoster, type GrantSummary } from "@/components/admin/StaffRoster";

interface AdminUser extends GrantSummary {
  id: string; first_name: string; last_name: string; email: string;
  phone?: string; role: string; is_active: boolean; created_at: string; last_login?: string;
}

const ROLE_C: Record<string, { bg: string; text: string; label: string }> = {
  super_admin: { bg: "rgba(139,92,246,0.15)", text: "#a78bfa", label: "Super Admin" },
  admin:       { bg: "rgba(59,130,246,0.15)",  text: "#60a5fa", label: "Admin" },
  event_manager: { bg: "rgba(16,185,129,0.15)", text: "#10b981", label: "Event Manager" },
  support:       { bg: "rgba(14,165,233,0.15)", text: "#38bdf8", label: "Support" },
  analyst:       { bg: "rgba(100,116,139,0.15)", text: "#94a3b8", label: "Analyst" },
};

const fmtDate = (s?: string) => !s ? "Never" : new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric" });
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const iS: React.CSSProperties  = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const iC = "w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none";
const lC = "block text-xs font-medium mb-1 text-slate-400";

type CreatePayload = { firstName: string; lastName: string; email: string; role: string; password: string };

export default function AdminUsersPage() {
  const access = useStaffAccess();
  const { rows: users, loading, failed, reload: fetchUsers } = useStaffRoster<AdminUser>(async (page, limit) => {
    const res = await adminFetch("/api/v1/admin/admin-users?page=" + page + "&limit=" + limit);
    if (!res.ok) throw new Error("Admin roster unavailable");
    const { data } = await res.json();
    return { rows: data.adminUsers, pagination: data.pagination };
  });
  const [search, setSearch] = useState("");
  const [roleFilter, setRoleFilter] = useState("all");
  const [statusFilter, setStatusFilter] = useState("all");
  const [selected, setSelected] = useState<AdminUser | null>(null);
  const [showCreate, setShowCreate] = useState(false);
  const [form, setForm] = useState<CreatePayload>({ firstName: "", lastName: "", email: "", role: "admin", password: "" });
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    void fetchUsers();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const filtered = users.filter(u => {
    const name = `${u.first_name || ""} ${u.last_name || ""}`.toLowerCase();
    const matchSearch = !search || name.includes(search.toLowerCase()) || u.email.toLowerCase().includes(search.toLowerCase());
    const matchRole = roleFilter === "all" || u.role === roleFilter;
    const matchStatus = statusFilter === "all" || (statusFilter === "active" ? u.is_active : !u.is_active);
    return matchSearch && matchRole && matchStatus;
  });
  const pg = usePagination(filtered, 15);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = adminUserCreateSchema.safeParse(form);
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setSubmitting(true);
    try {
      const res = await adminFetch("/api/v1/admin/admin-users", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          first_name: parsed.data!.firstName,
          last_name: parsed.data!.lastName,
          email: parsed.data!.email.toLowerCase(),
          role: parsed.data!.role,
          password: parsed.data!.password,
        }),
      });
      if (res.ok) {
        toast.success("Administrator created. They must change the temporary password at first login.");
        setShowCreate(false);
        setForm({ firstName: "", lastName: "", email: "", role: "admin", password: "" });
        await fetchUsers();
      } else {
        const data = await res.json().catch(() => ({}));
        toast.error(data.details || data.error || "Failed to create administrator");
      }
    } catch {
      toast.error("Failed to create administrator");
    } finally {
      setSubmitting(false);
    }
  };

  const ROLE_OPTIONS = "super_admin, admin, event_manager, support, analyst";

  const handleEditRole = async (u: AdminUser) => {
    const role = window.prompt(`New role for ${u.email}\n(${ROLE_OPTIONS}):`, u.role)?.trim();
    if (!role || role === u.role) return;
    const res = await adminFetch(`/api/v1/admin/admin-users/${u.id}`, { method: "PUT", body: JSON.stringify({ role }) });
    if (res.ok) { toast.success("Role updated"); fetchUsers(); }
    else { const d = await res.json().catch(() => ({})); toast.error(d.error || "Failed to update role"); }
  };

  const handleToggleStatus = async (u: AdminUser) => {
    const next = !u.is_active;
    if (!window.confirm(`${next ? "Activate" : "Deactivate"} ${u.email}?`)) return;
    const res = await adminFetch(`/api/v1/admin/admin-users/${u.id}/status`, { method: "PATCH", body: JSON.stringify({ is_active: next }) });
    if (res.ok) { toast.success(next ? "Account activated" : "Account deactivated"); fetchUsers(); }
    else { const d = await res.json().catch(() => ({})); toast.error(d.error || "Failed to update status"); }
  };

  const handleResetPassword = async (u: AdminUser) => {
    const password = window.prompt(`New temporary password for ${u.email} (min 8 chars):`)?.trim();
    if (!password) return;
    if (password.length < 8) { toast.error("Password must be at least 8 characters"); return; }
    const res = await adminFetch(`/api/v1/admin/admin-users/${u.id}/reset-password`, { method: "POST", body: JSON.stringify({ password }) });
    if (res.ok) { toast.success("Password reset — they must change it at next login"); }
    else { const d = await res.json().catch(() => ({})); toast.error(d.error || "Failed to reset password"); }
  };

  const total = users.length;
  const active = users.filter(u => u.is_active).length;
  const admins = users.filter(u => u.role === "admin").length;
  const superAdmins = users.filter(u => u.role === "super_admin").length;

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Management</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Admin User Management</h1>
        </div>
        <div className="flex gap-2">
          <button onClick={fetchUsers} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}><RefreshCw size={14} /> Refresh</button>
          {access.root && (<button onClick={() => { setForm({ firstName: "", lastName: "", email: "", role: "admin", password: "" }); setShowCreate(true); }}
            className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-bold" style={{ background: "#F59E0B", color: "#0f1729" }}>
            <Plus size={14} /> Add User
          </button>)}
        </div>
      </div>

      {/* Stats */}
      <div className="grid grid-cols-2 sm:grid-cols-4 gap-4">
        {[
          { icon: Users,     label: "Total",       value: total,      color: "#3b82f6" },
          { icon: UserCheck, label: "Active",       value: active,     color: "#10b981" },
          { icon: Shield,    label: "Admins",       value: admins,     color: "#F59E0B" },
          { icon: Crown,     label: "Super Admins", value: superAdmins, color: "#a78bfa" },
        ].map(s => (
          <div key={s.label} style={{ ...card, padding: 16 }}>
            <s.icon size={18} className="mb-2" style={{ color: s.color }} />
            <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{failed || loading ? "..." : s.value}</p>
            <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      {/* Filters */}
      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border" style={{ ...iS, outline: "none" }}
            placeholder="Search users..." value={search} onChange={e => setSearch(e.target.value)} />
        </div>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={iS} value={roleFilter} onChange={e => setRoleFilter(e.target.value)}>
          <option value="all">All Roles</option>
          <option value="super_admin">Super Admin</option>
          <option value="admin">Admin</option>
          <option value="event_manager">Event Manager</option>
          <option value="support">Support</option>
          <option value="analyst">Analyst</option>
        </select>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={iS} value={statusFilter} onChange={e => setStatusFilter(e.target.value)}>
          <option value="all">All Status</option>
          <option value="active">Active</option>
          <option value="inactive">Inactive</option>
        </select>
      </div>

      {/* Table */}
      <div style={{ ...card, overflow: "hidden" }}>
        <div className="px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Users {!failed && !loading && "(" + filtered.length + ")"}</p>
        </div>
        {failed ? <p role="alert" className="p-5 text-amber-300">Could not load the complete admin list. Please refresh.</p> : loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                  {["User", "Contact", "Role", "Status", "Created", "Last Login", "Actions"].map(h => (
                    <th key={h} className="text-left px-5 py-3 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {filtered.length === 0 ? (
                  <tr><td colSpan={7} className="text-center py-12 text-sm" style={{ color: "#64748b" }}>No users found</td></tr>
                ) : pg.pageItems.map(u => {
                  const rc = ROLE_C[u.role] || { bg: "rgba(255,255,255,0.08)", text: "#94a3b8", label: u.role };
                  return (
                    <tr key={u.id} className="border-b hover:bg-white/[0.02] transition-colors" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-2">
                          <div className="w-8 h-8 rounded-xl flex items-center justify-center text-xs font-bold flex-shrink-0"
                            style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
                            {(u.first_name || u.email).charAt(0).toUpperCase()}
                          </div>
                          <div>
                            <p className="text-xs font-semibold" style={{ color: "#f1f5f9" }}>
                              {[u.first_name, u.last_name].filter(Boolean).join(" ") || u.email}
                            </p>
                          </div>
                        </div>
                      </td>
                      <td className="px-5 py-3">
                        <p className="text-xs flex items-center gap-1" style={{ color: "#94a3b8" }}><Mail size={10} />{u.email}</p>
                        {u.phone && <p className="text-xs flex items-center gap-1 mt-0.5" style={{ color: "#64748b" }}><Phone size={10} />{u.phone}</p>}
                      </td>
                      <td className="px-5 py-3">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full" style={{ background: rc.bg, color: rc.text }}>{rc.label}</span>
                      </td>
                      <td className="px-5 py-3">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full"
                          style={{ background: u.is_active ? "rgba(16,185,129,0.15)" : "rgba(100,116,139,0.15)", color: u.is_active ? "#10b981" : "#64748b" }}>
                          {u.is_active ? "Active" : "Inactive"}
                        </span>
                      </td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#64748b" }}>{fmtDate(u.created_at)}</td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#64748b" }}>{fmtDate(u.last_login)}</td>
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-1">
                          <button onClick={() => setSelected(u)} title="View" className="p-1.5 rounded-lg" style={{ color: "#94a3b8", background: "rgba(255,255,255,0.05)" }}><Eye size={12} /></button>
                          {access.root && access.id !== u.id && (<button onClick={() => handleEditRole(u)} title="Change role" className="p-1.5 rounded-lg" style={{ color: "#94a3b8", background: "rgba(255,255,255,0.05)" }}><Pencil size={12} /></button>)}
                          {access.root && access.id !== u.id && (<button onClick={() => handleToggleStatus(u)} title={u.is_active ? "Deactivate" : "Activate"} className="p-1.5 rounded-lg" style={{ color: u.is_active ? "#f87171" : "#34d399", background: "rgba(255,255,255,0.05)" }}><Power size={12} /></button>)}
                          {access.root && access.id !== u.id && (<button onClick={() => handleResetPassword(u)} title="Reset password" className="p-1.5 rounded-lg" style={{ color: "#94a3b8", background: "rgba(255,255,255,0.05)" }}><KeyRound size={12} /></button>)}
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
            <AdminPagination page={pg.page} totalPages={pg.totalPages} total={pg.total} pageSize={pg.pageSize} onPage={pg.setPage} />
          </div>
        )}
      </div>

      {/* Create/Edit Dialog */}
      {showCreate && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ background: "rgba(0,0,0,0.7)" }}
          onClick={() => { setShowCreate(false); }}>
          <div className="w-full max-w-md rounded-2xl p-6" style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}
            onClick={e => e.stopPropagation()}>
            <div className="flex items-center justify-between mb-5">
              <h3 className="text-base font-bold" style={{ color: "#f1f5f9" }}>Add Administrator</h3>
              <button onClick={() => { setShowCreate(false); }} style={{ color: "#64748b" }}><X size={18} /></button>
            </div>
            <form onSubmit={handleCreate} className="space-y-3">
              <div className="grid grid-cols-2 gap-3">
                <div><label className={lC}>First Name</label><input className={iC} style={iS} required value={form.firstName} onChange={e => setForm(p => ({ ...p, firstName: e.target.value }))} /></div>
                <div><label className={lC}>Last Name</label><input className={iC} style={iS} required value={form.lastName} onChange={e => setForm(p => ({ ...p, lastName: e.target.value }))} /></div>
              </div>
              <div><label className={lC}>Email</label><input type="email" className={iC} style={iS} required value={form.email} onChange={e => setForm(p => ({ ...p, email: e.target.value }))} /></div>
              <div><label className={lC}>Temporary Password</label>
                <input type="password" minLength={12} className={iC} style={iS} required value={form.password} onChange={e => setForm(p => ({ ...p, password: e.target.value }))} />
                <p className="text-[11px] mt-1" style={{ color: "#64748b" }}>The administrator must change this password at first login.</p>
              </div>
              <div>
                <label className={lC}>Role</label>
                <select className={iC} style={iS} value={form.role} onChange={e => setForm(p => ({ ...p, role: e.target.value }))}>
                  <option value="admin">Admin</option>
                  <option value="event_manager">Event Manager</option>
          <option value="support">Support</option>
          <option value="analyst">Analyst</option>
                  <option value="super_admin">Super Admin</option>
                </select>
              </div>
              <div className="flex gap-2 pt-2">
                <button type="button" onClick={() => { setShowCreate(false); }}
                  className="flex-1 py-2.5 rounded-xl text-sm border" style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>Cancel</button>
                <button type="submit" disabled={submitting} className="flex-1 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                  style={{ background: "#F59E0B", color: "#0f1729" }}>{submitting ? "Creating..." : "Create Administrator"}</button>
              </div>
            </form>
          </div>
        </div>
      )}

      {/* View Dialog */}
      {selected && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ background: "rgba(0,0,0,0.7)" }}
          onClick={() => setSelected(null)}>
          <div className="w-full max-w-md max-h-[90vh] overflow-y-auto break-words rounded-2xl p-6 space-y-4" style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}
            onClick={e => e.stopPropagation()}>
            <div className="flex items-center justify-between">
              <h3 className="text-base font-bold" style={{ color: "#f1f5f9" }}>User Details</h3>
              <button onClick={() => setSelected(null)} style={{ color: "#64748b" }}><X size={18} /></button>
            </div>
            <div className="flex items-center gap-3">
              <div className="w-12 h-12 rounded-2xl flex items-center justify-center text-lg font-bold"
                style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B" }}>
                {selected.first_name.charAt(0).toUpperCase()}
              </div>
              <div>
                <p className="font-bold" style={{ color: "#f1f5f9" }}>{selected.first_name} {selected.last_name}</p>
                <p className="text-xs" style={{ color: "#64748b" }}>{selected.email}</p>
              </div>
            </div>
            <AccountGrants account={selected} />
            <div className="grid grid-cols-2 gap-3 text-sm">
              {[
                ["Role", (ROLE_C[selected.role] || { label: selected.role }).label],
                ["Status", selected.is_active ? "Active" : "Inactive"],
                ["Phone", selected.phone || "Not provided"],
                ["Created", fmtDate(selected.created_at)],
                ["Last Login", fmtDate(selected.last_login)],
                ["Email", selected.email],
              ].map(([k, v]) => (
                <div key={k}>
                  <p className="text-xs" style={{ color: "#64748b" }}>{k}</p>
                  <p className="text-sm font-medium mt-0.5" style={{ color: "#f1f5f9" }}>{v}</p>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
