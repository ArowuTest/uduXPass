"use client";
import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { Building, Mail, KeyRound, Globe, Phone, User, Info } from "lucide-react";
import { organizerFetch } from "@/lib/organizerFetch";

interface Account { name: string; email: string; }
interface OrganizerBrand { name: string; slug: string; email: string; phone?: string | null; website?: string | null; description?: string | null; }

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 24 };

export default function OrganizerProfilePage() {
  const router = useRouter();
  const [account, setAccount] = useState<Account | null>(null);
  const [organizer, setOrganizer] = useState<OrganizerBrand | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    organizerFetch("/api/v1/organizer/profile")
      .then(r => r.json())
      .then(d => { setAccount(d?.data?.account ?? null); setOrganizer(d?.data?.organizer ?? null); })
      .catch(() => undefined)
      .finally(() => setLoading(false));
  }, []);

  if (loading) {
    return (
      <div className="flex justify-center py-16">
        <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
      </div>
    );
  }

  return (
    <div className="space-y-6 max-w-xl">
      <div>
        <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Account</p>
        <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Profile</h1>
      </div>

      <div style={card} className="space-y-4">
        <div className="flex items-center gap-3">
          <div className="w-12 h-12 rounded-xl flex items-center justify-center" style={{ background: "rgba(245,158,11,0.12)" }}>
            <Building size={20} style={{ color: "#F59E0B" }} />
          </div>
          <div>
            <p className="text-base font-bold" style={{ color: "#f1f5f9" }}>{organizer?.name || "Your organization"}</p>
            <p className="text-xs" style={{ color: "#64748b" }}>{organizer?.slug}</p>
          </div>
        </div>
        <div className="space-y-2 pt-2 border-t" style={{ borderColor: "rgba(255,255,255,0.07)" }}>
          <p className="text-xs flex items-center gap-2" style={{ color: "#94a3b8" }}><User size={13} />{account?.name || "—"}</p>
          <p className="text-xs flex items-center gap-2" style={{ color: "#94a3b8" }}><Mail size={13} />{account?.email}</p>
          {organizer?.phone && <p className="text-xs flex items-center gap-2" style={{ color: "#94a3b8" }}><Phone size={13} />{organizer.phone}</p>}
          {organizer?.website && <p className="text-xs flex items-center gap-2" style={{ color: "#94a3b8" }}><Globe size={13} />{organizer.website}</p>}
          {organizer?.description && <p className="text-xs pt-1" style={{ color: "#64748b" }}>{organizer.description}</p>}
        </div>
      </div>

      <div className="flex items-start gap-2 p-3 rounded-xl text-xs" style={{ background: "rgba(100,116,139,0.1)", color: "#94a3b8" }}>
        <Info size={14} className="mt-0.5 flex-shrink-0" />
        <span>These organization details are managed by your uduXPass admin. Contact them if anything needs to change.</span>
      </div>

      <div style={card}>
        <button onClick={() => router.push("/organizer/change-password")}
          className="w-full flex items-center justify-center gap-2 py-2.5 rounded-xl text-sm font-semibold border"
          style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}>
          <KeyRound size={14} /> Change Password
        </button>
      </div>
    </div>
  );
}
