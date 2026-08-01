"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useState, useEffect, Suspense } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { motion } from "framer-motion";
import { Phone, Ticket } from "lucide-react";
import { Button, Input, Card, OTPInput, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { authApi } from "@/api";
import { useAuthStore } from "@/store/auth";
import { toast } from "sonner";
import { nigeriaPhoneSchema, otpSchema } from "@/lib/validation/forms";
import { firstValidationError } from "@/lib/validation/auth";

type Step = "phone" | "otp";

function VerifyOTPPageInner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const { setTokens } = useAuthStore();

  const [step, setStep] = useState<Step>("phone");
  const [phone, setPhone] = useState(searchParams.get("phone") ?? "");
  const [otp, setOtp] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [cooldown, setCooldown] = useState(0);

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = setTimeout(() => setCooldown(c => c - 1), 1000);
    return () => clearTimeout(timer);
  }, [cooldown]);

  const normalizePhone = (raw: string) => {
    const digits = raw.replace(/\D/g, "");
    if (digits.startsWith("0")) return "234" + digits.slice(1);
    if (digits.startsWith("234")) return digits;
    return "234" + digits;
  };

  const handleSendOTP = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    const normalized = normalizePhone(phone);
    const parsed = nigeriaPhoneSchema.safeParse(normalized);
    const validationError = firstValidationError(parsed);
    if (validationError) { setError(validationError); return; }
    setLoading(true);
    try {
      await authApi.sendOTP(parsed.data!);
      setStep("otp");
      setCooldown(60);
      toast.success("OTP sent! Check your SMS.");
    } catch (err: any) {
      setError(err?.response?.data?.message ?? "Failed to send OTP. Try again.");
    } finally {
      setLoading(false);
    }
  };

  const handleVerifyOTP = async (e: React.FormEvent) => {
    e.preventDefault();
    const parsedOTP = otpSchema.safeParse(otp);
    const validationError = firstValidationError(parsedOTP);
    if (validationError) { setError(validationError); return; }
    setError("");
    setLoading(true);
    try {
      const normalized = normalizePhone(phone);
      const parsedPhone = nigeriaPhoneSchema.safeParse(normalized);
      if (!parsedPhone.success) { setError("Enter a valid Nigerian phone number"); return; }
      const res = await authApi.verifyOTP(parsedPhone.data, parsedOTP.data!);
      const { access_token } = res.data.data;
      setTokens(access_token);
      toast.success("Verified!");
      // Return the buyer to where they came from (e.g. checkout), else the dashboard.
      // Only same-site relative paths are honoured to avoid open redirects.
      const r = typeof window !== "undefined"
        ? new URLSearchParams(window.location.search).get("redirect")
        : null;
      router.push(r && r.startsWith("/") && !r.startsWith("//") ? r : ROUTES.DASHBOARD);
    } catch (err: any) {
      setError(err?.response?.data?.message ?? "Invalid or expired OTP");
      setOtp("");
    } finally {
      setLoading(false);
    }
  };

  const handleResend = async () => {
    if (cooldown > 0) return;
    setError("");
    try {
      await authApi.sendOTP(normalizePhone(phone));
      setCooldown(60);
      toast.success("OTP resent!");
    } catch {
      toast.error("Failed to resend OTP");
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
          <div className="w-12 h-12 rounded-2xl bg-[var(--color-primary)] flex items-center justify-center mx-auto mb-6 shadow-xl shadow-[var(--color-primary)]/30">
            <Ticket className="w-6 h-6 text-[var(--color-primary-fg)]" />
          </div>
          <h1 className="text-2xl font-black">
            {step === "phone" ? "Sign in with phone" : "Enter your code"}
          </h1>
          <p className="text-sm text-[var(--color-text-muted)] mt-1">
            {step === "phone"
              ? "We'll send a 6-digit OTP to your number"
              : `Code sent to +${normalizePhone(phone)}`}
          </p>
        </motion.div>

        <motion.div variants={staggerItem}>
          <Card className="shadow-2xl shadow-black/30">
            {step === "phone" ? (
              <form onSubmit={handleSendOTP} className="space-y-4">
                <Input
                  label="Phone Number"
                  type="tel"
                  value={phone}
                  onChange={e => setPhone(e.target.value)}
                  placeholder="08012345678 or +2348012345678"
                  leftIcon={<Phone className="w-4 h-4" />}
                  autoComplete="tel"
                  required
                />
                {error && <ErrorMessage message={error} />}
                <Button type="submit" variant="primary" className="w-full" loading={loading}>
                  Send OTP
                </Button>
              </form>
            ) : (
              <form onSubmit={handleVerifyOTP} className="space-y-5">
                <div className="space-y-2">
                  <p className="text-sm text-center text-[var(--color-text-muted)]">
                    Enter the 6-digit code
                  </p>
                  <OTPInput value={otp} onChange={setOtp} length={6} disabled={loading} />
                </div>

                {error && <ErrorMessage message={error} />}

                <Button type="submit" variant="primary" className="w-full" loading={loading} disabled={otp.length < 6}>
                  Verify & Sign In
                </Button>

                <div className="text-center">
                  {cooldown > 0 ? (
                    <p className="text-xs text-[var(--color-text-muted)]">
                      Resend in {cooldown}s
                    </p>
                  ) : (
                    <button
                      type="button"
                      onClick={handleResend}
                      className="text-xs text-[var(--color-primary)] hover:underline"
                    >
                      Resend OTP
                    </button>
                  )}
                </div>

                <button
                  type="button"
                  onClick={() => { setStep("phone"); setOtp(""); setError(""); }}
                  className="w-full text-xs text-[var(--color-text-muted)] hover:text-[var(--color-text)] transition-colors"
                >
                  ← Change phone number
                </button>
              </form>
            )}
          </Card>
        </motion.div>

        <motion.p variants={staggerItem} className="text-center text-sm text-[var(--color-text-muted)] mt-5">
          Prefer email?{" "}
          <Link href={ROUTES.LOGIN} className="text-[var(--color-primary)] hover:underline font-medium">
            Sign in with email
          </Link>
        </motion.p>
      </motion.div>
    </div>
  );
}

export default function VerifyOTPPage() {
  return (
    <Suspense fallback={<div className="min-h-screen flex items-center justify-center" style={{background:"#0a0a1a"}}><div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{borderColor:"#F59E0B",borderTopColor:"transparent"}} /></div>}>
      <VerifyOTPPageInner />
    </Suspense>
  );
}
