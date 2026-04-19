"use client";
import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";
import { CheckCircle, Scan, Clock, User, Ticket } from "lucide-react";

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

export default function ValidationSuccessPage() {
  const router = useRouter();
  // lazy init — reads sessionStorage once at mount, avoids setState-in-effect rule
  const [result] = useState<ValidationResult | null>(readSessionResult);

  useEffect(() => {
    const timer = setTimeout(() => router.push("/scanner/scan"), 3000);
    return () => clearTimeout(timer);
  }, [router]);

  return (
    <div className="min-h-screen flex flex-col items-center justify-center p-6" style={{ background: "#0a1a0f" }}>
      <div className="w-full max-w-sm text-center space-y-6">
        <div className="w-24 h-24 rounded-3xl flex items-center justify-center mx-auto"
          style={{ background: "rgba(16,185,129,0.15)", border: "2px solid rgba(16,185,129,0.4)", boxShadow: "0 0 60px rgba(16,185,129,0.2)" }}>
          <CheckCircle size={44} style={{ color: "#10b981" }} />
        </div>
        <div>
          <h1 className="text-2xl font-bold" style={{ color: "#10b981", fontFamily: "'Space Grotesk', sans-serif" }}>Valid Ticket</h1>
          <p className="text-sm mt-1" style={{ color: "rgba(255,255,255,0.6)" }}>Ticket validated successfully</p>
        </div>
        {result && (
          <div className="rounded-2xl p-5 text-left space-y-3" style={{ background: "rgba(16,185,129,0.07)", border: "1px solid rgba(16,185,129,0.2)" }}>
            {result.holder_name && (
              <div className="flex items-center gap-2">
                <User size={15} style={{ color: "#10b981" }} />
                <p className="text-sm" style={{ color: "#f1f5f9" }}>{result.holder_name}</p>
              </div>
            )}
            {result.serial_number && (
              <div className="flex items-center gap-2">
                <Ticket size={15} style={{ color: "#10b981" }} />
                <p className="text-sm font-mono" style={{ color: "#f1f5f9" }}>{result.serial_number}</p>
              </div>
            )}
            {result.ticket_tier && (
              <div className="flex items-center gap-2">
                <Scan size={15} style={{ color: "#10b981" }} />
                <p className="text-sm" style={{ color: "#f1f5f9" }}>{result.ticket_tier}</p>
              </div>
            )}
            {result.validated_at && (
              <div className="flex items-center gap-2">
                <Clock size={15} style={{ color: "#10b981" }} />
                <p className="text-xs" style={{ color: "rgba(255,255,255,0.5)" }}>{new Date(result.validated_at).toLocaleTimeString()}</p>
              </div>
            )}
          </div>
        )}
        <div className="flex gap-3">
          <button onClick={() => router.push("/scanner/scan")} className="flex-1 h-12 rounded-2xl flex items-center justify-center gap-2 font-bold text-sm"
            style={{ background: "rgba(16,185,129,0.15)", border: "1px solid rgba(16,185,129,0.3)", color: "#10b981" }}>
            <Scan size={16} /> Scan Next
          </button>
          <button onClick={() => router.push("/scanner/dashboard")} className="flex-1 h-12 rounded-2xl font-semibold text-sm"
            style={{ background: "rgba(255,255,255,0.06)", color: "#94a3b8" }}>
            Dashboard
          </button>
        </div>
        <p className="text-xs" style={{ color: "rgba(255,255,255,0.3)" }}>Auto-returns to scanner in 3s</p>
      </div>
    </div>
  );
}
