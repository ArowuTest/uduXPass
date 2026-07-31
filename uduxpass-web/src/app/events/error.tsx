"use client";

import { useEffect } from "react";
import Link from "next/link";
import { AlertTriangle, RefreshCw } from "lucide-react";
import Navbar from "@/components/layout/Navbar";

export default function EventsError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  useEffect(() => {
    console.error("Event catalogue unavailable", error);
  }, [error]);

  return (
    <main className="min-h-screen bg-[var(--color-bg-primary)]">
      <Navbar />
      <section className="max-w-xl mx-auto px-6 pt-32 pb-24 text-center">
        <div className="w-14 h-14 rounded-2xl mx-auto mb-5 flex items-center justify-center bg-[var(--color-warning-bg)] text-[var(--color-warning-fg)]">
          <AlertTriangle className="w-7 h-7" />
        </div>
        <h1 className="text-3xl font-black tracking-tight">Events are temporarily unavailable</h1>
        <p className="mt-3 text-[var(--color-text-secondary)]">
          We could not load the live event catalogue. No substitute events or ticket inventory have been shown. Please retry shortly.
        </p>
        <div className="mt-7 flex flex-col sm:flex-row gap-3 justify-center">
          <button
            type="button"
            onClick={reset}
            className="ux-btn ux-btn-primary inline-flex items-center justify-center gap-2"
          >
            <RefreshCw className="w-4 h-4" /> Retry
          </button>
          <Link href="/" className="ux-btn ux-btn-secondary inline-flex items-center justify-center">
            Return home
          </Link>
        </div>
      </section>
    </main>
  );
}
