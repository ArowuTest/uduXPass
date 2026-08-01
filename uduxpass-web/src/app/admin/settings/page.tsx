"use client";
/**
 * Admin Settings — registry-driven platform configuration.
 *
 * The backend exposes GET /v1/admin/settings as { registry, values } where the
 * registry is the single source of truth for every admin-configurable value
 * (booking fee, order hold, OTP params, lockout, comp cap, etc.). This page
 * renders that registry grouped + editable; PUT validates server-side against the
 * same registry. Nothing here is hardcoded — adding a setting in the backend
 * registry makes it appear here automatically.
 *
 * The Two-Factor (TOTP) enrollment card is preserved (separate auth endpoints).
 */
import { useState, useEffect } from "react";
import { RefreshCw, Save, Shield, KeyRound, QrCode } from "lucide-react";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";
import QRCode from "react-qr-code";
import { otpSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

type Kind = "int" | "float" | "bool" | "string" | "duration_minutes";
interface Setting {
  key: string;
  kind: Kind;
  default: string;
  group: string;
  label: string;
  help: string;
  min?: number;
  max?: number;
}

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 24 };
const inputStyle: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const inputCls = "w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none";

function Toggle({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <label className="relative inline-flex items-center cursor-pointer">
      <input type="checkbox" className="sr-only" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <div className="w-11 h-6 rounded-full relative transition-colors" style={{ background: checked ? "#F59E0B" : "rgba(255,255,255,0.15)" }}>
        <div className="absolute top-0.5 left-0.5 w-5 h-5 rounded-full transition-transform" style={{ background: "#fff", transform: checked ? "translateX(20px)" : "translateX(0)" }} />
      </div>
    </label>
  );
}

export default function AdminSettingsPage() {
  const { adminToken } = useAuthStore();
  const authHeader: Record<string, string> = adminToken ? { Authorization: `Bearer ${adminToken}` } : {};

  const [registry, setRegistry] = useState<Setting[]>([]);
  const [values, setValues] = useState<Record<string, string>>({});
  const [waitingRoomBackend, setWaitingRoomBackend] = useState<string>("unavailable");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);

  // TOTP enrollment
  const [totpSetup, setTotpSetup] = useState<{ qr_url?: string; qr_code_url?: string; secret?: string; manual_key?: string } | null>(null);
  const [totpCode, setTotpCode] = useState("");
  const [totpLoading, setTotpLoading] = useState(false);

  const fetchSettings = async () => {
    setLoading(true);
    try {
      const res = await fetch("/api/v1/admin/settings", { headers: authHeader });
      const r = await res.json();
      if (res.ok && r.data) {
        setRegistry(r.data.registry ?? []);
        setValues(r.data.values ?? {});
        setWaitingRoomBackend(r.data.waiting_room_backend_mode ?? "unavailable");
      } else {
        toast.error(r.error || "Failed to load settings");
      }
    } catch {
      toast.error("Network error loading settings");
    } finally {
      setLoading(false);
    }
  };

  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { fetchSettings(); }, []);

  const handleSave = async () => {
    setSaving(true);
    try {
      const res = await fetch("/api/v1/admin/settings", {
        method: "PUT",
        headers: { ...authHeader, "Content-Type": "application/json" },
        body: JSON.stringify(values),
      });
      const body = await res.json().catch(() => ({}));
      if (res.ok) {
        toast.success("Settings saved — changes take effect immediately");
        if (body?.data?.values) setValues(body.data.values);
      } else {
        toast.error(body?.error || "Failed to save settings");
      }
    } catch {
      toast.error("An error occurred while saving");
    } finally {
      setSaving(false);
    }
  };

  const handleTotpSetup = async () => {
    setTotpLoading(true);
    try {
      const res = await fetch("/api/v1/admin/auth/totp/setup", { method: "POST", headers: { ...authHeader, "Content-Type": "application/json" } });
      const body = await res.json();
      if (res.ok) setTotpSetup(body.data);
      else toast.error(body.error || "Failed to generate 2FA");
    } catch { toast.error("Network error"); }
    finally { setTotpLoading(false); }
  };

  const handleTotpVerify = async () => {
    const parsed = otpSchema.safeParse(totpCode);
    const validationError = firstValidationError(parsed);
    if (validationError) { toast.error(validationError); return; }
    setTotpLoading(true);
    try {
      const res = await fetch("/api/v1/admin/auth/totp/verify", { method: "POST", headers: { ...authHeader, "Content-Type": "application/json" }, body: JSON.stringify({ code: parsed.data }) });
      const body = await res.json();
      if (res.ok) { toast.success("2FA enabled successfully!"); setTotpSetup(null); setTotpCode(""); }
      else toast.error(body.error || "Invalid code — try again");
    } catch { toast.error("Network error"); }
    finally { setTotpLoading(false); }
  };

  const setValue = (key: string, v: string) => setValues((p) => ({ ...p, [key]: v }));

  // Group registry by its "group" field, preserving first-seen order.
  const groups: { name: string; items: Setting[] }[] = [];
  for (const s of registry) {
    let g = groups.find((x) => x.name === s.group);
    if (!g) { g = { name: s.group, items: [] }; groups.push(g); }
    g.items.push(s);
  }

  if (loading) return (
    <div className="flex justify-center py-16">
      <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
    </div>
  );

  return (
    <div className="max-w-3xl mx-auto space-y-6 p-2">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Configuration</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Platform Settings</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Operational values are managed here — changes take effect immediately.</p>
        </div>
        <div className="flex gap-2">
          <button onClick={fetchSettings} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border" style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" }}>
            <RefreshCw size={14} /> Refresh
          </button>
          <button onClick={handleSave} disabled={saving} className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-bold disabled:opacity-50" style={{ background: "#F59E0B", color: "#0a0a1a" }}>
            <Save size={14} /> {saving ? "Saving…" : "Save changes"}
          </button>
        </div>
      </div>

      {groups.map((g) => {
        const hasWaitingRoomSetting = g.items.some((s) => s.key === "waiting_room_enabled");
        const waitingRoomOn = values["waiting_room_enabled"] === "true" || values["waiting_room_enabled"] === "1";
        const showWaitingRoomWarning = hasWaitingRoomSetting && waitingRoomOn && waitingRoomBackend === "memory";
        return (
        <div key={g.name} style={card}>
          <h2 className="text-sm font-bold uppercase tracking-wider mb-4" style={{ color: "#94a3b8" }}>{g.name}</h2>
          {showWaitingRoomWarning && (
            <div className="mb-4 p-3 rounded-xl text-xs" style={{ background: "rgba(239,68,68,0.1)", color: "#f87171", border: "1px solid rgba(239,68,68,0.25)" }}>
              <strong>Waiting room is running on the in-memory backend</strong> — safe only while exactly one API
              instance is running. If this deployment ever scales to 2+ instances without Redis configured, each
              instance keeps its own separate queue and admitted users will see stale/incorrect positions. Configure
              REDIS_URL to make the waiting room safe across multiple instances.
            </div>
          )}
          <div className="space-y-4">
            {g.items.map((s) => {
              const val = values[s.key] ?? s.default;
              return (
                <div key={s.key} className="flex items-start justify-between gap-4 pb-3 border-b" style={{ borderColor: "rgba(255,255,255,0.05)" }}>
                  <div className="flex-1 min-w-0">
                    <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>{s.label}</p>
                    {s.help && <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{s.help}</p>}
                  </div>
                  <div className="w-40 shrink-0 flex justify-end">
                    {s.kind === "bool" ? (
                      <Toggle checked={val === "true" || val === "1"} onChange={(v) => setValue(s.key, v ? "true" : "false")} />
                    ) : s.kind === "string" ? (
                      <input className={inputCls} style={inputStyle} value={val} onChange={(e) => setValue(s.key, e.target.value)} />
                    ) : (
                      <input
                        type="number"
                        className={inputCls}
                        style={inputStyle}
                        value={val}
                        min={s.min}
                        max={s.max}
                        step={s.kind === "float" ? "0.1" : "1"}
                        onChange={(e) => setValue(s.key, e.target.value)}
                      />
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        </div>
        );
      })}

      {/* ── Two-Factor Authentication (TOTP) ─────────────────────────────── */}
      <div style={card}>
        <div className="flex items-center gap-2 mb-4">
          <Shield size={16} style={{ color: "#F59E0B" }} />
          <h2 className="text-sm font-bold uppercase tracking-wider" style={{ color: "#94a3b8" }}>Two-Factor Authentication</h2>
        </div>
        {!totpSetup ? (
          <button onClick={handleTotpSetup} disabled={totpLoading} className="flex items-center gap-2 px-4 py-2 rounded-xl text-sm font-medium border disabled:opacity-50" style={{ borderColor: "rgba(245,158,11,0.4)", color: "#F59E0B" }}>
            <KeyRound size={14} /> {totpLoading ? "Generating…" : "Set up authenticator app"}
          </button>
        ) : (
          <div className="space-y-4">
            <p className="text-sm" style={{ color: "#94a3b8" }}>Scan this QR with your authenticator app, then enter the 6-digit code to enable 2FA.</p>
            {(totpSetup.qr_url || totpSetup.qr_code_url) && (
              <div className="inline-block p-3 rounded-xl bg-white">
                <QRCode value={(totpSetup.qr_url || totpSetup.qr_code_url)!} size={160} />
              </div>
            )}
            {(totpSetup.secret || totpSetup.manual_key) && (
              <p className="text-xs flex items-center gap-2" style={{ color: "#64748b" }}>
                <QrCode size={12} /> Manual key: <code style={{ color: "#cbd5e1" }}>{totpSetup.secret || totpSetup.manual_key}</code>
              </p>
            )}
            <div className="flex gap-2">
              <input className={inputCls} style={{ ...inputStyle, maxWidth: 160 }} placeholder="000000" maxLength={6} value={totpCode} onChange={(e) => setTotpCode(e.target.value.replace(/\D/g, ""))} />
              <button onClick={handleTotpVerify} disabled={totpLoading} className="px-4 py-2 rounded-xl text-sm font-bold disabled:opacity-50" style={{ background: "#F59E0B", color: "#0a0a1a" }}>
                Verify & enable
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
