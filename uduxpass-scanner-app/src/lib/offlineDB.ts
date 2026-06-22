/**
 * Offline Database (IndexedDB) for the uduXPass Scanner PWA.
 *
 * Holds everything needed to validate tickets with no network:
 *  - tickets:     the event manifest (one row per ticket, keyed by ticket_id) pre-downloaded
 *                 when a session starts, so offline scans can be checked against real data.
 *  - meta:        the event's RSA public key (to verify QR JWT signatures offline) + bookkeeping.
 *  - validations: a local audit log of every offline scan result (for history + sync).
 *  - sync_queue:  pending offline validations to push to the server when back online,
 *                 keyed by a device-generated client_validation_id for idempotent sync.
 */

const DB_NAME = 'uduxpass-scanner-offline';
const DB_VERSION = 2; // v2: tickets keyed by ticket_id + meta store (v1 was keyed by qr_code, never populated)

const STORES = {
  TICKETS: 'tickets',
  META: 'meta',
  VALIDATIONS: 'validations',
  SYNC_QUEUE: 'sync_queue',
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
  id: string; // == client_validation_id
  ticket_id?: string;
  serial_number?: string;
  event_id: string;
  session_id: string;
  validated_at: number;
  result: 'valid' | 'already_validated' | 'invalid';
  message: string;
  synced: boolean;
}

export interface SyncQueueItem {
  id: string; // client_validation_id (idempotency key)
  ticket_code: string;
  event_id: string;
  session_id: string;
  validated_at: number;
  retry_count: number;
  created_at: number;
}

function openDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DB_NAME, DB_VERSION);
    request.onerror = () => reject(request.error);
    request.onsuccess = () => resolve(request.result);
    request.onupgradeneeded = (event) => {
      const db = (event.target as IDBOpenDBRequest).result;

      // v1 -> v2: the old tickets store was keyed by qr_code and was never populated.
      // Drop and recreate keyed by ticket_id (the stable id extracted from the verified QR).
      if (db.objectStoreNames.contains(STORES.TICKETS)) db.deleteObjectStore(STORES.TICKETS);
      const tickets = db.createObjectStore(STORES.TICKETS, { keyPath: 'ticket_id' });
      tickets.createIndex('serial_number', 'serial_number', { unique: false });
      tickets.createIndex('event_id', 'event_id', { unique: false });
      tickets.createIndex('status', 'status', { unique: false });

      if (!db.objectStoreNames.contains(STORES.META)) {
        db.createObjectStore(STORES.META, { keyPath: 'key' });
      }

      if (db.objectStoreNames.contains(STORES.VALIDATIONS)) db.deleteObjectStore(STORES.VALIDATIONS);
      const validations = db.createObjectStore(STORES.VALIDATIONS, { keyPath: 'id' });
      validations.createIndex('validated_at', 'validated_at', { unique: false });
      validations.createIndex('event_id', 'event_id', { unique: false });

      if (!db.objectStoreNames.contains(STORES.SYNC_QUEUE)) {
        const sync = db.createObjectStore(STORES.SYNC_QUEUE, { keyPath: 'id' });
        sync.createIndex('created_at', 'created_at', { unique: false });
      }
    };
  });
}

function tx<T>(store: string, mode: IDBTransactionMode, fn: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  return openDB().then(
    (db) =>
      new Promise<T>((resolve, reject) => {
        const t = db.transaction([store], mode);
        const req = fn(t.objectStore(store));
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error);
      }),
  );
}

// ── Manifest (tickets + public key) ────────────────────────────────────────────

/**
 * Cache the offline manifest for an event: stores the RSA public key and replaces the
 * cached ticket set for that event. Called when a session starts (while online).
 */
export async function cacheEventManifest(
  eventId: string,
  publicKeyPem: string,
  tickets: Array<{ ticket_id: string; serial_number: string; status: string }>,
): Promise<void> {
  const db = await openDB();
  await new Promise<void>((resolve, reject) => {
    const t = db.transaction([STORES.TICKETS, STORES.META], 'readwrite');
    const tStore = t.objectStore(STORES.TICKETS);
    const mStore = t.objectStore(STORES.META);
    const now = Date.now();
    // Remove previously cached tickets for this event so stale rows don't linger,
    // then insert the fresh manifest.
    const cursorReq = tStore.index('event_id').openCursor(IDBKeyRange.only(eventId));
    cursorReq.onsuccess = () => {
      const cursor = cursorReq.result;
      if (cursor) {
        cursor.delete();
        cursor.continue();
      } else {
        for (const tk of tickets) {
          tStore.put({
            ticket_id: tk.ticket_id,
            serial_number: (tk.serial_number || '').toUpperCase(),
            event_id: eventId,
            status: (tk.status as OfflineTicketStatus) || 'active',
            cached_at: now,
          } as OfflineTicket);
        }
      }
    };
    mStore.put({ key: 'public_key', value: publicKeyPem });
    mStore.put({ key: 'manifest_event', value: eventId });
    mStore.put({ key: 'manifest_cached_at', value: now });
    t.oncomplete = () => resolve();
    t.onerror = () => reject(t.error);
  });
}

export async function getPublicKeyPem(): Promise<string | null> {
  const row = await tx<{ key: string; value: string } | undefined>(STORES.META, 'readonly', (s) => s.get('public_key'));
  return row?.value ?? null;
}

export async function getCachedTicketById(ticketId: string): Promise<OfflineTicket | null> {
  const row = await tx<OfflineTicket | undefined>(STORES.TICKETS, 'readonly', (s) => s.get(ticketId));
  return row ?? null;
}

export async function getCachedTicketBySerial(serial: string): Promise<OfflineTicket | null> {
  const db = await openDB();
  return new Promise((resolve, reject) => {
    const t = db.transaction([STORES.TICKETS], 'readonly');
    const req = t.objectStore(STORES.TICKETS).index('serial_number').get(serial.toUpperCase());
    req.onsuccess = () => resolve((req.result as OfflineTicket) ?? null);
    req.onerror = () => reject(req.error);
  });
}

/** Mark a cached ticket as locally redeemed so a second offline scan is caught as a duplicate. */
export async function markCachedTicketRedeemed(ticketId: string): Promise<void> {
  const existing = await getCachedTicketById(ticketId);
  if (!existing) return;
  existing.status = 'redeemed';
  await tx(STORES.TICKETS, 'readwrite', (s) => s.put(existing));
}

// ── Local validation audit log ─────────────────────────────────────────────────

export async function saveOfflineValidation(v: OfflineValidation): Promise<void> {
  await tx(STORES.VALIDATIONS, 'readwrite', (s) => s.put(v));
}

export async function getUnsyncedValidations(): Promise<OfflineValidation[]> {
  const all = await tx<OfflineValidation[]>(STORES.VALIDATIONS, 'readonly', (s) => s.getAll());
  // IndexedDB cannot index booleans reliably across browsers; filter in memory.
  return (all || []).filter((v) => !v.synced);
}

export async function markValidationSynced(id: string): Promise<void> {
  const existing = await tx<OfflineValidation | undefined>(STORES.VALIDATIONS, 'readonly', (s) => s.get(id));
  if (!existing) return;
  existing.synced = true;
  await tx(STORES.VALIDATIONS, 'readwrite', (s) => s.put(existing));
}

// ── Sync queue ──────────────────────────────────────────────────────────────────

export async function enqueueSync(item: SyncQueueItem): Promise<void> {
  await tx(STORES.SYNC_QUEUE, 'readwrite', (s) => s.put(item));
}

export async function getSyncQueue(): Promise<SyncQueueItem[]> {
  const items = await tx<SyncQueueItem[]>(STORES.SYNC_QUEUE, 'readonly', (s) => s.getAll());
  return items || [];
}

export async function removeFromSyncQueue(id: string): Promise<void> {
  await tx(STORES.SYNC_QUEUE, 'readwrite', (s) => s.delete(id));
}

export async function clearOfflineData(): Promise<void> {
  const db = await openDB();
  await Promise.all(
    [STORES.TICKETS, STORES.META, STORES.VALIDATIONS, STORES.SYNC_QUEUE].map(
      (name) =>
        new Promise<void>((resolve, reject) => {
          const t = db.transaction([name], 'readwrite');
          const req = t.objectStore(name).clear();
          req.onsuccess = () => resolve();
          req.onerror = () => reject(req.error);
        }),
    ),
  );
}

export async function getOfflineStats(): Promise<{ cachedTickets: number; queueItems: number }> {
  const cachedTickets = await tx<number>(STORES.TICKETS, 'readonly', (s) => s.count());
  const queueItems = await tx<number>(STORES.SYNC_QUEUE, 'readonly', (s) => s.count());
  return { cachedTickets, queueItems };
}
