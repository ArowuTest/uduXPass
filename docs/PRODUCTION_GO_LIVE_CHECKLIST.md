# uduXPass Production Go-Live Checklist

This document is a blocking release gate. A production deployment must not proceed until every mandatory item is evidenced, reviewed and signed off. Passing CI proves the software build; it does not prove that external services, credentials, operational controls or field procedures are ready.

## 1. Mandatory seeded-credential retirement

The legacy seeded administrator and scanner credentials have deliberately been retained during hardening at the product owner's request. This is a temporary development compatibility exception, not an acceptable production configuration.

Before production:

- [ ] Identify every migration, seed routine, fixture and deployment script capable of creating a predefined administrator, organizer, scanner or buyer account.
- [ ] Remove or production-gate all predefined passwords, password hashes, OTP values and reusable authentication secrets.
- [ ] Remove the legacy seeded administrator and scanner credentials from the production migration/seed path.
- [ ] Create the initial production super administrator through the governed administrator-creation flow using a unique named account.
- [ ] Require an immediate unique password and TOTP enrolment for every privileged production account.
- [ ] Create scanner users as named, event-scoped accounts; do not share a common scanner login.
- [ ] Prove that every historical seeded username/password combination is rejected in the production environment.
- [ ] Record the retirement evidence and approving persons in the release record.

**Release blocker:** production must not start while any retained seeded administrator or scanner credential can authenticate.

## 2. Secrets and cryptographic material

- [ ] Generate production access-token and refresh-token signing secrets independently; do not reuse test, staging or ticket-signing keys.
- [ ] Generate the ticket RS256 private key in the approved secret manager or protected file store, with least-privilege read access and a documented rotation procedure.
- [ ] Confirm no private key, API key, database password, webhook secret or SMTP credential is present in Git history, container layers, browser bundles, logs or build artifacts.
- [ ] Rotate any credential that has ever been exposed outside its intended secret store, even when it has since been deleted from source.
- [ ] Configure secret expiry, ownership, emergency rotation and break-glass access.

## 3. Production configuration

- [ ] Set `ENV=production` and `GIN_MODE=release`.
- [ ] Keep demo/E2E seeding and schema repair disabled.
- [ ] Confirm the checksum-verified migration chain succeeds from an empty production-equivalent PostgreSQL database.
- [ ] Use separate PostgreSQL migration-owner and application-runtime roles; the runtime role must not own tables, alter/disable triggers or execute DDL, and must have only the explicit data privileges it needs.
- [ ] Grant the runtime role insert/read access—but no update, delete or truncate access—to administrator and scanner audit evidence.
- [ ] Configure exact HTTPS CORS origins; no wildcard origins with credentials.
- [ ] Configure the production frontend, API and callback URLs and verify CSP `connect-src` permits only required origins.
- [ ] Configure Redis for multi-instance idempotency, rate limiting and waiting-room coordination.
- [ ] Configure durable object storage and verify backup, retention and access policies.
- [ ] Confirm health, readiness and liveness probes match the deployment platform.

## 4. Payments and settlement

- [ ] Provision live Paystack and MTN MoMo credentials through the secret store.
- [ ] Complete provider certification and end-to-end sandbox-to-live cutover tests.
- [ ] Verify webhook signatures, source controls, replay handling and idempotency under duplicate delivery.
- [ ] Test exact amount/currency validation before ticket issuance.
- [ ] Confirm settlement accounts, fees, reconciliation ownership, refund process and financial exception handling.
- [ ] Restrict manual payment confirmation to authorised super administrators and test dual operational review.
- [ ] Verify provider-accepted/local-persistence recovery does not create duplicate charges.

## 5. Messaging and ticket delivery

- [ ] Provision the live Termii account, approved sender ID, API key, account URL and sufficient balance.
- [ ] Provision SMTP credentials, DKIM, SPF and DMARC; complete deliverability testing.
- [ ] Verify the durable delivery outbox, retry policy, dead-letter/exception handling and operational dashboard or query procedure.
- [ ] Confirm OTP values and ticket secrets never appear in logs.
- [ ] Test complimentary-ticket, purchase-confirmation and retry flows with real production-equivalent providers.

## 6. Scanner and event-day readiness

- [ ] Complete real-device testing on every supported scanner device/browser combination.
- [ ] Run intermittent-connectivity, complete-offline and recovery drills.
- [ ] Run multi-scanner duplicate/replay and offline-conflict reconciliation drills.
- [ ] Verify manifest pagination, bounded downloads, atomic activation and storage-capacity behaviour for the largest planned event.
- [ ] Verify supervisor review of unresolved offline conflicts.
- [ ] Document device allocation, charging, network fallback, replacement and lost-device revocation procedures.
- [ ] Confirm event-day support contacts, escalation paths and decision authority.

## 7. Security and access governance

- [ ] Verify action-level RBAC for every admin, organizer and scanner mutation against production-like roles.
- [ ] Require TOTP for privileged administrators and validate recovery/break-glass controls.
- [ ] Verify refresh rotation, replay-family revocation, logout and session expiry in production-equivalent HTTPS conditions.
- [ ] Verify CSRF double-submit protection, trusted-origin checks, HttpOnly/Secure/SameSite cookie attributes and CORS preflights.
- [ ] Verify strict request-size and JSON validation on fixed-schema security-sensitive endpoints.
- [ ] Verify privileged mutation intent logging fails closed when the audit store is unavailable.
- [ ] Confirm audit retention, append-only access policy, export controls and investigation procedures.
- [ ] Complete an independent penetration test and remediate all critical/high findings before launch.

## 8. Reliability, monitoring and recovery

- [ ] Configure structured application, security, payment and delivery logs without secrets or unnecessary personal data.
- [ ] Configure metrics and alerts for availability, latency, error rates, authentication abuse, payment/webhook failures, outbox backlog, database saturation and scanner reconciliation conflicts.
- [ ] Configure on-call ownership and tested alert routing.
- [ ] Complete PostgreSQL backup and point-in-time recovery tests with recorded recovery time and recovery point evidence.
- [ ] Test restoration of object storage, configuration and signing material.
- [ ] Document rollback criteria and execute a staging rollback drill.
- [ ] Complete load and capacity testing for the largest expected ticket drop and event-entry profile.

## 9. Privacy, legal and operational ownership

- [ ] Confirm privacy notice, consent/marketing choices, retention schedule and data-subject request process.
- [ ] Confirm payment, messaging, cloud, storage and analytics processor agreements and data locations.
- [ ] Define customer support, refund, chargeback, fraud, incident and event-day operating procedures.
- [ ] Approve production SLAs/SLOs, maintenance windows and change-control process.
- [ ] Confirm business, engineering, security, finance and operations owners for every critical service.

## 10. Final release evidence

- [ ] The hardening pull request is reviewed and all required CI checks are green on the exact merge candidate.
- [ ] Production container images are built from the reviewed commit and identified by immutable digest.
- [ ] No temporary workflow, patch payload, test key or fixer artifact remains in the merge candidate.
- [ ] The seeded-credential retirement gate in section 1 is fully evidenced.
- [ ] External launch dependencies are provisioned and validated rather than merely configured on paper.
- [ ] Staging/UAT sign-off is recorded after production-equivalent end-to-end and operational testing.
- [ ] Named approvers from product, engineering, security and operations authorise deployment.

## Release record

Record the release commit, image digests, migration version, evidence locations, approvers, date/time, rollback reference and any formally accepted residual risk here or in the linked change record.
