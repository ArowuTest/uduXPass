"use client";
import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { XCircle, Scan, AlertTriangle, RefreshCw } from "lucide-react";

interface ValidationResult {
  message?: string;
  error?: string;
  serial_number?: string;
  holder_name?: string;
  ticket_tier?: string;
  validated_at?: string;
  already_validated?: boolean;
}

function readSessionResult(): ValidationResult | null {
  if (typeof window === "undefined") return null;
  try {
    const raw = sessionStorage.getItem("lastValidationResult");
    return raw ? JSON.parse(raw) : null;
  } catch { return null; }
}

export default function ValidationErrorPage() {
  const router = useRouter();
  // lazy init — reads sessionStorage once at mount, avoids setState-in-effect rule
  const [result] = useState<ValidationResult | null>(readSessionResult);

  useEffect(() => {
    const timer = setTimeout(() => router.push("/scanner/scan"), 4000);
    return () => clearTimeout(timer);
  }, [router]);

  const isAlreadyUsed = result?.already_validated || result?.error === "ALREADY_VALIDATED";
  const accentColor = isAlreadyUsed ? "#F59E0B" : "#f43f5e";
  const bg = isAlreadyUsed ? "rgba(245,158,11,0.07)" : "rgba(244,63,94,0.07)";
  const bdr = isAlreadyUsed ? "rgba(245,158,11,0.25)" : "rgba(244,63,94,0.25)";

  return (
    <div className="min-h-screen flex flex-col items-center justify-center p-6" style={{ background: "#1a0a0a" }}>
      <div className="w-full max-w-sm text-center space-y-6">
        <div className="w-24 h-24 rounded-3xl flex items-center justify-center mx-auto"
          style={{ background: `${accentColor}20`, border: `2px solid ${accentColor}50`, boxShadow: `0 0 60px ${accentColor}20` }}>
          {isAlreadyUsed ? <AlertTriangle size={44} style={{ color: accentColor }} /> : <XCircle size={44} style={{ color: accentColor }} />}
        </div>
        <div>
          <h1 className="text-2xl font-bold" style={{ color: accentColor, fontFamily: "'Space Grotesk', sans-serif" }}>
            {isAlreadyUsed ? "Already Used" : "Invalid Ticket"}
          </h1>
          <p className="text-sm mt-1" style={{ color: "rgba(255,255,255,0.6)" }}>
            {result?.message || (isAlreadyUsed ? "This ticket has already been validated" : "Ticket validation failed")}
          </p>
        </div>
        {result?.serial_number && (
          <div className="rounded-2xl p-4 text-left" style={{ background: bg, border: `1px solid ${bdr}` }}>
            <p className="text-xs mb-1" style={{ color: "rgba(255,255,255,0.4)" }}>Ticket Code</p>
            <p className="text-sm font-mono" style={{ color: "#f1f5f9" }}>{result.serial_number}</p>
          </div>
        )}
        <div className="flex gap-3">
          <button onClick={() => router.push("/scanner/scan")} className="flex-1 h-12 rounded-2xl flex items-center justify-center gap-2 font-bold text-sm"
            style={{ background: `${accentColor}20`, border: `1px solid ${accentColor}40`, color: accentColor }}>
            <Scan size={16} /> Scan Next
          </button>
          <button onClick={() => router.push("/scanner/scan")} className="flex-1 h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold text-sm"
            style={{ background: "rgba(255,255,255,0.06)", color: "#94a3b8" }}>
            <RefreshCw size={16} /> Retry
          </button>
        </div>
        <p className="text-xs" style={{ color: "rgba(255,255,255,0.3)" }}>Auto-returns to scanner in 4s</p>
      </div>
    </div>
  );
}
