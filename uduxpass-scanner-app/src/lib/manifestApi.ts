import api from './api';
import { isTrustedTicketRS256PublicKey } from './trustedSigningKeys';
import {
  verifySignedManifestPage,
  type SignedManifestPageLike,
} from './offlineAuthority';
import { deviceProofHeaders, manifestDeviceSubject } from './deviceIdentity';

export interface ManifestTicket {
  ticket_id: string;
  serial_number: string;
  status: 'active' | 'redeemed' | 'voided';
}

export interface ManifestPage {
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
  public_key_pem: string;
  tickets: ManifestTicket[];
  generated_at: string;
  page: number;
  limit: number;
  total: number;
  total_pages: number;
  has_next: boolean;
}

const DEFAULT_PAGE_SIZE = 2000;
const MAX_OFFSET = 10_000;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export function isNonNilUuid(value: unknown): value is string {
  return typeof value === 'string' && UUID.test(value) && value !== '00000000-0000-0000-0000-000000000000';
}

export function parseServerTimestamp(value: unknown): number | null {
  if (typeof value !== 'string') return null;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : null;
}

function integer(value: unknown, min: number): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= min;
}

function signedAuthorityShape(data: Record<string, unknown>): boolean {
  return (
    isNonNilUuid(data.scanner_id) &&
    isNonNilUuid(data.manifest_session_id) &&
    isNonNilUuid(data.lease_id) &&
    isNonNilUuid(data.manifest_id) &&
    isNonNilUuid(data.device_id) &&
    typeof data.device_key_fingerprint === 'string' &&
    /^[0-9a-f]{64}$/.test(data.device_key_fingerprint) &&
    typeof data.lease_token === 'string' &&
    typeof data.manifest_digest === 'string' &&
    /^[0-9a-f]{64}$/.test(data.manifest_digest) &&
    typeof data.lease_public_key === 'string' &&
    typeof data.lease_signature === 'string' &&
    typeof data.page_digest === 'string' &&
    /^[0-9a-f]{64}$/.test(data.page_digest) &&
    typeof data.page_signature === 'string' &&
    integer(data.authority_epoch, 1) &&
    integer(data.policy_version, 1)
  );
}

export async function getEventManifestPage(
  eventId: string,
  scannerId: string,
  page: number,
  limit = DEFAULT_PAGE_SIZE,
  leaseToken?: string,
): Promise<ManifestPage> {
  if (
    !isNonNilUuid(eventId) ||
    !isNonNilUuid(scannerId) ||
    !integer(page, 1) ||
    !integer(limit, 1) ||
    limit > 2000 ||
    (page - 1) * limit > MAX_OFFSET ||
    (page > 1 && !leaseToken)
  ) throw new Error('Manifest request exceeds the server pagination contract');

  const headers = await deviceProofHeaders(
    'MANIFEST',
    manifestDeviceSubject(eventId, page, limit, leaseToken),
    scannerId,
  );
  const response = await api.get(`/v1/scanner/events/${eventId}/manifest`, {
    params: { page, limit, ...(leaseToken ? { lease_token: leaseToken } : {}) },
    headers,
  });
  const data = response.data?.data as Record<string, any> | undefined;
  if (
    !data ||
    data.event_id !== eventId ||
    data.scanner_id !== scannerId ||
    !Array.isArray(data.tickets) ||
    !signedAuthorityShape(data)
  ) throw new Error('Invalid signed manifest identity');

  const issuedAt = parseServerTimestamp(data.issued_at);
  const expiresAt = parseServerTimestamp(data.expires_at);
  const generatedAt = parseServerTimestamp(data.generated_at);
  const now = Date.now();
  if (
    issuedAt === null ||
    expiresAt === null ||
    generatedAt === null ||
    issuedAt > now + 30_000 ||
    now >= expiresAt ||
    expiresAt <= issuedAt ||
    expiresAt - issuedAt > 15 * 60_000 ||
    generatedAt < issuedAt ||
    generatedAt > expiresAt
  ) throw new Error('Invalid or expired server-issued manifest lease');

  if (
    typeof data.public_key_pem !== 'string' ||
    !/^-----BEGIN PUBLIC KEY-----\r?\n[\s\S]+\r?\n-----END PUBLIC KEY-----\s*$/.test(data.public_key_pem)
  ) throw new Error('Ticket signing key missing');
  // The RSA ticket key is not covered by the manifest's Ed25519 digest.
  // Refuse an attacker-controlled public key even inside a valid-looking page.
  if (!(await isTrustedTicketRS256PublicKey(data.public_key_pem))) {
    throw new Error('Ticket signing key does not match the independent deployment trust anchor');
  }

  if (
    data.page !== page ||
    data.limit !== limit ||
    !integer(data.total, 0) ||
    data.total > 12_000 ||
    !integer(data.total_pages, 1) ||
    data.total_pages !== Math.max(1, Math.ceil(data.total / limit)) ||
    page > data.total_pages ||
    data.has_next !== (page < data.total_pages)
  ) throw new Error('Incoherent manifest pagination');

  if ((data.total_pages - 1) * limit > MAX_OFFSET) {
    throw new Error('Complete manifest exceeds offline pagination bounds; online scanning is required');
  }

  if (data.tickets.length !== Math.max(0, Math.min(limit, data.total - (page - 1) * limit))) {
    throw new Error('Incomplete manifest page');
  }

  const seen = new Set<string>();
  for (const ticket of data.tickets) {
    if (
      !ticket ||
      !isNonNilUuid(ticket.ticket_id) ||
      typeof ticket.serial_number !== 'string' ||
      !ticket.serial_number ||
      new TextEncoder().encode(ticket.serial_number).length > 50 ||
      !['active', 'redeemed', 'voided'].includes(ticket.status) ||
      seen.has(ticket.ticket_id)
    ) throw new Error('Invalid manifest ticket');
    seen.add(ticket.ticket_id);
  }

  if (!(await verifySignedManifestPage(data as SignedManifestPageLike))) {
    throw new Error('Manifest authority signature is invalid');
  }

  return {
    event_id: data.event_id,
    scanner_id: data.scanner_id,
    manifest_session_id: data.manifest_session_id,
    lease_id: data.lease_id,
    lease_token: data.lease_token,
    manifest_id: data.manifest_id,
    device_id: data.device_id,
    device_key_fingerprint: data.device_key_fingerprint,
    manifest_digest: data.manifest_digest,
    lease_public_key: data.lease_public_key,
    lease_signature: data.lease_signature,
    page_digest: data.page_digest,
    page_signature: data.page_signature,
    authority_epoch: data.authority_epoch,
    policy_version: data.policy_version,
    issued_at: data.issued_at,
    expires_at: data.expires_at,
    public_key_pem: data.public_key_pem,
    tickets: data.tickets,
    generated_at: data.generated_at,
    page: data.page,
    limit: data.limit,
    total: data.total,
    total_pages: data.total_pages,
    has_next: data.has_next,
  };
}
