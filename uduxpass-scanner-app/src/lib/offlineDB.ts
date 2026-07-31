/**
 * Offline Database (IndexedDB) for the uduXPass Scanner PWA.
 *
 * Stores the event manifest, local validation audit, pending reconciliation
 * queue and a durable conflict ledger for provisional admissions rejected by
 * the authoritative server.
 */

const DB_NAME = 'uduxpass-scanner-offline';
const DB_VERSION = 3;

const STORES = {
  TICKETS: 'tickets',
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
}

export interface OfflineValidation {
  id: string;
  ticket_id?: string;
  serial_number?: string;
  event_id: string;
  session_id: string;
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
  validated_at: number;
  retry_count: number;
  created_at: number;
}

export interface SyncConflict {
  id: string; // same client_validation_id as the local scan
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

function createTicketStore(db: IDBDatabase): void {
  const tickets = db.createObjectStore(STORES.TICKETS, { keyPath: 'ticket_id' });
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

      // v1 used an unusable qr_code key and had no populated manifest. Rebuild
      // those stores only for v1. Do not wipe v2 data when upgrading to v3.
      if (oldVersion < 2) {
        if (db.objectStoreNames.contains(STORES.TICKETS)) db.deleteObjectStore(STORES.TICKETS);
        if (db.objectStoreNames.contains(STORES.VALIDATIONS)) db.deleteObjectStore(STORES.VALIDATIONS);
      }

      if (!db.objectStoreNames.contains(STORES.TICKETS)) createTicketStore(db);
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

// ── Manifest ─────────────────────────────────────────────────────────────────

export async function cacheEventManifest(
  eventId: string,
  publicKeyPem: string,
  tickets: Array<{ ticket_id: string; serial_number: string; status: string }>,
): Promise<void> {
  const db = await openDB();
  await new Promise<void>((resolve, reject) => {
    const transaction = db.transaction([STORES.TICKETS, STORES.META], 'readwrite');
    const ticketStore = transaction.objectStore(STORES.TICKETS);
    const metaStore = transaction.objectStore(STORES.META);
    const now = Date.now();

    const cursorRequest = ticketStore.index('event_id').openCursor(IDBKeyRange.only(eventId));
    cursorRequest.onsuccess = () => {
      const cursor = cursorRequest.result;
      if (cursor) {
        cursor.delete();
        cursor.continue();
        return;
      }
      for (const ticket of tickets) {
        ticketStore.put({
          ticket_id: ticket.ticket_id,
          serial_number: (ticket.serial_number || '').toUpperCase(),
          event_id: eventId,
          status: (ticket.status as OfflineTicketStatus) || 'active',
          cached_at: now,
        } as OfflineTicket);
      }
    };

    metaStore.put({ key: 'public_key', value: publicKeyPem });
    metaStore.put({ key: 'manifest_event', value: eventId });
    metaStore.put({ key: 'manifest_cached_at', value: now });
    transaction.oncomplete = () => resolve();
    transaction.onerror = () => reject(transaction.error);
  });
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

export async function markValidationReconciled(
  id: string,
  server: { valid: boolean; already_validated: boolean; message: string },
): Promise<void> {
  const existing = await getOfflineValidation(id);
  if (!existing) return;
  existing.synced = true;
  existing.reconciled_at = Date.now();
  existing.server_valid = server.valid;
  existing.server_already_validated = server.already_validated;
  existing.server_message = server.message;
  await tx(STORES.VALIDATIONS, 'readwrite', (store) => store.put(existing));
}

// Backwards-compatible helper used by older callers.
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

export async function acknowledgeSyncConflict(id: string, operatorNote?: string): Promise<void> {
  const existing = await tx<SyncConflict | undefined>(STORES.CONFLICTS, 'readonly', (store) => store.get(id));
  if (!existing) return;
  existing.acknowledged = true;
  existing.acknowledged_at = Date.now();
  existing.operator_note = operatorNote?.trim() || undefined;
  await tx(STORES.CONFLICTS, 'readwrite', (store) => store.put(existing));
}

// ── Sync queue ────────────────────────────────────────────────────────────────

export async function enqueueSync(item: SyncQueueItem): Promise<void> {
  await tx(STORES.SYNC_QUEUE, 'readwrite', (store) => store.put(item));
}

export async function getSyncQueue(): Promise<SyncQueueItem[]> {
  const items = await tx<SyncQueueItem[]>(STORES.SYNC_QUEUE, 'readonly', (store) => store.getAll());
  return items || [];
}

export async function removeFromSyncQueue(id: string): Promise<void> {
  await tx(STORES.SYNC_QUEUE, 'readwrite', (store) => store.delete(id));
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
