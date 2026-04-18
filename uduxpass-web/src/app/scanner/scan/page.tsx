"use client";

/**
 * Scanner Scan Page — SRS FR-4.x
 *
 * Features:
 * 1. Real camera QR scanning via @zxing/browser (BrowserMultiFormatReader)
 * 2. Ticket JWT validation against backend POST /scanner/validate
 * 3. Offline queue — stores failed requests in IndexedDB, retries on reconnect
 * 4. Fullscreen PASS / DUPLICATE / INVALID overlays with haptic feedback
 * 5. Manual code entry fallback
 * 6. Live session stats (scanned/valid/rejected)
 * 7. Active event selection (from assigned events)
 */

import { useState, useEffect, useRef, useCallback } from "react";
import { useRouter } from "next/navigation";
import { motion, AnimatePresence } from "framer-motion";
import {
  Scan, CheckCircle2, XCircle, AlertTriangle, LogOut,
  Keyboard, Camera, CameraOff, Wifi, WifiOff, List,
  RefreshCw, ChevronDown,
} from "lucide-react";
import { Button, Badge, Spinner } from "@/components/ui";
import { ROUTES } from "@/lib/utils";
import { scannerApi } from "@/api";
import { toast } from "sonner";

// ── Types ─────────────────────────────────────────────────────────────────

type ScanStatus = "idle" | "scanning" | "processing" | "result";
type ResultType = "valid" | "duplicate" | "invalid" | "queued";

interface ScanResult {
  type: ResultType;
  message: string;
  detail?: string;
  ticket?: { serial_number: string; tier_name: string; holder_name?: string };
}

interface AssignedEvent {
  id: string;
  name: string;
  starts_at: string;
  venue_name: string;
  city: string;
}

interface SessionStats {
  scanned: number;
  valid: number;
  duplicate: number;
  invalid: number;
  queued: number;
}

// ── Result Config ─────────────────────────────────────────────────────────

const RESULT_CONFIG: Record<ResultType, {
  bg: string; border: string; icon: typeof CheckCircle2; title: string; iconColor: string;
}> = {
  valid:     { bg: "bg-green-950",  border: "border-green-500/60", icon: CheckCircle2,  title: "VALID ✓",           iconColor: "text-green-400" },
  duplicate: { bg: "bg-red-950",    border: "border-red-500/60",   icon: XCircle,       title: "ALREADY SCANNED",   iconColor: "text-red-400" },
  invalid:   { bg: "bg-amber-950",  border: "border-amber-500/60", icon: AlertTriangle, title: "INVALID TICKET",    iconColor: "text-amber-400" },
  queued:    { bg: "bg-sky-950",    border: "border-sky-500/60",   icon: RefreshCw,     title: "QUEUED (OFFLINE)",  iconColor: "text-sky-400" },
};

const HAPTICS: Record<ResultType, number[]> = {
  valid:     [60],
  duplicate: [200, 100, 200],
  invalid:   [100, 60, 100],
  queued:    [60, 40, 60],
};

const RESULT_DURATION = 3000; // ms before resetting to idle

// ── Offline IndexedDB queue ───────────────────────────────────────────────

const IDB_DB   = "uduxpass-offline";
const IDB_STORE = "scan_queue";

function openIDB(): Promise<IDBDatabase> {
  return new Promise((res, rej) => {
    const req = indexedDB.open(IDB_DB, 1);
    req.onupgradeneeded = (e) => {
      (e.target as IDBOpenDBRequest).result.createObjectStore(IDB_STORE, { autoIncrement: true });
    };
    req.onsuccess = () => res(req.result);
    req.onerror   = () => rej(req.error);
  });
}

async function enqueueOfflineScan(item: { ticket_code: string; event_id: string; timestamp: number }) {
  const db = await openIDB();
  return new Promise<void>((res, rej) => {
    const tx  = db.transaction(IDB_STORE, "readwrite");
    const req = tx.objectStore(IDB_STORE).add(item);
    req.onsuccess = () => res();
    req.onerror   = () => rej(req.error);
  });
}

async function getOfflineQueueCount(): Promise<number> {
  const db = await openIDB();
  return new Promise((res, rej) => {
    const req = db.transaction(IDB_STORE, "readonly").objectStore(IDB_STORE).count();
    req.onsuccess = () => res(req.result);
    req.onerror   = () => rej(req.error);
  });
}

async function drainOfflineQueue(eventId: string): Promise<number> {
  const db    = await openIDB();
  const token = localStorage.getItem("scanner_token");
  if (!token) return 0;

  const items: Array<{ key: IDBValidKey; ticket_code: string; event_id: string }> = await new Promise((res, rej) => {
    const list: typeof items = [];
    const cursor = db.transaction(IDB_STORE, "readonly").objectStore(IDB_STORE).openCursor();
    cursor.onsuccess = (e) => {
      const c = (e.target as IDBRequest<IDBCursorWithValue>).result;
      if (c) { list.push({ key: c.key, ...c.value }); c.continue(); }
      else res(list);
    };
    cursor.onerror = () => rej(cursor.error);
  });

  let synced = 0;
  for (const item of items) {
    try {
      const res = await scannerApi.validate(item.ticket_code, item.event_id ?? eventId);
      if (res.status < 500) {
        // Remove from queue
        await new Promise<void>((res2, rej2) => {
          const req = db.transaction(IDB_STORE, "readwrite").objectStore(IDB_STORE).delete(item.key);
          req.onsuccess = () => res2();
          req.onerror   = () => rej2(req.error);
        });
        synced++;
      }
    } catch { /* still offline */ }
  }
  return synced;
}

// ── Component ─────────────────────────────────────────────────────────────

export default function ScannerScanPage() {
  const router = useRouter();

  // Session state
  const [sessionId, setSessionId]       = useState<string | null>(null);
  const [events, setEvents]             = useState<AssignedEvent[]>([]);
  const [activeEvent, setActiveEvent]   = useState<AssignedEvent | null>(null);
  const [showEventPicker, setShowEventPicker] = useState(false);
  const [sessionLoading, setSessionLoading]   = useState(true);

  // Camera state
  const videoRef      = useRef<HTMLVideoElement>(null);
  const readerRef     = useRef<any>(null);
  const [cameraOn, setCameraOn]   = useState(false);
  const [cameraErr, setCameraErr] = useState<string | null>(null);

  // Scan state
  const [status, setStatus]       = useState<ScanStatus>("idle");
  const [result, setResult]       = useState<ScanResult | null>(null);
  const [manualMode, setManualMode] = useState(false);
  const [manualCode, setManualCode] = useState("");
  const cooldown = useRef(false);

  // Stats
  const [stats, setStats] = useState<SessionStats>({
    scanned: 0, valid: 0, duplicate: 0, invalid: 0, queued: 0,
  });
  const [isOnline, setIsOnline]       = useState(true);
  const [offlineQueue, setOfflineQueue] = useState(0);

  // ── On mount: load events, restore session, online watcher ──────────────
  useEffect(() => {
    const token = localStorage.getItem("scanner_token");
    if (!token) { router.replace(ROUTES.SCANNER_LOGIN); return; }

    // Online/offline watcher
    const handleOnline  = () => { setIsOnline(true);  handleReconnect(); };
    const handleOffline = () => setIsOnline(false);
    window.addEventListener("online",  handleOnline);
    window.addEventListener("offline", handleOffline);
    setIsOnline(navigator.onLine);

    // SW offline queue badge
    window.addEventListener("scanner-offline-queue", ((e: CustomEvent) => {
      setOfflineQueue(e.detail.count);
    }) as EventListener);

    // Ask SW for queue count
    navigator.serviceWorker?.controller?.postMessage({ type: "QUEUE_COUNT_REQUEST" });

    // Load assigned events
    loadEvents();

    // Also check queue count directly
    getOfflineQueueCount().then(setOfflineQueue).catch(() => {});

    return () => {
      window.removeEventListener("online",  handleOnline);
      window.removeEventListener("offline", handleOffline);
      stopCamera();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Start camera when event is selected and camera not yet on
  useEffect(() => {
    if (activeEvent && !cameraOn && !manualMode) startCamera();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [activeEvent, manualMode]);

  const loadEvents = async () => {
    setSessionLoading(true);
    try {
      const [eventsRes, sessionRes] = await Promise.allSettled([
        scannerApi.getAssignedEvents(),
        scannerApi.getCurrentSession(),
      ]);

      if (eventsRes.status === "fulfilled") {
        const evList: AssignedEvent[] = eventsRes.value.data?.data?.events ?? [];
        setEvents(evList);
        // If there's only one event, auto-select
        if (evList.length === 1) autoSelectEvent(evList[0]);
      }

      if (sessionRes.status === "fulfilled") {
        const ses = sessionRes.value.data?.data;
        if (ses) {
          setSessionId(ses.id);
          // Find the event for the active session
          const evList: AssignedEvent[] = (eventsRes.status === "fulfilled")
            ? eventsRes.value.data?.data?.events ?? []
            : [];
          const ev = evList.find(e => e.id === ses.event_id);
          if (ev) setActiveEvent(ev);
        }
      }
    } catch {
      toast.error("Failed to load assigned events");
    } finally {
      setSessionLoading(false);
    }
  };

  const autoSelectEvent = async (event: AssignedEvent) => {
    setActiveEvent(event);
    await startOrReuseSession(event.id);
  };

  const startOrReuseSession = async (eventId: string) => {
    try {
      // Check for existing active session
      const current = await scannerApi.getCurrentSession().catch(() => null);
      if (current?.data?.data?.event_id === eventId) {
        setSessionId(current.data.data.id);
        return;
      }
      // End any existing session first
      if (current?.data?.data) await scannerApi.endSession().catch(() => {});
      // Start new session
      const res = await scannerApi.startSession(eventId);
      setSessionId(res.data?.data?.id ?? null);
    } catch (err: any) {
      toast.error(err?.response?.data?.message ?? "Could not start scanning session");
    }
  };

  const handleEventSelect = async (event: AssignedEvent) => {
    setShowEventPicker(false);
    stopCamera();
    setCameraOn(false);
    setActiveEvent(event);
    await startOrReuseSession(event.id);
  };

  const handleReconnect = async () => {
    if (!activeEvent) return;
    const synced = await drainOfflineQueue(activeEvent.id);
    if (synced > 0) {
      toast.success(`Synced ${synced} offline scan${synced > 1 ? "s" : ""}`);
      getOfflineQueueCount().then(setOfflineQueue);
    }
  };

  // ── Camera ────────────────────────────────────────────────────────────────

  const startCamera = async () => {
    setCameraErr(null);
    if (!videoRef.current) return;

    try {
      // Dynamically import @zxing/browser to avoid SSR issues
      const zxing = await import("@zxing/browser");
      const { BrowserMultiFormatReader } = zxing;

      const reader = new BrowserMultiFormatReader();
      readerRef.current = reader;

      // Prefer rear camera on mobile
      const devices = await BrowserMultiFormatReader.listVideoInputDevices();
      const rearCam = devices.find(d =>
        /back|rear|environment/i.test(d.label)
      );
      const deviceId = rearCam?.deviceId ?? devices[0]?.deviceId ?? undefined;

      await reader.decodeFromVideoDevice(
        deviceId,
        videoRef.current,
        (scanResult, err) => {
          if (scanResult) {
            handleQRResult(scanResult.getText());
          }
          // Silently ignore continuous "no QR found" decoding errors
          void err;
        }
      );
      setCameraOn(true);
    } catch (err: any) {
      const msg = err?.message ?? "Camera error";
      if (/permission|denied/i.test(msg)) {
        setCameraErr("Camera permission denied. Tap the lock icon in your browser to allow camera access, then refresh.");
      } else if (/not found|notfound/i.test(msg)) {
        setCameraErr("No camera found on this device.");
      } else {
        setCameraErr(`Camera error: ${msg}. Try manual entry mode.`);
      }
      setCameraOn(false);
    }
  };

  const stopCamera = () => {
    try { readerRef.current?.reset(); } catch { /* ignore */ }
    readerRef.current = null;
    setCameraOn(false);
  };

  const toggleCamera = () => {
    if (cameraOn) {
      stopCamera();
    } else {
      startCamera();
    }
  };

  // ── Validation ────────────────────────────────────────────────────────────

  const handleQRResult = useCallback(async (ticketCode: string) => {
    if (cooldown.current || status === "processing" || !activeEvent) return;
    cooldown.current = true;
    await processTicket(ticketCode);
  }, [status, activeEvent]); // eslint-disable-line react-hooks/exhaustive-deps

  const processTicket = async (ticketCode: string) => {
    if (!activeEvent) { toast.warning("Select an event first"); cooldown.current = false; return; }
    if (!ticketCode.trim()) { cooldown.current = false; return; }

    setStatus("processing");
    setManualCode("");

    let scanResult: ScanResult;

    try {
      const res = await scannerApi.validate(ticketCode.trim(), activeEvent.id);
      const data = res.data;

      if (res.status === 202) {
        // Queued offline
        await enqueueOfflineScan({ ticket_code: ticketCode, event_id: activeEvent.id, timestamp: Date.now() });
        scanResult = { type: "queued", message: "Queued — will sync when online", detail: ticketCode.slice(-12) };
        setOfflineQueue(prev => prev + 1);
      } else if (data?.success && data?.data?.validation_result === "valid") {
        scanResult = {
          type: "valid",
          message: "Ticket verified",
          detail: data.data.ticket?.serial_number,
          ticket: data.data.ticket,
        };
        setStats(s => ({ ...s, scanned: s.scanned + 1, valid: s.valid + 1 }));
      } else if (data?.data?.validation_result === "duplicate") {
        scanResult = {
          type: "duplicate",
          message: "Already scanned",
          detail: `First scanned at ${data.data.scanned_at ?? "unknown"}`,
        };
        setStats(s => ({ ...s, scanned: s.scanned + 1, duplicate: s.duplicate + 1 }));
      } else {
        scanResult = {
          type: "invalid",
          message: data?.message ?? "Invalid ticket",
          detail: "Not found or wrong event",
        };
        setStats(s => ({ ...s, scanned: s.scanned + 1, invalid: s.invalid + 1 }));
      }
    } catch (err: any) {
      if (!navigator.onLine) {
        // Offline — queue it
        await enqueueOfflineScan({ ticket_code: ticketCode, event_id: activeEvent.id, timestamp: Date.now() }).catch(() => {});
        scanResult = { type: "queued", message: "Device offline — queued for sync", detail: ticketCode.slice(-12) };
        setOfflineQueue(prev => prev + 1);
        setStats(s => ({ ...s, scanned: s.scanned + 1, queued: s.queued + 1 }));
      } else {
        scanResult = {
          type: "invalid",
          message: err?.response?.data?.message ?? "Validation error",
          detail: "Network error — try again",
        };
        setStats(s => ({ ...s, scanned: s.scanned + 1, invalid: s.invalid + 1 }));
      }
    }

    // Haptic feedback
    if ("vibrate" in navigator) {
      try { navigator.vibrate(HAPTICS[scanResult.type]); } catch { /* ignore */ }
    }

    setResult(scanResult);
    setStatus("result");

    // Auto-reset
    setTimeout(() => {
      setResult(null);
      setStatus("idle");
      cooldown.current = false;
    }, RESULT_DURATION);
  };

  const handleManualSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    if (manualCode.trim()) processTicket(manualCode.trim());
  };

  const handleLogout = async () => {
    await scannerApi.endSession().catch(() => {});
    localStorage.removeItem("scanner_token");
    router.push(ROUTES.SCANNER_LOGIN);
  };

  // ── Render ────────────────────────────────────────────────────────────────

  if (sessionLoading) {
    return (
      <div className="min-h-screen bg-[var(--color-background)] flex items-center justify-center">
        <Spinner className="w-10 h-10" />
      </div>
    );
  }

  return (
    <div className="min-h-screen flex flex-col bg-black text-white select-none overflow-hidden">
      {/* ── Header ── */}
      <header className="flex items-center justify-between px-4 py-3 bg-black/90 border-b border-white/10 z-20 sticky top-0">
        <div className="flex items-center gap-2">
          {/* Event selector */}
          <button
            onClick={() => setShowEventPicker(!showEventPicker)}
            className="flex items-center gap-1.5 bg-white/10 rounded-lg px-3 py-1.5 text-sm max-w-[180px]"
          >
            <span className="truncate font-medium">
              {activeEvent?.name ?? "Select Event"}
            </span>
            <ChevronDown className="w-3.5 h-3.5 flex-shrink-0 opacity-60" />
          </button>
        </div>

        <div className="flex items-center gap-1">
          {/* Offline indicator */}
          <div className={`flex items-center gap-1 text-xs px-2 py-1 rounded-lg ${isOnline ? "text-green-400" : "text-amber-400 bg-amber-400/10"}`}>
            {isOnline ? <Wifi className="w-3.5 h-3.5" /> : <WifiOff className="w-3.5 h-3.5" />}
            {!isOnline && <span>Offline</span>}
            {offlineQueue > 0 && isOnline && (
              <span className="bg-amber-400 text-black rounded-full px-1.5 text-[10px] font-bold">{offlineQueue}</span>
            )}
          </div>

          <button
            onClick={() => { setManualMode(!manualMode); if (!manualMode) stopCamera(); }}
            className="p-2 text-white/50 hover:text-white transition-colors"
            title={manualMode ? "Camera mode" : "Manual entry"}
          >
            {manualMode ? <Camera className="w-4 h-4" /> : <Keyboard className="w-4 h-4" />}
          </button>

          <button onClick={handleLogout} className="p-2 text-white/50 hover:text-white transition-colors">
            <LogOut className="w-4 h-4" />
          </button>
        </div>
      </header>

      {/* ── Event picker dropdown ── */}
      <AnimatePresence>
        {showEventPicker && (
          <motion.div
            initial={{ opacity: 0, y: -8 }} animate={{ opacity: 1, y: 0 }} exit={{ opacity: 0, y: -8 }}
            className="absolute top-14 left-4 right-4 z-50 bg-[#111118] border border-white/15 rounded-xl shadow-2xl overflow-hidden"
          >
            {events.length === 0 ? (
              <div className="p-4 text-sm text-white/50 text-center">No events assigned</div>
            ) : events.map(ev => (
              <button
                key={ev.id}
                onClick={() => handleEventSelect(ev)}
                className={`w-full flex items-center gap-3 p-3 text-left hover:bg-white/10 transition-colors border-b border-white/5 last:border-0 ${activeEvent?.id === ev.id ? "bg-amber-400/10" : ""}`}
              >
                <div className={`w-2 h-2 rounded-full flex-shrink-0 ${activeEvent?.id === ev.id ? "bg-amber-400" : "bg-white/20"}`} />
                <div>
                  <div className="text-sm font-medium">{ev.name}</div>
                  <div className="text-xs text-white/50">{ev.venue_name}, {ev.city}</div>
                </div>
              </button>
            ))}
          </motion.div>
        )}
      </AnimatePresence>

      {/* ── Main: no event selected ── */}
      {!activeEvent && (
        <div className="flex-1 flex items-center justify-center p-6">
          <div className="text-center max-w-xs">
            <Scan className="w-16 h-16 text-white/20 mx-auto mb-4" />
            <h2 className="text-xl font-bold mb-2">Select an Event</h2>
            <p className="text-white/50 text-sm mb-5">
              {events.length === 0
                ? "No events have been assigned to your account yet. Ask your admin."
                : "Choose the event you are scanning for today."}
            </p>
            {events.length > 0 && (
              <Button variant="primary" onClick={() => setShowEventPicker(true)}>
                Choose Event
              </Button>
            )}
          </div>
        </div>
      )}

      {/* ── Main: event selected ── */}
      {activeEvent && (
        <div className="flex-1 flex flex-col relative">
          {/* ── Camera viewfinder ── */}
          {!manualMode && (
            <div className="relative flex-1 bg-black">
              {/* Video element — always mounted to avoid remount lag */}
              <video
                ref={videoRef}
                className={`w-full h-full object-cover ${cameraOn ? "opacity-100" : "opacity-0"}`}
                playsInline
                muted
                autoPlay
              />

              {/* Overlay when camera off */}
              {!cameraOn && (
                <div className="absolute inset-0 flex flex-col items-center justify-center bg-black/95">
                  {cameraErr ? (
                    <div className="p-6 text-center max-w-sm">
                      <CameraOff className="w-12 h-12 text-red-400/60 mx-auto mb-3" />
                      <p className="text-sm text-white/60 leading-relaxed mb-4">{cameraErr}</p>
                      <Button variant="outline" size="sm" onClick={startCamera}>
                        <Camera className="w-3.5 h-3.5 mr-1.5" /> Retry Camera
                      </Button>
                    </div>
                  ) : (
                    <div className="text-center p-6">
                      <Spinner className="w-8 h-8 mx-auto mb-3" />
                      <p className="text-sm text-white/50">Starting camera...</p>
                    </div>
                  )}
                </div>
              )}

              {/* Scan frame overlay */}
              {cameraOn && status === "idle" && (
                <div className="absolute inset-0 flex items-center justify-center pointer-events-none">
                  <div className="relative w-64 h-64">
                    {/* Corner brackets */}
                    {[
                      "top-0 left-0 border-t-4 border-l-4 rounded-tl-2xl",
                      "top-0 right-0 border-t-4 border-r-4 rounded-tr-2xl",
                      "bottom-0 left-0 border-b-4 border-l-4 rounded-bl-2xl",
                      "bottom-0 right-0 border-b-4 border-r-4 rounded-br-2xl",
                    ].map((cls, i) => (
                      <div key={i} className={`absolute w-10 h-10 border-amber-400 ${cls}`} />
                    ))}
                    {/* Animated scan line */}
                    <motion.div
                      className="absolute left-2 right-2 h-0.5 bg-amber-400/80 shadow-lg shadow-amber-400/60"
                      animate={{ top: ["10%", "88%", "10%"] }}
                      transition={{ duration: 2.5, repeat: Infinity, ease: "linear" }}
                    />
                  </div>
                </div>
              )}

              {/* Processing spinner */}
              {status === "processing" && (
                <div className="absolute inset-0 flex items-center justify-center bg-black/60 backdrop-blur-sm">
                  <Spinner className="w-12 h-12" />
                </div>
              )}
            </div>
          )}

          {/* ── Manual entry mode ── */}
          {manualMode && (
            <div className="flex-1 flex flex-col items-center justify-center p-6">
              <Keyboard className="w-12 h-12 text-white/30 mb-4" />
              <h2 className="text-lg font-bold mb-1">Manual Entry</h2>
              <p className="text-sm text-white/50 mb-5 text-center">
                Paste the ticket JWT or type the serial number
              </p>
              <form onSubmit={handleManualSubmit} className="w-full max-w-sm space-y-3">
                <textarea
                  value={manualCode}
                  onChange={e => setManualCode(e.target.value)}
                  placeholder="Paste ticket code here..."
                  rows={3}
                  autoFocus
                  className="w-full bg-white/10 border border-white/20 rounded-xl px-4 py-3 text-sm font-mono placeholder:text-white/30 focus:border-amber-400 focus:outline-none resize-none"
                />
                <Button
                  type="submit"
                  variant="primary"
                  className="w-full"
                  loading={status === "processing"}
                  disabled={!manualCode.trim()}
                >
                  Validate Ticket
                </Button>
              </form>
            </div>
          )}

          {/* ── Stats bar ── */}
          <div className="bg-black/90 border-t border-white/10 px-4 py-3">
            <div className="flex items-center justify-between max-w-sm mx-auto">
              {[
                { label: "Total",  value: stats.scanned,   color: "text-white" },
                { label: "Valid",  value: stats.valid,     color: "text-green-400" },
                { label: "Dupe",   value: stats.duplicate, color: "text-red-400" },
                { label: "Bad",    value: stats.invalid,   color: "text-amber-400" },
                { label: "Queue",  value: offlineQueue,    color: "text-sky-400" },
              ].map(s => (
                <div key={s.label} className="text-center">
                  <div className={`text-xl font-black ${s.color}`}>{s.value}</div>
                  <div className="text-[10px] text-white/40 uppercase tracking-wider">{s.label}</div>
                </div>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* ── Fullscreen result overlay ── */}
      <AnimatePresence>
        {status === "result" && result && (
          <motion.div
            key={result.type}
            initial={{ opacity: 0, scale: 0.95 }}
            animate={{ opacity: 1, scale: 1 }}
            exit={{ opacity: 0, scale: 0.95 }}
            transition={{ duration: 0.15 }}
            className={`fixed inset-0 z-50 flex flex-col items-center justify-center p-8 border-4 ${RESULT_CONFIG[result.type].bg} ${RESULT_CONFIG[result.type].border}`}
          >
            {(() => {
              const Cfg = RESULT_CONFIG[result.type];
              const Icon = Cfg.icon;
              return (
                <>
                  <motion.div
                    initial={{ scale: 0.5, opacity: 0 }}
                    animate={{ scale: 1, opacity: 1 }}
                    transition={{ type: "spring", stiffness: 500, damping: 25 }}
                  >
                    <Icon className={`w-32 h-32 ${Cfg.iconColor} mb-6`} strokeWidth={1.2} />
                  </motion.div>
                  <h1 className={`text-5xl font-black text-center mb-3 ${Cfg.iconColor}`}>
                    {Cfg.title}
                  </h1>
                  <p className="text-white/80 text-xl text-center mb-2">{result.message}</p>
                  {result.detail && (
                    <p className="text-white/50 text-sm font-mono text-center">{result.detail}</p>
                  )}
                  {result.ticket && (
                    <div className="mt-5 bg-white/10 rounded-xl p-4 text-center">
                      <div className="font-bold text-lg">{result.ticket.tier_name}</div>
                      {result.ticket.holder_name && (
                        <div className="text-white/60 text-sm mt-0.5">{result.ticket.holder_name}</div>
                      )}
                    </div>
                  )}
                  <div className="mt-8 flex items-center gap-1.5 text-white/30 text-sm">
                    <div className="w-2 h-2 rounded-full bg-white/30 animate-pulse" />
                    Resuming in {RESULT_DURATION / 1000}s...
                  </div>
                </>
              );
            })()}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  );
}
