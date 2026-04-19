"use client";
/* eslint-disable @typescript-eslint/no-explicit-any */
/**
 * Scanner Scan Page — full port of uduxpass-scanner-app/src/pages/Scanner.tsx
 * Features: html5-qrcode camera, processing overlay, manual code entry, offline mode,
 * ambient scan line animation, haptic feedback, SessionStorage result passing
 */
import { useState, useEffect, useRef, useCallback } from "react";
import { useRouter } from "next/navigation";
import { ArrowLeft, WifiOff, Keyboard, Camera, Loader2, AlertCircle, X } from "lucide-react";
import { toast } from "sonner";
import { scannerApiClient, ScanningSession } from "@/lib/scanner/api";
import { validateTicketOffline } from "@/lib/scanner/offlineValidation";

// Dynamically import html5-qrcode to avoid SSR issues
let Html5Qrcode: any = null;
if (typeof window !== "undefined") {
  import("html5-qrcode").then(m => { Html5Qrcode = m.Html5Qrcode; });
}

function isOnline() { return typeof navigator !== "undefined" ? navigator.onLine : true; }

export default function ScannerScanPage() {
  const router = useRouter();
  const [activeSession, setActiveSession] = useState<ScanningSession | null>(null);
  const activeSessionRef = useRef<ScanningSession | null>(null);
  const [isScanning, setIsScanning] = useState(false);
  const [isProcessing, setIsProcessing] = useState(false);
  const [cameraError, setCameraError] = useState<string | null>(null);
  const [offline, setOffline] = useState(!isOnline());
  const [showManual, setShowManual] = useState(false);
  const [manualCode, setManualCode] = useState("");
  const [isSubmittingManual, setIsSubmittingManual] = useState(false);
  const html5QrRef = useRef<any>(null);
  const processingRef = useRef(false);
  const SCANNER_DIV = "qr-reader-canvas";

  useEffect(() => {
    const on  = () => { setOffline(false); toast.success("Back online — syncing data"); };
    const off = () => { setOffline(true);  toast.warning("Offline mode — validations will sync when online"); };
    window.addEventListener("online", on);
    window.addEventListener("offline", off);
    return () => { window.removeEventListener("online", on); window.removeEventListener("offline", off); };
  }, []);

  const stopScanner = useCallback(async () => {
    if (html5QrRef.current) {
      try { await html5QrRef.current.stop(); html5QrRef.current.clear(); } catch {}
      html5QrRef.current = null;
    }
    setIsScanning(false);
  }, []);

  const startScanner = useCallback(async () => {
    if (!Html5Qrcode) {
      await import("html5-qrcode").then(m => { Html5Qrcode = m.Html5Qrcode; });
    }
    try {
      if (html5QrRef.current) {
        try { await html5QrRef.current.stop(); } catch {}
        html5QrRef.current = null;
      }
      const qr = new Html5Qrcode(SCANNER_DIV);
      html5QrRef.current = qr;
      await qr.start(
        { facingMode: "environment" },
        { fps: 10, qrbox: { width: 240, height: 240 } },
        onScanSuccess,
        onScanError
      );
      setIsScanning(true);
      setCameraError(null);
    } catch (err: any) {
      setCameraError(err?.message || "Failed to access camera. Please allow camera permissions.");
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const loadSession = useCallback(async () => {
    const session = await scannerApiClient.getCurrentSession();
    if (session) {
      activeSessionRef.current = session;
      setActiveSession(session);
      setTimeout(() => startScanner(), 300);
    } else {
      toast.error("No active session — start a session first");
      router.push("/scanner/dashboard");
    }
  }, [router, startScanner]);

  useEffect(() => {
    loadSession();
    return () => { stopScanner(); };
  }, [loadSession, stopScanner]);



  const processValidation = useCallback(async (decodedText: string) => {
    const session = activeSessionRef.current;
    if (!session || processingRef.current) return;
    processingRef.current = true;
    setIsProcessing(true);
    if (typeof navigator !== "undefined" && "vibrate" in navigator) navigator.vibrate(100);

    try {
      let result: any;
      if (!isOnline()) {
        result = await validateTicketOffline(decodedText, session.id);
        if (result.offline) toast.info("Offline mode — validation will sync when online");
      } else {
        result = await scannerApiClient.validateTicket({ ticket_code: decodedText, event_id: session.event_id });
      }

      const validationData = {
        success: result.success && result.valid,
        valid: result.valid,
        already_validated: result.already_validated || false,
        message: result.message || (result.success ? "Ticket validated successfully" : "Invalid ticket"),
        serial_number: result.serial_number,
        ticket_id: result.ticket_id,
        holder_name: result.holder_name,
        ticket_tier: result.ticket_type,
        validated_at: result.validation_time,
        error: result.already_validated ? "ALREADY_VALIDATED" : (!result.valid ? "INVALID" : undefined),
      };

      sessionStorage.setItem("lastValidationResult", JSON.stringify(validationData));

      if (result.success && result.valid) {
        router.push("/scanner/validation-success");
      } else {
        router.push("/scanner/validation-error");
      }
    } catch (err: any) {
      const msg = err?.message || "Failed to validate ticket";
      sessionStorage.setItem("lastValidationResult", JSON.stringify({
        success: false, valid: false, already_validated: false, message: msg, error: "SYSTEM_ERROR",
      }));
      router.push("/scanner/validation-error");
    } finally {
      processingRef.current = false;
      setIsProcessing(false);
    }
  }, [router]);

  const onScanSuccess = async (decodedText: string) => {
    await stopScanner();
    await processValidation(decodedText);
  };

  const onScanError = (msg: string) => {
    if (!msg.includes("NotFoundException")) console.warn("Scan error:", msg);
  };

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!manualCode.trim()) return;
    setIsSubmittingManual(true);
    await stopScanner();
    await processValidation(manualCode.trim());
    setManualCode("");
    setIsSubmittingManual(false);
  };

  const handleBack = async () => {
    await stopScanner();
    router.push("/scanner/dashboard");
  };

  return (
    <div className="min-h-screen bg-black flex flex-col relative overflow-hidden">
      {/* Floating Header */}
      <header className="absolute top-0 left-0 right-0 z-30 flex items-center justify-between px-4 py-4"
        style={{ background: "linear-gradient(to bottom, rgba(0,0,0,0.75) 0%, transparent 100%)" }}>
        <button onClick={handleBack}
          className="w-10 h-10 rounded-2xl flex items-center justify-center"
          style={{ background: "rgba(255,255,255,0.12)", backdropFilter: "blur(8px)", border: "1px solid rgba(255,255,255,0.15)", color: "white" }}>
          <ArrowLeft size={18} />
        </button>
        <div className="text-center">
          <p style={{ fontFamily: "'Space Grotesk', sans-serif", fontSize: 15, fontWeight: 700, color: "white", lineHeight: 1.2 }}>Scan Ticket</p>
          {activeSession?.event_name && (
            <p style={{ fontSize: 11, color: "rgba(255,255,255,0.65)", lineHeight: 1.2 }}>{activeSession.event_name}</p>
          )}
        </div>
        <button onClick={() => setShowManual(!showManual)}
          className="w-10 h-10 rounded-2xl flex items-center justify-center"
          style={{
            background: showManual ? "rgba(245,158,11,0.3)" : "rgba(255,255,255,0.12)",
            backdropFilter: "blur(8px)",
            border: `1px solid ${showManual ? "rgba(245,158,11,0.5)" : "rgba(255,255,255,0.15)"}`,
            color: showManual ? "#F59E0B" : "white",
          }}>
          <Keyboard size={17} />
        </button>
      </header>

      {/* Camera */}
      <div className="flex-1 relative">
        <div id={SCANNER_DIV} className="w-full" style={{ minHeight: "100vh" }} />

        {/* Scan frame overlay */}
        {isScanning && !isProcessing && !showManual && (
          <div className="absolute inset-0 flex items-center justify-center pointer-events-none">
            <div className="absolute inset-0" style={{ background: "radial-gradient(ellipse 280px 280px at center, transparent 0%, rgba(0,0,0,0.65) 100%)" }} />
            <div className="relative w-64 h-64">
              <div className="absolute top-0 left-0 w-12 h-12" style={{ borderTop: "3px solid #F59E0B", borderLeft: "3px solid #F59E0B", borderRadius: "6px 0 0 0" }} />
              <div className="absolute top-0 right-0 w-12 h-12" style={{ borderTop: "3px solid #F59E0B", borderRight: "3px solid #F59E0B", borderRadius: "0 6px 0 0" }} />
              <div className="absolute bottom-0 left-0 w-12 h-12" style={{ borderBottom: "3px solid #F59E0B", borderLeft: "3px solid #F59E0B", borderRadius: "0 0 0 6px" }} />
              <div className="absolute bottom-0 right-0 w-12 h-12" style={{ borderBottom: "3px solid #F59E0B", borderRight: "3px solid #F59E0B", borderRadius: "0 0 6px 0" }} />
              <div className="absolute left-3 right-3 h-0.5"
                style={{ background: "linear-gradient(90deg, transparent, #F59E0B, transparent)", animation: "scanLine 2s ease-in-out infinite" }} />
            </div>
          </div>
        )}

        {/* Processing overlay */}
        {isProcessing && (
          <div className="absolute inset-0 flex items-center justify-center z-20" style={{ background: "rgba(0,0,0,0.85)" }}>
            <div className="text-center">
              <div className="w-20 h-20 rounded-3xl flex items-center justify-center mx-auto mb-4"
                style={{ background: "rgba(245,158,11,0.15)", border: "2px solid rgba(245,158,11,0.4)", boxShadow: "0 0 40px rgba(245,158,11,0.2)" }}>
                <Loader2 size={36} className="animate-spin" style={{ color: "#F59E0B" }} />
              </div>
              <p style={{ fontFamily: "'Space Grotesk', sans-serif", fontSize: 16, fontWeight: 700, color: "white", marginBottom: 4 }}>Validating...</p>
              <p style={{ fontSize: 13, color: "rgba(255,255,255,0.5)" }}>Checking ticket authenticity</p>
            </div>
          </div>
        )}

        {/* Camera error overlay */}
        {cameraError && !showManual && (
          <div className="absolute inset-0 flex items-center justify-center z-20 p-6" style={{ background: "rgba(0,0,0,0.92)" }}>
            <div className="text-center max-w-xs w-full">
              <div className="w-16 h-16 rounded-3xl flex items-center justify-center mx-auto mb-4"
                style={{ background: "rgba(244,63,94,0.15)", border: "1px solid rgba(244,63,94,0.3)" }}>
                <AlertCircle size={28} style={{ color: "#F43F5E" }} />
              </div>
              <p style={{ fontFamily: "'Space Grotesk', sans-serif", fontSize: 18, fontWeight: 700, color: "white", marginBottom: 8 }}>Camera Access Required</p>
              <p style={{ fontSize: 13, color: "rgba(255,255,255,0.55)", marginBottom: 24, lineHeight: 1.5 }}>{cameraError}</p>
              <div className="space-y-2">
                <button onClick={startScanner} className="w-full h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold"
                  style={{ background: "linear-gradient(135deg, #F59E0B 0%, #D97706 100%)", color: "#0f1729", fontSize: 14, fontFamily: "'Space Grotesk', sans-serif" }}>
                  <Camera size={18} /> Try Again
                </button>
                <button onClick={() => setShowManual(true)} className="w-full h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold"
                  style={{ background: "rgba(255,255,255,0.08)", border: "1px solid rgba(255,255,255,0.15)", color: "rgba(255,255,255,0.85)", fontSize: 14, fontFamily: "'Space Grotesk', sans-serif" }}>
                  <Keyboard size={18} /> Enter Code Manually
                </button>
              </div>
            </div>
          </div>
        )}

        {/* Offline badge */}
        {offline && (
          <div className="absolute top-20 left-1/2 -translate-x-1/2 flex items-center gap-1.5 px-3 py-1.5 rounded-full z-20"
            style={{ background: "rgba(245,158,11,0.2)", border: "1px solid rgba(245,158,11,0.4)", backdropFilter: "blur(8px)" }}>
            <WifiOff size={12} style={{ color: "#F59E0B" }} />
            <span style={{ fontSize: 11, fontWeight: 600, color: "#F59E0B" }}>Offline Mode</span>
          </div>
        )}
      </div>

      {/* Bottom sheet */}
      <div className="relative z-20"
        style={{ background: "#141e35", borderTop: "1px solid #1e2d4a", borderRadius: "24px 24px 0 0", padding: showManual ? "20px 20px 32px" : "16px 20px 32px" }}>
        <div className="w-10 h-1 rounded-full mx-auto mb-4" style={{ background: "rgba(255,255,255,0.12)" }} />

        {showManual ? (
          <form onSubmit={handleManualSubmit}>
            <div className="flex items-center justify-between mb-3">
              <p style={{ fontFamily: "'Space Grotesk', sans-serif", fontSize: 15, fontWeight: 700, color: "#f1f5f9" }}>Enter Ticket Code</p>
              <button type="button" onClick={() => { setShowManual(false); setManualCode(""); }}
                className="w-7 h-7 rounded-lg flex items-center justify-center" style={{ background: "rgba(255,255,255,0.08)", color: "#64748b" }}>
                <X size={14} />
              </button>
            </div>
            <textarea
              value={manualCode} onChange={e => setManualCode(e.target.value)}
              placeholder="Paste or type the ticket QR code (JWT)..." autoFocus rows={3}
              className="w-full rounded-2xl px-4 py-3 font-mono resize-none mb-3"
              style={{ background: "rgba(255,255,255,0.05)", border: "1px solid rgba(255,255,255,0.12)", color: "#f1f5f9", fontSize: 12, outline: "none", lineHeight: 1.5 }}
            />
            <div className="flex gap-2">
              <button type="button" onClick={() => { setShowManual(false); setManualCode(""); }}
                className="flex-1 h-12 rounded-2xl font-semibold"
                style={{ background: "rgba(255,255,255,0.06)", border: "1px solid rgba(255,255,255,0.1)", color: "#64748b", fontSize: 14, fontFamily: "'Space Grotesk', sans-serif" }}>
                Cancel
              </button>
              <button type="submit" disabled={!manualCode.trim() || isSubmittingManual}
                className="flex-1 h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold"
                style={{
                  background: manualCode.trim() ? "linear-gradient(135deg, #F59E0B 0%, #D97706 100%)" : "rgba(255,255,255,0.06)",
                  color: manualCode.trim() ? "#0f1729" : "#475569",
                  fontSize: 14, fontFamily: "'Space Grotesk', sans-serif", transition: "all 150ms ease",
                }}>
                {isSubmittingManual ? <Loader2 size={18} className="animate-spin" /> : "Validate"}
              </button>
            </div>
          </form>
        ) : (
          <div className="text-center">
            <p style={{ fontFamily: "'Space Grotesk', sans-serif", fontSize: 14, fontWeight: 600, color: "#f1f5f9", marginBottom: 4 }}>
              {isScanning ? "Position QR code within the frame" : "Initialising camera..."}
            </p>
            <p style={{ fontSize: 12, color: "#475569", marginBottom: 12 }}>Camera will scan automatically</p>
            <button onClick={() => setShowManual(true)} style={{ fontSize: 12, fontWeight: 600, color: "#F59E0B", background: "none", border: "none", cursor: "pointer" }}>
              Enter code manually
            </button>
          </div>
        )}
      </div>

      <style>{`
        @keyframes scanLine {
          0% { top: 10%; opacity: 0; }
          10% { opacity: 1; }
          90% { opacity: 1; }
          100% { top: 90%; opacity: 0; }
        }
      `}</style>
    </div>
  );
}
