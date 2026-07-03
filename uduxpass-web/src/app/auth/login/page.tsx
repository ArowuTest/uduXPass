"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { Mail, Lock, Eye, EyeOff, Ticket, Phone, ArrowRight } from "lucide-react";
import { Button, Input, Card, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

type Method = "phone" | "email";

export default function LoginPage() {
  const router = useRouter();
  const { setTokens } = useAuthStore();
  // Phone/OTP is the default, lower-friction path; email+password is the fallback tab.
  const [method, setMethod] = useState<Method>("phone");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  // Honor a ?redirect= target (e.g. the checkout the buyer came from). Only allow
  // same-site relative paths to avoid open-redirects.
  const redirectParam = (): string | null => {
    if (typeof window === "undefined") return null;
    const r = new URLSearchParams(window.location.search).get("redirect");
    return r && r.startsWith("/") && !r.startsWith("//") ? r : null;
  };
  const postLoginTarget = (): string => redirectParam() ?? ROUTES.DASHBOARD;

  const goToPhoneOtp = () => {
    // Carry the ?redirect= target through the phone-OTP path so the buyer returns to
    // checkout after verifying, instead of dropping to the dashboard.
    const r = redirectParam();
    router.push(r ? `${ROUTES.VERIFY_OTP}?redirect=${encodeURIComponent(r)}` : ROUTES.VERIFY_OTP);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setLoading(true);
    try {
      const res = await authApi.login(email, password);
      const { access_token, refresh_token } = res.data.data;
      setTokens(access_token, refresh_token);
      // GAP-4 (user): Write access_token cookie so Edge Middleware can protect
      // /dashboard, /orders, /tickets, /checkout routes (mirrors admin login).
      const maxAge = 24 * 60 * 60; // 24h — matches JWT access token TTL
      // SameSite=Lax (not Strict) so the cookie is sent on the top-level navigation back
      // from external payment (Paystack) — Strict drops it and bounces the buyer to login.
      document.cookie = `access_token=${access_token}; path=/; max-age=${maxAge}; SameSite=Lax${location.protocol === 'https:' ? '; Secure' : ''}`;
      toast.success("Welcome back!");
      router.push(postLoginTarget());
    } catch (err: any) {
      setError(err?.response?.data?.message ?? "Invalid email or password");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center px-4 py-16">
      {/* Grid background */}
      <div className="fixed inset-0 bg-[linear-gradient(var(--color-border)_1px,transparent_1px),linear-gradient(90deg,var(--color-border)_1px,transparent_1px)] bg-[size:48px_48px] opacity-30 pointer-events-none" />

      <motion.div
        variants={staggerContainer}
        initial="hidden"
        animate="visible"
        className="relative w-full max-w-sm"
      >
        {/* Logo */}
        <motion.div variants={staggerItem} className="text-center mb-8">
          <Link href={ROUTES.HOME} className="inline-flex items-center gap-2.5 mb-6">
            <div className="w-12 h-12 rounded-2xl bg-[var(--color-primary)] flex items-center justify-center shadow-xl shadow-[var(--color-primary)]/30">
              <Ticket className="w-6 h-6 text-[var(--color-primary-fg)]" />
            </div>
          </Link>
          <h1 className="text-2xl font-black">Welcome back</h1>
          <p className="text-sm text-[var(--color-text-muted)] mt-1">
            Sign in to access your tickets
          </p>
        </motion.div>

        <motion.div variants={staggerItem}>
          <Card className="shadow-2xl shadow-black/30">
            {/* Method tabs — Phone default */}
            <div className="flex gap-1 p-1 rounded-xl bg-[var(--color-surface-2)] mb-5">
              {([
                { key: "phone", label: "Phone", icon: Phone },
                { key: "email", label: "Email", icon: Mail },
              ] as const).map(t => (
                <button
                  key={t.key}
                  type="button"
                  onClick={() => { setMethod(t.key); setError(""); }}
                  className={`flex-1 flex items-center justify-center gap-1.5 py-2 rounded-lg text-sm font-semibold transition-all ${
                    method === t.key
                      ? "bg-[var(--color-primary)] text-[var(--color-primary-fg)] shadow"
                      : "text-[var(--color-text-muted)] hover:text-[var(--color-text)]"
                  }`}
                >
                  <t.icon className="w-4 h-4" /> {t.label}
                </button>
              ))}
            </div>

            {method === "phone" ? (
              <div className="space-y-4">
                <div className="rounded-xl border border-[var(--color-border)] bg-[var(--color-surface-2)]/40 p-4 text-center">
                  <div className="w-11 h-11 rounded-full bg-[var(--color-primary)]/15 flex items-center justify-center mx-auto mb-3">
                    <Phone className="w-5 h-5 text-[var(--color-primary)]" />
                  </div>
                  <p className="text-sm font-semibold">Sign in with your phone</p>
                  <p className="text-xs text-[var(--color-text-muted)] mt-1">
                    We&apos;ll text you a one-time code — no password needed.
                  </p>
                </div>
                <Button type="button" variant="primary" className="w-full" onClick={goToPhoneOtp}>
                  Continue with phone <ArrowRight className="w-4 h-4 ml-1.5" />
                </Button>
              </div>
            ) : (
              <form onSubmit={handleSubmit} className="space-y-4">
                <Input
                  label="Email Address"
                  type="email"
                  value={email}
                  onChange={e => setEmail(e.target.value)}
                  placeholder="you@example.com"
                  leftIcon={<Mail className="w-4 h-4" />}
                  autoComplete="email"
                  required
                />

                <Input
                  label="Password"
                  type={showPw ? "text" : "password"}
                  value={password}
                  onChange={e => setPassword(e.target.value)}
                  placeholder="••••••••"
                  leftIcon={<Lock className="w-4 h-4" />}
                  rightIcon={
                    <button type="button" onClick={() => setShowPw(!showPw)}>
                      {showPw ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                    </button>
                  }
                  autoComplete="current-password"
                  required
                />

                {error && <ErrorMessage message={error} />}

                <Button type="submit" variant="primary" className="w-full" loading={loading}>
                  Sign In
                </Button>
              </form>
            )}
            {method === "phone" && error && <div className="mt-4"><ErrorMessage message={error} /></div>}
          </Card>
        </motion.div>

        <motion.p variants={staggerItem} className="text-center text-sm text-[var(--color-text-muted)] mt-5">
          Don&apos;t have an account?{" "}
          <Link href={ROUTES.REGISTER} className="text-[var(--color-primary)] hover:underline font-medium">
            Create one
          </Link>
        </motion.p>
      </motion.div>
    </div>
  );
}
