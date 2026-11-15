/**
 * Offline sync driver.
 *
 * The server remains authoritative. Offline admission is only provisional and
 * is bound to the exact Ed25519-signed manifest lease that was active when the
 * scan was captured.
 */

import { scannerApi } from './api';
import { getEventManifestPage } from './manifestApi';
import {
  canonicalLeaseText,
  leaseFromSignedPage,
  verifyCompleteSignedManifest,
  type SignedManifestTicketLike,
  type SignedOfflineLease,
} from './offlineAuthority';
import {
  activateEventManifest,
  appendEventManifestPage,
  beginEventManifestStage,
  getOfflineValidation,
  getSyncQueue,
  markValidationReconciled,
  removeFromSyncQueue,
  saveSyncConflict,
  type SyncQueueItem,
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

function isRetryableSyncFailure(result: { result?: string; valid: boolean; already_validated: boolean }): boolean {
  if (result.valid || result.already_validated) return false;
  return result.result === 'UNAVAILABLE' || result.result === 'PENDING';
}

function chunks<T>(items: T[], size: number): T[][] {
  const result: T[][] = [];
  for (let index = 0; index < items.length; index += size) {
    result.push(items.slice(index, index + size));
  }
  return result;
}

function queueAuthorityComplete(item: Partial<SyncQueueItem>): item is SyncQueueItem {
  return Boolean(
    item.id &&
    item.event_id &&
    item.manifest_session_id &&
    item.manifest_id &&
    item.lease_id &&
    item.lease_token,
  );
}

function authorityKey(item: SyncQueueItem): string {
  return [
    item.event_id,
    item.manifest_session_id,
    item.manifest_id,
    item.lease_id,
    item.lease_token,
  ].join('|');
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

    // Pre-v5 queue rows did not retain signed authority evidence. They cannot be
    // safely replayed into the new reconciliation endpoint. Preserve any locally
    // admitted ticket as a conflict for operator review, then remove the
    // unreplayable queue item so it does not spin forever.
    const signedQueue: SyncQueueItem[] = [];
    for (const raw of queue) {
      if (queueAuthorityComplete(raw)) {
        signedQueue.push(raw);
        continue;
      }
      const local = await getOfflineValidation(raw.id);
      const message = 'Legacy offline scan lacks signed manifest authority and requires manual review.';
      await markValidationReconciled(raw.id, {
        valid: false,
        already_validated: false,
        message,
      });
      if (local?.result === 'valid') {
        await saveSyncConflict({
          id: raw.id,
          ticket_id: local.ticket_id,
          serial_number: local.serial_number,
          event_id: raw.event_id,
          session_id: raw.session_id,
          validated_at: raw.validated_at,
          reconciled_at: Date.now(),
          local_result: local.result,
          server_valid: false,
          server_already_validated: false,
          server_message: message,
          acknowledged: false,
        });
        conflicts++;
      }
      await removeFromSyncQueue(raw.id);
      failed++;
    }

    const groups = new Map<string, SyncQueueItem[]>();
    for (const item of signedQueue) {
      const key = authorityKey(item);
      const group = groups.get(key);
      if (group) group.push(item);
      else groups.set(key, [item]);
    }

    for (const group of groups.values()) {
      for (const batch of chunks(group, OFFLINE_SYNC_BATCH_SIZE)) {
        const first = batch[0];
        const authority = {
          manifest_session_id: first.manifest_session_id,
          manifest_id: first.manifest_id,
          lease_token: first.lease_token,
        };
        const payload = batch.map((item) => ({
          client_validation_id: item.id,
          ticket_code: item.ticket_code,
          event_id: item.event_id,
          validated_at: new Date(item.validated_at).toISOString(),
        }));

        try {
          const results = await scannerApi.syncOfflineBatch(authority, payload);
          const byId = new Map(results.map((result) => [result.client_validation_id, result]));

          for (const item of batch) {
            const serverResult = byId.get(item.id);
            if (!serverResult) {
              failed++;
              continue;
            }
            if (isRetryableSyncFailure(serverResult)) {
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
          console.warn('[Offline] Signed batch reconciliation failed; items remain queued:', error);
          failed += batch.length;
          if (!isOnline()) break;
        }
      }
      if (!isOnline()) break;
    }

    if (synced > 0) console.log(`[Offline] Reconciled ${synced} offline validation(s)`);
    if (conflicts > 0) console.warn(`[Offline] ${conflicts} provisional admission conflict(s) require review`);
    return { synced, failed, conflicts };
  } finally {
    syncing = false;
  }
}

/**
 * Download and verify one complete signed manifest generation. The previous
 * active manifest remains untouched until every page, lease signature and the
 * global manifest digest have been verified.
 */
export async function cacheManifestForEvent(eventId: string): Promise<boolean> {
  if (manifestDownload) return manifestDownload;

  manifestDownload = (async () => {
    try {
      const pending = await getSyncQueue();
      if (pending.length > 0) {
        console.log(`[Offline] Skipping manifest refresh - ${pending.length} scan(s) awaiting reconciliation`);
        return true;
      }

      await beginEventManifestStage();

      let page = 1;
      let totalPages = 1;
      let totalTickets = 0;
      let downloaded = 0;
      let publicKeyPem = '';
      let lease: SignedOfflineLease | null = null;
      const allTickets: SignedManifestTicketLike[] = [];

      do {
        const manifest = await getEventManifestPage(
          eventId,
          page,
          lease?.pageLimit ?? 2000,
          page > 1 ? lease?.leaseToken : undefined,
        );
        if (manifest.page !== page) throw new Error(`Unexpected manifest page ${manifest.page}`);

        const pageLease = leaseFromSignedPage(manifest);
        if (!lease) {
          lease = pageLease;
          totalPages = manifest.total_pages;
          totalTickets = manifest.total;
          publicKeyPem = manifest.public_key_pem;
        } else {
          if (canonicalLeaseText(pageLease) !== canonicalLeaseText(lease) || pageLease.leaseToken !== lease.leaseToken) {
            throw new Error('Manifest generation changed during download');
          }
          if (
            manifest.total_pages !== totalPages ||
            manifest.total !== totalTickets ||
            manifest.public_key_pem !== publicKeyPem
          ) {
            throw new Error('Manifest metadata changed during download');
          }
        }

        const startOrdinal = downloaded;
        await appendEventManifestPage(eventId, manifest.tickets, startOrdinal);
        allTickets.push(...manifest.tickets);
        downloaded += manifest.tickets.length;
        page++;
      } while (page <= totalPages);

      if (!lease) throw new Error('Signed manifest lease was not issued');
      if (downloaded !== totalTickets || allTickets.length !== totalTickets) {
        throw new Error(`Manifest incomplete: downloaded ${downloaded} of ${totalTickets}`);
      }
      if (!(await verifyCompleteSignedManifest(lease, allTickets))) {
        throw new Error('Complete manifest digest or lease signature is invalid');
      }
      if (Date.now() >= Date.parse(lease.expiresAt)) {
        throw new Error('Signed manifest lease expired before activation');
      }

      const cachedAt = Date.now();
      await activateEventManifest({
        eventId,
        publicKeyPem,
        manifestId: lease.manifestId,
        totalTickets,
        cachedAt,
        lease,
        lastObservedAt: cachedAt,
      });

      console.log(
        `[Offline] Activated signed manifest for event ${eventId}: ${totalTickets} tickets across ${totalPages} page(s)`,
      );
      return true;
    } catch (error) {
      console.warn('[Offline] Failed to cache signed event manifest:', error);
      return false;
    } finally {
      manifestDownload = null;
    }
  })();

  return manifestDownload;
}
