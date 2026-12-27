import { useEffect, useState } from 'react';
import { AlertTriangle, ArrowLeft, Check, RefreshCw } from 'lucide-react';
import { useLocation } from 'wouter';
import { toast } from 'sonner';

import { useAuth } from '@/contexts/AuthContext';
import { acknowledgeSyncConflict } from '@/lib/offlineDB';
import { useOfflineReview } from '@/lib/useOfflineReview';
import { syncOfflineQueue } from '@/lib/offlineSync';

export default function OfflineConflicts() {
  const [, setLocation] = useLocation();
  const { scanner } = useAuth();
  const { review, refresh, error } = useOfflineReview(scanner?.id);
  const [syncing, setSyncing] = useState(false);
  const [online, setOnline] = useState(navigator.onLine);

  useEffect(() => {
    const update = () => setOnline(navigator.onLine);
    window.addEventListener('online', update);
    window.addEventListener('offline', update);
    return () => {
      window.removeEventListener('online', update);
      window.removeEventListener('offline', update);
    };
  }, []);

  const reconcileNow = async () => {
    setSyncing(true);
    try {
      await syncOfflineQueue();
      const state = await refresh();
      if (!state) toast.error('Unable to verify offline scans');
      else if (state.pending) toast.warning('Scans still pending. Keep this device for supervisor review.');
      else if (state.conflicts.length || state.restricted) toast.warning('Offline scans need review');
      else toast.success('No pending scans or open conflicts');
    } catch {
      toast.error('Cannot sync offline scans. Keep this device for supervisor review.');
    } finally {
      setSyncing(false);
    }
  };

  const acknowledge = async (id: string) => {
    if (!scanner?.id) return;
    try {
      await acknowledgeSyncConflict(id, scanner.id);
      await refresh();
      toast.success('Conflict acknowledged');
    } catch {
      toast.error('Could not acknowledge this conflict.');
    }
  };

  return (
    <div className="min-h-screen px-4 py-5" style={{ background: 'oklch(0.13 0.025 245)' }}>
      <div className="mx-auto w-full max-w-2xl">
        <header className="mb-5 flex items-center justify-between gap-3">
          <button
            type="button"
            onClick={() => setLocation('/dashboard')}
            className="inline-flex items-center gap-2 rounded-xl px-3 py-2 text-sm font-semibold"
            style={{ background: 'oklch(0.20 0.025 245)', color: 'oklch(0.92 0.01 240)' }}
          >
            <ArrowLeft size={16} /> Dashboard
          </button>
          <button
            type="button"
            onClick={reconcileNow}
            disabled={syncing || !online}
            className="inline-flex items-center gap-2 rounded-xl px-3 py-2 text-sm font-semibold disabled:opacity-50"
            style={{ background: 'rgba(245,158,11,0.15)', color: '#F59E0B', border: '1px solid rgba(245,158,11,0.3)' }}
          >
            <RefreshCw size={16} className={syncing ? 'animate-spin' : ''} /> Reconcile
          </button>
        </header>

        <div className="mb-5">
          <div className="mb-2 flex items-center gap-2">
            <AlertTriangle size={22} color="#F59E0B" />
            <h1 className="text-2xl font-black" style={{ color: 'oklch(0.97 0.005 240)' }}>
              Review offline scans
            </h1>
          </div>
          <p className="text-sm" style={{ color: 'oklch(0.60 0.015 240)' }}>
            Offline admissions are provisional. A supervisor should review each conflict before acknowledging it.
          </p>
        </div>

        {error && <p role="alert" className="text-amber-200">Cannot check offline scans. Keep this device for supervisor review.</p>}
        {!error && !review && <p role="status" className="text-slate-300">Checking offline scans...</p>}
        {review && review.pending > 0 && (
          <div role="status" className="mb-4 rounded-xl border border-amber-400/40 bg-amber-400/10 p-4 text-amber-200">
            <p className="font-bold">{review.pending} pending on this device</p>
            <p className="mt-1 text-sm">
              Server confirmation is outstanding. Reconnect and select Reconcile with the original scanner account.
              If scans remain pending, keep this device for a supervisor. Do not clear its data.
            </p>
          </div>
        )}
        {review && review.restricted > 0 && (
          <p className="mb-4 rounded-xl bg-amber-400/10 p-4 text-sm text-amber-200">
            {review.restricted} conflict(s) require the original scanner account or supervisor assistance.
          </p>
        )}
        {review && !review.pending && !review.restricted && review.conflicts.length === 0 && (
          <div className="rounded-2xl bg-slate-800 p-8 text-center text-slate-100">
            <Check className="mx-auto mb-3 text-emerald-400" size={30} />
            <p className="font-bold">No pending scans or open conflicts</p>
          </div>
        )}
        {review && review.conflicts.length > 0 && (
          <div className="space-y-3">
            {review.conflicts.map((conflict) => (
              <article
                key={conflict.id}
                className="rounded-2xl p-4"
                style={{ background: 'oklch(0.18 0.025 245)', border: '1px solid rgba(244,63,94,0.35)' }}
              >
                <div className="mb-3 flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <p className="font-mono text-sm font-bold" style={{ color: '#F8FAFC' }}>
                      {conflict.serial_number || conflict.ticket_id || 'Unknown ticket'}
                    </p>
                    <p className="mt-1 text-xs" style={{ color: 'oklch(0.52 0.015 240)' }}>
                      Scanned {new Date(conflict.validated_at).toLocaleString()} · reconciled {new Date(conflict.reconciled_at).toLocaleString()}
                    </p>
                  </div>
                  <span className="rounded-full px-2.5 py-1 text-xs font-bold" style={{ background: 'rgba(244,63,94,0.14)', color: '#FB7185' }}>
                    {conflict.server_already_validated ? 'Duplicate redemption' : 'Server rejected'}
                  </span>
                </div>

                <div className="rounded-xl p-3 text-sm" style={{ background: 'oklch(0.15 0.025 245)', color: 'oklch(0.78 0.015 240)' }}>
                  {conflict.server_message || 'The server did not accept this provisional admission.'}
                </div>

                <div className="mt-3 grid gap-1 text-xs" style={{ color: 'oklch(0.52 0.015 240)' }}>
                  <span>Event: {conflict.event_id}</span>
                  <span>Session: {conflict.session_id}</span>
                  <span>Client validation: {conflict.id}</span>
                </div>

                <button
                  type="button"
                  onClick={() => void acknowledge(conflict.id)}
                  className="mt-4 inline-flex items-center gap-2 rounded-xl px-4 py-2 text-sm font-bold"
                  style={{ background: 'rgba(16,185,129,0.14)', color: '#34D399', border: '1px solid rgba(16,185,129,0.3)' }}
                >
                  <Check size={16} /> Acknowledge reviewed
                </button>
              </article>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
