/**
 * Scanner.tsx — uduXPass Scanner PWA
 * Design: Enterprise Amber/Slate — "Professional Event Operations"
 * - Full-screen camera with amber scan frame
 * - Processing overlay with spinner
 * - Manual entry bottom sheet
 * - Offline mode support
 * - Full API integration via ValidationResultContext
 */

import { useState, useEffect, useRef, useCallback } from 'react';
import { useLocation } from 'wouter';
import { Html5Qrcode } from 'html5-qrcode';
import { scannerApi, ScanningSession } from '@/lib/api';
import { ArrowLeft, WifiOff, Keyboard, Camera, Loader2, AlertCircle, X, Flashlight, RefreshCw, CloudUpload } from 'lucide-react';
import { toast } from 'sonner';
import { isOnline } from '@/lib/registerServiceWorker';
import { validateTicketOffline, shouldUseOfflineValidation } from '@/lib/offlineValidation';
import { syncOfflineQueue, cacheManifestForEvent } from '@/lib/offlineSync';
import { getPendingOfflineReceiptCount } from '@/lib/offlineDB';
import { feedbackProvisional, feedbackValid, feedbackDuplicate, feedbackInvalid, primeAudio } from '@/lib/feedback';
import { useAuth } from '@/contexts/AuthContext';
import { loadScanSession } from '@/lib/scanSession';
import { useValidationResult } from '@/contexts/ValidationResultContext';

// html5-qrcode resolves start() before the browser settles video.play().
// Removing the video during that gap interrupts playback. Wait for the first
// frame, with a bounded fallback so a stalled stream cannot block manual use.
async function releaseCamera(qr: Html5Qrcode, video?: HTMLVideoElement | null) {
  if (video && video.readyState < HTMLMediaElement.HAVE_FUTURE_DATA) {
    await new Promise<void>(resolve => {
      const finish = () => {
        clearTimeout(timer);
        video.removeEventListener('playing', finish);
        video.removeEventListener('error', finish);
        resolve();
      };
      const timer = setTimeout(finish, 1000);
      video.addEventListener('playing', finish);
      video.addEventListener('error', finish);
    });
  }
  try {
    await qr.stop();
  } catch {
    // If startup is still waiting for permission it will release on resolve.
    const stream = video?.srcObject;
    if (stream instanceof MediaStream) stream.getTracks().forEach(track => track.stop());
  }
}

export default function Scanner() {
  const [, setLocation] = useLocation();
  const flow = useValidationResult();
  const { scanner } = useAuth();

  // Refs to avoid stale closures
  const setLocationRef = useRef(setLocation);
  useEffect(() => { setLocationRef.current = setLocation; }, [setLocation]);

  const [activeSession, setActiveSession] = useState<ScanningSession | null>(null);
  const activeSessionRef = useRef<ScanningSession | null>(null); // always up-to-date ref
  const [isScanning, setIsScanning] = useState(false);
  const [isProcessing, setIsProcessing] = useState(false);
  const [cameraError, setCameraError] = useState<string | null>(null);
  const [offline, setOffline] = useState(!isOnline());
  const [showManual, setShowManual] = useState(false);
  const manualRef = useRef(false);
  const [manualCode, setManualCode] = useState('');
  const [isSubmittingManual, setIsSubmittingManual] = useState(false);
  const [pendingSync, setPendingSync] = useState(0);
  const [torchOn, setTorchOn] = useState(false);
  const [torchAvailable, setTorchAvailable] = useState(false);
  const [isSyncing, setIsSyncing] = useState(false);
  const html5QrCodeRef = useRef<Html5Qrcode | null>(null);
  const cameraRelease = useRef(Promise.resolve());
  const scannerDivId = 'qr-reader-canvas';
  const processingRef = useRef(false);

  // Prime the audio context on the first user interaction so result beeps can play
  // (browsers block audio that isn't tied to a gesture).
  useEffect(() => {
    const prime = () => primeAudio();
    window.addEventListener('pointerdown', prime, { once: true });
    return () => window.removeEventListener('pointerdown', prime);
  }, []);

  // Poll the offline queue depth so staff can see scans waiting to sync.
  const refreshPending = useCallback(async () => {
    try { setPendingSync(await getPendingOfflineReceiptCount()); } catch { /* ignore */ }
  }, []);
  useEffect(() => {
    refreshPending();
    const t = setInterval(refreshPending, 5000);
    window.addEventListener('scanner:sync-complete', refreshPending);
    return () => {
      clearInterval(t);
      window.removeEventListener('scanner:sync-complete', refreshPending);
    };
  }, [refreshPending]);

  // Periodically refresh the offline manifest while online so the cached ticket statuses
  // stay current — this shrinks the window in which an offline scan could admit a ticket
  // that was already redeemed elsewhere after the session started.
  useEffect(() => {
    const t = setInterval(() => {
      const s = activeSessionRef.current;
      if (s && isOnline()) void cacheManifestForEvent(s.event_id);
    }, 180000); // every 3 minutes
    return () => clearInterval(t);
  }, []);

  const handleManualSync = useCallback(async () => {
    if (isSyncing) return;
    setIsSyncing(true);
    try {
      const r = await syncOfflineQueue();
      const remaining = await getPendingOfflineReceiptCount();
      setPendingSync(remaining);
      if (r.conflicts > 0) toast.warning('Review offline conflicts on the dashboard.');
      else if (remaining) toast.warning('Scans still pending. Check your connection and review offline scans on the dashboard.');
      else if (r.synced) toast.success('Offline scans synced');
      else toast.info('Nothing to sync');
    } catch {
      toast.error('Unable to verify offline scans. Keep this device for supervisor review.');
    } finally {
      setIsSyncing(false);
    }
  }, [isSyncing]);

  useEffect(() => {
    const on = () => {
      setOffline(false);
      // The authenticated app listener owns reconnect sync on every page.
      toast.info('Back online');
    };
    const off = () => { setOffline(true); toast.warning('Offline mode — validations will sync when online'); };
    window.addEventListener('online', on);
    window.addEventListener('offline', off);
    return () => { window.removeEventListener('online', on); window.removeEventListener('offline', off); };
  }, []);

  useEffect(() => {
    let disposed = false;
    flow.current.result = null;
    const load = async () => {
      try {
        const session = scanner && await loadScanSession(scanner.id, flow.current.session);
        if (disposed) return;
        if (!session) {
          toast.error(isOnline() ? 'No active session. Start a session first.' :
            'Reconnect to verify the scanner session before continuing.');
          setLocationRef.current('/dashboard');
          return;
        }
        flow.current.session = session;
        activeSessionRef.current = session;
        setActiveSession(session);
      } catch {
        if (disposed) return;
        toast.error('Failed to verify scanner session');
        setLocationRef.current('/dashboard');
      }
    };
    void load();
    return () => {
      disposed = true;
      activeSessionRef.current = null;
    };
  }, [flow, scanner]);

  // Manual entry owns the input while open. Cancel pending camera startup
  // and ignore late decoder callbacks when switching modes or leaving /scan.
  useEffect(() => {
    manualRef.current = showManual;
    if (!activeSession || showManual) return;
    const timer = setTimeout(() => void startScanner(), 300);
    return () => {
      clearTimeout(timer);
      void stopScanner();
    };
  }, [activeSession, showManual]);

  const startScanner = async () => {
    if (!activeSessionRef.current || showManual || html5QrCodeRef.current) return;
    await cameraRelease.current;
    if (!activeSessionRef.current || manualRef.current || html5QrCodeRef.current) return;
    const qr = new Html5Qrcode(scannerDivId);
    html5QrCodeRef.current = qr;
    try {
      await qr.start(
        { facingMode: 'environment' },
        { fps: 10, qrbox: { width: 240, height: 240 } },
        text => {
          if (html5QrCodeRef.current === qr) void onScanSuccess(text);
        },
        onScanError
      );
      if (html5QrCodeRef.current !== qr) {
        // Permission may have been granted after switching to manual entry.
        await releaseCamera(qr, document.getElementById(scannerDivId)?.querySelector('video'));
        return;
      }
      setIsScanning(true);
      setCameraError(null);
      detectTorch();
    } catch (err: any) {
      if (html5QrCodeRef.current !== qr) return;
      html5QrCodeRef.current = null;
      setCameraError(err?.message || 'Failed to access camera');
    }
  };

  /** Returns the live camera MediaStreamTrack started by html5-qrcode, if any. */
  const getVideoTrack = (): MediaStreamTrack | null => {
    const video = document.getElementById(scannerDivId)?.querySelector('video');
    const stream = (video as HTMLVideoElement | null)?.srcObject as MediaStream | null;
    return stream?.getVideoTracks?.()[0] ?? null;
  };

  const detectTorch = () => {
    try {
      const track = getVideoTrack();
      const caps = track?.getCapabilities?.() as (MediaTrackCapabilities & { torch?: boolean }) | undefined;
      setTorchAvailable(Boolean(caps && 'torch' in caps && caps.torch));
    } catch { setTorchAvailable(false); }
  };

  const toggleTorch = async () => {
    const track = getVideoTrack();
    if (!track) return;
    const next = !torchOn;
    try {
      const torch: MediaTrackConstraintSet & { torch: boolean } = { torch: next };
      await track.applyConstraints({ advanced: [torch] });
      setTorchOn(next);
    } catch {
      toast.error('Torch not available on this device');
      setTorchAvailable(false);
    }
  };

  const stopScanner = async () => {
    const qr = html5QrCodeRef.current;
    html5QrCodeRef.current = null;
    if (qr) {
      const video = document.getElementById(scannerDivId)?.querySelector('video');
      cameraRelease.current = releaseCamera(qr, video);
    }
    await cameraRelease.current;
    setIsScanning(false);
    setTorchOn(false);
    setTorchAvailable(false);
  };

  const processValidation = useCallback(async (decodedText: string) => {
    const session = activeSessionRef.current; // use ref to avoid stale closure
    if (!session || processingRef.current) return;
    processingRef.current = true;
    setIsProcessing(true);

    try {
      let result: any;
      if (shouldUseOfflineValidation()) {
        result = await validateTicketOffline(decodedText, session.event_id, session.id, session.scanner_id);
      } else {
        result = await scannerApi.validateTicket({
          ticket_code: decodedText,
          event_id: session.event_id,
        });
      }

      if (activeSessionRef.current !== session) return;
      if (result.success && result.valid && !result.already_validated) {
        if (result.offline) feedbackProvisional(); else feedbackValid();
        const successData = {
          success: true,
          valid: true,
          offline: result.offline === true,
          already_validated: result.already_validated || false,
          message: result.message || 'Ticket validated successfully',
          serial_number: result.serial_number,
          ticket_id: result.ticket_id,
          holder_name: result.holder_name,
          ticket_tier: result.ticket_type,
          validated_at: result.validation_time,
        };
        flow.current.result = successData;
        setLocationRef.current('/validation-success');
      } else {
        if (result.already_validated) feedbackDuplicate(); else feedbackInvalid();
        const errorData = {
          success: false,
          valid: false,
          already_validated: result.already_validated || false,
          message: result.message || 'Invalid ticket',
          serial_number: result.serial_number,
          ticket_id: result.ticket_id,
          error: result.already_validated ? 'ALREADY_VALIDATED' : 'INVALID',
        };
        flow.current.result = errorData;
        setLocationRef.current('/validation-error');
      }
    } catch (err: any) {
      if (activeSessionRef.current !== session) return;
      feedbackInvalid();
      const msg = err?.response?.data?.error || err?.message || 'Failed to validate ticket';
      const sysErrorData = {
        success: false,
        valid: false,
        already_validated: false,
        message: msg,
        error: 'SYSTEM_ERROR',
      };
      flow.current.result = sysErrorData;
      setLocationRef.current('/validation-error');
    } finally {
      processingRef.current = false;
      setIsProcessing(false);
    }
  }, [flow]);

  const onScanSuccess = async (decodedText: string) => {
    await stopScanner();
    await processValidation(decodedText);
  };

  const onScanError = (msg: string) => {
    if (!msg.includes('NotFoundException')) console.warn('Scan error:', msg);
  };

  const handleManualSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!manualCode.trim()) return;
    setIsSubmittingManual(true);
    await stopScanner();
    await processValidation(manualCode.trim());
    setManualCode('');
    setIsSubmittingManual(false);
  };

  const handleBack = async () => {
    await stopScanner();
    setLocation('/dashboard');
  };

  return (
    <div className="min-h-screen bg-black flex flex-col relative overflow-hidden">

      {/* Floating Header */}
      <header
        className="absolute top-0 left-0 right-0 z-30 flex items-center justify-between px-4 py-4"
        style={{
          background: 'linear-gradient(to bottom, rgba(0,0,0,0.75) 0%, transparent 100%)',
        }}
      >
        <button
          onClick={handleBack}
          className="w-10 h-10 rounded-2xl flex items-center justify-center"
          style={{
            background: 'rgba(255,255,255,0.12)',
            backdropFilter: 'blur(8px)',
            border: '1px solid rgba(255,255,255,0.15)',
            color: 'white',
          }}
        >
          <ArrowLeft size={18} />
        </button>

        <div className="text-center">
          <p
            style={{
              fontFamily: 'Space Grotesk, sans-serif',
              fontSize: '15px',
              fontWeight: 700,
              color: 'white',
              lineHeight: 1.2,
            }}
          >
            Scan Ticket
          </p>
          {activeSession?.event_name && (
            <p style={{ fontSize: '11px', color: 'rgba(255,255,255,0.65)', lineHeight: 1.2 }}>
              {activeSession.event_name}
            </p>
          )}
        </div>

        <div className="flex items-center gap-2">
          {torchAvailable && (
            <button
              onClick={toggleTorch}
              aria-label="Toggle flashlight"
              className="w-10 h-10 rounded-2xl flex items-center justify-center"
              style={{
                background: torchOn ? 'rgba(245,158,11,0.3)' : 'rgba(255,255,255,0.12)',
                backdropFilter: 'blur(8px)',
                border: `1px solid ${torchOn ? 'rgba(245,158,11,0.5)' : 'rgba(255,255,255,0.15)'}`,
                color: torchOn ? '#F59E0B' : 'white',
              }}
            >
              <Flashlight size={17} />
            </button>
          )}
          <button
            onClick={() => setShowManual(!showManual)}
            aria-label="Manual entry"
            className="w-10 h-10 rounded-2xl flex items-center justify-center"
            style={{
              background: showManual ? 'rgba(245,158,11,0.3)' : 'rgba(255,255,255,0.12)',
              backdropFilter: 'blur(8px)',
              border: `1px solid ${showManual ? 'rgba(245,158,11,0.5)' : 'rgba(255,255,255,0.15)'}`,
              color: showManual ? '#F59E0B' : 'white',
            }}
          >
            <Keyboard size={17} />
          </button>
        </div>
      </header>

      {/* Pending offline-sync pill — shows scans queued for the server with a manual sync */}
      {pendingSync > 0 && (
        <button
          onClick={handleManualSync}
          className="absolute top-20 right-4 z-30 flex items-center gap-1.5 px-3 py-1.5 rounded-full"
          style={{
            background: 'rgba(245,158,11,0.2)',
            border: '1px solid rgba(245,158,11,0.45)',
            backdropFilter: 'blur(8px)',
            color: '#F59E0B',
            fontSize: '11px',
            fontWeight: 700,
          }}
        >
          {isSyncing ? <RefreshCw size={12} className="animate-spin" /> : <CloudUpload size={12} />}
          {pendingSync} to sync
        </button>
      )}

      {/* Camera / QR Reader */}
      <div className="flex-1 relative">
        <div
          id={scannerDivId}
          className="w-full"
          style={{ minHeight: '100vh' }}
        />

        {/* Scan frame overlay */}
        {isScanning && !isProcessing && !showManual && (
          <div className="absolute inset-0 flex items-center justify-center pointer-events-none">
            {/* Vignette */}
            <div
              className="absolute inset-0"
              style={{
                background: 'radial-gradient(ellipse 280px 280px at center, transparent 0%, rgba(0,0,0,0.65) 100%)',
              }}
            />
            {/* Amber corner brackets */}
            <div className="relative w-64 h-64">
              {/* TL */}
              <div className="absolute top-0 left-0 w-12 h-12" style={{ borderTop: '3px solid #F59E0B', borderLeft: '3px solid #F59E0B', borderRadius: '6px 0 0 0' }} />
              {/* TR */}
              <div className="absolute top-0 right-0 w-12 h-12" style={{ borderTop: '3px solid #F59E0B', borderRight: '3px solid #F59E0B', borderRadius: '0 6px 0 0' }} />
              {/* BL */}
              <div className="absolute bottom-0 left-0 w-12 h-12" style={{ borderBottom: '3px solid #F59E0B', borderLeft: '3px solid #F59E0B', borderRadius: '0 0 0 6px' }} />
              {/* BR */}
              <div className="absolute bottom-0 right-0 w-12 h-12" style={{ borderBottom: '3px solid #F59E0B', borderRight: '3px solid #F59E0B', borderRadius: '0 0 6px 0' }} />
              {/* Scan line */}
              <div
                className="absolute left-3 right-3 h-0.5"
                style={{
                  background: 'linear-gradient(90deg, transparent, #F59E0B, transparent)',
                  animation: 'scanLine 2s ease-in-out infinite',
                }}
              />
            </div>
          </div>
        )}

        {/* Processing overlay */}
        {isProcessing && (
          <div className="absolute inset-0 flex items-center justify-center z-20" style={{ background: 'rgba(0,0,0,0.85)' }}>
            <div className="text-center">
              <div
                className="w-20 h-20 rounded-3xl flex items-center justify-center mx-auto mb-4"
                style={{
                  background: 'rgba(245,158,11,0.15)',
                  border: '2px solid rgba(245,158,11,0.4)',
                  boxShadow: '0 0 40px rgba(245,158,11,0.2)',
                }}
              >
                <Loader2 size={36} style={{ color: '#F59E0B', animation: 'spin 0.8s linear infinite' }} />
              </div>
              <p
                style={{
                  fontFamily: 'Space Grotesk, sans-serif',
                  fontSize: '16px',
                  fontWeight: 700,
                  color: 'white',
                  marginBottom: '4px',
                }}
              >
                Validating...
              </p>
              <p style={{ fontSize: '13px', color: 'rgba(255,255,255,0.5)' }}>Checking ticket authenticity</p>
            </div>
          </div>
        )}

        {/* Camera error overlay — hide when manual is active */}
        {cameraError && !showManual && (
          <div className="absolute inset-0 flex items-center justify-center z-20 p-6" style={{ background: 'rgba(0,0,0,0.92)' }}>
            <div className="text-center max-w-xs w-full">
              <div
                className="w-16 h-16 rounded-3xl flex items-center justify-center mx-auto mb-4"
                style={{ background: 'rgba(244,63,94,0.15)', border: '1px solid rgba(244,63,94,0.3)' }}
              >
                <AlertCircle size={28} style={{ color: '#F43F5E' }} />
              </div>
              <p
                style={{
                  fontFamily: 'Space Grotesk, sans-serif',
                  fontSize: '18px',
                  fontWeight: 700,
                  color: 'white',
                  marginBottom: '8px',
                }}
              >
                Camera Access Required
              </p>
              <p style={{ fontSize: '13px', color: 'rgba(255,255,255,0.55)', marginBottom: '24px', lineHeight: 1.5 }}>
                {cameraError}
              </p>
              <div className="space-y-2">
                <button
                  onClick={startScanner}
                  className="w-full h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold"
                  style={{
                    background: 'linear-gradient(135deg, #F59E0B 0%, #D97706 100%)',
                    color: 'oklch(0.13 0.025 245)',
                    fontSize: '14px',
                    fontFamily: 'Space Grotesk, sans-serif',
                  }}
                >
                  <Camera size={18} />
                  Try Again
                </button>
                <button
                  onClick={() => setShowManual(true)}
                  className="w-full h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold"
                  style={{
                    background: 'rgba(255,255,255,0.08)',
                    border: '1px solid rgba(255,255,255,0.15)',
                    color: 'rgba(255,255,255,0.85)',
                    fontSize: '14px',
                    fontFamily: 'Space Grotesk, sans-serif',
                  }}
                >
                  <Keyboard size={18} />
                  Enter Code Manually
                </button>
              </div>
            </div>
          </div>
        )}

        {/* Offline badge */}
        {offline && (
          <div
            className="absolute top-20 left-1/2 -translate-x-1/2 flex items-center gap-1.5 px-3 py-1.5 rounded-full z-20"
            style={{
              background: 'rgba(245,158,11,0.2)',
              border: '1px solid rgba(245,158,11,0.4)',
              backdropFilter: 'blur(8px)',
            }}
          >
            <WifiOff size={12} style={{ color: '#F59E0B' }} />
            <span style={{ fontSize: '11px', fontWeight: 600, color: '#F59E0B' }}>Offline Mode</span>
          </div>
        )}
      </div>

      {/* Bottom sheet — instructions or manual entry */}
      <div
        className="relative z-20"
        style={{
          background: 'oklch(0.16 0.025 245)',
          borderTop: '1px solid oklch(0.24 0.025 245)',
          borderRadius: '24px 24px 0 0',
          padding: showManual ? '20px 20px 32px' : '16px 20px 32px',
        }}
      >
        {/* Drag handle */}
        <div
          className="w-10 h-1 rounded-full mx-auto mb-4"
          style={{ background: 'oklch(0.30 0.025 245)' }}
        />

        {showManual ? (
          <form onSubmit={handleManualSubmit}>
            <div className="flex items-center justify-between mb-3">
              <p
                style={{
                  fontFamily: 'Space Grotesk, sans-serif',
                  fontSize: '15px',
                  fontWeight: 700,
                  color: 'oklch(0.97 0.005 240)',
                }}
              >
                Enter Ticket Code
              </p>
              <button
                type="button"
                onClick={() => { setShowManual(false); setManualCode(''); }}
                className="w-7 h-7 rounded-lg flex items-center justify-center"
                style={{ background: 'oklch(0.24 0.025 245)', color: 'oklch(0.55 0.015 240)' }}
              >
                <X size={14} />
              </button>
            </div>

            <textarea
              value={manualCode}
              onChange={(e) => setManualCode(e.target.value)}
              placeholder="Paste or type the ticket QR code (JWT)..."
              autoFocus
              rows={3}
              className="w-full rounded-2xl px-4 py-3 font-mono resize-none mb-3"
              style={{
                background: 'oklch(0.20 0.025 245)',
                border: '1px solid oklch(0.28 0.025 245)',
                color: 'oklch(0.97 0.005 240)',
                fontSize: '12px',
                outline: 'none',
                lineHeight: 1.5,
              }}
            />

            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => { setShowManual(false); setManualCode(''); }}
                className="flex-1 h-12 rounded-2xl font-semibold"
                style={{
                  background: 'oklch(0.22 0.025 245)',
                  border: '1px solid oklch(0.28 0.025 245)',
                  color: 'oklch(0.70 0.015 240)',
                  fontSize: '14px',
                  fontFamily: 'Space Grotesk, sans-serif',
                }}
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={!activeSession || !manualCode.trim() || isSubmittingManual}
                className="flex-1 h-12 rounded-2xl flex items-center justify-center gap-2 font-semibold"
                style={{
                  background: manualCode.trim() ? 'linear-gradient(135deg, #F59E0B 0%, #D97706 100%)' : 'oklch(0.22 0.025 245)',
                  color: manualCode.trim() ? 'oklch(0.13 0.025 245)' : 'oklch(0.45 0.015 240)',
                  fontSize: '14px',
                  fontFamily: 'Space Grotesk, sans-serif',
                  transition: 'all 150ms ease',
                }}
              >
                {isSubmittingManual ? (
                  <Loader2 size={18} className="animate-spin" />
                ) : (
                  'Validate'
                )}
              </button>
            </div>
          </form>
        ) : (
          <div className="text-center">
            <p
              style={{
                fontFamily: 'Space Grotesk, sans-serif',
                fontSize: '14px',
                fontWeight: 600,
                color: 'oklch(0.97 0.005 240)',
                marginBottom: '4px',
              }}
            >
              {isScanning ? 'Position QR code within the frame' : 'Initialising camera...'}
            </p>
            <p style={{ fontSize: '12px', color: 'oklch(0.50 0.015 240)', marginBottom: '12px' }}>
              Camera will scan automatically
            </p>
            <button
              onClick={() => setShowManual(true)}
              style={{
                fontSize: '12px',
                fontWeight: 600,
                color: '#F59E0B',
                background: 'none',
                border: 'none',
                cursor: 'pointer',
              }}
            >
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
        @keyframes spin {
          from { transform: rotate(0deg); }
          to { transform: rotate(360deg); }
        }
      `}</style>
    </div>
  );
}
