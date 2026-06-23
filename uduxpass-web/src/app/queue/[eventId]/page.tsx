"use client";

/**
 * Waiting room — fair admission queue for high-demand on-sales.
 * Polls the backend for queue position and, once admitted, stores the entry token and
 * returns the buyer to the checkout they came from.
 */

import { useEffect, useRef, useState } from "react";
import { useParams, useRouter, useSearchParams } from "next/navigation";
import { Users, Loader2, Clock } from "lucide-react";
import { queueApi, setQueueToken, type QueueStatus } from "@/api";

function formatEta(seconds: number): string {
  if (seconds <= 0) return "almost there";
  if (seconds < 60) return `~${seconds}s`;
  const m = Math.ceil(seconds / 60);
  return `~${m} min`;
}

export default function WaitingRoomPage() {
  const router = useRouter();
  const params = useParams();
  const search = useSearchParams();
  const eventId = String(params?.eventId ?? "");
  const redirect = search.get("redirect") || "/dashboard";

  const [status, setStatus] = useState<QueueStatus | null>(null);
  const [error, setError] = useState("");
  const admittedRef = useRef(false);

  useEffect(() => {
    if (!eventId) return;
    let stop = false;

    const goAdmitted = (token: string) => {
      if (admittedRef.current) return;
      admittedRef.current = true;
      setQueueToken(eventId, token);
      // Only follow same-site relative redirects (open-redirect safety).
      const dest = redirect.startsWith("/") && !redirect.startsWith("//") ? redirect : "/dashboard";
      router.replace(dest);
    };

    const poll = async () => {
      try {
        const res = await queueApi.status(eventId);
        const s = res.data?.data;
        if (stop || !s) return;
        setStatus(s);
        // Not gated (or already admitted) → proceed immediately.
        if (!s.enabled || s.admitted) {
          goAdmitted(s.token ?? "");
        }
      } catch {
        if (!stop) setError("Lost connection to the queue. Retrying…");
      }
    };

    poll();
    const t = setInterval(poll, 3000);
    return () => { stop = true; clearInterval(t); };
  }, [eventId, redirect, router]);

  return (
    <div className="min-h-screen flex items-center justify-center px-4 py-16">
      <div className="fixed inset-0 bg-[linear-gradient(var(--color-border)_1px,transparent_1px),linear-gradient(90deg,var(--color-border)_1px,transparent_1px)] bg-[size:48px_48px] opacity-30 pointer-events-none" />
      <div className="relative w-full max-w-md text-center">
        <div className="w-16 h-16 rounded-2xl bg-[var(--color-primary)]/15 border border-[var(--color-primary)]/30 flex items-center justify-center mx-auto mb-6">
          <Users className="w-8 h-8 text-[var(--color-primary)]" />
        </div>

        <h1 className="text-2xl font-black mb-2">You&apos;re in the queue</h1>
        <p className="text-sm text-[var(--color-text-muted)] mb-8">
          This event is in high demand. To keep things fair, we&apos;re letting buyers in a
          few at a time. Please keep this page open — you&apos;ll be sent to checkout
          automatically.
        </p>

        <div className="rounded-2xl border border-[var(--color-border)] bg-[var(--color-surface-2)] p-6 mb-6">
          {status && !status.admitted ? (
            <>
              <p className="text-xs uppercase tracking-wide text-[var(--color-text-muted)] mb-1">Your position</p>
              <p className="text-5xl font-black text-[var(--color-primary)] tabular-nums">
                {status.position.toLocaleString()}
              </p>
              <p className="text-sm text-[var(--color-text-muted)] mt-2">
                {status.ahead.toLocaleString()} ahead of you
                {status.total > 0 ? ` · ${status.total.toLocaleString()} waiting` : ""}
              </p>
              <div className="flex items-center justify-center gap-1.5 mt-4 text-sm text-[var(--color-text)]">
                <Clock className="w-4 h-4 text-[var(--color-primary)]" />
                <span>Estimated wait: {formatEta(status.eta_seconds)}</span>
              </div>
            </>
          ) : (
            <div className="flex flex-col items-center gap-3 py-4">
              <Loader2 className="w-8 h-8 text-[var(--color-primary)] animate-spin" />
              <p className="text-sm text-[var(--color-text-muted)]">
                {status?.admitted ? "You're in! Taking you to checkout…" : "Joining the queue…"}
              </p>
            </div>
          )}
        </div>

        {error && <p className="text-sm text-amber-500">{error}</p>}
        <p className="text-xs text-[var(--color-text-muted)] mt-4">
          Don&apos;t refresh or close this tab — you could lose your place in line.
        </p>
      </div>
    </div>
  );
}
