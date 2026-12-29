"use client";
/**
 * Admin Organizers Page — brand records + their organizer-portal login accounts.
 * Admin-created only (no self-registration): creating an organizer here also creates
 * its first login, mirroring the Scanners page create/edit/reset-password/status UX.
 */
import { useStaffAccess } from "@/lib/adminAccess";
import { useState, useEffect } from "react";
import {
  Building, Search, RefreshCw, Mail, Globe, CheckCircle, XCircle, Calendar,
  Plus, Edit2, KeyRound, Power, X, Eye, EyeOff,
} from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";
import { Button, Input, ErrorMessage } from "@/components/ui";
import AdminPagination, { usePagination } from "@/components/admin/AdminPagination";
import { organizerCreateSchema, organizerEditSchema, passwordResetSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";
import { toast } from "sonner";

const inpS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9", outline: "none" };

interface Organizer {
  id: string; name: string; slug: string; email: string;
  phone?: string | null; website?: string | null;
  description: string; is_active: boolean; created_at: string;
}

type ModalType = "create" | "edit" | "reset-pw" | null;

const fmtDate = (s: string) => new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric" });
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };

export default function AdminOrganizersPage() {
  const access = useStaffAccess();
  const [organizers, setOrganizers] = useState<Organizer[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<"all" | "active" | "inactive">("all");

  const [modal, setModal] = useState<ModalType>(null);
  const [selected, setSelected] = useState<Organizer | null>(null);
  const [modalLoading, setModalLoading] = useState(false);
  const [modalError, setModalError] = useState("");

  const [createForm, setCreateForm] = useState({ name: "", slug: "", email: "", password: "", confirmPassword: "", phone: "", website: "", description: "" });
  const [editForm, setEditForm] = useState({ name: "", email: "", phone: "", website: "", description: "" });
  const [newPw, setNewPw] = useState("");
  const [confirmNewPw, setConfirmNewPw] = useState("");
  const [showCreatePw, setShowCreatePw] = useState(false);
  const [showConfirmPw, setShowConfirmPw] = useState(false);
  const [showResetPw, setShowResetPw] = useState(false);

  const fetchOrganizers = async () => {
    setLoading(true); setError(null);
    try {
      const res = await adminFetch("/api/v1/admin/organizers");
      if (res.ok) {
        const r = await res.json();
        const raw = r.data || [];
        setOrganizers(Array.isArray(raw) ? raw : raw.organizers || []);
      } else setError("Failed to load organizers");
    } catch { setError("Network error while loading organizers"); }
    finally { setLoading(false); }
  };

  useEffect(() => { fetchOrganizers(); }, []);

  const filtered = organizers.filter(o => {
    const lower = search.toLowerCase();
    const matchSearch = !search || o.name.toLowerCase().includes(lower) || o.email.toLowerCase().includes(lower) || o.slug.toLowerCase().includes(lower);
    const matchStatus = statusFilter === "all" || (statusFilter === "active" ? o.is_active : !o.is_active);
    return matchSearch && matchStatus;
  });
  const pg = usePagination(filtered, 15);

  const active = organizers.filter(o => o.is_active).length;
  const inactive = organizers.filter(o => !o.is_active).length;

  const openModal = (type: ModalType, org?: Organizer) => {
    setModalError("");
    setSelected(org ?? null);
    if (type === "create") {
      setCreateForm({ name: "", slug: "", email: "", password: "", confirmPassword: "", phone: "", website: "", description: "" });
      setShowCreatePw(false); setShowConfirmPw(false);
    } else if (type === "edit" && org) {
      setEditForm({ name: org.name, email: org.email, phone: org.phone || "", website: org.website || "", description: org.description || "" });
    } else if (type === "reset-pw") {
      setNewPw(""); setConfirmNewPw(""); setShowResetPw(false);
    }
    setModal(type);
  };
  const closeModal = () => { setModal(null); setModalError(""); };

  const slugify = (s: string) => s.toLowerCase().trim().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = organizerCreateSchema.safeParse(createForm);
    const validationError = firstValidationError(parsed);
    if (validationError) { setModalError(validationError); return; }
    setModalLoading(true);
    try {
      const { confirmPassword: _confirmPassword, ...payload } = parsed.data!;
      const res = await adminFetch("/api/v1/admin/organizers", {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload),
      });
      if (res.ok) {
        toast.success(`Organizer "${createForm.name}" created`);
        closeModal();
        fetchOrganizers();
      } else {
        const d = await res.json().catch(() => ({}));
        setModalError(d?.error || "Failed to create organizer");
      }
    } catch { setModalError("Failed to create organizer"); }
    finally { setModalLoading(false); }
  };

  const handleEdit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    const parsed = organizerEditSchema.safeParse(editForm);
    const validationError = firstValidationError(parsed);
    if (validationError) { setModalError(validationError); return; }
    setModalLoading(true);
    try {
      const res = await adminFetch(`/api/v1/admin/organizers/${selected.id}`, {
        method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(parsed.data),
      });
      if (res.ok) { toast.success("Organizer updated"); closeModal(); fetchOrganizers(); }
      else { const d = await res.json().catch(() => ({})); setModalError(d?.error || "Update failed"); }
    } catch { setModalError("Update failed"); }
    finally { setModalLoading(false); }
  };

  const handleResetPassword = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selected) return;
    const parsed = passwordResetSchema.safeParse({ password: newPw, confirmPassword: confirmNewPw });
    const validationError = firstValidationError(parsed);
    if (validationError) { setModalError(validationError); return; }
    setModalLoading(true);
    try {
      const res = await adminFetch(`/api/v1/admin/organizers/${selected.id}/reset-password`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ password: parsed.data!.password }),
      });
      if (res.ok) { toast.success("Password reset — they'll be asked to change it at next login"); closeModal(); }
      else { const d = await res.json().catch(() => ({})); setModalError(d?.error || "Failed to reset password"); }
    } catch { setModalError("Failed to reset password"); }
    finally { setModalLoading(false); }
  };

  const handleToggleStatus = async (org: Organizer) => {
    const next = !org.is_active;
    setOrganizers(prev => prev.map(o => o.id === org.id ? { ...o, is_active: next } : o));
    try {
      const res = await adminFetch(`/api/v1/admin/organizers/${org.id}/status`, {
        method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ is_active: next }),
      });
      if (res.ok) toast.success(next ? "Organizer enabled" : "Organizer disabled");
      else throw new Error();
    } catch {
      setOrganizers(prev => prev.map(o => o.id === org.id ? { ...o, is_active: org.is_active } : o));
      toast.error("Status update failed");
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Management</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Organizer Management</h1>
        </div>
        <div className="flex gap-2">
          <button onClick={fetchOrganizers} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <RefreshCw size={14} /> Refresh
          </button>
          {access.has("organizer_create") && (<Button variant="primary" onClick={() => openModal("create")}>
            <Plus className="w-4 h-4 mr-1.5" /> New Organizer
          </Button>)}
        </div>
      </div>

      <div className="grid grid-cols-3 gap-4">
        {[
          { icon: Building, label: "Total", value: organizers.length, color: "#3b82f6" },
          { icon: CheckCircle, label: "Active", value: active, color: "#10b981" },
          { icon: XCircle, label: "Inactive", value: inactive, color: "#f87171" },
        ].map(s => (
          <div key={s.label} style={{ ...card, padding: 16 }}>
            <s.icon size={18} className="mb-2" style={{ color: s.color }} />
            <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
            <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
          </div>
        ))}
      </div>

      <div className="flex flex-wrap gap-3">
        <div className="relative flex-1 min-w-[200px]">
          <Search size={15} className="absolute left-3 top-1/2 -translate-y-1/2" style={{ color: "#475569" }} />
          <input className="w-full pl-9 pr-4 py-2.5 text-sm rounded-xl border"
            style={inpS}
            placeholder="Search organizers..." value={search} onChange={e => setSearch(e.target.value)} />
        </div>
        <select className="px-3 py-2.5 text-sm rounded-xl border" style={inpS}
          value={statusFilter} onChange={e => setStatusFilter(e.target.value as "all" | "active" | "inactive")}>
          <option value="all">All statuses</option>
          <option value="active">Active</option>
          <option value="inactive">Inactive</option>
        </select>
      </div>

      {error && <div className="p-3 rounded-xl text-sm" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171" }}>{error}</div>}

      <div style={{ ...card, padding: 24 }}>
        <p className="text-sm font-semibold mb-4" style={{ color: "#f1f5f9" }}>Organizers ({filtered.length})</p>
        {loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : filtered.length === 0 ? (
          <div className="text-center py-12">
            <Building size={32} className="mx-auto mb-2" style={{ color: "#334155" }} />
            <p className="text-sm" style={{ color: "#64748b" }}>No organizers found</p>
          </div>
        ) : (
          <div className="space-y-3">
            {pg.pageItems.map(org => (
              <div key={org.id} className="flex items-start justify-between p-4 rounded-xl hover:bg-white/[0.02] transition-colors"
                style={{ background: "rgba(255,255,255,0.02)", border: "1px solid rgba(255,255,255,0.06)" }}>
                <div className="flex items-start gap-3">
                  <div className="w-10 h-10 rounded-xl flex items-center justify-center flex-shrink-0"
                    style={{ background: "rgba(245,158,11,0.12)" }}>
                    <Building size={18} style={{ color: "#F59E0B" }} />
                  </div>
                  <div>
                    <div className="flex items-center gap-2">
                      <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>{org.name}</p>
                      <span className="text-xs font-semibold px-1.5 py-0.5 rounded-full"
                        style={{ background: org.is_active ? "rgba(16,185,129,0.15)" : "rgba(239,68,68,0.15)", color: org.is_active ? "#10b981" : "#f87171" }}>
                        {org.is_active ? "Active" : "Inactive"}
                      </span>
                    </div>
                    {org.description && <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{org.description}</p>}
                    <div className="flex flex-wrap items-center gap-4 mt-1.5">
                      <span className="text-xs flex items-center gap-1" style={{ color: "#64748b" }}><Mail size={11} />{org.email}</span>
                      <span className="text-xs flex items-center gap-1" style={{ color: "#64748b" }}><Globe size={11} />{org.slug}</span>
                      <span className="text-xs flex items-center gap-1" style={{ color: "#64748b" }}><Calendar size={11} />Joined {fmtDate(org.created_at)}</span>
                    </div>
                  </div>
                </div>
                <div className="flex items-center gap-1 flex-shrink-0">
                  {access.has("organizer_edit") && (<button title="Edit" onClick={() => openModal("edit", org)}
                    className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                    <Edit2 className="w-3.5 h-3.5" />
                  </button>)}
                  {access.has("organizer_edit") && (<button title="Reset password" onClick={() => openModal("reset-pw", org)}
                    className="p-1.5 rounded-lg transition-colors hover:bg-white/5" style={{ color: "#94a3b8" }}>
                    <KeyRound className="w-3.5 h-3.5" />
                  </button>)}
                  {access.has("organizer_approve") && (<button title={org.is_active ? "Disable" : "Enable"} onClick={() => handleToggleStatus(org)}
                    className="p-1.5 rounded-lg transition-colors"
                    style={{ color: org.is_active ? "#f87171" : "#10b981" }}>
                    <Power className="w-3.5 h-3.5" />
                  </button>)}
                </div>
              </div>
            ))}
            <AdminPagination page={pg.page} totalPages={pg.totalPages} total={pg.total} pageSize={pg.pageSize} onPage={pg.setPage} />
          </div>
        )}
      </div>

      {/* ── Modals ── */}
      {modal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ background: "rgba(0,0,0,0.7)" }}
          onClick={closeModal}>
          <div className="w-full max-w-md rounded-2xl p-6 space-y-4 max-h-[90vh] overflow-y-auto" style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}
            onClick={e => e.stopPropagation()}>

            {modal === "create" && (
              <>
                <div className="flex items-center justify-between">
                  <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>New Organizer</h2>
                  <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                </div>
                <p className="text-xs" style={{ color: "#64748b" }}>
                  Creates the organizer brand record plus its first portal login. They&apos;ll be asked to change this password on first sign-in.
                </p>
                <form onSubmit={handleCreate} className="space-y-3">
                  <Input label="Organizer / Brand Name" value={createForm.name}
                    onChange={e => setCreateForm(f => ({ ...f, name: e.target.value, slug: f.slug || slugify(e.target.value) }))} required />
                  <Input label="Web Address ID (Slug)" hint="A unique, URL-safe identifier for this organizer — auto-filled from the name above. Only change it if you have a specific reason to."
                    value={createForm.slug} onChange={e => setCreateForm(f => ({ ...f, slug: slugify(e.target.value) }))} required />
                  <Input label="Login Email" type="email" value={createForm.email} hint="Also used as the organizer's public contact email — this can be changed separately later."
                    onChange={e => setCreateForm(f => ({ ...f, email: e.target.value }))} required />
                  <Input label="Initial Password" type={showCreatePw ? "text" : "password"} value={createForm.password} placeholder="Min 8 characters"
                    onChange={e => setCreateForm(f => ({ ...f, password: e.target.value }))} required
                    rightIcon={
                      <button type="button" tabIndex={-1} onClick={() => setShowCreatePw(v => !v)} aria-label={showCreatePw ? "Hide password" : "Show password"}>
                        {showCreatePw ? <EyeOff size={15} /> : <Eye size={15} />}
                      </button>
                    } />
                  <Input label="Confirm Password" type={showConfirmPw ? "text" : "password"} value={createForm.confirmPassword} placeholder="Re-enter the password above"
                    onChange={e => setCreateForm(f => ({ ...f, confirmPassword: e.target.value }))} required
                    rightIcon={
                      <button type="button" tabIndex={-1} onClick={() => setShowConfirmPw(v => !v)} aria-label={showConfirmPw ? "Hide password" : "Show password"}>
                        {showConfirmPw ? <EyeOff size={15} /> : <Eye size={15} />}
                      </button>
                    } />
                  <div className="pt-1 border-t" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
                    <p className="text-xs font-semibold pt-3 pb-1" style={{ color: "#94a3b8" }}>Brand details (optional — can be added now or later)</p>
                  </div>
                  <Input label="Phone" value={createForm.phone} placeholder="e.g. +234 801 234 5678"
                    onChange={e => setCreateForm(f => ({ ...f, phone: e.target.value }))} />
                  <Input label="Website" value={createForm.website} placeholder="https://…"
                    onChange={e => setCreateForm(f => ({ ...f, website: e.target.value }))} />
                  <Input label="Description" value={createForm.description} placeholder="Short blurb shown on their public organizer profile"
                    onChange={e => setCreateForm(f => ({ ...f, description: e.target.value }))} />
                  {modalError && <ErrorMessage message={modalError} />}
                  <div className="flex gap-2 pt-2">
                    <Button type="button" variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                    <Button type="submit" variant="primary" className="flex-1" loading={modalLoading}>Create</Button>
                  </div>
                </form>
              </>
            )}

            {modal === "edit" && selected && (
              <>
                <div className="flex items-center justify-between">
                  <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>Edit {selected.name}</h2>
                  <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                </div>
                <form onSubmit={handleEdit} className="space-y-3">
                  <Input label="Organizer / Brand Name" value={editForm.name} onChange={e => setEditForm(f => ({ ...f, name: e.target.value }))} required />
                  <Input label="Contact Email" type="email" value={editForm.email} onChange={e => setEditForm(f => ({ ...f, email: e.target.value }))} required />
                  <Input label="Phone (optional)" value={editForm.phone} onChange={e => setEditForm(f => ({ ...f, phone: e.target.value }))} />
                  <Input label="Website (optional)" value={editForm.website} onChange={e => setEditForm(f => ({ ...f, website: e.target.value }))} />
                  {modalError && <ErrorMessage message={modalError} />}
                  <div className="flex gap-2 pt-2">
                    <Button type="button" variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                    <Button type="submit" variant="primary" className="flex-1" loading={modalLoading}>Save</Button>
                  </div>
                </form>
              </>
            )}

            {modal === "reset-pw" && selected && (
              <>
                <div className="flex items-center justify-between">
                  <h2 className="text-lg font-black" style={{ color: "#f1f5f9" }}>Reset Password</h2>
                  <button onClick={closeModal}><X className="w-5 h-5" style={{ color: "#64748b" }} /></button>
                </div>
                <p className="text-sm" style={{ color: "#94a3b8" }}>
                  Set a new password for <strong style={{ color: "#f1f5f9" }}>{selected.name}</strong>&apos;s portal login.
                  They&apos;ll need to use this next time and will be asked to change it.
                </p>
                <form onSubmit={handleResetPassword} className="space-y-3">
                  <Input label="New Password" type={showResetPw ? "text" : "password"} value={newPw} placeholder="Min 8 characters"
                    onChange={e => setNewPw(e.target.value)} required
                    rightIcon={
                      <button type="button" tabIndex={-1} onClick={() => setShowResetPw(v => !v)} aria-label={showResetPw ? "Hide password" : "Show password"}>
                        {showResetPw ? <EyeOff size={15} /> : <Eye size={15} />}
                      </button>
                    } />
                  <Input label="Confirm New Password" type={showResetPw ? "text" : "password"} value={confirmNewPw} placeholder="Re-enter the password above"
                    onChange={e => setConfirmNewPw(e.target.value)} required />
                  {modalError && <ErrorMessage message={modalError} />}
                  <div className="flex gap-2 pt-2">
                    <Button type="button" variant="outline" className="flex-1" onClick={closeModal}>Cancel</Button>
                    <Button type="submit" variant="primary" className="flex-1" loading={modalLoading}>Reset</Button>
                  </div>
                </form>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
