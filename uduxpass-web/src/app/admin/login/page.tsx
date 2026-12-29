"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { motion, AnimatePresence } from "framer-motion";
import { Ticket, Mail, Lock, Shield, Eye, EyeOff, ArrowLeft } from "lucide-react";
import { Button, Input, Card, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { adminApi } from "@/api";
import { toast } from "sonner";
import { useAuthStore } from "@/store/auth";
import { adminLoginSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

type Step = "credentials" | "totp";

export default function AdminLoginPage() {
  const router = useRouter();
  const [step, setStep] = useState<Step>("credentials");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [totp, setTotp] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  // Surface a clear message when adminFetch bounced us here on an expired session.
  useEffect(() => {
    if (typeof window === "undefined") return;
    const params = new URLSearchParams(window.location.search);
    if (params.get("enrolled") === "1") {
      toast.success("Authenticator enabled. Sign in again with your code.");
    } else if (params.get("passwordChanged") === "1") {
      toast.success("Password changed. Sign in with your new password.");
    } else if (params.get("expired") === "1") {
      toast.info("Your session expired — please sign in again.");
    }
  }, []);

  // After login, return to the page the admin was on (if any), else dashboard.
  // Only same-origin /admin paths are honoured (never /admin/login) to avoid open redirects.
  const postLoginDest = (): string => {
    if (typeof window === "undefined") return ROUTES.ADMIN_DASHBOARD;
    const r = new URLSearchParams(window.location.search).get("redirect");
    if (r && r.startsWith("/admin/") && !r.startsWith("/admin/login")) return r;
    return ROUTES.ADMIN_DASHBOARD;
  };

  const handleCredentials = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = adminLoginSchema.safeParse({ email, password });
    const validationError = firstValidationError(parsed);
    if (validationError) { setError(validationError); return; }
    setError("");
    setLoading(true);
    try {
      const res = await adminApi.login(parsed.data!.email, parsed.data!.password);
      useAuthStore.getState().setAdminToken(res.data.data.access_token);
      // Refresh credentials are set by the API as HttpOnly cookies. Only this
      // non-sensitive display label is persisted in the web origin.
      const maxAge = 24 * 60 * 60;
      const secure = location.protocol === 'https:' ? '; Secure' : '';
      // Persist a human-friendly display name. Display-only, non-sensitive.
      const a = res.data.data.admin;
      const displayName = [a?.first_name, a?.last_name].filter(Boolean).join(" ").trim() || a?.email || "Admin";
      document.cookie = `admin_name=${encodeURIComponent(displayName)}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;
      // Fix #8: admin user info no longer stored in sessionStorage
      if (a?.must_change_password) {
        toast.info("Please set a new password to continue");
        router.push("/admin/change-password");
      } else {
        toast.success("Welcome, Admin!");
        router.push(postLoginDest());
      }
    } catch (err: any) {
      if (err?.response?.data?.code === "TOTP_REQUIRED") {
        setStep("totp");
        toast.info("Enter your 2FA code to continue");
      } else {
        setError(err?.response?.data?.message ?? "Invalid credentials");
      }
    } finally { setLoading(false); }
  };

  const handleTOTP = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = adminLoginSchema.safeParse({ email, password, totp });
    const validationError = firstValidationError(parsed);
    if (validationError) { setError(validationError); return; }
    setError("");
    setLoading(true);
    try {
      const res = await adminApi.login(parsed.data!.email, parsed.data!.password, parsed.data!.totp);
      useAuthStore.getState().setAdminToken(res.data.data.access_token);
      // Refresh credentials are set by the API as HttpOnly cookies. Only this
      // non-sensitive display label is persisted in the web origin.
      const maxAge = 24 * 60 * 60;
      const secure = location.protocol === 'https:' ? '; Secure' : '';
      // Persist a human-friendly display name. Display-only, non-sensitive.
      const a = res.data.data.admin;
      const displayName = [a?.first_name, a?.last_name].filter(Boolean).join(" ").trim() || a?.email || "Admin";
      document.cookie = `admin_name=${encodeURIComponent(displayName)}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;
      // Fix #8: admin user info no longer stored in sessionStorage
      if (a?.must_change_password) {
        toast.info("Please set a new password to continue");
        router.push("/admin/change-password");
      } else {
        toast.success("Welcome, Admin!");
        router.push(postLoginDest());
      }
    } catch (err: any) {
      setError(err?.response?.data?.code === "INVALID_TOTP"
        ? "Incorrect code. Check your authenticator app."
        : (err?.response?.data?.message ?? "Authentication failed"));
      setTotp("");
    } finally { setLoading(false); }
  };

  return (
    <div className="min-h-screen flex items-center justify-center px-4">
      <div className="fixed inset-0 bg-[linear-gradient(var(--color-border)_1px,transparent_1px),linear-gradient(90deg,var(--color-border)_1px,transparent_1px)] bg-[size:48px_48px] opacity-30 pointer-events-none" />

      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="relative w-full max-w-sm">
        <motion.div variants={staggerItem} className="flex justify-center mb-8">
          <div className="w-16 h-16 rounded-2xl bg-[var(--color-primary)] flex items-center justify-center shadow-2xl shadow-[var(--color-primary)]/30">
            <Ticket className="w-8 h-8 text-[var(--color-primary-fg)]" />
          </div>
        </motion.div>

        <AnimatePresence mode="wait">
          {step === "credentials" && (
            <motion.div key="creds" initial={{ opacity: 0, x: -20 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0, x: -20 }}>
              <motion.div variants={staggerItem} className="text-center mb-8">
                <h1 className="text-2xl font-black mb-1">Admin Portal</h1>
                <p className="text-sm text-[var(--color-text-muted)]">Sign in to manage events and tickets</p>
              </motion.div>
              <motion.div variants={staggerItem}>
                <Card className="shadow-2xl shadow-black/30">
                  <form onSubmit={handleCredentials} className="space-y-4">
                    <Input label="Email" type="email" value={email} onChange={e => setEmail(e.target.value)}
                      placeholder="admin@uduxpass.com" leftIcon={<Mail className="w-4 h-4" />} autoComplete="email" required />
                    <Input label="Password" type={showPw ? "text" : "password"} value={password}
                      onChange={e => setPassword(e.target.value)} placeholder="••••••••"
                      leftIcon={<Lock className="w-4 h-4" />}
                      rightIcon={<button type="button" onClick={() => setShowPw(!showPw)}>{showPw ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}</button>}
                      autoComplete="current-password" required />
                    {error && <ErrorMessage message={error} />}
                    <Button type="submit" variant="primary" className="w-full" loading={loading}>Sign In</Button>
                  </form>
                </Card>
              </motion.div>
            </motion.div>
          )}

          {step === "totp" && (
            <motion.div key="totp" initial={{ opacity: 0, x: 20 }} animate={{ opacity: 1, x: 0 }} exit={{ opacity: 0, x: 20 }}>
              <motion.div variants={staggerItem} className="text-center mb-8">
                <div className="w-14 h-14 rounded-xl bg-[var(--color-surface-2)] border border-[var(--color-border)] flex items-center justify-center mx-auto mb-4">
                  <Shield className="w-7 h-7 text-[var(--color-primary)]" />
                </div>
                <h1 className="text-2xl font-black mb-1">Two-Factor Auth</h1>
                <p className="text-sm text-[var(--color-text-muted)]">Enter the 6-digit code from your authenticator app</p>
              </motion.div>
              <motion.div variants={staggerItem}>
                <Card className="shadow-2xl shadow-black/30">
                  <form onSubmit={handleTOTP} className="space-y-5">
                    <div>
                      <label className="block text-sm font-medium mb-2 text-center">Authenticator Code</label>
                      <input value={totp} onChange={e => { if (/^\d{0,6}$/.test(e.target.value)) setTotp(e.target.value); }}
                        inputMode="numeric" maxLength={6} autoFocus autoComplete="one-time-code"
                        className="w-full text-center text-2xl font-mono tracking-[0.5em] h-14 rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)] focus:border-[var(--color-primary)] focus:outline-none focus:ring-1 focus:ring-[var(--color-primary)]/40" />
                      <p className="text-xs text-[var(--color-text-muted)] text-center mt-1.5">Refreshes every 30 seconds</p>
                    </div>
                    {error && <ErrorMessage message={error} />}
                    <Button type="submit" variant="primary" className="w-full" loading={loading} disabled={totp.length !== 6}>Verify & Sign In</Button>
                    <button type="button" onClick={() => { setStep("credentials"); setTotp(""); setError(""); }}
                      className="flex items-center gap-1.5 text-xs text-[var(--color-text-muted)] hover:text-[var(--color-text)] transition-colors mx-auto">
                      <ArrowLeft className="w-3.5 h-3.5" /> Back to login
                    </button>
                  </form>
                </Card>
              </motion.div>
            </motion.div>
          )}
        </AnimatePresence>
      </motion.div>
    </div>
  );
}
