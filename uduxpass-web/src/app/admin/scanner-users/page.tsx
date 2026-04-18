"use client";
/**
 * Admin Scanner Users Page — ported from frontend/src/pages/admin/AdminScannerUserManagementPage.tsx
 * Features: list scanners, create scanner user, role badges, event assignments
 */
import { useState, useEffect } from "react";
import { Scan, UserPlus, RefreshCw, Shield, Settings, User, CheckCircle, XCircle, X } from "lucide-react";
import { toast } from "sonner";

interface ScannerUser {
  id: string; username: string; name: string; email: string;
  role: string; status: string; must_change_password: boolean; last_login?: string; created_at: string;
}

const ROLE_C: Record<string, { bg: string; text: string; label: string }> = {
  scanner_operator:    { bg: "rgba(59,130,246,0.15)",  text: "#60a5fa", label: "Operator" },
  lead_scanner:        { bg: "rgba(245,158,11,0.15)",  text: "#F59E0B", label: "Lead Scanner" },
  scanner_supervisor:  { bg: "rgba(139,92,246,0.15)",  text: "#a78bfa", label: "Supervisor" },
};

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };
const iS: React.CSSProperties  = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const iC = "w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none";
const lC = "block text-xs font-medium mb-1 text-slate-400";

export default function AdminScannerUsersPage() {
  const [scannerUsers, setScannerUsers] = useState<ScannerUser[]>([]);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [form, setForm] = useState({ username: "", name: "", email: "", password: "", role: "scanner_operator" });

  const fetchData = async () => {
    setLoading(true);
    try {
      const token = localStorage.getItem("adminToken");
      const res = await fetch("/api/v1/admin/scanner-users", { headers: { Authorization: `Bearer ${token}` } });
      if (res.ok) {
        const r = await res.json();
        const data = r.data?.data?.scannerUsers || r.data?.scannerUsers || r.data || [];
        setScannerUsers(Array.isArray(data) ? data : []);
      } else toast.error("Failed to fetch scanner users");
    } catch { toast.error("An unexpected error occurred"); }
    finally { setLoading(false); }
  };

  useEffect(() => { fetchData(); }, []);

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setSubmitting(true);
    try {
      const token = localStorage.getItem("adminToken");
      const res = await fetch("/api/v1/admin/scanner-users", {
        method: "POST",
        headers: { Authorization: `Bearer ${token}`, "Content-Type": "application/json" },
        body: JSON.stringify(form),
      });
      if (res.ok) {
        toast.success("Scanner user created successfully");
        setShowCreate(false);
        setForm({ username: "", name: "", email: "", password: "", role: "scanner_operator" });
        fetchData();
      } else {
        const d = await res.json().catch(() => ({}));
        toast.error(d.error || "Failed to create scanner user");
      }
    } catch { toast.error("An unexpected error occurred"); }
    finally { setSubmitting(false); }
  };

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Management</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Scanner User Management</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Manage scanner accounts, roles, and event assignments</p>
        </div>
        <div className="flex gap-2">
          <button onClick={fetchData} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            <RefreshCw size={14} /> Refresh
          </button>
          <button onClick={() => setShowCreate(true)} className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-bold"
            style={{ background: "#F59E0B", color: "#0f1729" }}>
            <UserPlus size={14} /> Add Scanner User
          </button>
        </div>
      </div>

      {/* Table */}
      <div style={{ ...card, overflow: "hidden" }}>
        <div className="px-5 py-4 border-b" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>
            {scannerUsers.length === 0 ? "No scanner users found" : `${scannerUsers.length} scanner user${scannerUsers.length !== 1 ? "s" : ""}`}
          </p>
        </div>

        {loading ? (
          <div className="flex justify-center py-12">
            <div className="w-6 h-6 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : scannerUsers.length === 0 ? (
          <div className="text-center py-16">
            <Scan size={40} className="mx-auto mb-3" style={{ color: "#334155" }} />
            <h3 className="text-base font-semibold mb-1" style={{ color: "#f1f5f9" }}>No Scanner Users Yet</h3>
            <p className="text-sm mb-5" style={{ color: "#64748b" }}>Create scanner user accounts to allow staff to scan tickets at events.</p>
            <button onClick={() => setShowCreate(true)} className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-bold mx-auto"
              style={{ background: "#F59E0B", color: "#0f1729" }}>
              <UserPlus size={14} /> Add First Scanner User
            </button>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr style={{ borderBottom: "1px solid rgba(255,255,255,0.07)" }}>
                  {["Username", "Name", "Email", "Role", "Status", "Last Login", "Actions"].map(h => (
                    <th key={h} className="text-left px-5 py-3 text-xs font-semibold" style={{ color: "#64748b" }}>{h}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {scannerUsers.map(u => {
                  const rc = ROLE_C[u.role] || { bg: "rgba(255,255,255,0.08)", text: "#94a3b8", label: u.role };
                  const isActive = u.status === "active";
                  return (
                    <tr key={u.id} className="border-b hover:bg-white/[0.02] transition-colors" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                      <td className="px-5 py-3 font-mono text-xs font-medium" style={{ color: "#f1f5f9" }}>{u.username}</td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#f1f5f9" }}>{u.name}</td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#64748b" }}>{u.email}</td>
                      <td className="px-5 py-3">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full" style={{ background: rc.bg, color: rc.text }}>{rc.label}</span>
                      </td>
                      <td className="px-5 py-3">
                        <span className="text-xs font-semibold px-2 py-0.5 rounded-full flex items-center gap-1 w-fit"
                          style={{ background: isActive ? "rgba(16,185,129,0.15)" : "rgba(239,68,68,0.15)", color: isActive ? "#10b981" : "#f87171" }}>
                          {isActive ? <CheckCircle size={10} /> : <XCircle size={10} />}
                          {u.status.charAt(0).toUpperCase() + u.status.slice(1)}
                        </span>
                      </td>
                      <td className="px-5 py-3 text-xs" style={{ color: "#64748b" }}>
                        {u.last_login ? new Date(u.last_login).toLocaleDateString() : "Never"}
                      </td>
                      <td className="px-5 py-3">
                        <div className="flex gap-1">
                          <button className="px-2.5 py-1 rounded-lg text-xs border"
                            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}
                            onClick={() => toast.info("Edit scanner coming soon")}>
                            Edit
                          </button>
                          <button className="px-2.5 py-1 rounded-lg text-xs border"
                            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}
                            onClick={() => toast.info("Reset password coming soon")}>
                            Reset PW
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* Create Dialog */}
      {showCreate && (
        <div className="fixed inset-0 z-50 flex items-center justify-center p-4" style={{ background: "rgba(0,0,0,0.7)" }}
          onClick={() => setShowCreate(false)}>
          <div className="w-full max-w-lg rounded-2xl p-6" style={{ background: "#141e35", border: "1px solid rgba(255,255,255,0.1)" }}
            onClick={e => e.stopPropagation()}>
            <div className="flex items-center justify-between mb-5">
              <div>
                <h3 className="text-base font-bold" style={{ color: "#f1f5f9" }}>Create New Scanner User</h3>
                <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>Add a new scanner user account with role and event assignments</p>
              </div>
              <button onClick={() => setShowCreate(false)} style={{ color: "#64748b" }}><X size={18} /></button>
            </div>
            <form onSubmit={handleCreate} className="space-y-3">
              <div className="grid grid-cols-2 gap-3">
                <div>
                  <label className={lC}>Username *</label>
                  <input className={iC} style={iS} required placeholder="e.g. scanner01"
                    value={form.username} onChange={e => setForm(p => ({ ...p, username: e.target.value }))} />
                </div>
                <div>
                  <label className={lC}>Full Name *</label>
                  <input className={iC} style={iS} required placeholder="e.g. John Doe"
                    value={form.name} onChange={e => setForm(p => ({ ...p, name: e.target.value }))} />
                </div>
              </div>
              <div>
                <label className={lC}>Email *</label>
                <input type="email" className={iC} style={iS} required placeholder="scanner@example.com"
                  value={form.email} onChange={e => setForm(p => ({ ...p, email: e.target.value }))} />
              </div>
              <div>
                <label className={lC}>Password *</label>
                <input type="password" className={iC} style={iS} required minLength={8} placeholder="Min. 8 characters"
                  value={form.password} onChange={e => setForm(p => ({ ...p, password: e.target.value }))} />
              </div>
              <div>
                <label className={lC}>Role</label>
                <select className={iC} style={iS} value={form.role} onChange={e => setForm(p => ({ ...p, role: e.target.value }))}>
                  <option value="scanner_operator">Scanner Operator</option>
                  <option value="lead_scanner">Lead Scanner</option>
                  <option value="scanner_supervisor">Supervisor</option>
                </select>
              </div>
              <div className="flex gap-2 pt-2">
                <button type="button" onClick={() => setShowCreate(false)}
                  className="flex-1 py-2.5 rounded-xl text-sm border" style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
                  Cancel
                </button>
                <button type="submit" disabled={submitting} className="flex-1 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
                  style={{ background: "#F59E0B", color: "#0f1729" }}>
                  {submitting ? "Creating..." : "Create User"}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
