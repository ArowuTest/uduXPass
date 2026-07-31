/**
 * Offline sync driver.
 *
 * Sync runs in the authenticated app on startup, reconnect and session start.
 * The server remains authoritative. Provisional admissions rejected during
 * reconciliation are persisted in a conflict ledger instead of disappearing.
 */

import { scannerApi } from './api';
import { getEventManifestPage } from './manifestApi';
import {
  activateEventManifest,
  appendEventManifestPage,
  beginEventManifestStage,
  getOfflineValidation,
  getSyncQueue,
  markValidationReconciled,
  removeFromSyncQueue,
  saveSyncConflict,
} from './offlineDB';
import { isOnline } from './registerServiceWorker';

const OFFLINE_SYNC_BATCH_SIZE = 100;

let syncing = false;
let manifestDownload: Promise<boolean> | null = null;

export interface OfflineSyncSummary {
  synced: number;
  failed: number;
  conflicts: number;
}

function chunks<T>(items: T[], size: number): T[][] {
  const result: T[][] = [];
  for (let index = 0; index < items.length; index += size) {
    result.push(items.slice(index, index + size));
  }
  return result;
}

/** Drain the offline validation queue to the server. Safe to call repeatedly. */
export async function syncOfflineQueue(): Promise<OfflineSyncSummary> {
  if (syncing || !isOnline()) return { synced: 0, failed: 0, conflicts: 0 };
  syncing = true;
  try {
    const queue = await getSyncQueue();
    if (queue.length === 0) return { synced: 0, failed: 0, conflicts: 0 };

    let synced = 0;
    let failed = 0;
    let conflicts = 0;

    // Keep each request bounded. A large venue can accumulate thousands of
    // offline scans; sending the entire queue as one JSON body would create a
    // second unbounded memory/timeout problem immediately after reconnect.
    for (const batch of chunks(queue, OFFLINE_SYNC_BATCH_SIZE)) {
      const payload = batch.map((item) => ({
        client_validation_id: item.id,
        ticket_code: item.ticket_code,
        event_id: item.event_id,
        validated_at: new Date(item.validated_at).toISOString(),
      }));

      try {
        const results = await scannerApi.syncOfflineBatch(payload);
        const byId = new Map(results.map((result) => [result.client_validation_id, result]));

        for (const item of batch) {
          const serverResult = byId.get(item.id);
          if (!serverResult) {
            failed++;
            continue;
          }

          const local = await getOfflineValidation(item.id);
          await markValidationReconciled(item.id, serverResult);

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

          await removeFromSyncQueue(item.id);
          synced++;
        }
      } catch (error) {
        console.warn('[Offline] Batch sync failed; remaining items will retry later:', error);
        failed += batch.length;
        // Continue to later chunks only while online; a transport failure normally
        // means all following requests would fail and waste battery/data.
        if (!isOnline()) break;
      }
    }

    if (synced > 0) console.log(`[Offline] Reconciled ${synced} offline validation(s)`);
    if (conflicts > 0) console.warn(`[Offline] ${conflicts} provisional admission conflict(s) require review`);
    return { synced, failed, conflicts };
  } finally {
    syncing = false;
  }
}

/**
 * Download the manifest in bounded pages and write each page directly to an
 * IndexedDB staging store. The previous complete manifest remains active until
 * every page has arrived and the staged snapshot is atomically activated.
 */
export async function cacheManifestForEvent(eventId: string): Promise<boolean> {
  if (manifestDownload) return manifestDownload;

  manifestDownload = (async () => {
    try {
      await beginEventManifestStage();

      let page = 1;
      let totalPages = 1;
      let totalTickets = 0;
      let downloaded = 0;
      let publicKeyPem = '';
      let generatedAt = '';

      do {
        const manifest = await getEventManifestPage(eventId, page);
        if (manifest.page !== page) throw new Error(`Unexpected manifest page ${manifest.page}`);
        if (!manifest.public_key_pem) throw new Error('Manifest public key missing');

        if (!publicKeyPem) publicKeyPem = manifest.public_key_pem;
        if (publicKeyPem !== manifest.public_key_pem) {
          throw new Error('Manifest signing key changed during download');
        }

        totalPages = manifest.total_pages;
        totalTickets = manifest.total;
        generatedAt = manifest.generated_at || generatedAt;
        await appendEventManifestPage(eventId, manifest.tickets);
        downloaded += manifest.tickets.length;
        page++;
      } while (page <= totalPages);

      if (downloaded !== totalTickets) {
        throw new Error(`Manifest incomplete: downloaded ${downloaded} of ${totalTickets}`);
      }

      const manifestId = `${eventId}:${generatedAt || Date.now()}:${totalTickets}`;
      await activateEventManifest({
        eventId,
        publicKeyPem,
        manifestId,
        totalTickets,
        cachedAt: Date.now(),
      });
      console.log(`[Offline] Activated manifest for event ${eventId}: ${totalTickets} tickets across ${totalPages} page(s)`);
      return true;
    } catch (error) {
      console.warn('[Offline] Failed to cache event manifest:', error);
      return false;
    } finally {
      manifestDownload = null;
    }
  })();

  return manifestDownload;
}
