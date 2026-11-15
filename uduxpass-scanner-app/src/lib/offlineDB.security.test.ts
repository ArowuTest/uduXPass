import 'fake-indexeddb/auto';

import { beforeEach, describe, expect, it } from 'vitest';
import {
  activateEventManifest,
  appendEventManifestPage,
  beginEventManifestStage,
  commitOfflineAdmission,
  getManifestMetadata,
  getOfflineAuthorization,
  getSyncQueue,
  type OfflineAuthorityIdentity,
} from './offlineDB';
import {
  canonicalLeaseText,
  offlineAuthorityInternals,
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

async function signedFixture(suffix: string) {
  const pair = await crypto.subtle.generateKey({ name: 'Ed25519' }, true, ['sign', 'verify']) as CryptoKeyPair;
  const publicKey = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey));
  const scannerId = `aaaaaaaa-aaaa-4aaa-8aaa-${suffix.padStart(12, 'a').slice(0, 12)}`;
  const sessionId = `bbbbbbbb-bbbb-4bbb-8bbb-${suffix.padStart(12, 'b').slice(0, 12)}`;
  const eventId = `cccccccc-cccc-4ccc-8ccc-${suffix.padStart(12, 'c').slice(0, 12)}`;
  const leaseId = `dddddddd-dddd-4ddd-8ddd-${suffix.padStart(12, 'd').slice(0, 12)}`;
  const manifestId = `eeeeeeee-eeee-4eee-8eee-${suffix.padStart(12, 'e').slice(0, 12)}`;
  const deviceId = `ffffffff-ffff-4fff-8fff-${suffix.padStart(12, 'f').slice(0, 12)}`;
  const ticketId = `11111111-1111-4111-8111-${suffix.padStart(12, '1').slice(0, 12)}`;
  const ticket = {
    ticket_id: ticketId,
    serial_number: 'TIX-ABC123-' + ticketId.replace(/-/g, '').toUpperCase(),
    status: 'active',
  };
  const manifestDigest = await offlineAuthorityInternals.sha256Hex(
    offlineAuthorityInternals.ticketStream([ticket], 0),
  );
  const now = Date.now();
  const lease: SignedOfflineLease = {
    scannerId,
    sessionId,
    eventId,
    leaseId,
    leaseToken: '',
    manifestId,
    deviceId,
    deviceKeyFingerprint: 'a'.repeat(64),
    manifestDigest,
    leasePublicKey: b64(publicKey),
    leaseSignature: '',
    authorityEpoch: 1,
    policyVersion: 1,
    pageLimit: 1,
    ticketCount: 1,
    issuedAt: new Date(now - 5_000).toISOString(),
    expiresAt: new Date(now + 5 * 60_000).toISOString(),
  };
  const signature = new Uint8Array(await crypto.subtle.sign(
    'Ed25519',
    pair.privateKey,
    new TextEncoder().encode(canonicalLeaseText(lease)),
  ));
  lease.leaseSignature = b64url(signature);
  lease.leaseToken = lease.leaseId + '.' + lease.leaseSignature;

  await beginEventManifestStage();
  await appendEventManifestPage(eventId, [ticket], 0);
  await activateEventManifest({
    eventId,
    publicKeyPem: '-----BEGIN PUBLIC KEY-----\nTEST\n-----END PUBLIC KEY-----',
    manifestId,
    totalTickets: 1,
    cachedAt: now,
    lease,
    lastObservedAt: now,
  });

  const identity: OfflineAuthorityIdentity = { scannerId, sessionId, eventId, deviceId };
  return { identity, lease, ticketId };
}

describe('offline admission storage authority', () => {
  beforeEach(async () => {
    // Each test activates a unique event/lease/ticket. Existing immutable audit
    // history is intentionally left intact; production code has no blanket clear.
  });

  it('serializes concurrent duplicate admissions into one provisional queue item', async () => {
    const { identity, ticketId } = await signedFixture('000000000001');
    const at = Date.now();

    const [a, b] = await Promise.all([
      commitOfflineAdmission(identity, (await getManifestMetadata())!, ticketId, 'signed-qr-a', crypto.randomUUID(), at),
      commitOfflineAdmission(identity, (await getManifestMetadata())!, ticketId, 'signed-qr-b', crypto.randomUUID(), at),
    ]);

    expect([a.result, b.result].sort()).toEqual(['already_validated', 'valid']);
    const queue = (await getSyncQueue()).filter((item) => item.event_id === identity.eventId);
    expect(queue).toHaveLength(1);
    expect(queue[0].manifest_session_id).toBe(identity.sessionId);
    expect(queue[0].manifest_id).toBe((await getManifestMetadata())!.manifestId);
    expect(queue[0].lease_token).toContain('.');
  });

  it('denies unsigned legacy metadata as offline authority', async () => {
    const eventId = 'cccccccc-cccc-4ccc-8ccc-000000000002';
    await beginEventManifestStage();
    await appendEventManifestPage(eventId, [{
      ticket_id: '11111111-1111-4111-8111-000000000002',
      serial_number: 'UDUX-ABC123-XYZ789',
      status: 'active',
    }], 0);
    await activateEventManifest({
      eventId,
      publicKeyPem: '-----BEGIN PUBLIC KEY-----\nLEGACY\n-----END PUBLIC KEY-----',
      manifestId: eventId + ':legacy',
      totalTickets: 1,
      cachedAt: Date.now(),
    });

    const gate = await getOfflineAuthorization({
      scannerId: 'aaaaaaaa-aaaa-4aaa-8aaa-000000000002',
      sessionId: 'bbbbbbbb-bbbb-4bbb-8bbb-000000000002',
      eventId,
      deviceId: 'ffffffff-ffff-4fff-8fff-000000000002',
    });
    expect(gate.authorized).toBe(false);
    expect(gate.reason).toMatch(/not signed/i);
  });

  it('never revives a lease after expiry has been observed and the clock moves backwards', async () => {
    const { identity, lease } = await signedFixture('000000000003');
    const expiresAt = Date.parse(lease.expiresAt);

    const expired = await getOfflineAuthorization(identity, expiresAt);
    expect(expired.authorized).toBe(false);

    const movedBack = await getOfflineAuthorization(identity, expiresAt - 60_000);
    expect(movedBack.authorized).toBe(false);
    expect(movedBack.reason).toMatch(/expiry was already observed/i);
  });
});
