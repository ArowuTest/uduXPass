/**
 * Release-provisioned Scanner trust roots. Never learn public keys from the
 * same manifest/IndexedDB data whose signature is being verified.
 *
 * Values are PUBLIC and configured when the Scanner PWA is built. The server's
 * Ed25519 private seed and RS256 private key NEVER belong in the frontend.
 * Missing, malformed or mismatched trust roots disable offline admission only.
 */
const SHA256_HEX = /^[0-9a-f]{64}$/;
const ED25519_B64 = /^[A-Za-z0-9+/]{43}=$/;
const SPKI_BASE64 = /^[A-Za-z0-9+/]+={0,2}$/;

export function trustedOfflineAuthorityPublicKey(): Uint8Array | null {
  const value: unknown = import.meta.env.VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64;
  if (typeof value !== 'string' || !ED25519_B64.test(value)) return null;
  try {
    const raw = atob(value);
    if (raw.length !== 32) return null;
    const bytes = Uint8Array.from(raw, (ch) => ch.charCodeAt(0));
    // Do not let alternate encodings silently substitute a different key.
    if (btoa(raw) !== value) return null;
    return bytes;
  } catch {
    return null;
  }
}

export function isTrustedOfflineAuthorityPublicKey(candidateBase64: string): boolean {
  const pinned = trustedOfflineAuthorityPublicKey();
  if (!pinned || typeof candidateBase64 !== 'string' || !ED25519_B64.test(candidateBase64)) {
    return false;
  }
  try {
    const candidate = atob(candidateBase64);
    if (candidate.length !== pinned.length) return false;
    let diff = 0;
    for (let i = 0; i < pinned.length; i++) diff |= pinned[i] ^ candidate.charCodeAt(i);
    return diff === 0;
  } catch {
    return false;
  }
}

function ticketSPKI(pem: string): Uint8Array | null {
  if (typeof pem !== 'string' || pem.length > 8192) return null;
  const match = /^-----BEGIN PUBLIC KEY-----\r?\n([A-Za-z0-9+/=\r\n]+)\r?\n-----END PUBLIC KEY-----\s*$/.exec(pem);
  if (!match) return null;
  const encoded = match[1].replace(/\r?\n/g, '');
  if (!SPKI_BASE64.test(encoded) || encoded.length % 4 !== 0) return null;
  try {
    const raw = atob(encoded);
    if (!raw || btoa(raw) !== encoded) return null;
    return Uint8Array.from(raw, (ch) => ch.charCodeAt(0));
  } catch {
    return null;
  }
}

export async function isTrustedTicketRS256PublicKey(pem: string): Promise<boolean> {
  const pinned: unknown = import.meta.env.VITE_SCANNER_TICKET_RS256_SPKI_SHA256;
  if (typeof pinned !== 'string' || !SHA256_HEX.test(pinned)) return false;
  const spki = ticketSPKI(pem);
  if (!spki) return false;
  try {
    const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', spki));
    const actual = Array.from(digest, (byte) => byte.toString(16).padStart(2, '0')).join('');
    return actual === pinned;
  } catch {
    return false;
  }
}
