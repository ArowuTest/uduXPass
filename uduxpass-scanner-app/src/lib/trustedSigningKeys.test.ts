import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  isTrustedOfflineAuthorityPublicKey,
  isTrustedTicketRS256PublicKey,
  trustedOfflineAuthorityPublicKey,
} from './trustedSigningKeys';

const b64 = (bytes: Uint8Array) => btoa(Array.from(bytes, b => String.fromCharCode(b)).join(''));
const hex = (bytes: Uint8Array) => Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('');

describe('deployment-controlled Scanner trust roots', () => {
  afterEach(() => vi.unstubAllEnvs());

  it('never accepts an attacker-controlled lease public key or a missing release pin', async () => {
    const trusted = await crypto.subtle.generateKey({ name: 'Ed25519' }, true, ['sign', 'verify']) as CryptoKeyPair;
    const attacker = await crypto.subtle.generateKey({ name: 'Ed25519' }, true, ['sign', 'verify']) as CryptoKeyPair;
    const trustedBase64 = b64(new Uint8Array(await crypto.subtle.exportKey('raw', trusted.publicKey)));
    const attackerBase64 = b64(new Uint8Array(await crypto.subtle.exportKey('raw', attacker.publicKey)));
    vi.stubEnv('VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64', '');
    expect(trustedOfflineAuthorityPublicKey()).toBeNull();
    expect(isTrustedOfflineAuthorityPublicKey(attackerBase64)).toBe(false);
    vi.stubEnv('VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64', trustedBase64);
    expect(isTrustedOfflineAuthorityPublicKey(trustedBase64)).toBe(true);
    expect(isTrustedOfflineAuthorityPublicKey(attackerBase64)).toBe(false);
    expect(isTrustedOfflineAuthorityPublicKey('invalid')).toBe(false);
  });

  it('rejects RSA public-key substitution even when its key is syntactically valid', async () => {
    const make = async () => {
      const pair = await crypto.subtle.generateKey({
        name: 'RSASSA-PKCS1-v1_5', modulusLength: 2048,
        publicExponent: new Uint8Array([1, 0, 1]), hash: 'SHA-256',
      }, true, ['sign', 'verify']) as CryptoKeyPair;
      const spki = new Uint8Array(await crypto.subtle.exportKey('spki', pair.publicKey));
      const source = b64(spki);
      const pem = '-----BEGIN PUBLIC KEY-----\n' +
        (source.match(/.{1,64}/g) ?? []).join('\n') + '\n-----END PUBLIC KEY-----';
      const fp = hex(new Uint8Array(await crypto.subtle.digest('SHA-256', spki)));
      return { pem, fp };
    };
    const trusted = await make();
    const attacker = await make();
    vi.stubEnv('VITE_SCANNER_TICKET_RS256_SPKI_SHA256', '');
    await expect(isTrustedTicketRS256PublicKey(trusted.pem)).resolves.toBe(false);
    vi.stubEnv('VITE_SCANNER_TICKET_RS256_SPKI_SHA256', trusted.fp);
    await expect(isTrustedTicketRS256PublicKey(trusted.pem)).resolves.toBe(true);
    await expect(isTrustedTicketRS256PublicKey(attacker.pem)).resolves.toBe(false);
    await expect(isTrustedTicketRS256PublicKey('-----BEGIN PUBLIC KEY-----\nTEST\n-----END PUBLIC KEY-----')).resolves.toBe(false);
  });
});
