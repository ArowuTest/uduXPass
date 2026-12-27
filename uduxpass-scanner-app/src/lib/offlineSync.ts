/**
 * Offline sync driver.
 *
 * PostgreSQL remains final admission authority. Offline admission is provisional
 * and every accepted receipt is bound to the exact server-signed manifest lease,
 * Scanner account, session and Admin-approved device key that existed at capture.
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
  saveOfflineValidation,
  type SyncQueueItem,
} from './offlineDB';
import {
  currentScannerId,
  deviceProofHeaders,
  getLocalDevice,
  getOrCreateLocalDevice,
  reconcileDeviceSubject,
  rotateLocalDevice,
  saveDeviceRegistration,
  type LocalScannerDevice,
} from './deviceIdentity';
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
  for (let index = 0; index < items.length; index += size) result.push(items.slice(index, index + size));
  return result;
}

function queueAuthorityComplete(item: Partial<SyncQueueItem>): item is SyncQueueItem {
  return Boolean(
    item.id &&
    item.event_id &&
    item.session_id &&
    item.scanner_id &&
    item.device_id &&
    item.manifest_session_id &&
    item.manifest_id &&
    item.lease_id &&
    item.lease_token,
  );
}

function authorityKey(item: SyncQueueItem): string {
  return [
    item.scanner_id,
    item.device_id,
    item.event_id,
    item.manifest_session_id,
    item.manifest_id,
    item.lease_id,
    item.lease_token,
  ].join('|');
}

async function registerFreshDevice(scannerId: string): Promise<LocalScannerDevice> {
  const local = await getOrCreateLocalDevice(scannerId);
  const registered = await scannerApi.registerDevice(local.publicKey, 'uduXPass Scanner PWA');
  return saveDeviceRegistration(scannerId, registered);
}

/**
 * Return the current locally-owned device only after the backend confirms it is
 * ACTIVE. A missing/revoked server device generates a new PENDING key rather than
 * silently reusing stale authority.
 */
export async function ensureApprovedScannerDevice(): Promise<LocalScannerDevice | null> {
  const scannerId = currentScannerId();
  if (!scannerId) return null;

  let local = await getOrCreateLocalDevice(scannerId);
  if (!local.deviceId || !local.status) {
    local = await registerFreshDevice(scannerId);
  }

  const devices = await scannerApi.getDevices();
  const serverDevice = local.deviceId
    ? devices.find((device) => device.id === local.deviceId)
    : undefined;

  if (!serverDevice) {
    local = await rotateLocalDevice(scannerId);
    const registered = await scannerApi.registerDevice(local.publicKey, 'uduXPass Scanner PWA');
    await saveDeviceRegistration(scannerId, registered);
    return null;
  }

  local = await saveDeviceRegistration(scannerId, serverDevice);
  if (local.status === 'ACTIVE') return local;

  if (local.status === 'REVOKED') {
    const rotated = await rotateLocalDevice(scannerId);
    const registered = await scannerApi.registerDevice(rotated.publicKey, 'uduXPass Scanner PWA');
    await saveDeviceRegistration(scannerId, registered);
  }
  return null;
}

async function preserveLegacyQueueForReview(raw: SyncQueueItem): Promise<boolean> {
  const local = await getOfflineValidation(raw.id);
  const message = 'Offline scan lacks complete approved-device manifest authority and requires manual review.';
  await markValidationReconciled(raw.id, {
    valid: false,
    already_validated: false,
    message,
  });
  let conflict = false;
  if (local?.result === 'valid') {
    await saveSyncConflict({
      id: raw.id,
      scanner_id: raw.scanner_id,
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
    conflict = true;
  }
  await removeFromSyncQueue(raw.id);
  return conflict;
}

/** Drain the offline validation queue. Safe to call repeatedly. */
export async function syncOfflineQueue(): Promise<OfflineSyncSummary> {
  // IndexedDB is shared by every operator on a handset. A queue must never
  // initiate authentication or submit another operator's receipts.
  const owner = currentScannerId();
  const signedIn = () => currentScannerId() === owner && !!sessionStorage.getItem('scanner_token');
  if (!owner || !signedIn() || syncing || !isOnline()) return { synced: 0, failed: 0, conflicts: 0 };
  syncing = true;
  try {
    const queue = await getSyncQueue();
    if (queue.length === 0) return { synced: 0, failed: 0, conflicts: 0 };

    let synced = 0;
    let failed = 0;
    let conflicts = 0;
    const signedQueue: SyncQueueItem[] = [];

    for (const raw of queue) {
      if (!signedIn()) break;
      if (raw.scanner_id !== owner) {
        failed++;
        continue;
      }
      if (queueAuthorityComplete(raw)) {
        signedQueue.push(raw);
        continue;
      }
      if (await preserveLegacyQueueForReview(raw)) conflicts++;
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
      if (!signedIn()) break;
      const first = group[0];
      const localDevice = await getLocalDevice(first.scanner_id);
      if (
        !localDevice ||
        localDevice.status !== 'ACTIVE' ||
        localDevice.deviceId !== first.device_id
      ) {
        // Do not delete evidence. A revoked/lost device requires supervised
        // reconciliation rather than rebinding old receipts to a new key.
        failed += group.length;
        continue;
      }

      for (const pending of chunks(group, OFFLINE_SYNC_BATCH_SIZE)) {
        // Older releases also queued local refusals. Never submit these as
        // redemptions. Keep their audit history, and retain orphaned receipts
        // for review if we cannot establish the local admission decision.
        const audits = await Promise.all(pending.map(item => getOfflineValidation(item.id)));
        const batch: SyncQueueItem[] = [];
        for (const [index, item] of pending.entries()) {
          const local = audits[index];
          if (local?.result === 'valid') {
            batch.push(item);
          } else if (local?.result === 'invalid' || local?.result === 'already_validated') {
            await saveOfflineValidation({ ...local, synced: true });
            await removeFromSyncQueue(item.id);
          } else {
            failed++;
          }
        }
        if (!batch.length) continue;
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
          const headers = await deviceProofHeaders(
            'RECONCILE',
            reconcileDeviceSubject(
              first.manifest_session_id,
              first.manifest_id,
              first.lease_token,
            ),
            first.scanner_id,
          );
          if (!signedIn()) {
            failed += batch.length;
            break;
          }
          const results = await scannerApi.syncOfflineBatch(authority, payload, headers);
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
                scanner_id: item.scanner_id,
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
          console.warn('[Offline] Device-bound batch reconciliation failed; evidence remains queued:', error);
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
    if (typeof window !== 'undefined') window.dispatchEvent(new Event('scanner:sync-complete'));
  }
}

/**
 * Download and verify one complete device-bound signed manifest generation.
 * The previous active manifest remains untouched until every page and the global
 * digest have been verified.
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

      const device = await ensureApprovedScannerDevice();
      if (!device?.deviceId || !device.fingerprint || device.status !== 'ACTIVE') {
        console.warn('[Offline] Device registration is pending Admin approval; offline admission remains disabled.');
        return false;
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
          device.scannerId,
          page,
          lease?.pageLimit ?? 2000,
          page > 1 ? lease?.leaseToken : undefined,
        );
        if (manifest.page !== page) throw new Error(`Unexpected manifest page ${manifest.page}`);

        const pageLease = leaseFromSignedPage(manifest);
        if (
          pageLease.deviceId !== device.deviceId ||
          pageLease.deviceKeyFingerprint.toLowerCase() !== device.fingerprint.toLowerCase()
        ) {
          throw new Error('Manifest lease is bound to a different Scanner device key');
        }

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

        await appendEventManifestPage(eventId, manifest.tickets, downloaded);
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
        `[Offline] Activated device-bound signed manifest for event ${eventId}: ${totalTickets} tickets across ${totalPages} page(s)`,
      );
      return true;
    } catch (error) {
      console.warn('[Offline] Failed to cache device-bound signed event manifest:', error);
      return false;
    } finally {
      manifestDownload = null;
    }
  })();

  return manifestDownload;
}
