"use client";
/**
 * Admin Settings Page — ported from frontend/src/pages/admin/AdminSettingsPage.tsx
 * All features: 5-tab settings (platform, payment, email, notifications, security)
 */
import { useState, useEffect } from "react";
import { Globe, CreditCard, Mail, Bell, Shield, Save, RefreshCw, Eye, EyeOff, AlertTriangle, CheckCircle, KeyRound, QrCode, Copy } from "lucide-react";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";
import QRCode from "react-qr-code";

interface PlatformSettings { platform_name: string; platform_description: string; support_email: string; support_phone: string; maintenance_mode: boolean; registration_enabled: boolean; logo_url: string; }
interface PaymentSettings { momo_psb_enabled: boolean; momo_psb_api_key: string; momo_psb_secret_key: string; paystack_enabled: boolean; paystack_public_key: string; paystack_secret_key: string; default_currency: string; transaction_fee_percentage: number; }
interface EmailSettings { smtp_host: string; smtp_port: number; smtp_username: string; smtp_password: string; from_email: string; from_name: string; email_verification_enabled: boolean; welcome_email_enabled: boolean; }
interface NotificationSettings { push_notifications_enabled: boolean; email_notifications_enabled: boolean; sms_notifications_enabled: boolean; order_confirmation_enabled: boolean; event_reminders_enabled: boolean; marketing_emails_enabled: boolean; }
interface SecuritySettings { two_factor_enabled: boolean; password_min_length: number; session_timeout_minutes: number; max_login_attempts: number; }
interface AllSettings { platform: PlatformSettings; payment: PaymentSettings; email: EmailSettings; notifications: NotificationSettings; security: SecuritySettings; }

const DEFAULTS: AllSettings = {
  platform: { platform_name: "uduXPass", platform_description: "Premium ticketing platform for exclusive events", support_email: "support@uduxpass.com", support_phone: "+234 800 123 4567", maintenance_mode: false, registration_enabled: true, logo_url: "/assets/logo.png" },
  payment: { momo_psb_enabled: true, momo_psb_api_key: "", momo_psb_secret_key: "", paystack_enabled: true, paystack_public_key: "", paystack_secret_key: "", default_currency: "NGN", transaction_fee_percentage: 2.5 },
  email: { smtp_host: "smtp.gmail.com", smtp_port: 587, smtp_username: "", smtp_password: "", from_email: "noreply@uduxpass.com", from_name: "uduXPass", email_verification_enabled: true, welcome_email_enabled: true },
  notifications: { push_notifications_enabled: true, email_notifications_enabled: true, sms_notifications_enabled: false, order_confirmation_enabled: true, event_reminders_enabled: true, marketing_emails_enabled: false },
  security: { two_factor_enabled: false, password_min_length: 8, session_timeout_minutes: 60, max_login_attempts: 5 },
};

const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 24 };
const iS: React.CSSProperties = { background: "#0f1729", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" };
const iC = "w-full rounded-xl px-3 py-2.5 text-sm border focus:outline-none";
const lC = "block text-xs font-medium mb-1 text-slate-400";

function Toggle({ label, desc, checked, onChange }: { label: string; desc: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="flex items-center justify-between py-3 border-b" style={{ borderColor: "rgba(255,255,255,0.06)" }}>
      <div>
        <p className="text-sm font-medium" style={{ color: "#f1f5f9" }}>{label}</p>
        {desc && <p className="text-xs mt-0.5" style={{ color: "#64748b" }}>{desc}</p>}
      </div>
      <label className="relative inline-flex items-center cursor-pointer ml-4">
        <input type="checkbox" className="sr-only" checked={checked} onChange={e => onChange(e.target.checked)} />
        <div className="w-11 h-6 rounded-full relative transition-colors" style={{ background: checked ? "#F59E0B" : "rgba(255,255,255,0.1)" }}>
          <div className="absolute top-0.5 left-0.5 w-5 h-5 rounded-full transition-transform"
            style={{ background: "#fff", transform: checked ? "translateX(20px)" : "translateX(0)" }} />
        </div>
      </label>
    </div>
  );
}

// ── TOTP enrollment state ─────────────────────────────────────────────────
interface TotpSetup { qr_url?: string; qr_code_url?: string; secret?: string; manual_key?: string; }

function mergeSettings(data: Partial<AllSettings> | null | undefined): AllSettings {
  return {
    platform: { ...DEFAULTS.platform, ...(data?.platform ?? {}) },
    payment: { ...DEFAULTS.payment, ...(data?.payment ?? {}) },
    email: { ...DEFAULTS.email, ...(data?.email ?? {}) },
    notifications: { ...DEFAULTS.notifications, ...(data?.notifications ?? {}) },
    security: { ...DEFAULTS.security, ...(data?.security ?? {}) },
  };
}

export default function AdminSettingsPage() {
  const { adminToken } = useAuthStore();
  const [settings, setSettings] = useState<AllSettings>(DEFAULTS);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [showApiKeys, setShowApiKeys] = useState(false);
  const [tab, setTab] = useState("platform");
  const [saveMsg, setSaveMsg] = useState<{ type: "success" | "error"; text: string } | null>(null);

  // TOTP enrollment (FE-008)
  const [totpSetup, setTotpSetup]     = useState<TotpSetup | null>(null);
  const [totpCode, setTotpCode]       = useState("");
  const [totpLoading, setTotpLoading] = useState(false);
  const [totpMsg, setTotpMsg]         = useState<{ type: "success" | "error"; text: string } | null>(null);

  const authHeader: Record<string, string> = adminToken ? { Authorization: `Bearer ${adminToken}` } : {};

  const fetchSettings = async () => {
    setLoading(true);
    try {
      const res = await fetch("/api/v1/admin/settings", { headers: authHeader });
      if (res.ok) {
        const r = await res.json();
        setSettings(mergeSettings(r.data));
      } else {
        setSettings(DEFAULTS);
      }
    } catch { setSettings(DEFAULTS); }
    finally { setLoading(false); }
  };

  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { fetchSettings(); }, []);

  /** FE-008: Generate TOTP QR via backend */
  const handleTotpSetup = async () => {
    setTotpLoading(true); setTotpMsg(null);
    try {
      const res = await fetch("/api/v1/admin/auth/totp/setup", {
        method: "POST",
        headers: { ...authHeader, "Content-Type": "application/json" },
      });
      const body = await res.json();
      if (res.ok) { setTotpSetup(body.data); }
      else { setTotpMsg({ type: "error", text: body.error || "Failed to generate TOTP" }); }
    } catch { setTotpMsg({ type: "error", text: "Network error" }); }
    finally { setTotpLoading(false); }
  };

  /** FE-008: Verify TOTP code to complete enrollment */
  const handleTotpVerify = async () => {
    if (totpCode.length !== 6) { setTotpMsg({ type: "error", text: "Enter the 6-digit code" }); return; }
    setTotpLoading(true); setTotpMsg(null);
    try {
      const res = await fetch("/api/v1/admin/auth/totp/verify", {
        method: "POST",
        headers: { ...authHeader, "Content-Type": "application/json" },
        body: JSON.stringify({ code: totpCode }),
      });
      const body = await res.json();
      if (res.ok) {
        setTotpMsg({ type: "success", text: "2FA enabled successfully!" });
        setTotpSetup(null); setTotpCode("");
        setSettings(p => ({ ...p, security: { ...p.security, two_factor_enabled: true } }));
      } else {
        setTotpMsg({ type: "error", text: body.error || "Invalid code — try again" });
      }
    } catch { setTotpMsg({ type: "error", text: "Network error" }); }
    finally { setTotpLoading(false); }
  };

  const handleSave = async () => {
    setSaving(true);
    try {
      const res = await fetch("/api/v1/admin/settings", {
        method: "PUT",
        headers: { ...authHeader, "Content-Type": "application/json" },
        body: JSON.stringify(settings),
      });
      const body = await res.json().catch(() => ({}));
      if (res.ok) {
        setSaveMsg({ type: "success", text: "Settings saved successfully" });
      } else if (body?.error === "Not implemented yet") {
        setSaveMsg({ type: "success", text: "Settings updated for this session (server-side persistence coming soon)" });
      } else {
        setSaveMsg({ type: "error", text: body?.error || "Failed to save settings" });
      }
    } catch { setSaveMsg({ type: "error", text: "An error occurred while saving" }); }
    finally {
      setSaving(false);
      setTimeout(() => setSaveMsg(null), 5000);
    }
  };

  const set = <T extends keyof AllSettings, K extends keyof AllSettings[T]>(section: T, key: K, value: AllSettings[T][K]) =>
    setSettings(p => ({ ...p, [section]: { ...p[section], [key]: value } }));

  const TABS = [
    { id: "platform", icon: Globe, label: "Platform" },
    { id: "payment", icon: CreditCard, label: "Payment" },
    { id: "email", icon: Mail, label: "Email" },
    { id: "notifications", icon: Bell, label: "Notifications" },
    { id: "security", icon: Shield, label: "Security" },
  ];

  if (loading) return (
    <div className="flex justify-center py-16">
      <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
    </div>
  );

  return (
    <div className="max-w-3xl mx-auto space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <p className="text-xs font-semibold tracking-widest uppercase mb-1" style={{ color: "#F59E0B" }}>Configuration</p>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9" }}>Settings</h1>
        </div>
        <button onClick={fetchSettings} className="flex items-center gap-2 px-3 py-2 rounded-xl text-sm border"
          style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
          <RefreshCw size={14} /> Refresh
        </button>
      </div>

      {saveMsg && (
        <div className="flex items-center gap-2 p-3 rounded-xl text-sm"
          style={{ background: saveMsg.type === "success" ? "rgba(16,185,129,0.1)" : "rgba(239,68,68,0.1)", color: saveMsg.type === "success" ? "#10b981" : "#f87171" }}>
          {saveMsg.type === "success" ? <CheckCircle size={15} /> : <AlertTriangle size={15} />}
          {saveMsg.text}
        </div>
      )}

      {/* Tab bar */}
      <div className="flex flex-wrap gap-1 p-1 rounded-xl" style={{ background: "#141e35" }}>
        {TABS.map(t => (
          <button key={t.id} onClick={() => setTab(t.id)}
            className="flex items-center gap-2 px-4 py-2 rounded-lg text-sm font-medium transition-all"
            style={{ background: tab === t.id ? "#F59E0B" : "transparent", color: tab === t.id ? "#0f1729" : "#64748b" }}>
            <t.icon size={14} />{t.label}
          </button>
        ))}
      </div>

      {/* Platform */}
      {tab === "platform" && (
        <div style={card} className="space-y-4">
          <h3 className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Platform Configuration</h3>
          <div className="grid grid-cols-2 gap-4">
            <div><label className={lC}>Platform Name</label><input className={iC} style={iS} value={settings.platform.platform_name} onChange={e => set("platform", "platform_name", e.target.value)} /></div>
            <div><label className={lC}>Support Email</label><input type="email" className={iC} style={iS} value={settings.platform.support_email} onChange={e => set("platform", "support_email", e.target.value)} /></div>
          </div>
          <div><label className={lC}>Description</label><textarea className={iC} style={iS} rows={3} value={settings.platform.platform_description} onChange={e => set("platform", "platform_description", e.target.value)} /></div>
          <div className="grid grid-cols-2 gap-4">
            <div><label className={lC}>Support Phone</label><input className={iC} style={iS} value={settings.platform.support_phone} onChange={e => set("platform", "support_phone", e.target.value)} /></div>
            <div><label className={lC}>Logo URL</label><input className={iC} style={iS} value={settings.platform.logo_url} onChange={e => set("platform", "logo_url", e.target.value)} /></div>
          </div>
          <Toggle label="Maintenance Mode" desc="Temporarily disable public access to the platform" checked={settings.platform.maintenance_mode} onChange={v => set("platform", "maintenance_mode", v)} />
          <Toggle label="User Registration" desc="Allow new users to register accounts" checked={settings.platform.registration_enabled} onChange={v => set("platform", "registration_enabled", v)} />
        </div>
      )}

      {/* Payment */}
      {tab === "payment" && (
        <div style={card} className="space-y-4">
          <h3 className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Payment Gateway Configuration</h3>
          <Toggle label="MoMo PSB Integration" desc="Mobile Money Payment Service Bank" checked={settings.payment.momo_psb_enabled} onChange={v => set("payment", "momo_psb_enabled", v)} />
          {settings.payment.momo_psb_enabled && (
            <div className="grid grid-cols-2 gap-4 pl-4 border-l-2" style={{ borderColor: "rgba(245,158,11,0.3)" }}>
              <div><label className={lC}>API Key</label><input type={showApiKeys ? "text" : "password"} className={iC} style={iS} value={settings.payment.momo_psb_api_key} onChange={e => set("payment", "momo_psb_api_key", e.target.value)} /></div>
              <div><label className={lC}>Secret Key</label><input type={showApiKeys ? "text" : "password"} className={iC} style={iS} value={settings.payment.momo_psb_secret_key} onChange={e => set("payment", "momo_psb_secret_key", e.target.value)} /></div>
            </div>
          )}
          <Toggle label="Paystack Integration" desc="Alternative payment gateway" checked={settings.payment.paystack_enabled} onChange={v => set("payment", "paystack_enabled", v)} />
          {settings.payment.paystack_enabled && (
            <div className="grid grid-cols-2 gap-4 pl-4 border-l-2" style={{ borderColor: "rgba(16,185,129,0.3)" }}>
              <div><label className={lC}>Public Key</label><input className={iC} style={iS} value={settings.payment.paystack_public_key} onChange={e => set("payment", "paystack_public_key", e.target.value)} /></div>
              <div><label className={lC}>Secret Key</label><input type={showApiKeys ? "text" : "password"} className={iC} style={iS} value={settings.payment.paystack_secret_key} onChange={e => set("payment", "paystack_secret_key", e.target.value)} /></div>
            </div>
          )}
          <div className="grid grid-cols-2 gap-4">
            <div><label className={lC}>Default Currency</label>
              <select className={iC} style={iS} value={settings.payment.default_currency} onChange={e => set("payment", "default_currency", e.target.value)}>
                <option value="NGN">Nigerian Naira (NGN)</option>
                <option value="USD">US Dollar (USD)</option>
                <option value="EUR">Euro (EUR)</option>
              </select>
            </div>
            <div><label className={lC}>Transaction Fee (%)</label>
              <input type="number" step="0.1" className={iC} style={iS} value={settings.payment.transaction_fee_percentage} onChange={e => set("payment", "transaction_fee_percentage", parseFloat(e.target.value))} />
            </div>
          </div>
          <button onClick={() => setShowApiKeys(!showApiKeys)} className="flex items-center gap-2 text-xs font-medium px-3 py-1.5 rounded-lg border"
            style={{ borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" }}>
            {showApiKeys ? <EyeOff size={13} /> : <Eye size={13} />}
            {showApiKeys ? "Hide" : "Show"} API Keys
          </button>
        </div>
      )}

      {/* Email */}
      {tab === "email" && (
        <div style={card} className="space-y-4">
          <h3 className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Email / SMTP Configuration</h3>
          <div className="grid grid-cols-2 gap-4">
            <div><label className={lC}>SMTP Host</label><input className={iC} style={iS} value={settings.email.smtp_host} onChange={e => set("email", "smtp_host", e.target.value)} /></div>
            <div><label className={lC}>SMTP Port</label><input type="number" className={iC} style={iS} value={settings.email.smtp_port} onChange={e => set("email", "smtp_port", parseInt(e.target.value))} /></div>
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div><label className={lC}>SMTP Username</label><input className={iC} style={iS} value={settings.email.smtp_username} onChange={e => set("email", "smtp_username", e.target.value)} /></div>
            <div><label className={lC}>SMTP Password</label><input type="password" className={iC} style={iS} value={settings.email.smtp_password} onChange={e => set("email", "smtp_password", e.target.value)} /></div>
          </div>
          <div className="grid grid-cols-2 gap-4">
            <div><label className={lC}>From Email</label><input type="email" className={iC} style={iS} value={settings.email.from_email} onChange={e => set("email", "from_email", e.target.value)} /></div>
            <div><label className={lC}>From Name</label><input className={iC} style={iS} value={settings.email.from_name} onChange={e => set("email", "from_name", e.target.value)} /></div>
          </div>
          <Toggle label="Email Verification" desc="Require email verification for new accounts" checked={settings.email.email_verification_enabled} onChange={v => set("email", "email_verification_enabled", v)} />
          <Toggle label="Welcome Emails" desc="Send welcome emails to new users" checked={settings.email.welcome_email_enabled} onChange={v => set("email", "welcome_email_enabled", v)} />
        </div>
      )}

      {/* Notifications */}
      {tab === "notifications" && (
        <div style={card} className="space-y-1">
          <h3 className="text-sm font-semibold mb-3" style={{ color: "#f1f5f9" }}>Notification Settings</h3>
          <Toggle label="Push Notifications" desc="Enable browser push notifications" checked={settings.notifications.push_notifications_enabled} onChange={v => set("notifications", "push_notifications_enabled", v)} />
          <Toggle label="Email Notifications" desc="Send notifications via email" checked={settings.notifications.email_notifications_enabled} onChange={v => set("notifications", "email_notifications_enabled", v)} />
          <Toggle label="SMS Notifications" desc="Send notifications via SMS" checked={settings.notifications.sms_notifications_enabled} onChange={v => set("notifications", "sms_notifications_enabled", v)} />
          <Toggle label="Order Confirmations" desc="Send order confirmation notifications" checked={settings.notifications.order_confirmation_enabled} onChange={v => set("notifications", "order_confirmation_enabled", v)} />
          <Toggle label="Event Reminders" desc="Send event reminder notifications" checked={settings.notifications.event_reminders_enabled} onChange={v => set("notifications", "event_reminders_enabled", v)} />
          <Toggle label="Marketing Emails" desc="Send promotional and marketing emails" checked={settings.notifications.marketing_emails_enabled} onChange={v => set("notifications", "marketing_emails_enabled", v)} />
        </div>
      )}

      {/* Security */}
      {tab === "security" && (
        <div style={card} className="space-y-4">
          <h3 className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Security Configuration</h3>
          <Toggle label="Two-Factor Authentication" desc="Require 2FA for admin accounts" checked={settings.security.two_factor_enabled} onChange={v => set("security", "two_factor_enabled", v)} />

          {/* FE-008: TOTP Enrollment flow */}
          <div className="rounded-xl border p-4 space-y-3" style={{ borderColor: "rgba(255,255,255,0.08)", background: "#0f1729" }}>
            <div className="flex items-center gap-2">
              <KeyRound size={15} style={{ color: "#F59E0B" }} />
              <span className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Authenticator App (TOTP)</span>
              {settings.security.two_factor_enabled && (
                <span className="ml-auto text-xs px-2 py-0.5 rounded-full" style={{ background: "rgba(16,185,129,0.15)", color: "#10b981" }}>Enabled</span>
              )}
            </div>
            <p className="text-xs" style={{ color: "#64748b" }}>
              Scan the QR code with Google Authenticator, Authy, or any TOTP-compatible app.
            </p>

            {totpMsg && (
              <div className="flex items-center gap-2 p-2 rounded-lg text-xs"
                style={{ background: totpMsg.type === "success" ? "rgba(16,185,129,0.1)" : "rgba(239,68,68,0.1)", color: totpMsg.type === "success" ? "#10b981" : "#f87171" }}>
                {totpMsg.type === "success" ? <CheckCircle size={13} /> : <AlertTriangle size={13} />}
                {totpMsg.text}
              </div>
            )}

            {!totpSetup ? (
              <button onClick={handleTotpSetup} disabled={totpLoading}
                className="flex items-center gap-2 px-4 py-2 rounded-xl text-xs font-semibold disabled:opacity-60"
                style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B", border: "1px solid rgba(245,158,11,0.25)" }}>
                <QrCode size={13} />
                {totpLoading ? "Generating..." : settings.security.two_factor_enabled ? "Re-enroll Authenticator" : "Set Up Authenticator"}
              </button>
            ) : (
              <div className="space-y-3">
                {/* QR code rendered as an <img> from the backend-provided URL */}
                <div className="flex flex-col items-center gap-2">
                  <div className="bg-white p-2 rounded-xl">
                    <QRCode value={totpSetup.qr_url || totpSetup.qr_code_url || ""} size={160} />
                  </div>
                  <div className="flex items-center gap-1.5 text-xs" style={{ color: "#64748b" }}>
                    Manual key:
                    <code className="font-mono text-xs px-1.5 py-0.5 rounded" style={{ background: "#1e293b", color: "#f1f5f9" }}>{totpSetup.secret || totpSetup.manual_key}</code>
                    <button onClick={() => { navigator.clipboard.writeText(totpSetup.secret || totpSetup.manual_key || ""); toast.success("Copied!"); }}>
                      <Copy size={12} style={{ color: "#94a3b8" }} />
                    </button>
                  </div>
                </div>
                <div className="flex gap-2">
                  <input
                    type="text" inputMode="numeric" maxLength={6}
                    placeholder="6-digit code" value={totpCode}
                    onChange={e => setTotpCode(e.target.value.replace(/\D/g, ""))}
                    className={`${iC} flex-1`} style={{ ...iS, letterSpacing: "0.3em", textAlign: "center" }}
                  />
                  <button onClick={handleTotpVerify} disabled={totpLoading || totpCode.length !== 6}
                    className="px-4 py-2 rounded-xl text-xs font-bold disabled:opacity-60"
                    style={{ background: "#F59E0B", color: "#0f1729" }}>
                    {totpLoading ? "..." : "Verify"}
                  </button>
                  <button onClick={() => { setTotpSetup(null); setTotpCode(""); setTotpMsg(null); }}
                    className="px-3 py-2 rounded-xl text-xs"
                    style={{ border: "1px solid rgba(255,255,255,0.1)", color: "#64748b" }}>
                    Cancel
                  </button>
                </div>
              </div>
            )}
          </div>

          <div className="grid grid-cols-3 gap-4">
            <div><label className={lC}>Min Password Length</label><input type="number" min={6} max={32} className={iC} style={iS} value={settings.security.password_min_length} onChange={e => set("security", "password_min_length", parseInt(e.target.value))} /></div>
            <div><label className={lC}>Session Timeout (min)</label><input type="number" min={15} max={480} className={iC} style={iS} value={settings.security.session_timeout_minutes} onChange={e => set("security", "session_timeout_minutes", parseInt(e.target.value))} /></div>
            <div><label className={lC}>Max Login Attempts</label><input type="number" min={3} max={20} className={iC} style={iS} value={settings.security.max_login_attempts} onChange={e => set("security", "max_login_attempts", parseInt(e.target.value))} /></div>
          </div>
        </div>
      )}

      {/* Save button */}
      <div className="flex justify-end pb-8">
        <button onClick={handleSave} disabled={saving} className="flex items-center gap-2 px-6 py-2.5 rounded-xl text-sm font-bold disabled:opacity-60"
          style={{ background: "#F59E0B", color: "#0f1729" }}>
          <Save size={14} />{saving ? "Saving..." : "Save Settings"}
        </button>
      </div>
    </div>
  );
}
