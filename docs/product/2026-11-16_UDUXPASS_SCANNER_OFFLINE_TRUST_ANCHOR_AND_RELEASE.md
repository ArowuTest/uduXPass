# uduXPass Scanner — independently pinned offline verification keys
**Engineering correction:** 16 November 2026
**Applies to:** isolated branch `feat/uduxpass-production-hardening-20261115`
**Scope:** PWA-side signature verification and secure release configuration only; no change to established Scanner entity/repository/UoW, enums, PostgreSQL migration history or online admission.

## Confirmed defect and security impact

The previous PWA `verifySignedOfflineLease` imported `lease.leasePublicKey` from the same untrusted lease that it was verifying. Offline page verification likewise imported the key supplied by that page. The PWA then used the ticket RSA verification key stored in the manifest/IndexedDB without comparing it to an independent trust root. A malicious local manifest signed by a different Ed25519 key therefore passed the original self-signature test. A forged RSA key and signed ticket could potentially produce false *provisional physical admission* on the device, even though the canonical PostgreSQL reconciliation would ultimately refuse its settlement. That physical-admission exposure is the reason for this correction.

## Corrected authority

Two distinct public release values are compiled into the Scanner PWA by Vite:

- `VITE_SCANNER_OFFLINE_ED25519_PUBLIC_KEY_B64`: the **base64-encoded 32-byte public key** derived from the backend's `SCANNER_OFFLINE_ED25519_SEED_B64`; it must match the Ed25519 offline lease signer running in production.
- `VITE_SCANNER_TICKET_RS256_SPKI_SHA256`: lowercase **SHA-256 hex fingerprint of DER SubjectPublicKeyInfo** for the *same* ticket RSA public key the backend uses to verify signed `RS256` QR tickets.

`src/lib/trustedSigningKeys.ts` validates their encoding, length and fingerprint. `offlineAuthority.ts` imports only the independently pinned Ed25519 public key and rejects a lease/page with any different embedded key. `manifestApi.ts` refuses to download/copy a ticket public key whose SPKI digest does not match the configured ticket signer. `offlineValidation.ts` verifies the ticket fingerprint **on every use, before reusing any cached CryptoKey**, so browser-stored key substitution cannot inherit an earlier good cache entry.

**Fail-closed:** If either key is missing/invalid/mismatched, no new signed offline authority can produce an accepted ticket in the PWA. The online Scanner remains governed by its existing backend authority and is not configured through these frontend pins. The PWA must never accept an alternate self-signed key as a fallback. The PWA and browser cannot guarantee resistance to a fully compromised OS, modified application bundle, cloned device identity or malicious local clock.

## Secure deployment procedure

1. Configure the existing backend signing environment using secure runtime secrets. **Never publish** `SCANNER_OFFLINE_ED25519_SEED_B64`, `TICKET_JWT_PRIVATE_KEY_PEM` or any private key to Vite, frontend source, PWA build artifacts or CI logs.
2. From the backend environment where `SCANNER_OFFLINE_ED25519_SEED_B64` and `TICKET_JWT_PUBLIC_KEY_PEM` (or `TICKET_JWT_PUBLIC_KEY_FILE`) are set, execute:

   ```sh
   cd backend
   go run ./cmd/scannertrust
   ```

   This pure public-derivation CLI checks seed length and RSA SPKI validity, and prints only the two `VITE_SCANNER_...` public release values. It does not print private keys, write files or contact PostgreSQL.
3. Configure both printed public values in the Scanner PWA **build environment**, not merely the backend runtime. Rebuild and deploy the PWA and service worker. Record the corresponding public-key fingerprints and backend deployment/version in the release manifest.
4. Verify the deployed PWA against a real approved Scanner device: logged-in device → signed manifest download → offline signed ticket → reconciliation. Test that an incorrect Ed25519 key, incorrect RSA fingerprint and omitted key *each* produce a visible offline-denial, never an implicit fallback to an embedded key.
5. Key rotation requires a coordinated release of new backend signing keys and a newly built PWA. The current model pins exactly one authority key and ticket key; do not rotate server keys without planning expiry of outstanding (at most 15-minute) leases and installed service-worker updates. Older installed clients must safely deny offline scanning until refreshed.

## Regression evidence and continuing acceptance

- New red test `offlineAuthority.test.ts`: forged manifest signed with a separate Ed25519 key was erroneously trusted before correction; now rejected at lease, page and complete-manifest verification.
- Missing trust anchor is rejected; legitimate key remains accepted.
- `trustedSigningKeys.test.ts` creates *two genuine RSA public keys*; only the pinned fingerprint is accepted. Malformed/unconfigured keys are rejected.
- Existing indexed-DB test fixtures now explicitly provision synthetic **independent** test keys rather than silently trusting their own manifest payload.
- Existing Scanner backend UoW, rejected-scan audit, device PoP, rollback/replay, ownership and offline reconciliation domains remain unchanged.

**Release HOLD:** Independent real browser/device tests, two disconnected devices accepting the same QR, clock rollback/backdated capture, physical admission dispute SOP, real Admin-approved device lifecycle, multi-instance PostgreSQL/Redis load and security sign-off. A self-signed key cannot provide independent evidence; a browser-clock timestamp is also not independently trustworthy. For high-assurance venues, keep offline admission provisional and require controlled online-first or segmented admission operations. The existing 12,000-ticket offline manifest limit still applies; larger events require online-first or a separately approved event-sharding design.

Do **not** merge or push this branch to main without independent acceptance.
