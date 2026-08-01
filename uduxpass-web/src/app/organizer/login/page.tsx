"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useState, useEffect } from "react";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { Ticket, Mail, Lock, Eye, EyeOff } from "lucide-react";
import { Button, Input, Card, ErrorMessage } from "@/components/ui";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { organizerApi } from "@/api";
import { toast } from "sonner";
import { useAuthStore } from "@/store/auth";
import { firstValidationError, loginSchema } from "@/lib/validation/auth";

export default function OrganizerLoginPage() {
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (typeof window === "undefined") return;
    if (new URLSearchParams(window.location.search).get("expired") === "1") {
      toast.info("Your session expired — please sign in again.");
    }
  }, []);

  const postLoginDest = (): string => {
    if (typeof window === "undefined") return "/organizer/dashboard";
    const r = new URLSearchParams(window.location.search).get("redirect");
    if (r && r.startsWith("/organizer/") && !r.startsWith("/organizer/login")) return r;
    return "/organizer/dashboard";
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsed = loginSchema.safeParse({ email, password });
    const validationError = firstValidationError(parsed);
    if (validationError) { setError(validationError); return; }
    setError("");
    setLoading(true);
    try {
      const res = await organizerApi.login(parsed.data!.email, parsed.data!.password);
      const { access_token, organizer } = res.data.data;
      useAuthStore.getState().setOrganizerToken(access_token);
      // The refresh token is a backend-managed HttpOnly cookie. Persist only a
      // non-sensitive display label in the web origin.
      const maxAge = 24 * 60 * 60;
      const secure = location.protocol === "https:" ? "; Secure" : "";
      document.cookie = `organizer_name=${encodeURIComponent(organizer?.name || "Organizer")}; path=/; max-age=${maxAge}; SameSite=Strict${secure}`;
      toast.success("Welcome!");
      if (organizer?.must_change_password) {
        router.push("/organizer/change-password");
      } else {
        router.push(postLoginDest());
      }
    } catch (err: any) {
      setError(err?.response?.data?.error ?? "Invalid email or password");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center px-4" style={{ background: "#0a0a1a" }}>
      <div className="fixed inset-0 bg-[linear-gradient(rgba(255,255,255,0.04)_1px,transparent_1px),linear-gradient(90deg,rgba(255,255,255,0.04)_1px,transparent_1px)] bg-[size:48px_48px] pointer-events-none" />

      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="relative w-full max-w-sm">
        <motion.div variants={staggerItem} className="flex justify-center mb-8">
          <div className="w-16 h-16 rounded-2xl flex items-center justify-center shadow-2xl" style={{ background: "#F59E0B" }}>
            <Ticket className="w-8 h-8" style={{ color: "#0f1729" }} />
          </div>
        </motion.div>

        <motion.div variants={staggerItem} className="text-center mb-8">
          <h1 className="text-2xl font-black mb-1" style={{ color: "#f1f5f9" }}>Organizer Portal</h1>
          <p className="text-sm" style={{ color: "#64748b" }}>Manage your events, tickets and orders</p>
        </motion.div>

        <motion.div variants={staggerItem}>
          <Card className="shadow-2xl shadow-black/30">
            <form onSubmit={handleSubmit} className="space-y-4">
              <Input label="Email" type="email" value={email} onChange={e => setEmail(e.target.value)}
                placeholder="you@yourbrand.com" leftIcon={<Mail className="w-4 h-4" />} autoComplete="email" required />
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

        <motion.p variants={staggerItem} className="text-center text-xs mt-5" style={{ color: "#475569" }}>
          Organizer accounts are created by uduXPass admin. Contact support if you need access.
        </motion.p>
      </motion.div>
    </div>
  );
}
