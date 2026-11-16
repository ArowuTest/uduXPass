/**
 * Offline validation for the uduXPass Scanner PWA.
 *
 * Offline admission is provisional and only permitted while a cryptographically
 * verified server lease for the exact event + Scanner session remains usable.
 * Manual serial entry is online-only because a serial has no ticket signature.
 */

import { importSPKI, jwtVerify } from 'jose';
import { isTrustedTicketRS256PublicKey } from './trustedSigningKeys';
import {
  getCachedTicketById,
  getOfflineAuthorization,
  commitOfflineAdmission,
  saveOfflineValidation,
  enqueueSync,
  type ManifestMetadata,
  type OfflineAuthorityIdentity,
  type OfflineValidation,
} from './offlineDB';
import { getLocalDevice } from './deviceIdentity';
import { isOnline } from './registerServiceWorker';

// TIX is the current production prefix. UDUX remains accepted for historical
// tickets, but all human-entered serials are online-only.
export const SERIAL_RE = /^(?:TIX-[A-Z0-9]{6}-(?:[A-Z0-9]{6}|[A-F0-9]{32})|UDUX-[A-Z0-9]{6}-[A-Z0-9]{6})$/i;
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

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

async function getVerificationKey(pem: string): Promise<CryptoKey | null> {
  // Re-evaluate the independent trust anchor BEFORE using a cached CryptoKey;
  // mutated IndexedDB metadata must never change which key signs admission.
  if (!pem || !(await isTrustedTicketRS256PublicKey(pem))) return null;
  if (cachedKey && cachedKeyPem === pem) return cachedKey;
  try {
    cachedKey = await importSPKI(pem, 'RS256');
    cachedKeyPem = pem;
    return cachedKey;
  } catch (error) {
    console.error('[Offline] Failed to import ticket public key:', error);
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

async function persistLocalOnly(
  id: string,
  ticketId: string | undefined,
  serial: string | undefined,
  eventId: string,
  sessionId: string,
  validatedAt: number,
  res: OfflineValidation['result'],
  message: string,
): Promise<void> {
  await saveOfflineValidation({
    id,
    ticket_id: ticketId,
    serial_number: serial,
    event_id: eventId,
    session_id: sessionId,
    validated_at: validatedAt,
    result: res,
    message,
    // No signed authority means this observation cannot enter server
    // reconciliation as an offline admission.
    synced: true,
  });
}

async function persistWithAuthority(
  id: string,
  ticketId: string | undefined,
  serial: string | undefined,
  eventId: string,
  sessionId: string,
  validatedAt: number,
  res: OfflineValidation['result'],
  message: string,
  rawCode: string,
  authority: ManifestMetadata,
): Promise<void> {
  const lease = authority.lease;
  if (!lease) throw new Error('signed offline authority missing');

  await saveOfflineValidation({
    id,
    ticket_id: ticketId,
    serial_number: serial,
    event_id: eventId,
    session_id: sessionId,
    scanner_id: lease.scannerId,
    device_id: lease.deviceId,
    manifest_session_id: lease.sessionId,
    manifest_id: lease.manifestId,
    lease_id: lease.leaseId,
    validated_at: validatedAt,
    result: res,
    message,
    synced: false,
  });
  await enqueueSync({
    id,
    ticket_code: rawCode,
    event_id: eventId,
    session_id: sessionId,
    scanner_id: lease.scannerId,
    device_id: lease.deviceId,
    manifest_session_id: lease.sessionId,
    manifest_id: lease.manifestId,
    lease_id: lease.leaseId,
    lease_token: lease.leaseToken,
    validated_at: validatedAt,
    retry_count: 0,
    created_at: Date.now(),
  });
}

/**
 * Validate a scanned signed QR offline. Every locally admitted ticket is bound
 * to the active signed lease and queued with that immutable evidence.
 */
export async function validateTicketOffline(
  code: string,
  eventId: string,
  sessionId: string,
  scannerId: string,
): Promise<ValidationResult> {
  const trimmed = code.trim();
  const validatedAt = Date.now();
  const clientId = newClientId();

  if (SERIAL_RE.test(trimmed)) {
    const message = 'Manual ticket serial entry requires an online connection.';
    await persistLocalOnly(clientId, undefined, trimmed.toUpperCase(), eventId, sessionId, validatedAt, 'invalid', message);
    return result(false, false, message, trimmed.toUpperCase());
  }

  if (!UUID_RE.test(scannerId)) {
    const message = 'Offline admission requires the authenticated Scanner identity.';
    await persistLocalOnly(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid', message);
    return result(false, false, message);
  }
  const localDevice = await getLocalDevice(scannerId);
  if (!localDevice?.deviceId || localDevice.status !== 'ACTIVE') {
    const message = 'This Scanner device is not approved for offline admission.';
    await persistLocalOnly(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid', message);
    return result(false, false, message);
  }
  const identity: OfflineAuthorityIdentity = { scannerId, sessionId, eventId, deviceId: localDevice.deviceId };
  const gate = await getOfflineAuthorization(identity, validatedAt);
  const authority = gate.manifest;
  if (!authority?.lease) {
    const message = 'Offline admission authority is missing, expired, or no longer valid. Reconnect to refresh.';
    await persistLocalOnly(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid', message);
    return result(false, false, message);
  }
  if (
    !localDevice.fingerprint ||
    authority.lease.deviceKeyFingerprint.toLowerCase() !== localDevice.fingerprint.toLowerCase()
  ) {
    const message = 'Offline authority is bound to a different Scanner device key.';
    await persistLocalOnly(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid', message);
    return result(false, false, message);
  }

  const key = await getVerificationKey(authority.publicKeyPem);
  if (!key) {
    const message = 'Cannot verify ticket signature offline. Reconnect to refresh Scanner authority.';
    await persistLocalOnly(clientId, undefined, undefined, eventId, sessionId, validatedAt, 'invalid', message);
    return result(false, false, message);
  }

  let ticketId: string | undefined;
  let serial: string | undefined;
  try {
    const { payload } = await jwtVerify(trimmed, key, {
      algorithms: ['RS256'],
      issuer: 'uduxpass-tickets',
    });
    const eid = String(payload.eid ?? '');
    ticketId = String(payload.tid ?? '');
    serial = payload.sn ? String(payload.sn) : undefined;

    if (!UUID_RE.test(ticketId) || payload.sub !== ticketId) {
      throw new Error('ticket identity claims are malformed');
    }
    if (eid !== eventId) {
      await persistWithAuthority(
        clientId,
        ticketId,
        serial,
        eventId,
        sessionId,
        validatedAt,
        'invalid',
        'Ticket is for a different event',
        trimmed,
        authority,
      );
      return result(false, false, 'This ticket is for a different event.', serial, ticketId);
    }
  } catch {
    await persistWithAuthority(
      clientId,
      undefined,
      undefined,
      eventId,
      sessionId,
      validatedAt,
      'invalid',
      'Invalid ticket: signature verification failed',
      trimmed,
      authority,
    );
    return result(false, false, 'Invalid ticket: signature check failed.');
  }

  const cached = await getCachedTicketById(ticketId);
  if (!cached || cached.event_id !== eventId) {
    await persistWithAuthority(
      clientId,
      ticketId,
      serial,
      eventId,
      sessionId,
      validatedAt,
      'invalid',
      'Ticket not found in the active signed offline manifest',
      trimmed,
      authority,
    );
    return result(false, false, 'Ticket not found in signed offline data.', serial, ticketId);
  }
  if (serial && cached.serial_number !== serial.toUpperCase()) {
    await persistWithAuthority(
      clientId,
      ticketId,
      serial,
      eventId,
      sessionId,
      validatedAt,
      'invalid',
      'Ticket serial does not match the active signed manifest',
      trimmed,
      authority,
    );
    return result(false, false, 'Ticket identity does not match signed offline data.', serial, ticketId);
  }
  if (cached.status === 'redeemed') {
    await persistWithAuthority(
      clientId,
      ticketId,
      serial,
      eventId,
      sessionId,
      validatedAt,
      'already_validated',
      'Ticket already redeemed locally',
      trimmed,
      authority,
    );
    return {
      success: true,
      valid: false,
      already_validated: true,
      offline: true,
      message: 'Ticket already redeemed.',
      serial_number: serial,
      ticket_id: ticketId,
    };
  }
  if (cached.status !== 'active') {
    await persistWithAuthority(
      clientId,
      ticketId,
      serial,
      eventId,
      sessionId,
      validatedAt,
      'invalid',
      `Ticket ${cached.status}`,
      trimmed,
      authority,
    );
    return result(false, false, `Invalid ticket (${cached.status}).`, serial, ticketId);
  }

  // Cached redemption, immutable local audit and reconciliation queue are
  // committed in one IndexedDB transaction. A storage failure therefore cannot
  // strand a locally-redeemed ticket without the receipt required for server finality.
  const audit = await commitOfflineAdmission(
    identity,
    authority,
    ticketId,
    trimmed,
    clientId,
    validatedAt,
  );
  return {
    success: true,
    valid: audit.result === 'valid',
    already_validated: audit.result === 'already_validated',
    offline: true,
    message: audit.message,
    serial_number: audit.serial_number ?? serial,
    ticket_id: audit.ticket_id ?? ticketId,
  };
}

function result(
  valid: boolean,
  already: boolean,
  message: string,
  serial?: string,
  ticketId?: string,
): ValidationResult {
  return {
    success: true,
    valid,
    already_validated: already,
    offline: true,
    message,
    serial_number: serial,
    ticket_id: ticketId,
  };
}
