import { beforeEach, describe, expect, it } from 'vitest';
import { IDBKeyRange, indexedDB } from 'fake-indexeddb';
import {
  canonicalDeviceProof,
  currentScannerId,
  deviceProofHeaders,
  getLocalDevice,
  getOrCreateLocalDevice,
  rotateLocalDevice,
  saveDeviceRegistration,
  scannerDeviceKeyInternals,
} from './deviceIdentity';

const SCANNER = '11111111-1111-4111-8111-111111111111';
const OTHER = '22222222-2222-4222-8222-222222222222';
const DEVICE = '33333333-3333-4333-8333-333333333333';

Object.defineProperty(globalThis, 'indexedDB', { configurable: true, value: indexedDB });
Object.defineProperty(globalThis, 'IDBKeyRange', { configurable: true, value: IDBKeyRange });

const storage = new Map<string, string>();
Object.defineProperty(globalThis, 'sessionStorage', {
  configurable: true,
  value: {
    getItem: (key: string) => storage.get(key) ?? null,
    setItem: (key: string, value: string) => { storage.set(key, String(value)); },
    removeItem: (key: string) => { storage.delete(key); },
    clear: () => { storage.clear(); },
  },
});

function deleteDeviceDB(): Promise<void> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.deleteDatabase(scannerDeviceKeyInternals.DB_NAME);
    request.onsuccess = () => resolve();
    request.onerror = () => reject(request.error ?? new Error('device test DB cleanup failed'));
    request.onblocked = () => reject(new Error('device test DB cleanup was blocked'));
  });
}
function fromBase64(value: string): Uint8Array {
  return Uint8Array.from(atob(value), (ch) => ch.charCodeAt(0));
}
function fromBase64Url(value: string): Uint8Array {
  const normalized = value.replace(/-/g, '+').replace(/_/g, '/');
  const padded = normalized + '='.repeat((4 - (normalized.length % 4)) % 4);
  return fromBase64(padded);
}
async function fingerprint(publicKey: string): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', fromBase64(publicKey)));
  return Array.from(digest, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

beforeEach(async () => {
  sessionStorage.clear();
  await deleteDeviceDB();
});

describe('uduXPass scanner device proof-of-possession', () => {
  it('persists one scanner key and signs the exact approved-device proof', async () => {
    sessionStorage.setItem('scanner_user', JSON.stringify({ id: SCANNER }));
    expect(currentScannerId()).toBe(SCANNER);
    const first = await getOrCreateLocalDevice(SCANNER);
    const replay = await getOrCreateLocalDevice(SCANNER);
    expect(replay.publicKey).toBe(first.publicKey);

    await saveDeviceRegistration(SCANNER, {
      id: DEVICE,
      status: 'ACTIVE',
      fingerprint: await fingerprint(first.publicKey),
    });
    const subject = 'event=44444444-4444-4444-8444-444444444444&page=1&limit=2000&lease=-';
    const headers = await deviceProofHeaders('MANIFEST', subject);
    expect(headers['X-Scanner-Device-Id']).toBe(DEVICE);

    const publicKey = await crypto.subtle.importKey(
      'raw',
      fromBase64(first.publicKey),
      { name: 'Ed25519' },
      false,
      ['verify'],
    );
    const material = canonicalDeviceProof(
      'MANIFEST',
      SCANNER,
      DEVICE,
      subject,
      headers['X-Scanner-Device-Time'],
      headers['X-Scanner-Device-Nonce'],
    );
    await expect(
      crypto.subtle.verify(
        'Ed25519',
        publicKey,
        fromBase64Url(headers['X-Scanner-Device-Signature']),
        new TextEncoder().encode(material),
      ),
    ).resolves.toBe(true);
  });

  it('refuses proof until the server marks this device ACTIVE', async () => {
    const local = await getOrCreateLocalDevice(SCANNER);
    await saveDeviceRegistration(SCANNER, {
      id: DEVICE,
      status: 'PENDING',
      fingerprint: await fingerprint(local.publicKey),
    });
    await expect(
      deviceProofHeaders('RECONCILE', 'session=x&manifest=y&lease=z', SCANNER),
    ).rejects.toThrow(/not approved/i);
  });

  it('rejects a server fingerprint that does not match the local public key', async () => {
    await getOrCreateLocalDevice(SCANNER);
    await expect(saveDeviceRegistration(SCANNER, {
      id: DEVICE,
      status: 'ACTIVE',
      fingerprint: '0'.repeat(64),
    })).rejects.toThrow(/does not match/i);
  });

  it('rotates local key authority when the scanner account changes', async () => {
    const first = await getOrCreateLocalDevice(SCANNER);
    const second = await getOrCreateLocalDevice(OTHER);
    expect(second.publicKey).not.toBe(first.publicKey);
    await expect(getLocalDevice(SCANNER)).resolves.toMatchObject({
      scannerId: SCANNER,
      publicKey: first.publicKey,
    });
    await expect(getLocalDevice(OTHER)).resolves.toMatchObject({
      scannerId: OTHER,
      publicKey: second.publicKey,
    });

    const rotated = await rotateLocalDevice(OTHER);
    expect(rotated.publicKey).not.toBe(second.publicKey);
    expect(rotated.deviceId).toBeUndefined();
    expect(rotated.status).toBeUndefined();
    await expect(getLocalDevice(SCANNER)).resolves.toMatchObject({
      publicKey: first.publicKey,
    });
  });
});
