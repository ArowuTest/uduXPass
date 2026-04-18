"use client";

/**
 * Scanner Dashboard — post-session analytics view.
 * Shows current session stats, validation history, and allows
 * navigating to assigned events or starting a new session.
 */

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import Link from "next/link";
import { motion } from "framer-motion";
import { Scan, CheckCircle2, XCircle, AlertTriangle, RefreshCw,
  Clock, Calendar, ChevronRight, LogOut, Play, BarChart2 } from "lucide-react";
import { Card, Badge, Button, Spinner } from "@/components/ui";
import { ROUTES, formatDate } from "@/lib/utils";
import { staggerContainer, staggerItem } from "@/lib/motion";
import { scannerApi } from "@/api";
import { toast } from "sonner";

interface ScannerStats {
  total_scanned: number; valid: number; duplicate: number;
  invalid: number; session_count: number;
}

interface ValidationEntry {
  id: string; ticket_serial: string; result: string;
  scanned_at: string; tier_name?: string; event_name?: string;
}

interface AssignedEvent {
  id: string; name: string; starts_at: string; venue_name: string; city: string;
}

const RESULT_BADGE: Record<string, { variant: "success" | "error" | "warning" | "default"; label: string }> = {
  valid:     { variant: "success", label: "Valid" },
  duplicate: { variant: "error",   label: "Duplicate" },
  invalid:   { variant: "warning", label: "Invalid" },
};

export default function ScannerDashboardPage() {
  const router = useRouter();
  const [loading, setLoading]     = useState(true);
  const [stats, setStats]         = useState<ScannerStats | null>(null);
  const [history, setHistory]     = useState<ValidationEntry[]>([]);
  const [events, setEvents]       = useState<AssignedEvent[]>([]);
  const [profile, setProfile]     = useState<{ first_name: string; last_name: string; username?: string } | null>(null);
  const [activeSession, setActiveSession] = useState<{ id: string; event_id: string; event_name?: string } | null>(null);

  useEffect(() => {
    const token = localStorage.getItem("scanner_token");
    if (!token) { router.replace(ROUTES.SCANNER_LOGIN); return; }
    loadAll();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const loadAll = async () => {
    setLoading(true);
    try {
      const [statsRes, histRes, evRes, profRes, sesRes] = await Promise.allSettled([
        scannerApi.getStats(),
        scannerApi.getValidationHistory({ limit: 20 }),
        scannerApi.getAssignedEvents(),
        scannerApi.getProfile(),
        scannerApi.getCurrentSession(),
      ]);

      if (statsRes.status === "fulfilled") setStats(statsRes.value.data?.data ?? null);
      if (histRes.status === "fulfilled")  setHistory(histRes.value.data?.data ?? []);
      if (evRes.status === "fulfilled")    setEvents(evRes.value.data?.data?.events ?? []);
      if (profRes.status === "fulfilled")  setProfile(profRes.value.data?.data ?? null);
      if (sesRes.status === "fulfilled")   setActiveSession(sesRes.value.data?.data ?? null);
    } catch {
      toast.error("Failed to load dashboard data");
    } finally {
      setLoading(false);
    }
  };

  const handleEndSession = async () => {
    try {
      await scannerApi.endSession();
      setActiveSession(null);
      toast.success("Session ended");
      loadAll();
    } catch { toast.error("Could not end session"); }
  };

  const handleLogout = async () => {
    await scannerApi.endSession().catch(() => {});
    localStorage.removeItem("scanner_token");
    router.push(ROUTES.SCANNER_LOGIN);
  };

  if (loading) return (
    <div className="min-h-screen flex items-center justify-center">
      <Spinner className="w-10 h-10" />
    </div>
  );

  return (
    <div className="min-h-screen pb-12">
      {/* Header */}
      <div className="sticky top-0 z-30 bg-[var(--color-background)]/95 backdrop-blur-sm border-b border-[var(--color-border)] px-4 py-3">
        <div className="max-w-lg mx-auto flex items-center justify-between">
          <div>
            <div className="font-bold text-sm">
              uduXPass <span className="text-[var(--color-primary)]">Scanner</span>
            </div>
            {profile && (
              <div className="text-xs text-[var(--color-text-muted)]">
                {profile.first_name} {profile.last_name}
              </div>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Link href={ROUTES.SCANNER_SCAN}>
              <Button variant="primary" size="sm">
                <Scan className="w-3.5 h-3.5 mr-1.5" /> Scan
              </Button>
            </Link>
            <button onClick={handleLogout} className="p-2 text-[var(--color-text-muted)] hover:text-[var(--color-text)]">
              <LogOut className="w-4 h-4" />
            </button>
          </div>
        </div>
      </div>

      <motion.div variants={staggerContainer} initial="hidden" animate="visible"
        className="max-w-lg mx-auto px-4 py-6 space-y-5">

        {/* Active session banner */}
        {activeSession && (
          <motion.div variants={staggerItem}>
            <div className="flex items-center justify-between bg-[var(--color-primary)]/15 border border-[var(--color-primary)]/30 rounded-xl px-4 py-3">
              <div className="flex items-center gap-2.5">
                <div className="w-2 h-2 rounded-full bg-[var(--color-primary)] animate-pulse" />
                <div>
                  <div className="text-xs font-semibold text-[var(--color-primary)]">Session Active</div>
                  <div className="text-xs text-[var(--color-text-muted)]">{activeSession.event_name ?? "Event"}</div>
                </div>
              </div>
              <Button variant="ghost" size="sm" onClick={handleEndSession}>End</Button>
            </div>
          </motion.div>
        )}

        {/* Stats */}
        {stats && (
          <motion.div variants={staggerItem}>
            <Card>
              <div className="flex items-center gap-2 mb-4">
                <BarChart2 className="w-4 h-4 text-[var(--color-primary)]" />
                <h2 className="font-bold">Your Statistics</h2>
              </div>
              <div className="grid grid-cols-4 gap-3">
                {[
                  { label: "Scanned", value: stats.total_scanned, icon: Scan,         color: "text-[var(--color-text)]" },
                  { label: "Valid",   value: stats.valid,          icon: CheckCircle2, color: "text-green-400" },
                  { label: "Dupe",    value: stats.duplicate,      icon: XCircle,      color: "text-red-400" },
                  { label: "Invalid", value: stats.invalid,        icon: AlertTriangle,color: "text-amber-400" },
                ].map(s => (
                  <div key={s.label} className="text-center p-2 bg-[var(--color-surface-2)] rounded-xl">
                    <s.icon className={`w-4 h-4 mx-auto mb-1 ${s.color}`} />
                    <div className={`text-2xl font-black ${s.color}`}>{s.value}</div>
                    <div className="text-[10px] text-[var(--color-text-muted)] mt-0.5">{s.label}</div>
                  </div>
                ))}
              </div>
            </Card>
          </motion.div>
        )}

        {/* Assigned events */}
        {events.length > 0 && (
          <motion.div variants={staggerItem}>
            <Card>
              <div className="flex items-center gap-2 mb-4">
                <Calendar className="w-4 h-4 text-[var(--color-primary)]" />
                <h2 className="font-bold">Your Events</h2>
              </div>
              <div className="space-y-2">
                {events.map(ev => (
                  <Link key={ev.id} href={`${ROUTES.SCANNER_SCAN}?event_id=${ev.id}`}
                    className="flex items-center justify-between p-3 rounded-xl bg-[var(--color-surface-2)] hover:bg-[var(--color-surface-3)] transition-colors group">
                    <div>
                      <div className="text-sm font-medium">{ev.name}</div>
                      <div className="text-xs text-[var(--color-text-muted)]">
                        {ev.venue_name}, {ev.city} · {formatDate(ev.starts_at)}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5">
                      {activeSession?.event_id === ev.id && (
                        <div className="w-1.5 h-1.5 rounded-full bg-[var(--color-primary)] animate-pulse" />
                      )}
                      <ChevronRight className="w-4 h-4 text-[var(--color-text-muted)] group-hover:text-[var(--color-text)] transition-colors" />
                    </div>
                  </Link>
                ))}
              </div>
            </Card>
          </motion.div>
        )}

        {/* Recent validations */}
        {history.length > 0 && (
          <motion.div variants={staggerItem}>
            <Card>
              <div className="flex items-center gap-2 mb-4">
                <Clock className="w-4 h-4 text-[var(--color-primary)]" />
                <h2 className="font-bold">Recent Scans</h2>
              </div>
              <div className="space-y-2">
                {history.map(entry => {
                  const cfg = RESULT_BADGE[entry.result] ?? RESULT_BADGE.invalid;
                  return (
                    <div key={entry.id} className="flex items-center justify-between py-2.5 border-b border-[var(--color-border)]/40 last:border-0">
                      <div>
                        <div className="text-xs font-mono text-[var(--color-text)]">
                          {entry.ticket_serial ?? "—"}
                        </div>
                        <div className="text-[10px] text-[var(--color-text-muted)] mt-0.5">
                          {entry.tier_name} · {formatDate(entry.scanned_at)}
                        </div>
                      </div>
                      <Badge variant={cfg.variant} className="text-[10px]">{cfg.label}</Badge>
                    </div>
                  );
                })}
              </div>
            </Card>
          </motion.div>
        )}
      </motion.div>
    </div>
  );
}
