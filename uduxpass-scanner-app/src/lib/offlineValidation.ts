/**
 * Offline Validation Service
 *
 * When the network is unavailable the scanner validates against the event manifest that was
 * pre-downloaded (with the event's RSA public key) at session start:
 *   1. Verify the QR code's JWT signature offline with the cached public key (jose/WebCrypto)
 *      — a forged QR is rejected even offline. Manual serial codes are matched against the
 *      cached manifest instead (they are not signed).
 *   2. Check the ticket exists in the manifest, is for this event, and is still 'active'.
 *   3. Provisionally mark it redeemed locally (so a second offline scan is caught) and queue
 *      the raw code for server-side reconciliation when back online.
 *
 * The offline result is provisional; the server is the final arbiter on sync.
 */

import { importSPKI, jwtVerify } from 'jose';
import {
  getPublicKeyPem,
  getCachedTicketById,
  getCachedTicketBySerial,
  markCachedTicketRedeemed,
  saveOfflineValidation,
  enqueueSync,
  type OfflineValidation,
} from './offlineDB';
import { isOnline } from './registerServiceWorker';

// TIX is the current production prefix. UDUX remains accepted for tickets issued
// before the serial-number migration so old tickets do not become unusable.
export const SERIAL_RE = /^(?:TIX|UDUX)-[A-Z0-9]{6}-[A-Z0-9]{6}$/i;

export interface ValidationResult {
  success: boolean;
  valid: boolean;
  already_validated: boolean;
  offline: boolean;
  message: string;
  serial_number?: string;
  ticket_id?: string;
}

let cachedKey: CryptoKey | null = null;
let cachedKeyPem: string | null = null;

async function getVerificationKey(): Promise<CryptoKey | null> {
  const pem = await getPublicKeyPem();
  if (!pem) return null;
  if (cachedKey && cachedKeyPem === pem) return cachedKey;
  try {
    cachedKey = await importSPKI(pem, 'RS256');
    cachedKeyPem = pem;
    return cachedKey;
  } catch (e) {
    console.error('[Offline] Failed to import public key:', e);
    return null;
  }
}

/** True when the device is offline and should validate from the local cache. */
export function shouldUseOfflineValidation(): boolean {
  return !isOnline();
}

function newClientId(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) return crypto.randomUUID();
  return `val_${Date.now()}_${Math.random().toString(36).slice(2, 10)}`;
}

/**
 * Validate a scanned code offline. Always records a local audit row and queues the raw code
 * for server reconciliation; returns a provisional result for the gate operator.
 */
export async function validateTicketOffline(
  code: string,
  eventId: string,
  sessionId: string,
): Promise<ValidationResult> {
  const trimmed = code.trim();
  const validatedAt = Date.now();
  const clientId = newClientId();

  // Resolve the ticket id + serial, verifying the signature for JWT codes.
  let ticketId: string | undefined;
  let serial: string | undefined;
  let signatureFailed = false;

  if (SERIAL_RE.test(trimmed)) {
    // Manual serial entry — the hardware fallback for a broken camera/phone. It is
    // not signed, so match it against the cached manifest for THIS event; it then
    // fully redeems the ticket (locally now, reconciled to the server on sync) just
    // like a QR scan. Guard against a serial that resolves to a DIFFERENT event's
    // cached ticket (the manifest store is shared across events on the device).
    const bySerial = await getCachedTicketBySerial(trimmed);
    if (bySerial && bySerial.event_id === eventId) {
      ticketId = bySerial.ticket_id;
      serial = bySerial.serial_number;
    } else if (bySerial) {
      await persist(clientId, undefined, bySerial.serial_number, eventId, sessionId, validatedAt, 'invalid',
        'Ticket is for a different event', trimmed);
      return result(false, false, 'This ticket is for a different event.', bySerial.serial_number);
    }
    // Not in the cache at all → ticketId stays undefined → "not found" path below.
  } else {
    const key = await getVerificationKey();
    if (!key) {
      // No cached key — cannot make a safe offline decision. Queue for server reconciliation
      // and tell the operator to confirm once back online (fail closed against forgery).
      await persist(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid',
        'Cannot verify offline (no event key cached). Will confirm when back online.', trimmed);
      return result(false, false, 'Cannot verify offline — reconnect to confirm this ticket.');
    }
    try {
      const { payload } = await jwtVerify(trimmed, key);
      const eid = String(payload.eid ?? '');
      ticketId = String(payload.tid ?? '');
      serial = payload.sn ? String(payload.sn) : undefined;
      if (eid && eid !== eventId) {
        await persist(clientId, ticketId, serial, eventId, sessionId, validatedAt, 'invalid',
          'Ticket is for a different event', trimmed);
        return result(false, false, 'This ticket is for a different event.', serial, ticketId);
      }
    } catch {
      signatureFailed = true;
    }
  }

  if (signatureFailed) {
    await persist(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid',
      'Invalid ticket: signature verification failed', trimmed);
    return result(false, false, 'Invalid ticket: signature check failed.');
  }

  if (!ticketId) {
    await persist(clientId, undefined, serial, eventId, sessionId, validatedAt, 'invalid',
      'Ticket not found in offline cache', trimmed);
    return result(false, false, 'Ticket not found in offline data.');
  }

  const cached = await getCachedTicketById(ticketId);
  if (!cached) {
    await persist(clientId, ticketId, serial, eventId, sessionId, validatedAt, 'invalid',
      'Ticket not found in offline cache', trimmed);
    return result(false, false, 'Ticket not found in offline data.', serial, ticketId);
  }
  if (cached.status === 'redeemed') {
    await persist(clientId, ticketId, serial, eventId, sessionId, validatedAt, 'already_validated',
      'Ticket already redeemed', trimmed);
    return { success: true, valid: false, already_validated: true, offline: true,
      message: 'Ticket already redeemed.', serial_number: serial, ticket_id: ticketId };
  }
  if (cached.status !== 'active') {
    await persist(clientId, ticketId, serial, eventId, sessionId, validatedAt, 'invalid',
      `Ticket ${cached.status}`, trimmed);
    return result(false, false, `Invalid ticket (${cached.status}).`, serial, ticketId);
  }

  // Valid — provisionally redeem locally so a duplicate offline scan is caught.
  await markCachedTicketRedeemed(ticketId);
  await persist(clientId, ticketId, serial, eventId, sessionId, validatedAt, 'valid',
    'Ticket validated (offline)', trimmed);
  return { success: true, valid: true, already_validated: false, offline: true,
    message: 'Ticket validated (offline).', serial_number: serial, ticket_id: ticketId };
}

function result(valid: boolean, already: boolean, message: string, serial?: string, ticketId?: string): ValidationResult {
  return { success: true, valid, already_validated: already, offline: true, message, serial_number: serial, ticket_id: ticketId };
}

async function persist(
  id: string,
  ticketId: string | undefined,
  serial: string | undefined,
  eventId: string,
  sessionId: string,
  validatedAt: number,
  res: OfflineValidation['result'],
  message: string,
  rawCode: string,
): Promise<void> {
  await saveOfflineValidation({
    id, ticket_id: ticketId, serial_number: serial, event_id: eventId,
    session_id: sessionId, validated_at: validatedAt, result: res, message, synced: false,
  });
  // Queue the raw code so the server can authoritatively re-validate on sync (idempotent by id).
  await enqueueSync({
    id, ticket_code: rawCode, event_id: eventId, session_id: sessionId,
    validated_at: validatedAt, retry_count: 0, created_at: Date.now(),
  });
}
