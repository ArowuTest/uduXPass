/**
 * Offline sync driver.
 *
 * Replaces the old service-worker `sync` stub (which never ran and could not authenticate).
 * Sync happens in the app where the scanner's auth token is available: on app load, on the
 * browser `online` event, and after a session starts. Each queued offline scan is pushed to
 * the server's idempotent batch endpoint; successfully reconciled items are cleared.
 */

import { scannerApi } from './api';
import { cacheEventManifest, getSyncQueue, markValidationSynced, removeFromSyncQueue } from './offlineDB';
import { isOnline } from './registerServiceWorker';

let syncing = false;

/** Drain the offline validation queue to the server. Safe to call repeatedly. */
export async function syncOfflineQueue(): Promise<{ synced: number; failed: number }> {
  if (syncing || !isOnline()) return { synced: 0, failed: 0 };
  syncing = true;
  try {
    const queue = await getSyncQueue();
    if (queue.length === 0) return { synced: 0, failed: 0 };

    const payload = queue.map((q) => ({
      client_validation_id: q.id,
      ticket_code: q.ticket_code,
      event_id: q.event_id,
      validated_at: new Date(q.validated_at).toISOString(),
    }));

    let synced = 0;
    let failed = 0;
    try {
      const results = await scannerApi.syncOfflineBatch(payload);
      const acknowledged = new Set(results.map((r) => r.client_validation_id));
      for (const q of queue) {
        // Any item the server acknowledged (valid, already-redeemed conflict, or invalid) is
        // reconciled — the server is the source of truth — so clear it from the queue.
        if (acknowledged.has(q.id)) {
          await markValidationSynced(q.id);
          await removeFromSyncQueue(q.id);
          synced++;
        } else {
          failed++;
        }
      }
    } catch (err) {
      // Whole batch failed (network/auth/no active session) — keep the queue for next attempt.
      console.warn('[Offline] Batch sync failed; will retry later:', err);
      failed = queue.length;
    }
    if (synced > 0) console.log(`[Offline] Synced ${synced} offline validation(s)`);
    return { synced, failed };
  } finally {
    syncing = false;
  }
}

/**
 * Pre-download and cache the offline manifest (public key + ticket list) for an event.
 * Best-effort: failures are logged but do not block starting a session.
 */
export async function cacheManifestForEvent(eventId: string): Promise<boolean> {
  try {
    const manifest = await scannerApi.getEventManifest(eventId);
    if (manifest?.public_key_pem) {
      await cacheEventManifest(manifest.event_id, manifest.public_key_pem, manifest.tickets || []);
      console.log(`[Offline] Cached manifest for event ${eventId}: ${manifest.tickets?.length ?? 0} tickets`);
      return true;
    }
  } catch (err) {
    console.warn('[Offline] Failed to cache event manifest:', err);
  }
  return false;
}
