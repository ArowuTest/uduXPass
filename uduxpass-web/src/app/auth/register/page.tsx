"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useState } from "react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { Mail, Lock, User, Eye, EyeOff, Ticket } from "lucide-react";
import { Button, Input, Card, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";

export default function RegisterPage() {
  const router = useRouter();
  const { setTokens } = useAuthStore();
  const [form, setForm] = useState({ first_name: "", last_name: "", email: "", password: "", confirm: "" });
  const [showPw, setShowPw] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm(f => ({ ...f, [k]: e.target.value }));

  const validate = () => {
    if (!form.first_name || !form.last_name) return "First and last name required";
    if (!form.email.includes("@")) return "Enter a valid email address";
    if (form.password.length < 8) return "Password must be at least 8 characters";
    if (!/[!@#$%^&*(),.?":{}|<>]/.test(form.password)) return "Password must contain at least one special character";
    if (form.password !== form.confirm) return "Passwords do not match";
    return "";
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const err = validate();
    if (err) { setError(err); return; }
    setError("");
    setLoading(true);
    try {
      const res = await authApi.register(form.first_name, form.last_name, form.email, form.password);
      const authPayload = res.data?.data ?? res.data;
      const { access_token, refresh_token } = authPayload;
      if (!access_token || !refresh_token) {
        throw new Error("Registration response did not include session tokens");
      }
      setTokens(access_token, refresh_token);
      // GAP-4 (user): Write access_token cookie so Edge Middleware can protect
      // /dashboard, /orders, /tickets, /checkout routes (mirrors admin login).
      const maxAge = 24 * 60 * 60; // 24h — matches JWT access token TTL
      document.cookie = `access_token=${access_token}; path=/; max-age=${maxAge}; SameSite=Strict${location.protocol === 'https:' ? '; Secure' : ''}`;
      toast.success("Account created! Check your email to verify.");
      router.push(ROUTES.DASHBOARD);
    } catch (err: any) {
      setError(err?.response?.data?.message ?? err?.response?.data?.error ?? err?.message ?? "Registration failed. Please try again.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center px-4 py-16">
      <div className="fixed inset-0 bg-[linear-gradient(var(--color-border)_1px,transparent_1px),linear-gradient(90deg,var(--color-border)_1px,transparent_1px)] bg-[size:48px_48px] opacity-30 pointer-events-none" />

      <motion.div
        variants={staggerContainer}
        initial="hidden"
        animate="visible"
        className="relative w-full max-w-sm"
      >
        <motion.div variants={staggerItem} className="text-center mb-8">
          <Link href={ROUTES.HOME} className="inline-flex items-center gap-2.5 mb-6">
            <div className="w-12 h-12 rounded-2xl bg-[var(--color-primary)] flex items-center justify-center shadow-xl shadow-[var(--color-primary)]/30">
              <Ticket className="w-6 h-6 text-[var(--color-primary-fg)]" />
            </div>
          </Link>
          <h1 className="text-2xl font-black">Create your account</h1>
          <p className="text-sm text-[var(--color-text-muted)] mt-1">Join thousands of concert-goers</p>
        </motion.div>

        <motion.div variants={staggerItem}>
          <Card className="shadow-2xl shadow-black/30">
            <form onSubmit={handleSubmit} className="space-y-4">
              <div className="grid grid-cols-2 gap-3">
                <Input
                  label="First Name"
                  value={form.first_name}
                  onChange={set("first_name")}
                  placeholder="Ada"
                  leftIcon={<User className="w-4 h-4" />}
                  required
                />
                <Input
                  label="Last Name"
                  value={form.last_name}
                  onChange={set("last_name")}
                  placeholder="Obi"
                  required
                />
              </div>

              <Input
                label="Email Address"
                type="email"
                value={form.email}
                onChange={set("email")}
                placeholder="you@example.com"
                leftIcon={<Mail className="w-4 h-4" />}
                autoComplete="email"
                required
              />

              <Input
                label="Password"
                type={showPw ? "text" : "password"}
                value={form.password}
                onChange={set("password")}
                placeholder="Min 8 chars + special character"
                leftIcon={<Lock className="w-4 h-4" />}
                rightIcon={
                  <button type="button" onClick={() => setShowPw(!showPw)}>
                    {showPw ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                  </button>
                }
                hint="Must contain at least one special character (!@#$...)"
                autoComplete="new-password"
                required
              />

              <Input
                label="Confirm Password"
                type="password"
                value={form.confirm}
                onChange={set("confirm")}
                placeholder="••••••••"
                leftIcon={<Lock className="w-4 h-4" />}
                autoComplete="new-password"
                required
              />

              {error && <ErrorMessage message={error} />}

              <Button type="submit" variant="primary" className="w-full" loading={loading}>
                Create Account
              </Button>
            </form>
          </Card>
        </motion.div>

        <motion.p variants={staggerItem} className="text-center text-sm text-[var(--color-text-muted)] mt-5">
          Already have an account?{" "}
          <Link href={ROUTES.LOGIN} className="text-[var(--color-primary)] hover:underline font-medium">
            Sign in
          </Link>
        </motion.p>
      </motion.div>
    </div>
  );
}
