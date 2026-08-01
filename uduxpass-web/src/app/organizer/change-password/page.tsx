"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */

import { useState } from "react";
import { useRouter } from "next/navigation";
import { KeyRound, Lock } from "lucide-react";
import { Button, Input, Card, ErrorMessage } from "@/components/ui";
import { organizerApi } from "@/api";
import { toast } from "sonner";
import { firstValidationError, passwordChangeSchema } from "@/lib/validation/auth";

/**
 * Forced password-change screen. Shown on first login (admin sets an initial
 * password, the organizer must replace it) or after an admin resets it. Not gated
 * by the layout's auth guard's redirect logic — organizer/layout.tsx renders this
 * page's children directly, without the sidebar chrome.
 */
export default function OrganizerChangePasswordPage() {
  const router = useRouter();
  const [currentPassword, setCurrentPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [confirmPassword, setConfirmPassword] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    const parsed = passwordChangeSchema.safeParse({ currentPassword, newPassword, confirmPassword });
    const validationError = firstValidationError(parsed);
    if (validationError) { setError(validationError); return; }
    setLoading(true);
    try {
      await organizerApi.changePassword(parsed.data!.currentPassword, parsed.data!.newPassword);
      toast.success("Password changed — welcome aboard!");
      router.push("/organizer/dashboard");
    } catch (err: any) {
      setError(err?.response?.data?.error ?? "Failed to change password");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center px-4" style={{ background: "#0a0a1a" }}>
      <div className="relative w-full max-w-sm">
        <div className="flex justify-center mb-6">
          <div className="w-14 h-14 rounded-2xl flex items-center justify-center" style={{ background: "rgba(245,158,11,0.15)" }}>
            <KeyRound className="w-7 h-7" style={{ color: "#F59E0B" }} />
          </div>
        </div>
        <div className="text-center mb-6">
          <h1 className="text-xl font-black" style={{ color: "#f1f5f9" }}>Set a new password</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>
            For security, you need to set your own password before continuing.
          </p>
        </div>
        <Card className="shadow-2xl shadow-black/30">
          <form onSubmit={handleSubmit} className="space-y-4">
            <Input label="Current (temporary) password" type="password" value={currentPassword}
              onChange={e => setCurrentPassword(e.target.value)} leftIcon={<Lock className="w-4 h-4" />} required />
            <Input label="New password" type="password" value={newPassword} placeholder="Min 8 characters"
              onChange={e => setNewPassword(e.target.value)} leftIcon={<Lock className="w-4 h-4" />} required />
            <Input label="Confirm new password" type="password" value={confirmPassword}
              onChange={e => setConfirmPassword(e.target.value)} leftIcon={<Lock className="w-4 h-4" />} required />
            {error && <ErrorMessage message={error} />}
            <Button type="submit" variant="primary" className="w-full" loading={loading}>Set Password</Button>
          </form>
        </Card>
      </div>
    </div>
  );
}
