/**
 * Offline sync driver.
 *
 * Sync runs in the authenticated app on startup, reconnect and session start.
 * The server remains authoritative. Provisional admissions rejected during
 * reconciliation are persisted in a conflict ledger instead of disappearing.
 */

import { scannerApi } from './api';
import {
  cacheEventManifest,
  getOfflineValidation,
  getSyncQueue,
  markValidationReconciled,
  removeFromSyncQueue,
  saveSyncConflict,
} from './offlineDB';
import { isOnline } from './registerServiceWorker';

let syncing = false;

export interface OfflineSyncSummary {
  synced: number;
  failed: number;
  conflicts: number;
}

/** Drain the offline validation queue to the server. Safe to call repeatedly. */
export async function syncOfflineQueue(): Promise<OfflineSyncSummary> {
  if (syncing || !isOnline()) return { synced: 0, failed: 0, conflicts: 0 };
  syncing = true;
  try {
    const queue = await getSyncQueue();
    if (queue.length === 0) return { synced: 0, failed: 0, conflicts: 0 };

    const payload = queue.map((item) => ({
      client_validation_id: item.id,
      ticket_code: item.ticket_code,
      event_id: item.event_id,
      validated_at: new Date(item.validated_at).toISOString(),
    }));

    let synced = 0;
    let failed = 0;
    let conflicts = 0;
    try {
      const results = await scannerApi.syncOfflineBatch(payload);
      const byId = new Map(results.map((result) => [result.client_validation_id, result]));

      for (const item of queue) {
        const serverResult = byId.get(item.id);
        if (!serverResult) {
          failed++;
          continue;
        }

        const local = await getOfflineValidation(item.id);
        await markValidationReconciled(item.id, serverResult);

        // A gate operator was shown a provisional green admission, but the
        // server later rejected it or reported that another scanner had already
        // redeemed it. Preserve the incident for supervisor acknowledgement.
        if (local?.result === 'valid' && (!serverResult.valid || serverResult.already_validated)) {
          await saveSyncConflict({
            id: item.id,
            ticket_id: local.ticket_id,
            serial_number: local.serial_number,
            event_id: item.event_id,
            session_id: item.session_id,
            validated_at: item.validated_at,
            reconciled_at: Date.now(),
            local_result: local.result,
            server_valid: serverResult.valid,
            server_already_validated: serverResult.already_validated,
            server_message: serverResult.message,
            acknowledged: false,
          });
          conflicts++;
        }

        // An acknowledged result is reconciled and no longer needs retrying.
        // The full local audit and any conflict remain durable in IndexedDB.
        await removeFromSyncQueue(item.id);
        synced++;
      }
    } catch (error) {
      console.warn('[Offline] Batch sync failed; will retry later:', error);
      failed = queue.length;
    }

    if (synced > 0) console.log(`[Offline] Reconciled ${synced} offline validation(s)`);
    if (conflicts > 0) console.warn(`[Offline] ${conflicts} provisional admission conflict(s) require review`);
    return { synced, failed, conflicts };
  } finally {
    syncing = false;
  }
}

/**
 * Pre-download and cache the offline manifest for an event.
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
  } catch (error) {
    console.warn('[Offline] Failed to cache event manifest:', error);
  }
  return false;
}
