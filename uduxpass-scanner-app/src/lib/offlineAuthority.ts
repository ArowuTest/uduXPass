/**
 * Cryptographic Scanner offline authority for uduXPass.
 *
 * Ticket QR authenticity is independently protected by RS256. This module verifies
 * the server-issued Ed25519 lease and every immutable manifest page before browser
 * storage is allowed to become offline admission authority.
 */

import {
  isTrustedOfflineAuthorityPublicKey,
  trustedOfflineAuthorityPublicKey,
} from './trustedSigningKeys';

export interface SignedOfflineLease {
  scannerId: string;
  sessionId: string;
  eventId: string;
  leaseId: string;
  leaseToken: string;
  manifestId: string;
  deviceId: string;
  deviceKeyFingerprint: string;
  manifestDigest: string;
  leasePublicKey: string;
  leaseSignature: string;
  authorityEpoch: number;
  policyVersion: number;
  pageLimit: number;
  ticketCount: number;
  issuedAt: string;
  expiresAt: string;
}

export interface SignedManifestTicketLike {
  ticket_id: string;
  serial_number: string;
  status: string;
}

export interface SignedManifestPageLike {
  event_id: string;
  scanner_id: string;
  manifest_session_id: string;
  lease_id: string;
  lease_token: string;
  manifest_id: string;
  device_id: string;
  device_key_fingerprint: string;
  manifest_digest: string;
  lease_public_key: string;
  lease_signature: string;
  page_digest: string;
  page_signature: string;
  authority_epoch: number;
  policy_version: number;
  issued_at: string;
  expires_at: string;
  page: number;
  limit: number;
  total: number;
  tickets: SignedManifestTicketLike[];
}

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const SHA256_HEX = /^[0-9a-f]{64}$/;
const BASE64URL = /^[A-Za-z0-9_-]+$/;
const RFC3339 = /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[+-]\d\d:\d\d)$/;
const encoder = new TextEncoder();

function safeInteger(value: unknown, min: number, max = Number.MAX_SAFE_INTEGER): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= min && value <= max;
}

function validUuid(value: unknown): value is string {
  return typeof value === 'string' && UUID.test(value) && value !== '00000000-0000-0000-0000-000000000000';
}

function validTime(value: unknown): value is string {
  return typeof value === 'string' && RFC3339.test(value) && Number.isFinite(Date.parse(value));
}

function decodeBase64Url(value: string): Uint8Array | null {
  if (!BASE64URL.test(value) || value.length > 128) return null;
  try {
    const standard = value.replace(/-/g, '+').replace(/_/g, '/');
    const padded = standard + '='.repeat((4 - (standard.length % 4)) % 4);
    const raw = atob(padded);
    return Uint8Array.from(raw, (ch) => ch.charCodeAt(0));
  } catch {
    return null;
  }
}

function bytesToHex(bytes: Uint8Array): string {
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

async function sha256Hex(bytes: Uint8Array): Promise<string> {
  return bytesToHex(new Uint8Array(await crypto.subtle.digest('SHA-256', bytes)));
}

function ticketRecord(ordinal: number, ticket: SignedManifestTicketLike): string {
  const serialBytes = encoder.encode(ticket.serial_number).length;
  return `${ordinal.toString().padStart(8, '0')}:${ticket.ticket_id}:${serialBytes}:${ticket.serial_number}:${ticket.status}\n`;
}

function ticketStream(tickets: SignedManifestTicketLike[], startOrdinal: number): Uint8Array {
  return encoder.encode(tickets.map((ticket, index) => ticketRecord(startOrdinal + index, ticket)).join(''));
}

export function signedOfflineLeaseShape(lease: unknown): lease is SignedOfflineLease {
  const row = lease as Partial<SignedOfflineLease> | null;
  if (
    !row ||
    !validUuid(row.scannerId) ||
    !validUuid(row.sessionId) ||
    !validUuid(row.eventId) ||
    !validUuid(row.leaseId) ||
    !validUuid(row.manifestId) ||
    !validUuid(row.deviceId) ||
    typeof row.deviceKeyFingerprint !== 'string' ||
    !SHA256_HEX.test(row.deviceKeyFingerprint) ||
    typeof row.leaseToken !== 'string' ||
    typeof row.manifestDigest !== 'string' ||
    !SHA256_HEX.test(row.manifestDigest) ||
    typeof row.leasePublicKey !== 'string' ||
    typeof row.leaseSignature !== 'string' ||
    !BASE64URL.test(row.leaseSignature) ||
    !safeInteger(row.authorityEpoch, 1) ||
    !safeInteger(row.policyVersion, 1) ||
    !safeInteger(row.pageLimit, 1, 2000) ||
    !safeInteger(row.ticketCount, 0, 12000) ||
    !validTime(row.issuedAt) ||
    !validTime(row.expiresAt)
  ) return false;

  if (row.leaseToken !== row.leaseId + '.' + row.leaseSignature) return false;
  const issued = Date.parse(row.issuedAt);
  const expires = Date.parse(row.expiresAt);
  return expires > issued && expires - issued <= 15 * 60_000;
}

export function canonicalLeaseText(lease: SignedOfflineLease): string {
  return [
    'UDUXPASS-OFFLINE-V2',
    lease.leaseId,
    lease.scannerId,
    lease.sessionId,
    lease.eventId,
    lease.manifestId,
    lease.deviceId,
    lease.deviceKeyFingerprint,
    String(lease.authorityEpoch),
    String(lease.policyVersion),
    String(lease.pageLimit),
    String(lease.ticketCount),
    lease.manifestDigest,
    lease.issuedAt,
    lease.expiresAt,
  ].join('|');
}

async function importLeaseKey(lease: SignedOfflineLease): Promise<CryptoKey | null> {
  // A correctly self-signed attacker manifest is not server authority. Only
  // the independent, deployment-provisioned public key is a trust root.
  if (!isTrustedOfflineAuthorityPublicKey(lease.leasePublicKey)) return null;
  const pinned = trustedOfflineAuthorityPublicKey();
  if (!pinned) return null;
  try {
    return await crypto.subtle.importKey('raw', pinned, { name: 'Ed25519' }, false, ['verify']);
  } catch {
    return null;
  }
}

export async function verifySignedOfflineLease(lease: SignedOfflineLease | undefined): Promise<boolean> {
  if (!signedOfflineLeaseShape(lease)) return false;
  const signature = decodeBase64Url(lease.leaseSignature);
  if (!signature || signature.length !== 64) return false;
  const key = await importLeaseKey(lease);
  if (!key) return false;
  try {
    return await crypto.subtle.verify(
      { name: 'Ed25519' },
      key,
      signature,
      encoder.encode(canonicalLeaseText(lease)),
    );
  } catch {
    return false;
  }
}

export function leaseFromSignedPage(page: SignedManifestPageLike): SignedOfflineLease {
  return {
    scannerId: page.scanner_id,
    sessionId: page.manifest_session_id,
    eventId: page.event_id,
    leaseId: page.lease_id,
    leaseToken: page.lease_token,
    manifestId: page.manifest_id,
    deviceId: page.device_id,
    deviceKeyFingerprint: page.device_key_fingerprint,
    manifestDigest: page.manifest_digest,
    leasePublicKey: page.lease_public_key,
    leaseSignature: page.lease_signature,
    authorityEpoch: page.authority_epoch,
    policyVersion: page.policy_version,
    pageLimit: page.limit,
    ticketCount: page.total,
    issuedAt: page.issued_at,
    expiresAt: page.expires_at,
  };
}

export async function verifySignedManifestPage(page: SignedManifestPageLike): Promise<boolean> {
  if (
    !safeInteger(page.page, 1) ||
    !safeInteger(page.limit, 1, 2000) ||
    !safeInteger(page.total, 0, 12000) ||
    !Array.isArray(page.tickets) ||
    typeof page.page_digest !== 'string' ||
    !SHA256_HEX.test(page.page_digest) ||
    typeof page.page_signature !== 'string' ||
    !BASE64URL.test(page.page_signature)
  ) return false;

  const lease = leaseFromSignedPage(page);
  if (lease.pageLimit !== page.limit || lease.ticketCount !== page.total || !(await verifySignedOfflineLease(lease))) {
    return false;
  }

  const digest = await sha256Hex(ticketStream(page.tickets, (page.page - 1) * page.limit));
  if (digest !== page.page_digest) return false;

  const signature = decodeBase64Url(page.page_signature);
  if (!signature || signature.length !== 64) return false;
  const key = await importLeaseKey(lease);
  if (!key) return false;

  try {
    return await crypto.subtle.verify(
      { name: 'Ed25519' },
      key,
      signature,
      encoder.encode(canonicalLeaseText(lease) + '|PAGE|' + String(page.page) + '|' + digest),
    );
  } catch {
    return false;
  }
}

export async function verifyCompleteSignedManifest(
  lease: SignedOfflineLease,
  tickets: SignedManifestTicketLike[],
): Promise<boolean> {
  if (!(await verifySignedOfflineLease(lease)) || tickets.length !== lease.ticketCount) return false;

  const seen = new Set<string>();
  for (const ticket of tickets) {
    if (!validUuid(ticket.ticket_id) || seen.has(ticket.ticket_id)) return false;
    seen.add(ticket.ticket_id);
  }
  return (await sha256Hex(ticketStream(tickets, 0))) === lease.manifestDigest;
}

export const offlineAuthorityInternals = { ticketStream, sha256Hex };
