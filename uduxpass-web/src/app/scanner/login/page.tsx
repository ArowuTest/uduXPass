"use client";
import { useState } from "react";
import { useRouter } from "next/navigation";
import { Scan, Eye, EyeOff, Loader2 } from "lucide-react";
import { toast } from "sonner";
import { scannerApiClient } from "@/lib/scanner/api";

export default function ScannerLoginPage() {
  const router = useRouter();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [showPw, setShowPw] = useState(false);
  const [loading, setLoading] = useState(false);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    try {
      const res = await scannerApiClient.login({ username, password });
      if (res.access_token && res.scanner) {
        localStorage.setItem("scanner_token", res.access_token);
        if (res.refresh_token) localStorage.setItem("scanner_refresh_token", res.refresh_token);
        localStorage.setItem("scanner_user", JSON.stringify(res.scanner));
        toast.success(`Welcome, ${res.scanner.name || res.scanner.username}!`);
        router.push("/scanner/dashboard");
      } else {
        toast.error(res.message || "Login failed — check your credentials");
      }
    } catch (err: any) {
      toast.error(err?.message || "Login failed");
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen flex items-center justify-center p-4" style={{ background: "#0a0a1a" }}>
      <div className="w-full max-w-sm">
        <div className="text-center mb-8">
          <div className="w-16 h-16 rounded-2xl flex items-center justify-center mx-auto mb-4"
            style={{ background: "rgba(245,158,11,0.15)", border: "1px solid rgba(245,158,11,0.25)" }}>
            <Scan size={28} style={{ color: "#F59E0B" }} />
          </div>
          <h1 className="text-2xl font-bold" style={{ color: "#f1f5f9", fontFamily: "'Space Grotesk', sans-serif" }}>Scanner Login</h1>
          <p className="text-sm mt-1" style={{ color: "#64748b" }}>Sign in to access the ticket scanner</p>
        </div>

        <form onSubmit={handleLogin} className="space-y-4">
          <div>
            <label className="block text-xs font-medium mb-1.5" style={{ color: "#94a3b8" }}>Username</label>
            <input
              type="text" required autoComplete="username"
              className="w-full rounded-xl px-4 py-3 text-sm border focus:outline-none"
              style={{ background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" }}
              placeholder="e.g. scanner01"
              value={username} onChange={e => setUsername(e.target.value)}
            />
          </div>
          <div>
            <label className="block text-xs font-medium mb-1.5" style={{ color: "#94a3b8" }}>Password</label>
            <div className="relative">
              <input
                type={showPw ? "text" : "password"} required autoComplete="current-password"
                className="w-full rounded-xl px-4 py-3 pr-12 text-sm border focus:outline-none"
                style={{ background: "#141e35", borderColor: "rgba(255,255,255,0.1)", color: "#f1f5f9" }}
                placeholder="Enter your password"
                value={password} onChange={e => setPassword(e.target.value)}
              />
              <button type="button" onClick={() => setShowPw(!showPw)}
                className="absolute right-3 top-1/2 -translate-y-1/2 p-1" style={{ color: "#64748b" }}>
                {showPw ? <EyeOff size={16} /> : <Eye size={16} />}
              </button>
            </div>
          </div>
          <button type="submit" disabled={loading}
            className="w-full h-12 rounded-2xl flex items-center justify-center gap-2 font-bold text-sm disabled:opacity-60 mt-2"
            style={{ background: "linear-gradient(135deg, #F59E0B, #D97706)", color: "#0f1729", fontFamily: "'Space Grotesk', sans-serif" }}>
            {loading ? <><Loader2 size={18} className="animate-spin" /> Signing in...</> : "Sign In"}
          </button>
        </form>

        <p className="text-center text-xs mt-6" style={{ color: "#475569" }}>
          Use the credentials provided by your event administrator
        </p>
      </div>
    </div>
  );
}
