"use client";
/**
 * Admin Organizers Page — ported from frontend/src/pages/admin/AdminOrganizersPage.tsx
 */
import { useState, useEffect } from "react";
import { Building, Search, RefreshCw, Mail, Globe, CheckCircle, XCircle, Calendar } from "lucide-react";
import { adminFetch } from "@/lib/adminFetch";
import AdminPagination, { usePagination } from "@/components/admin/AdminPagination";

const inpS: React.CSSProperties = { background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9", outline: "none" };

interface Organizer {
  id: string; name: string; slug: string; email: string;
  description: string; is_active: boolean; created_at: string;
}

const fmtDate = (s: string) => new Date(s).toLocaleDateString("en-NG", { year: "numeric", month: "short", day: "numeric" });
const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16 };

export default function AdminOrganizersPage() {
  const [organizers, setOrganizers] = useState<Organizer[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<"all" | "active" | "inactive">("all");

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

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Management</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Organizer Management</h1>
        </div>
        <button onClick={fetchOrganizers} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
          style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
          <RefreshCw size={14} /> Refresh
        </button>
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
              </div>
            ))}
            <AdminPagination page={pg.page} totalPages={pg.totalPages} total={pg.total} pageSize={pg.pageSize} onPage={pg.setPage} />
          </div>
        )}
      </div>
    </div>
  );
}
