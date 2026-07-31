import { useCallback, useEffect, useState } from 'react';
import { AlertTriangle, ArrowLeft, Check, RefreshCw } from 'lucide-react';
import { useLocation } from 'wouter';
import { toast } from 'sonner';

import {
  acknowledgeSyncConflict,
  getSyncConflicts,
  type SyncConflict,
} from '@/lib/offlineDB';
import { syncOfflineQueue } from '@/lib/offlineSync';

export default function OfflineConflicts() {
  const [, setLocation] = useLocation();
  const [conflicts, setConflicts] = useState<SyncConflict[]>([]);
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setConflicts(await getSyncConflicts());
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const reconcileNow = async () => {
    setSyncing(true);
    try {
      const summary = await syncOfflineQueue();
      if (summary.failed > 0) toast.error(`${summary.failed} scan(s) still pending reconciliation`);
      else toast.success('Offline queue reconciled');
      await load();
    } finally {
      setSyncing(false);
    }
  };

  const acknowledge = async (id: string) => {
    await acknowledgeSyncConflict(id);
    setConflicts((current) => current.filter((conflict) => conflict.id !== id));
    toast.success('Conflict acknowledged');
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
            disabled={syncing || !navigator.onLine}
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
              Offline admission conflicts
            </h1>
          </div>
          <p className="text-sm" style={{ color: 'oklch(0.60 0.015 240)' }}>
            These tickets were provisionally admitted while offline but were later rejected or reported as already redeemed by the server. A supervisor should review and acknowledge each incident.
          </p>
        </div>

        {loading ? (
          <div className="py-16 text-center" style={{ color: 'oklch(0.60 0.015 240)' }}>Loading conflicts…</div>
        ) : conflicts.length === 0 ? (
          <div className="rounded-2xl p-8 text-center" style={{ background: 'oklch(0.18 0.025 245)', border: '1px solid oklch(0.26 0.025 245)' }}>
            <Check className="mx-auto mb-3" size={30} color="#10B981" />
            <p className="font-bold" style={{ color: 'oklch(0.95 0.005 240)' }}>No unacknowledged conflicts</p>
            <p className="mt-1 text-sm" style={{ color: 'oklch(0.55 0.015 240)' }}>All provisional admissions currently agree with the server record.</p>
          </div>
        ) : (
          <div className="space-y-3">
            {conflicts.map((conflict) => (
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
