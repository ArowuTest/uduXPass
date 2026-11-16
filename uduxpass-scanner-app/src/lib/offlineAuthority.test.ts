import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  canonicalLeaseText,
  leaseFromSignedPage,
  offlineAuthorityInternals,
  verifyCompleteSignedManifest,
  verifySignedManifestPage,
  verifySignedOfflineLease,
  type SignedManifestPageLike,
  type SignedOfflineLease,
} from './offlineAuthority';

function b64(bytes: Uint8Array): string {
  let raw = '';
  for (const byte of bytes) raw += String.fromCharCode(byte);
  return btoa(raw);
}
function b64url(bytes: Uint8Array): string {
  return b64(bytes).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

async function fixture() {
  const pair = await crypto.subtle.generateKey({ name: 'Ed25519' }, true, ['sign', 'verify']) as CryptoKeyPair;
  const publicKey = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey));
  // Deployment trust is independent of the response's embedded signing key.
  vi.stubEnv('VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64', b64(publicKey));
  const tickets = [
    { ticket_id: '11111111-1111-4111-8111-111111111111', serial_number: 'TIX-ABC123-11111111111141118111111111111111', status: 'active' },
    { ticket_id: '22222222-2222-4222-8222-222222222222', serial_number: 'TIX-ABC123-22222222222242228222222222222222', status: 'active' },
  ];
  const manifestDigest = await offlineAuthorityInternals.sha256Hex(
    offlineAuthorityInternals.ticketStream(tickets, 0),
  );
  const lease: SignedOfflineLease = {
    scannerId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
    sessionId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
    eventId: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
    leaseId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd',
    leaseToken: '',
    manifestId: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee',
    deviceId: 'ffffffff-ffff-4fff-8fff-ffffffffffff',
    deviceKeyFingerprint: 'a'.repeat(64),
    manifestDigest,
    leasePublicKey: b64(publicKey),
    leaseSignature: '',
    authorityEpoch: 7,
    policyVersion: 1,
    pageLimit: 2,
    ticketCount: 2,
    issuedAt: '2026-11-15T13:00:00Z',
    expiresAt: '2026-11-15T13:05:00Z',
  };
  const leaseSignature = new Uint8Array(await crypto.subtle.sign(
    'Ed25519', pair.privateKey, new TextEncoder().encode(canonicalLeaseText(lease)),
  ));
  lease.leaseSignature = b64url(leaseSignature);
  lease.leaseToken = lease.leaseId + '.' + lease.leaseSignature;

  const pageDigest = await offlineAuthorityInternals.sha256Hex(
    offlineAuthorityInternals.ticketStream(tickets, 0),
  );
  const pageSignature = new Uint8Array(await crypto.subtle.sign(
    'Ed25519',
    pair.privateKey,
    new TextEncoder().encode(canonicalLeaseText(lease) + '|PAGE|1|' + pageDigest),
  ));
  const page: SignedManifestPageLike = {
    event_id: lease.eventId,
    scanner_id: lease.scannerId,
    manifest_session_id: lease.sessionId,
    lease_id: lease.leaseId,
    lease_token: lease.leaseToken,
    manifest_id: lease.manifestId,
    device_id: lease.deviceId,
    device_key_fingerprint: lease.deviceKeyFingerprint,
    manifest_digest: lease.manifestDigest,
    lease_public_key: lease.leasePublicKey,
    lease_signature: lease.leaseSignature,
    page_digest: pageDigest,
    page_signature: b64url(pageSignature),
    authority_epoch: lease.authorityEpoch,
    policy_version: lease.policyVersion,
    issued_at: lease.issuedAt,
    expires_at: lease.expiresAt,
    page: 1,
    limit: 2,
    total: 2,
    tickets,
  };
  return { lease, page, tickets };
}

describe('signed offline authority', () => {
  afterEach(() => vi.unstubAllEnvs());

  it('rejects a self-signed attacker manifest after trusting the independent deployment key', async () => {
    const trusted = await fixture();
    const forged = await fixture();
    // Different, valid Ed25519 key pair; both forged lease and page were
    // signed correctly with the key included inside the attacker payload.
    vi.stubEnv('VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64', trusted.lease.leasePublicKey);
    await expect(verifySignedOfflineLease(forged.lease)).resolves.toBe(false);
    await expect(verifySignedManifestPage(forged.page)).resolves.toBe(false);
    await expect(verifyCompleteSignedManifest(forged.lease, forged.tickets)).resolves.toBe(false);
    // The original lease must remain usable with the exact pinned key.
    await expect(verifySignedOfflineLease(trusted.lease)).resolves.toBe(true);
  });

  it('fails closed when the independent signing key is not deployed', async () => {
    const { lease } = await fixture();
    vi.stubEnv('VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64', '');
    await expect(verifySignedOfflineLease(lease)).resolves.toBe(false);
  });
  it('verifies an authentic lease, page and complete manifest', async () => {
    const { lease, page, tickets } = await fixture();
    await expect(verifySignedOfflineLease(lease)).resolves.toBe(true);
    await expect(verifySignedManifestPage(page)).resolves.toBe(true);
    await expect(verifyCompleteSignedManifest(lease, tickets)).resolves.toBe(true);
    expect(leaseFromSignedPage(page)).toEqual(lease);
  });

  it('rejects ticket tampering even when lease metadata is unchanged', async () => {
    const { page } = await fixture();
    page.tickets[0] = { ...page.tickets[0], status: 'redeemed' };
    await expect(verifySignedManifestPage(page)).resolves.toBe(false);
  });

  it('rejects lease identity or expiry tampering', async () => {
    const { lease } = await fixture();
    await expect(verifySignedOfflineLease({ ...lease, authorityEpoch: lease.authorityEpoch + 1 })).resolves.toBe(false);
    await expect(verifySignedOfflineLease({ ...lease, expiresAt: '2026-11-15T13:30:00Z' })).resolves.toBe(false);
  });
});
