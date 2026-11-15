const DB_NAME = 'uduxpass-scanner-device-key';
const DB_VERSION = 2;
const STORE = 'identity';

export type ScannerDeviceStatus = 'PENDING' | 'ACTIVE' | 'REVOKED';

export type LocalScannerDevice = {
  scannerId: string;
  publicKey: string;
  privateKey: CryptoKey;
  createdAt: number;
  deviceId?: string;
  status?: ScannerDeviceStatus;
  fingerprint?: string;
};

export type DeviceProofHeaders = {
  'X-Scanner-Device-Id': string;
  'X-Scanner-Device-Time': string;
  'X-Scanner-Device-Nonce': string;
  'X-Scanner-Device-Signature': string;
};

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const SHA256_HEX = /^[0-9a-f]{64}$/;
const encoder = new TextEncoder();

function bytesToBase64(bytes: Uint8Array): string {
  let out = '';
  for (const byte of bytes) out += String.fromCharCode(byte);
  return btoa(out);
}

function bytesToBase64Url(bytes: Uint8Array): string {
  return bytesToBase64(bytes).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

function base64ToBytes(value: string): Uint8Array {
  return Uint8Array.from(atob(value), (ch) => ch.charCodeAt(0));
}

async function publicKeyFingerprintHex(publicKeyBase64: string): Promise<string> {
  const digest = new Uint8Array(
    await crypto.subtle.digest('SHA-256', base64ToBytes(publicKeyBase64)),
  );
  return Array.from(digest, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

function openDB(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DB_NAME, DB_VERSION);
    request.onupgradeneeded = () => {
      const db = request.result;
      if (db.objectStoreNames.contains(STORE) && request.transaction) {
        const store = request.transaction.objectStore(STORE);
        if (store.keyPath !== 'scannerId') db.deleteObjectStore(STORE);
      }
      if (!db.objectStoreNames.contains(STORE)) {
        db.createObjectStore(STORE, { keyPath: 'scannerId' });
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error ?? new Error('device key database unavailable'));
  });
}

async function readLocalDevice(scannerId: string): Promise<LocalScannerDevice | null> {
  if (!UUID.test(scannerId)) return null;
  const db = await openDB();
  try {
    return await new Promise((resolve, reject) => {
      const tx = db.transaction(STORE, 'readonly');
      const request = tx.objectStore(STORE).get(scannerId);
      request.onsuccess = () => resolve((request.result as LocalScannerDevice | undefined) ?? null);
      request.onerror = () => reject(request.error ?? new Error('device key read failed'));
    });
  } finally {
    db.close();
  }
}

async function writeLocalDevice(device: LocalScannerDevice): Promise<void> {
  const db = await openDB();
  try {
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(STORE, 'readwrite');
      tx.objectStore(STORE).put(device);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error ?? new Error('device key write failed'));
      tx.onabort = () => reject(tx.error ?? new Error('device key write aborted'));
    });
  } finally {
    db.close();
  }
}

async function deleteLocalDevice(scannerId: string): Promise<void> {
  const db = await openDB();
  try {
    await new Promise<void>((resolve, reject) => {
      const tx = db.transaction(STORE, 'readwrite');
      tx.objectStore(STORE).delete(scannerId);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error ?? new Error('device key delete failed'));
      tx.onabort = () => reject(tx.error ?? new Error('device key delete aborted'));
    });
  } finally {
    db.close();
  }
}

async function generateDevice(scannerId: string): Promise<LocalScannerDevice> {
  if (!UUID.test(scannerId)) throw new Error('Valid Scanner identity required for device key');
  const pair = (await crypto.subtle.generateKey(
    { name: 'Ed25519' },
    true,
    ['sign', 'verify'],
  )) as CryptoKeyPair;
  const publicRaw = new Uint8Array(await crypto.subtle.exportKey('raw', pair.publicKey));
  const privatePKCS8 = new Uint8Array(await crypto.subtle.exportKey('pkcs8', pair.privateKey));
  const privateKey = await crypto.subtle.importKey(
    'pkcs8',
    privatePKCS8,
    { name: 'Ed25519' },
    false,
    ['sign'],
  );
  privatePKCS8.fill(0);

  const device: LocalScannerDevice = {
    scannerId,
    publicKey: bytesToBase64(publicRaw),
    privateKey,
    createdAt: Date.now(),
  };
  await writeLocalDevice(device);
  return device;
}

export function currentScannerId(): string | null {
  try {
    const raw = sessionStorage.getItem('scanner_user');
    if (!raw) return null;
    const id = String(JSON.parse(raw)?.id ?? '');
    return UUID.test(id) ? id : null;
  } catch {
    return null;
  }
}

export async function getOrCreateLocalDevice(scannerId: string): Promise<LocalScannerDevice> {
  const existing = await readLocalDevice(scannerId);
  if (existing?.privateKey?.type === 'private') return existing;
  return generateDevice(scannerId);
}

export async function rotateLocalDevice(scannerId: string): Promise<LocalScannerDevice> {
  await deleteLocalDevice(scannerId);
  return generateDevice(scannerId);
}

export async function saveDeviceRegistration(
  scannerId: string,
  registration: { id: string; status: ScannerDeviceStatus; fingerprint?: string; label?: string },
): Promise<LocalScannerDevice> {
  const device = await getOrCreateLocalDevice(scannerId);
  if (!UUID.test(registration.id)) throw new Error('Invalid server device identity');
  if (registration.fingerprint && !SHA256_HEX.test(registration.fingerprint)) {
    throw new Error('Invalid server device fingerprint');
  }
  if (registration.fingerprint) {
    const localFingerprint = await publicKeyFingerprintHex(device.publicKey);
    if (localFingerprint !== registration.fingerprint.toLowerCase()) {
      throw new Error('Server device fingerprint does not match this local key');
    }
  }
  const updated: LocalScannerDevice = {
    ...device,
    deviceId: registration.id,
    status: registration.status,
    fingerprint: registration.fingerprint,
  };
  await writeLocalDevice(updated);
  return updated;
}

export async function getLocalDevice(scannerId: string): Promise<LocalScannerDevice | null> {
  return readLocalDevice(scannerId);
}

export function canonicalDeviceProof(
  kind: 'MANIFEST' | 'RECONCILE',
  scannerId: string,
  deviceId: string,
  subject: string,
  timestamp: string,
  nonce: string,
): string {
  return ['UDUXPASS-DEVICE-V1', kind, scannerId, deviceId, subject, timestamp, nonce].join('|');
}

export async function deviceProofHeaders(
  kind: 'MANIFEST' | 'RECONCILE',
  subject: string,
  scannerId?: string,
): Promise<DeviceProofHeaders> {
  const owner = scannerId ?? currentScannerId();
  if (!owner) throw new Error('Current Scanner identity is unavailable');
  const device = await getLocalDevice(owner);
  if (
    !device ||
    device.status !== 'ACTIVE' ||
    !device.deviceId ||
    !UUID.test(device.deviceId) ||
    !device.fingerprint ||
    !SHA256_HEX.test(device.fingerprint)
  ) {
    throw new Error('This Scanner device is not approved for offline authority');
  }

  const timestamp = new Date().toISOString();
  const nonce = bytesToBase64Url(crypto.getRandomValues(new Uint8Array(18)));
  const material = canonicalDeviceProof(kind, owner, device.deviceId, subject, timestamp, nonce);
  const signature = new Uint8Array(
    await crypto.subtle.sign('Ed25519', device.privateKey, encoder.encode(material)),
  );
  return {
    'X-Scanner-Device-Id': device.deviceId,
    'X-Scanner-Device-Time': timestamp,
    'X-Scanner-Device-Nonce': nonce,
    'X-Scanner-Device-Signature': bytesToBase64Url(signature),
  };
}

export function manifestDeviceSubject(
  eventId: string,
  page: number,
  limit: number,
  leaseToken?: string,
): string {
  return 'event=' + eventId + '&page=' + page + '&limit=' + limit + '&lease=' + (leaseToken || '-');
}

export function reconcileDeviceSubject(
  sessionId: string,
  manifestId: string,
  leaseToken: string,
): string {
  return 'session=' + sessionId + '&manifest=' + manifestId + '&lease=' + leaseToken;
}

export const scannerDeviceKeyInternals = { DB_NAME, STORE, DB_VERSION };
