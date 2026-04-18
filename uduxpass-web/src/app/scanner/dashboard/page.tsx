"use client";
/**
 * Scanner Dashboard — ported from uduxpass-scanner-app/src/pages/Dashboard.tsx
 * Features: real-time session timer, stats (valid/invalid/total), create session, end session
 */
import { useState, useEffect, useCallback } from "react";
import { useRouter } from "next/navigation";
import { Scan, Clock, CheckCircle, XCircle, BarChart3, Play, Square, RefreshCw, LogOut, WifiOff } from "lucide-react";
import { toast } from "sonner";
import { scannerApiClient, ScanningSession, ScannerStats } from "@/lib/scanner/api";

function isOnline() { return typeof navigator !== "undefined" ? navigator.onLine : true; }
function formatDuration(startTime: string): string {
  const diff = Math.floor((Date.now() - new Date(startTime).getTime()) / 1000);
  const h = Math.floor(diff / 3600);
  const m = Math.floor((diff % 3600) / 60);
  const s = diff % 60;
  return h > 0 ? `${h}h ${m}m` : `${m}m ${s}s`;
}

export default function ScannerDashboardPage() {
  const router = useRouter();
  const [session, setSession] = useState<ScanningSession | null>(null);
  const [stats, setStats] = useState<ScannerStats | null>(null);
  const [loading, setLoading] = useState(true);
  const [offline, setOffline] = useState(!isOnline());
  const [elapsed, setElapsed] = useState("0m 0s");
  const [ending, setEnding] = useState(false);

  const fetchData = useCallback(async () => {
    try {
      const [currentSession, scannerStats] = await Promise.all([
        scannerApiClient.getCurrentSession(),
        scannerApiClient.getStats().catch(() => null),
      ]);
      setSession(currentSession);
      setStats(scannerStats);
    } catch { toast.error("Failed to load scanner data"); }
    finally { setLoading(false); }
  }, []);

  useEffect(() => {
    // Check auth
    if (!scannerApiClient.isLoggedIn()) { router.push("/scanner/login"); return; }
    fetchData();
    const on  = () => setOffline(false);
    const off = () => setOffline(true);
    window.addEventListener("online", on);
    window.addEventListener("offline", off);
    return () => { window.removeEventListener("online", on); window.removeEventListener("offline", off); };
  }, []);

  // Session timer
  useEffect(() => {
    if (!session?.is_active || !session.start_time) return;
    const id = setInterval(() => setElapsed(formatDuration(session.start_time)), 1000);
    return () => clearInterval(id);
  }, [session]);

  const handleEndSession = async () => {
    if (!confirm("Are you sure you want to end this scanning session?")) return;
    setEnding(true);
    try {
      await scannerApiClient.endSession();
      toast.success("Session ended successfully");
      setSession(null);
      fetchData();
    } catch { toast.error("Failed to end session"); }
    finally { setEnding(false); }
  };

  const handleLogout = () => {
    scannerApiClient.logout();
    router.push("/scanner/login");
  };

  const card: React.CSSProperties = { background: "#141e35", border: "1px solid rgba(255,255,255,0.07)", borderRadius: 16, padding: 20 };

  return (
    <div className="min-h-screen" style={{ background: "#0a0a1a", color: "#f1f5f9" }}>
      <div className="max-w-lg mx-auto px-4 pt-6 pb-12 space-y-5">
        {/* Header */}
        <div className="flex items-center justify-between">
          <div>
            <p className="text-xs font-semibold tracking-widest uppercase mb-0.5" style={{ color: "#F59E0B" }}>Scanner</p>
            <h1 className="text-xl font-bold" style={{ color: "#f1f5f9" }}>Dashboard</h1>
          </div>
          <div className="flex items-center gap-2">
            {offline && (
              <div className="flex items-center gap-1.5 px-2.5 py-1.5 rounded-full text-xs font-semibold"
                style={{ background: "rgba(245,158,11,0.15)", color: "#F59E0B", border: "1px solid rgba(245,158,11,0.3)" }}>
                <WifiOff size={11} /> Offline
              </div>
            )}
            <button onClick={fetchData} className="p-2 rounded-xl" style={{ background: "rgba(255,255,255,0.06)", color: "#94a3b8" }}><RefreshCw size={16} /></button>
            <button onClick={handleLogout} className="p-2 rounded-xl" style={{ background: "rgba(239,68,68,0.08)", color: "#f87171" }}><LogOut size={16} /></button>
          </div>
        </div>

        {loading ? (
          <div className="flex justify-center py-16">
            <div className="w-8 h-8 border-2 border-t-transparent rounded-full animate-spin" style={{ borderColor: "#F59E0B", borderTopColor: "transparent" }} />
          </div>
        ) : (
          <>
            {/* Active Session Card */}
            {session?.is_active ? (
              <div style={{ ...card, borderColor: "rgba(245,158,11,0.25)", background: "rgba(245,158,11,0.05)" }}>
                <div className="flex items-start justify-between mb-4">
                  <div>
                    <div className="flex items-center gap-2 mb-1">
                      <div className="w-2 h-2 rounded-full animate-pulse" style={{ background: "#10b981" }} />
                      <span className="text-xs font-semibold" style={{ color: "#10b981" }}>ACTIVE SESSION</span>
                    </div>
                    <p className="text-base font-bold" style={{ color: "#f1f5f9" }}>{session.event_name || session.event?.name || "Event"}</p>
                  </div>
                  <div className="text-right">
                    <p className="text-lg font-bold font-mono" style={{ color: "#F59E0B" }}>{elapsed}</p>
                    <p className="text-xs" style={{ color: "#64748b" }}>Duration</p>
                  </div>
                </div>

                <div className="grid grid-cols-3 gap-3 mb-4">
                  {[
                    { icon: Scan,         label: "Total Scans",  value: session.scans_count || 0,   color: "#3b82f6" },
                    { icon: CheckCircle,  label: "Valid",         value: session.valid_scans || 0,   color: "#10b981" },
                    { icon: XCircle,      label: "Invalid",       value: session.invalid_scans || 0, color: "#f87171" },
                  ].map(s => (
                    <div key={s.label} className="text-center p-3 rounded-xl" style={{ background: "rgba(255,255,255,0.04)" }}>
                      <s.icon size={16} className="mx-auto mb-1" style={{ color: s.color }} />
                      <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
                      <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
                    </div>
                  ))}
                </div>

                <div className="flex gap-2">
                  <button onClick={() => router.push("/scanner/scan")}
                    className="flex-1 flex items-center justify-center gap-2 h-12 rounded-2xl font-bold"
                    style={{ background: "linear-gradient(135deg, #F59E0B, #D97706)", color: "#0f1729", fontSize: 14, fontFamily: "'Space Grotesk', sans-serif" }}>
                    <Scan size={18} /> Start Scanning
                  </button>
                  <button onClick={handleEndSession} disabled={ending}
                    className="flex items-center justify-center gap-2 h-12 px-4 rounded-2xl font-semibold disabled:opacity-60"
                    style={{ background: "rgba(239,68,68,0.12)", border: "1px solid rgba(239,68,68,0.2)", color: "#f87171", fontSize: 14 }}>
                    <Square size={16} />{ending ? "Ending..." : "End"}
                  </button>
                </div>
              </div>
            ) : (
              <div style={card}>
                <div className="text-center py-4">
                  <div className="w-14 h-14 rounded-2xl flex items-center justify-center mx-auto mb-3"
                    style={{ background: "rgba(245,158,11,0.12)", border: "1px solid rgba(245,158,11,0.2)" }}>
                    <Play size={24} style={{ color: "#F59E0B" }} />
                  </div>
                  <p className="text-sm font-semibold mb-1" style={{ color: "#f1f5f9" }}>No Active Session</p>
                  <p className="text-xs mb-4" style={{ color: "#64748b" }}>Start a scanning session to begin validating tickets</p>
                  <button onClick={() => router.push("/scanner/create-session")}
                    className="flex items-center justify-center gap-2 h-11 px-6 rounded-2xl font-bold mx-auto"
                    style={{ background: "linear-gradient(135deg, #F59E0B, #D97706)", color: "#0f1729", fontSize: 14 }}>
                    <Play size={16} /> Start Session
                  </button>
                </div>
              </div>
            )}

            {/* Overall Stats */}
            {stats && (
              <div style={card}>
                <div className="flex items-center gap-2 mb-4">
                  <BarChart3 size={16} style={{ color: "#F59E0B" }} />
                  <p className="text-sm font-semibold" style={{ color: "#f1f5f9" }}>Overall Statistics</p>
                </div>
                <div className="grid grid-cols-2 gap-3">
                  {[
                    { label: "Total Sessions", value: stats.total_sessions || 0 },
                    { label: "Total Scans", value: stats.total_scans || 0 },
                    { label: "Valid Scans", value: stats.valid_scans || 0 },
                    { label: "Success Rate", value: `${(stats.success_rate || 0).toFixed(1)}%` },
                  ].map(s => (
                    <div key={s.label} className="p-3 rounded-xl" style={{ background: "rgba(255,255,255,0.03)" }}>
                      <p className="text-lg font-bold" style={{ color: "#f1f5f9" }}>{s.value}</p>
                      <p className="text-xs" style={{ color: "#64748b" }}>{s.label}</p>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}
