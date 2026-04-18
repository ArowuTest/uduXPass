"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { motion } from "framer-motion";
import { Ticket, User, Lock } from "lucide-react";
import { Button, Input, Card, ErrorMessage } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { fadeInUp, staggerContainer, staggerItem } from "@/lib/motion";
import { scannerApi } from "@/api";
import { toast } from "sonner";

export default function ScannerLoginPage() {
  const router = useRouter();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!username || !password) { setError("Username and password required"); return; }
    setError("");
    setLoading(true);
    try {
      const res = await scannerApi.login(username, password);
      localStorage.setItem("scanner_token", res.data.data.access_token);
      toast.success("Scanner ready!");
      router.push(ROUTES.SCANNER_SCAN);
    } catch {
      setError("Invalid scanner credentials");
    } finally { setLoading(false); }
  };

  return (
    <div className="min-h-screen flex items-center justify-center px-4">
      <motion.div variants={staggerContainer} initial="hidden" animate="visible" className="w-full max-w-sm">
        <motion.div variants={staggerItem} className="flex justify-center mb-8">
          <div className="w-16 h-16 rounded-2xl bg-[var(--color-primary)] flex items-center justify-center shadow-xl shadow-[var(--color-primary)]/30">
            <Ticket className="w-8 h-8 text-[var(--color-primary-fg)]" />
          </div>
        </motion.div>
        <motion.div variants={staggerItem} className="text-center mb-8">
          <h1 className="text-2xl font-black mb-1">Scanner Login</h1>
          <p className="text-sm text-[var(--color-text-muted)]">Event staff only</p>
        </motion.div>
        <motion.div variants={staggerItem}>
          <Card className="shadow-2xl shadow-black/30">
            <form onSubmit={handleLogin} className="space-y-4">
              <Input label="Username" value={username} onChange={e => setUsername(e.target.value)}
                placeholder="scanner01" leftIcon={<User className="w-4 h-4" />} required />
              <Input label="Password" type="password" value={password} onChange={e => setPassword(e.target.value)}
                placeholder="••••••••" leftIcon={<Lock className="w-4 h-4" />} required />
              {error && <ErrorMessage message={error} />}
              <Button type="submit" variant="primary" className="w-full" loading={loading}>Start Scanning</Button>
            </form>
          </Card>
        </motion.div>
      </motion.div>
    </div>
  );
}
