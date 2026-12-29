/**
 * Offline Database (IndexedDB) for the uduXPass Scanner PWA.
 *
 * Stores the active event manifest, a staging manifest used for paged refreshes,
 * local validation audit, pending reconciliation queue and a durable conflict
 * ledger for provisional admissions rejected by the authoritative server.
 */

import { verifySignedOfflineLease, type SignedOfflineLease } from './offlineAuthority';
import { isTrustedTicketRS256PublicKey } from './trustedSigningKeys';

const DB_NAME = 'uduxpass-scanner-offline';
const DB_VERSION = 5;

const STORES = {
  TICKETS: 'tickets',
  MANIFEST_STAGING: 'manifest_staging',
  META: 'meta',
  VALIDATIONS: 'validations',
  SYNC_QUEUE: 'sync_queue',
  CONFLICTS: 'sync_conflicts',
} as const;

export type OfflineTicketStatus = 'active' | 'redeemed' | 'voided';

export interface OfflineTicket {
  ticket_id: string;
  serial_number: string;
  event_id: string;
  status: OfflineTicketStatus;
  cached_at: number;
  manifest_ordinal?: number;
}

export interface OfflineValidation {
  id: string;
  ticket_id?: string;
  serial_number?: string;
  event_id: string;
  session_id: string;
  scanner_id?: string;
  device_id?: string;
  manifest_session_id?: string;
  manifest_id?: string;
  lease_id?: string;
  validated_at: number;
  result: 'valid' | 'already_validated' | 'invalid';
  message: string;
  synced: boolean;
  reconciled_at?: number;
  server_valid?: boolean;
  server_already_validated?: boolean;
  server_message?: string;
}

export interface SyncQueueItem {
  id: string;
  ticket_code: string;
  event_id: string;
  session_id: string;
  scanner_id: string;
  device_id: string;
  manifest_session_id: string;
  manifest_id: string;
  lease_id: string;
  lease_token: string;
  validated_at: number;
  retry_count: number;
  created_at: number;
}

export interface SyncConflict {
  scanner_id?: string;
  id: string;
  ticket_id?: string;
  serial_number?: string;
  event_id: string;
  session_id: string;
  validated_at: number;
  reconciled_at: number;
  local_result: OfflineValidation['result'];
  server_valid: boolean;
  server_already_validated: boolean;
  server_message: string;
  acknowledged: boolean;
  acknowledged_at?: number;
  operator_note?: string;
}

export interface ManifestMetadata {
  eventId: string;
  publicKeyPem: string;
  manifestId: string;
  totalTickets: number;
  cachedAt: number;
  lease?: SignedOfflineLease;
  lastObservedAt?: number;
  expiryObservedAt?: number;
}

type ManifestTicketInput = {
  ticket_id: string;
  serial_number: string;
  status: string;
  manifest_ordinal?: number;
};

function createTicketStore(db: IDBDatabase, name: string): void {
  const tickets = db.createObjectStore(name, { keyPath: 'ticket_id' });
  tickets.createIndex('serial_number', 'serial_number', { unique: false });
  tickets.createIndex('event_id', 'event_id', { unique: false });
  tickets.createIndex('status', 'status', { unique: false });
}

function createValidationStore(db: IDBDatabase): void {
  const validations = db.createObjectStore(STORES.VALIDATIONS, { keyPath: 'id' });
  validations.createIndex('validated_at', 'validated_at', { unique: false });
  validations.createIndex('event_id', 'event_id', { unique: false });
}

function createSyncQueueStore(db: IDBDatabase): void {
  const sync = db.createObjectStore(STORES.SYNC_QUEUE, { keyPath: 'id' });
  sync.createIndex('created_at', 'created_at', { unique: false });
}

function createConflictStore(db: IDBDatabase): void {
  const conflicts = db.createObjectStore(STORES.CONFLICTS, { keyPath: 'id' });
  conflicts.createIndex('reconciled_at', 'reconciled_at', { unique: false });
  conflicts.createIndex('event_id', 'event_id', { unique: false });
  conflicts.createIndex('acknowledged', 'acknowledged', { unique: false });
}

function openDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DB_NAME, DB_VERSION);
    request.onerror = () => reject(request.error);
    request.onsuccess = () => resolve(request.result);
    request.onupgradeneeded = (event) => {
      const db = (event.target as IDBOpenDBRequest).result;
      const oldVersion = event.oldVersion;

      // v1 used an unusable qr_code key. v4 adds a separate staging store so a
      // failed paged refresh can never destroy the last complete active manifest.
      if (oldVersion < 2) {
        if (db.objectStoreNames.contains(STORES.TICKETS)) db.deleteObjectStore(STORES.TICKETS);
        if (db.objectStoreNames.contains(STORES.VALIDATIONS)) db.deleteObjectStore(STORES.VALIDATIONS);
      }

      if (!db.objectStoreNames.contains(STORES.TICKETS)) createTicketStore(db, STORES.TICKETS);
      if (!db.objectStoreNames.contains(STORES.MANIFEST_STAGING)) {
        createTicketStore(db, STORES.MANIFEST_STAGING);
      }
      if (!db.objectStoreNames.contains(STORES.META)) {
        db.createObjectStore(STORES.META, { keyPath: 'key' });
      }
      if (!db.objectStoreNames.contains(STORES.VALIDATIONS)) createValidationStore(db);
      if (!db.objectStoreNames.contains(STORES.SYNC_QUEUE)) createSyncQueueStore(db);
      if (!db.objectStoreNames.contains(STORES.CONFLICTS)) createConflictStore(db);
    };
  });
}

function tx<T>(store: string, mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return openDB().then(
    (db) =>
      new Promise<T>((resolve, reject) => {
        const transaction = db.transaction([store], mode);
        const request = fn(transaction.objectStore(store));
        request.onsuccess = () => resolve(request.result);
        request.onerror = () => reject(request.error);
      }),
  );
}

function toOfflineTicket(eventId: string, ticket: ManifestTicketInput, cachedAt: number): OfflineTicket {
  return {
    ticket_id: ticket.ticket_id,
    serial_number: (ticket.serial_number || '').toUpperCase(),
    event_id: eventId,
    status: (ticket.status as OfflineTicketStatus) || 'active',
    cached_at: cachedAt,
    manifest_ordinal: ticket.manifest_ordinal,
  };
}

// ── Manifest ─────────────────────────────────────────────────────────────────

/**
 * Clear only the staging area. The currently active manifest remains usable
 * throughout a multi-page download and after any network/storage failure.
 */
export async function beginEventManifestStage(): Promise<void> {
  await tx(STORES.MANIFEST_STAGING, 'readwrite', (store) => store.clear());
}

/** Append one server page without retaining previous pages in JavaScript memory. */
export async function appendEventManifestPage(
  eventId: string,
  tickets: ManifestTicketInput[],
  startOrdinal = 0,
): Promise<void> {
  if (tickets.length === 0) return;
  const db = await openDB();
  await new Promise<void>((resolve, reject) => {
    const transaction = db.transaction([STORES.MANIFEST_STAGING], 'readwrite');
    const store = transaction.objectStore(STORES.MANIFEST_STAGING);
    const now = Date.now();
    tickets.forEach((ticket, index) => {
      store.put(toOfflineTicket(eventId, { ...ticket, manifest_ordinal: startOrdinal + index }, now));
    });
    transaction.oncomplete = () => resolve();
    transaction.onerror = () => reject(transaction.error);
    transaction.onabort = () => reject(transaction.error ?? new Error('manifest page transaction aborted'));
  });
}

/**
 * Atomically replace one event's active manifest after every page is present in
 * staging. If this transaction fails, IndexedDB rolls it back and the previous
 * active manifest remains available.
 */
export async function activateEventManifest(metadata: ManifestMetadata): Promise<void> {
  const db = await openDB();
  await new Promise<void>((resolve, reject) => {
    const transaction = db.transaction(
      [STORES.TICKETS, STORES.MANIFEST_STAGING, STORES.META],
      'readwrite',
    );
    const active = transaction.objectStore(STORES.TICKETS);
    const staging = transaction.objectStore(STORES.MANIFEST_STAGING);
    const meta = transaction.objectStore(STORES.META);

    // Delete the previous manifest only for this event. Other assigned-event
    // caches remain intact.
    const deleteCursor = active.index('event_id').openCursor(IDBKeyRange.only(metadata.eventId));
    deleteCursor.onerror = () => transaction.abort();
    deleteCursor.onsuccess = () => {
      const cursor = deleteCursor.result;
      if (cursor) {
        cursor.delete();
        cursor.continue();
        return;
      }

      // Copy the complete staged snapshot into the active store without loading
      // it into an array. Staging contains only the current download.
      const copyCursor = staging.openCursor();
      copyCursor.onerror = () => transaction.abort();
      copyCursor.onsuccess = () => {
        const staged = copyCursor.result;
        if (staged) {
          active.put(staged.value as OfflineTicket);
          staged.continue();
          return;
        }
        meta.put({ key: 'public_key', value: metadata.publicKeyPem });
        meta.put({ key: 'manifest_event', value: metadata.eventId });
        meta.put({ key: 'manifest_id', value: metadata.manifestId });
        meta.put({ key: 'manifest_total_tickets', value: metadata.totalTickets });
        meta.put({ key: 'manifest_cached_at', value: metadata.cachedAt });
        if (metadata.lease) {
          meta.put({ key: 'manifest_lease', value: metadata.lease });
          meta.put({ key: 'manifest_last_observed_at', value: metadata.lastObservedAt ?? metadata.cachedAt });
          if (metadata.expiryObservedAt) meta.put({ key: 'manifest_expiry_observed_at', value: metadata.expiryObservedAt });
          else meta.delete('manifest_expiry_observed_at');
        } else {
          meta.delete('manifest_lease');
          meta.delete('manifest_last_observed_at');
          meta.delete('manifest_expiry_observed_at');
        }
        staging.clear();
      };
    };

    transaction.oncomplete = () => resolve();
    transaction.onerror = () => reject(transaction.error);
    transaction.onabort = () => reject(transaction.error ?? new Error('manifest activation aborted'));
  });
}

/** Backwards-compatible one-shot helper for small manifests and tests. */
export async function cacheEventManifest(
  eventId: string,
  publicKeyPem: string,
  tickets: ManifestTicketInput[],
): Promise<void> {
  await beginEventManifestStage();
  await appendEventManifestPage(eventId, tickets);
  await activateEventManifest({
    eventId,
    publicKeyPem,
    manifestId: `${eventId}:${Date.now()}`,
    totalTickets: tickets.length,
    cachedAt: Date.now(),
  });
}

export async function getManifestMetadata(): Promise<ManifestMetadata | null> {
  const db = await openDB();
  return new Promise((resolve, reject) => {
    const transaction = db.transaction([STORES.META], 'readonly');
    const store = transaction.objectStore(STORES.META);
    const keys = [
      'manifest_event',
      'public_key',
      'manifest_id',
      'manifest_total_tickets',
      'manifest_cached_at',
      'manifest_lease',
      'manifest_last_observed_at',
      'manifest_expiry_observed_at',
    ];
    const values = new Map<string, unknown>();
    let remaining = keys.length;
    for (const key of keys) {
      const request = store.get(key);
      request.onerror = () => reject(request.error);
      request.onsuccess = () => {
        values.set(key, request.result?.value);
        remaining--;
        if (remaining !== 0) return;
        const eventId = values.get('manifest_event');
        const publicKeyPem = values.get('public_key');
        const manifestId = values.get('manifest_id');
        if (typeof eventId !== 'string' || typeof publicKeyPem !== 'string' || typeof manifestId !== 'string') {
          resolve(null);
          return;
        }
        const lease = values.get('manifest_lease');
        resolve({
          eventId,
          publicKeyPem,
          manifestId,
          totalTickets: Number(values.get('manifest_total_tickets') ?? 0),
          cachedAt: Number(values.get('manifest_cached_at') ?? 0),
          lease: lease && typeof lease === 'object' ? lease as SignedOfflineLease : undefined,
          lastObservedAt: Number(values.get('manifest_last_observed_at') ?? 0) || undefined,
          expiryObservedAt: Number(values.get('manifest_expiry_observed_at') ?? 0) || undefined,
        });
      };
    }
  });
}



async function persistManifestClockObservation(lastObservedAt: number, expiryObservedAt?: number): Promise<void> {
  const db = await openDB();
  await new Promise<void>((resolve, reject) => {
    const transaction = db.transaction([STORES.META], 'readwrite');
    const store = transaction.objectStore(STORES.META);
    store.put({ key: 'manifest_last_observed_at', value: lastObservedAt });
    if (expiryObservedAt !== undefined) {
      store.put({ key: 'manifest_expiry_observed_at', value: expiryObservedAt });
    }
    transaction.oncomplete = () => resolve();
    transaction.onerror = () => reject(transaction.error);
    transaction.onabort = () => reject(transaction.error ?? new Error('manifest clock observation aborted'));
  });
}

/**
 * Return the currently usable signed manifest authority for this exact event and
 * Scanner session. Browser time is not a trust root, but two fail-closed guards
 * make common clock rollback attacks ineffective:
 *  - time may never move materially backwards from the last persisted observation;
 *  - once this device has observed lease expiry, that lease can never be revived.
 *
 * A fully compromised browser/OS can still tamper with IndexedDB and its clock;
 * server reconciliation remains the final admission authority.
 */
export async function getUsableManifestAuthority(
  eventId: string,
  sessionId: string,
  now = Date.now(),
): Promise<ManifestMetadata | null> {
  const metadata = await getManifestMetadata();
  const lease = metadata?.lease;
  if (
    !metadata ||
    !lease ||
    metadata.eventId !== eventId ||
    metadata.manifestId !== lease.manifestId ||
    lease.eventId !== eventId ||
    lease.sessionId !== sessionId ||
    !(await verifySignedOfflineLease(lease)) ||
    !(await isTrustedTicketRS256PublicKey(metadata.publicKeyPem))
  ) {
    return null;
  }

  const issuedAt = Date.parse(lease.issuedAt);
  const expiresAt = Date.parse(lease.expiresAt);
  if (!Number.isFinite(issuedAt) || !Number.isFinite(expiresAt)) return null;

  const previous = metadata.lastObservedAt ?? metadata.cachedAt;
  // Five seconds allows benign timer jitter while refusing meaningful rollback.
  if (Number.isFinite(previous) && previous > 0 && now + 5_000 < previous) {
    return null;
  }

  if (metadata.expiryObservedAt !== undefined || now < issuedAt - 30_000 || now >= expiresAt) {
    await persistManifestClockObservation(Math.max(previous || 0, now), now);
    return null;
  }

  const observed = Math.max(previous || 0, now);
  await persistManifestClockObservation(observed);
  return { ...metadata, lastObservedAt: observed };
}

export async function getPublicKeyPem(): Promise<string | null> {
  const row = await tx<{ key: string; value: string } | undefined>(STORES.META, 'readonly', (store) => store.get('public_key'));
  return row?.value ?? null;
}

export async function getCachedTicketById(ticketId: string): Promise<OfflineTicket | null> {
  const row = await tx<OfflineTicket | undefined>(STORES.TICKETS, 'readonly', (store) => store.get(ticketId));
  return row ?? null;
}

export async function getCachedTicketBySerial(serial: string): Promise<OfflineTicket | null> {
  const db = await openDB();
  return new Promise((resolve, reject) => {
    const transaction = db.transaction([STORES.TICKETS], 'readonly');
    const request = transaction.objectStore(STORES.TICKETS).index('serial_number').get(serial.toUpperCase());
    request.onsuccess = () => resolve((request.result as OfflineTicket) ?? null);
    request.onerror = () => reject(request.error);
  });
}

export async function markCachedTicketRedeemed(ticketId: string): Promise<void> {
  const existing = await getCachedTicketById(ticketId);
  if (!existing) return;
  existing.status = 'redeemed';
  await tx(STORES.TICKETS, 'readwrite', (store) => store.put(existing));
}

// ── Local validation audit ───────────────────────────────────────────────────

export async function saveOfflineValidation(validation: OfflineValidation): Promise<void> {
  await tx(STORES.VALIDATIONS, 'readwrite', (store) => store.put(validation));
}

export async function getOfflineValidation(id: string): Promise<OfflineValidation | null> {
  const row = await tx<OfflineValidation | undefined>(STORES.VALIDATIONS, 'readonly', (store) => store.get(id));
  return row ?? null;
}

export async function getUnsyncedValidations(): Promise<OfflineValidation[]> {
  const all = await tx<OfflineValidation[]>(STORES.VALIDATIONS, 'readonly', (store) => store.getAll());
  return (all || []).filter((validation) => !validation.synced);
}

// Earlier captures stored the scanner and device only on the queue row.
// Never infer an owner from the currently signed-in operator.
export function matchesCapture(item: SyncQueueItem, audit: OfflineValidation): boolean {
  return !!item.scanner_id && item.id === audit.id &&
    !!item.event_id && item.event_id === audit.event_id &&
    !!item.session_id && item.session_id === audit.session_id &&
    item.validated_at === audit.validated_at &&
    Number.isFinite(new Date(item.validated_at).getTime()) &&
    (!audit.scanner_id || audit.scanner_id === item.scanner_id) &&
    (!audit.device_id || audit.device_id === item.device_id) &&
    (!audit.manifest_session_id || audit.manifest_session_id === item.manifest_session_id) &&
    (!audit.manifest_id || audit.manifest_id === item.manifest_id) &&
    (!audit.lease_id || audit.lease_id === item.lease_id);
}

type Decision = Pick<OfflineValidation, 'result'> & {
  server?: { valid: boolean; already_validated: boolean; message: string };
};

// Serialize competing tabs and commit the audit, conflict and dequeue together.
// Reject stale work without touching the original evidence or an operator note.
export async function settleReceipt(expected: SyncQueueItem, decision: Decision): Promise<boolean> {
  const db = await openDB();
  return new Promise((resolve, reject) => {
    const transaction = db.transaction([STORES.SYNC_QUEUE, STORES.VALIDATIONS, STORES.CONFLICTS], 'readwrite');
    const queue = transaction.objectStore(STORES.SYNC_QUEUE);
    const audits = transaction.objectStore(STORES.VALIDATIONS);
    const conflicts = transaction.objectStore(STORES.CONFLICTS);
    const queued = queue.get(expected.id);
    const audit = audits.get(expected.id);
    const existing = conflicts.get(expected.id);
    let written = false;
    transaction.oncomplete = () => resolve(written);
    transaction.onabort = () => reject(transaction.error ?? new Error('Receipt transaction aborted'));
    existing.onsuccess = () => {
      const item: SyncQueueItem | undefined = queued.result;
      const local: OfflineValidation | undefined = audit.result;
      if (!item || !local || existing.result || !matchesCapture(item, local) ||
          local.result !== decision.result ||
          (Object.keys(expected) as (keyof SyncQueueItem)[]).some(key => item[key] !== expected[key])) return;

      const server = decision.server;
      if ((local.result === 'valid') !== !!server) return;
      const now = Date.now();
      if (server) {
        local.reconciled_at = now;
        local.server_valid = server.valid;
        local.server_already_validated = server.already_validated;
        local.server_message = server.message;
        if (!server.valid) {
          conflicts.add({
            id: item.id, scanner_id: item.scanner_id, ticket_id: local.ticket_id,
            serial_number: local.serial_number, event_id: item.event_id, session_id: item.session_id,
            validated_at: item.validated_at, reconciled_at: now, local_result: local.result,
            server_valid: false, server_already_validated: server.already_validated,
            server_message: server.message, acknowledged: false,
          } satisfies SyncConflict);
        }
      }
      audits.put({ ...local, synced: true });
      queue.delete(item.id);
      written = true;
    };
  });
}

export async function markValidationSynced(id: string): Promise<void> {
  const existing = await getOfflineValidation(id);
  if (!existing) return;
  existing.synced = true;
  existing.reconciled_at = Date.now();
  await tx(STORES.VALIDATIONS, 'readwrite', (store) => store.put(existing));
}

// ── Reconciliation conflict ledger ───────────────────────────────────────────

export async function saveSyncConflict(conflict: SyncConflict): Promise<void> {
  await tx(STORES.CONFLICTS, 'readwrite', (store) => store.put(conflict));
}

export async function getSyncConflicts(includeAcknowledged = false): Promise<SyncConflict[]> {
  const all = await tx<SyncConflict[]>(STORES.CONFLICTS, 'readonly', (store) => store.getAll());
  return (all || [])
    .filter((conflict) => includeAcknowledged || !conflict.acknowledged)
    .sort((a, b) => b.reconciled_at - a.reconciled_at);
}

async function conflictOwner(row: SyncConflict) {
  // Older records predate the owner field. Only trust an associated local audit.
  return row.scanner_id ?? (await getOfflineValidation(row.id))?.scanner_id;
}

export async function getOfflineReview(scannerId: string) {
  const pending = await getPendingOfflineReceiptCount();
  const all = await getSyncConflicts();
  const owners = await Promise.all(all.map(conflictOwner));
  const conflicts = all.filter((_, index) => !!scannerId && owners[index] === scannerId);
  return { pending, conflicts, restricted: all.length - conflicts.length };
}

export async function acknowledgeSyncConflict(id: string, scannerId: string, operatorNote?: string): Promise<void> {
  const existing = await tx<SyncConflict | undefined>(STORES.CONFLICTS, 'readonly', (store) => store.get(id));
  if (!existing || !scannerId || await conflictOwner(existing) !== scannerId) {
    throw new Error('Conflict is unavailable for this scanner');
  }
  existing.acknowledged = true;
  existing.acknowledged_at = Date.now();
  existing.operator_note = operatorNote?.trim() || undefined;
  await tx(STORES.CONFLICTS, 'readwrite', (store) => store.put(existing));
}

// ── Sync queue ────────────────────────────────────────────────────────────────

export async function getSyncQueue(): Promise<SyncQueueItem[]> {
  const items = await tx<SyncQueueItem[]>(STORES.SYNC_QUEUE, 'readonly', (store) => store.getAll());
  return items || [];
}

/** Count unconfirmed local captures without loading signed ticket codes into memory. */
export async function getPendingOfflineReceiptCount(): Promise<number> {
  return tx<number>(STORES.SYNC_QUEUE, 'readonly', (store) => store.count());
}

export async function clearOfflineData(): Promise<void> {
  const db = await openDB();
  await Promise.all(
    Object.values(STORES).map(
      (name) =>
        new Promise<void>((resolve, reject) => {
          const transaction = db.transaction([name], 'readwrite');
          const request = transaction.objectStore(name).clear();
          request.onsuccess = () => resolve();
          request.onerror = () => reject(request.error);
        }),
    ),
  );
}

export async function getOfflineStats(): Promise<{ cachedTickets: number; queueItems: number; conflicts: number }> {
  const cachedTickets = await tx<number>(STORES.TICKETS, 'readonly', (store) => store.count());
  const queueItems = await tx<number>(STORES.SYNC_QUEUE, 'readonly', (store) => store.count());
  const conflicts = (await getSyncConflicts()).length;
  return { cachedTickets, queueItems, conflicts };
}


export interface OfflineAuthorityIdentity {
  scannerId: string;
  sessionId: string;
  eventId: string;
  deviceId: string;
}

export interface OfflineAuthorizationResult {
  authorized: boolean;
  reason: string;
  manifest?: ManifestMetadata;
}

/**
 * Re-verify the signed lease from durable storage before every offline decision.
 * The local clock is not trusted as remote time authority, but once this browser
 * observes lease expiry or time rollback it never revives the same manifest.
 */
export async function getOfflineAuthorization(
  identity: OfflineAuthorityIdentity,
  observedAt = Date.now(),
): Promise<OfflineAuthorizationResult> {
  const manifest = await getManifestMetadata();
  if (!manifest?.lease) return { authorized: false, reason: 'Offline authority is not signed by the server.' };
  const lease = manifest.lease;
  if (
    lease.scannerId !== identity.scannerId ||
    lease.sessionId !== identity.sessionId ||
    lease.eventId !== identity.eventId ||
    lease.deviceId !== identity.deviceId ||
    lease.manifestId !== manifest.manifestId ||
    manifest.eventId !== identity.eventId
  ) {
    return { authorized: false, reason: 'Offline authority belongs to another scanner, session or event.' };
  }
  if (!(await verifySignedOfflineLease(lease))) {
    return { authorized: false, reason: 'Offline authority signature is invalid.' };
  }
  if (!(await isTrustedTicketRS256PublicKey(manifest.publicKeyPem))) {
    return { authorized: false, reason: 'Offline ticket signing key is not independently trusted.' };
  }

  const issuedAt = Date.parse(lease.issuedAt);
  const expiresAt = Date.parse(lease.expiresAt);
  if (!Number.isFinite(observedAt) || !Number.isFinite(issuedAt) || !Number.isFinite(expiresAt)) {
    return { authorized: false, reason: 'Offline authority time evidence is invalid.' };
  }

  const db = await openDB();
  return new Promise<OfflineAuthorizationResult>((resolve, reject) => {
    const transaction = db.transaction([STORES.META], 'readwrite');
    const store = transaction.objectStore(STORES.META);
    const idReq = store.get('manifest_id');
    idReq.onerror = () => reject(idReq.error);
    idReq.onsuccess = () => {
      if (idReq.result?.value !== manifest.manifestId) {
        resolve({ authorized: false, reason: 'Offline manifest changed during validation.' });
        return;
      }
      const lastReq = store.get('manifest_last_observed_at');
      lastReq.onerror = () => reject(lastReq.error);
      lastReq.onsuccess = () => {
        const lastObserved = Number(lastReq.result?.value ?? manifest.cachedAt ?? 0);
        const expiredReq = store.get('manifest_expiry_observed_at');
        expiredReq.onerror = () => reject(expiredReq.error);
        expiredReq.onsuccess = () => {
          const expiryObserved = Number(expiredReq.result?.value ?? 0);
          if (expiryObserved > 0) {
            resolve({ authorized: false, reason: 'Offline authority expiry was already observed.' });
            return;
          }
          if (lastObserved > 0 && observedAt < lastObserved) {
            resolve({ authorized: false, reason: 'Device clock moved backwards; reconnect to refresh authority.' });
            return;
          }
          if (observedAt < issuedAt) {
            resolve({ authorized: false, reason: 'Offline authority is not yet valid on this device.' });
            return;
          }
          if (observedAt >= expiresAt) {
            store.put({ key: 'manifest_expiry_observed_at', value: observedAt });
            store.put({ key: 'manifest_last_observed_at', value: observedAt });
            transaction.oncomplete = () => resolve({ authorized: false, reason: 'Offline authority has expired.' });
            return;
          }
          store.put({ key: 'manifest_last_observed_at', value: observedAt });
          transaction.oncomplete = () => resolve({
            authorized: true,
            reason: 'Server-signed offline authority verified.',
            manifest: { ...manifest, lastObservedAt: observedAt },
          });
        };
      };
    };
    transaction.onerror = () => reject(transaction.error);
    transaction.onabort = () => reject(transaction.error ?? new Error('offline authority transaction aborted'));
  });
}

/** Return the staged manifest in original server ordinal order for digest verification. */
export async function getStagedManifestTickets(): Promise<ManifestTicketInput[]> {
  const rows = await tx<OfflineTicket[]>(STORES.MANIFEST_STAGING, 'readonly', (store) => store.getAll());
  return (rows || [])
    .slice()
    .sort((a, b) => (a.manifest_ordinal ?? Number.MAX_SAFE_INTEGER) - (b.manifest_ordinal ?? Number.MAX_SAFE_INTEGER))
    .map((row) => ({
      ticket_id: row.ticket_id,
      serial_number: row.serial_number,
      status: row.status,
      manifest_ordinal: row.manifest_ordinal,
    }));
}

/**
 * Atomically make one provisional offline admission decision. The cached ticket
 * status, immutable local audit and reconciliation queue entry are one IndexedDB
 * transaction, so concurrent scans cannot both become provisional admissions.
 */
export async function commitOfflineAdmission(
  identity: OfflineAuthorityIdentity,
  manifest: ManifestMetadata,
  ticketId: string,
  rawCode: string,
  clientValidationId: string,
  validatedAt: number,
): Promise<OfflineValidation> {
  if (!manifest.lease) throw new Error('signed offline authority is required');
  const lease = manifest.lease;
  // Defend the atomic provisional-admission boundary, not just the UI gate:
  // a forged self-signed lease or substituted ticket key is not authority.
  if (!(await verifySignedOfflineLease(lease)) ||
      !(await isTrustedTicketRS256PublicKey(manifest.publicKeyPem))) {
    throw new Error('offline admission requires independently trusted signing keys');
  }
  if (
    lease.scannerId !== identity.scannerId ||
    lease.sessionId !== identity.sessionId ||
    lease.eventId !== identity.eventId ||
    lease.deviceId !== identity.deviceId ||
    lease.manifestId !== manifest.manifestId
  ) throw new Error('offline authority identity mismatch');

  const db = await openDB();
  return new Promise<OfflineValidation>((resolve, reject) => {
    const transaction = db.transaction(
      [STORES.TICKETS, STORES.VALIDATIONS, STORES.SYNC_QUEUE, STORES.META],
      'readwrite',
    );
    const meta = transaction.objectStore(STORES.META);
    const tickets = transaction.objectStore(STORES.TICKETS);
    const validations = transaction.objectStore(STORES.VALIDATIONS);
    const queue = transaction.objectStore(STORES.SYNC_QUEUE);
    let outcome: OfflineValidation | null = null;

    const manifestReq = meta.get('manifest_id');
    manifestReq.onerror = () => transaction.abort();
    manifestReq.onsuccess = () => {
      if (manifestReq.result?.value !== manifest.manifestId) {
        transaction.abort();
        return;
      }
      const leaseReq = meta.get('manifest_lease');
      leaseReq.onerror = () => transaction.abort();
      leaseReq.onsuccess = () => {
        const storedLease = leaseReq.result?.value as SignedOfflineLease | undefined;
        if (!storedLease || storedLease.leaseId !== lease.leaseId || storedLease.leaseToken !== lease.leaseToken || storedLease.deviceId !== identity.deviceId) {
          transaction.abort();
          return;
        }
        const ticketReq = tickets.get(ticketId);
        ticketReq.onerror = () => transaction.abort();
        ticketReq.onsuccess = () => {
          const ticket = ticketReq.result as OfflineTicket | undefined;
          if (!ticket || ticket.event_id !== identity.eventId) {
            outcome = {
              id: clientValidationId,
              ticket_id: ticketId,
              event_id: identity.eventId,
              session_id: identity.sessionId,
              scanner_id: identity.scannerId,
              device_id: identity.deviceId,
              manifest_session_id: lease.sessionId,
              manifest_id: lease.manifestId,
              lease_id: lease.leaseId,
              validated_at: validatedAt,
              result: 'invalid',
              message: 'Ticket is not present in the signed offline manifest.',
              synced: true,
            };
            validations.add(outcome);
            return;
          }

          if (ticket.status === 'redeemed') {
            outcome = {
              id: clientValidationId,
              ticket_id: ticket.ticket_id,
              serial_number: ticket.serial_number,
              event_id: identity.eventId,
              session_id: identity.sessionId,
              scanner_id: identity.scannerId,
              device_id: identity.deviceId,
              manifest_session_id: lease.sessionId,
              manifest_id: lease.manifestId,
              lease_id: lease.leaseId,
              validated_at: validatedAt,
              result: 'already_validated',
              message: 'Ticket already redeemed on this device.',
              synced: true,
            };
            validations.add(outcome);
            return;
          }

          if (ticket.status !== 'active') {
            outcome = {
              id: clientValidationId,
              ticket_id: ticket.ticket_id,
              serial_number: ticket.serial_number,
              event_id: identity.eventId,
              session_id: identity.sessionId,
              scanner_id: identity.scannerId,
              device_id: identity.deviceId,
              manifest_session_id: lease.sessionId,
              manifest_id: lease.manifestId,
              lease_id: lease.leaseId,
              validated_at: validatedAt,
              result: 'invalid',
              message: `Ticket is ${ticket.status}.`,
              synced: true,
            };
            validations.add(outcome);
            return;
          }

          const redeemed = { ...ticket, status: 'redeemed' as OfflineTicketStatus };
          tickets.put(redeemed);
          outcome = {
            id: clientValidationId,
            ticket_id: ticket.ticket_id,
            serial_number: ticket.serial_number,
            event_id: identity.eventId,
            session_id: identity.sessionId,
            scanner_id: identity.scannerId,
            device_id: identity.deviceId,
            manifest_session_id: lease.sessionId,
            manifest_id: lease.manifestId,
            lease_id: lease.leaseId,
            validated_at: validatedAt,
            result: 'valid',
            message: 'Ticket provisionally admitted offline.',
            synced: false,
          };
          validations.add(outcome);
          queue.add({
            id: clientValidationId,
            ticket_code: rawCode,
            event_id: identity.eventId,
            session_id: identity.sessionId,
            scanner_id: identity.scannerId,
            device_id: identity.deviceId,
            manifest_session_id: lease.sessionId,
            manifest_id: lease.manifestId,
            lease_id: lease.leaseId,
            lease_token: lease.leaseToken,
            validated_at: validatedAt,
            retry_count: 0,
            created_at: Date.now(),
          } satisfies SyncQueueItem);
        };
      };
    };

    transaction.oncomplete = () => {
      if (!outcome) {
        reject(new Error('offline admission did not produce an outcome'));
        return;
      }
      resolve(outcome);
    };
    transaction.onerror = () => reject(transaction.error ?? new Error('offline admission transaction failed'));
    transaction.onabort = () => reject(transaction.error ?? new Error('offline admission transaction aborted'));
  });
}
