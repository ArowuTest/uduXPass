# uduXPass Enterprise Production Readiness Audit

Date: 2026-04-26

## Executive Verdict

uduXPass has a credible platform shape: a Go API, PostgreSQL, a Next.js public/admin web app, and a dedicated scanner PWA. The codebase is not production ready yet. It is closer to an advanced prototype/staging build than an enterprise-grade ticketing platform.

The main blockers are not the framework choices. They are the transactional safety of ticket inventory, payment idempotency, stale/demo data, deployment drift, auth/session hardening, missing object storage, missing observability, and very thin automated test coverage around the money-to-ticket-to-entry path.

The platform can become best-in-class, but it needs a focused hardening phase before any real paid launch.

## Current System Map

- Backend: Go, Gin, PostgreSQL, clean-ish domain/usecase/repository structure.
- Web app: Next.js, TypeScript, Tailwind, public site plus admin portal.
- Scanner app: Vite React PWA, QR camera scanning, scanner auth, local offline storage.
- Hosting: Vercel for frontend, Render for API and PostgreSQL.
- Payments: Paystack and MoMo provider abstractions.
- Ticket security: RS256 ticket JWT signing is present.

## Live Deployment Snapshot

Verified on 2026-04-26:

- `https://uduxpass-web.vercel.app/` returns HTTP 200.
- `https://uduxpass-api.onrender.com/health` returns HTTP 200 with database healthy.
- `https://uduxpass-api.onrender.com/v1/events` returns HTTP 200.
- `https://uduxpass-api.onrender.com/api/v1/events` returns HTTP 404.
- `https://uduxpass-web.vercel.app/v1/events` returns HTTP 404.
- `https://uduxpass-web.vercel.app/api/v1/events` returns HTTP 404.

This means the local routing fixes are not yet deployed, or the live Vercel project is not using the updated rewrite configuration.

Also observed: the live API event data still contains demo/seed content such as artist-specific events. This must be cleaned before production.

## P0 Blockers

These must be fixed before taking real customer money.

### 1. Order creation is not fully transactional

`backend/internal/usecases/orders/order_service.go` creates the order, then loops through each line, atomically claims capacity, creates an inventory hold, and creates an order line. These operations are not wrapped in one database transaction.

Impact:

- If line 1 succeeds and line 2 fails, earlier capacity claims and order rows can remain.
- If order total update fails, holds and lines can already exist.
- This can create orphaned pending orders, stuck held inventory, and customer-visible checkout failures.

Required fix:

- Move the entire create-order workflow into `UnitOfWork`.
- Use one transaction for order, order lines, inventory holds, and final order total.
- On any failure, rollback all capacity claims and rows.
- Add integration tests covering partial failure and concurrent orders.

### 2. Paid orders appear to keep capacity in `held_count`

`AtomicClaimCapacity` increments `ticket_tiers.held_count`. Expired/cancelled orders call `ReleaseCapacity`, but the paid path generates tickets and increments `sold` without decrementing `held_count`.

Impact:

- A paid ticket can count as both sold and held.
- Availability becomes lower than reality.
- Popular events can appear sold out too early.

Required fix:

- On payment completion, convert holds from active to confirmed and decrement `held_count` in the same transaction that increments `sold`.
- Make availability derive from one canonical source, not a mix of `sold`, `held_count`, and unfiltered `inventory_holds`.
- Add tests for pending, paid, expired, cancelled, refunded, and manually confirmed orders.

### 3. Payment completion is not idempotent enough

`PaymentService.VerifyPayment` checks `payment.Status != completed` in memory, then starts a transaction, marks payment/order paid, and generates tickets. There is no row-level lock or conditional update guarding completion.

Impact:

- A Paystack callback and user verify action can race.
- Two concurrent verification attempts may both see a pending payment and generate duplicate tickets.
- Manual confirmation uses a similar pattern for pending orders.

Required fix:

- Lock the payment/order row with `SELECT ... FOR UPDATE`, or use a conditional update such as `UPDATE payments SET status='completed' WHERE id=$1 AND status='pending' RETURNING ...`.
- Add a unique constraint or guard preventing more than expected ticket count per order line.
- Add webhook replay tests and concurrent verification tests.

### 4. Email delivery env names do not match Render configuration

Render and `.env.example` define:

- `SMTP_USER`
- `SMTP_PASSWORD`
- `SMTP_FROM_EMAIL`
- `SMTP_FROM_NAME`

The email service reads:

- `SMTP_USERNAME`
- `SMTP_PASSWORD`
- `SMTP_FROM`

Impact:

- In production, emails can silently not send or send with an empty sender.
- Ticket PDF delivery, confirmation emails, and password reset emails become unreliable.

Required fix:

- Align env names in code and deployment.
- Fail loudly in production if SMTP is required and not configured.
- Add a startup config validation report.
- Add an email smoke test against the configured provider.

### 5. Production storage is local Render disk

`render.yaml` sets `STORAGE_PROVIDER=local`, and the GCS implementation is a stub.

Impact:

- Uploaded event media and generated assets are not durable across rebuilds or instance replacement.
- Horizontal scaling would split files across instances.

Required fix:

- Implement S3/R2/GCS storage.
- Store only URLs/keys in PostgreSQL.
- Add signed upload/delete paths for admin media.
- Remove local disk from production except for temporary files.

### 6. Live frontend API routing and CSP are not production-correct

The deployed Vercel paths `/v1/*` and `/api/v1/*` return 404. The live CSP allows `connect-src` to `https://api.uduxpass.com` and Paystack, but not the current Render API origin.

Impact:

- Client-side API calls can fail or be blocked by browser CSP.
- Checkout/admin flows can work in one environment and fail in another.

Required fix:

- Deploy the updated Vercel rewrites.
- Make `connect-src` include the actual configured API origin.
- Prefer one canonical API origin and route prefix across all apps.
- Add post-deploy smoke tests for web-to-API, admin-to-API, checkout, and scanner login.

## P1 High-Priority Gaps

### 7. Admin 2FA exists but is not mandatory

Admin TOTP enrollment and verification exist, but login only requires TOTP if `two_factor_enabled` is true for the user. The requirement baseline says admin 2FA should be mandatory.

Required fix:

- Enforce 2FA enrollment before accessing admin routes.
- Add break-glass admin recovery with audit logging.
- Ensure seeded or first admin users must change password and enroll TOTP.

### 8. Admin token storage is browser-readable

The admin login writes `admin_access_token` via `document.cookie`, deliberately not HttpOnly so middleware can read it. This improves route guarding but increases XSS blast radius.

Required fix:

- Move admin auth to a backend-set HttpOnly, Secure, SameSite cookie, or use a BFF/session route that edge middleware can validate without exposing tokens.
- Eliminate inconsistent `adminSession`/`adminUser`/memory fallback behavior.
- Add logout that clears all auth cookies and state.

### 9. Scanner offline mode is incomplete for real event-day operations

The scanner has IndexedDB stores and local validation, but the inspected code does not show a complete, secure preload workflow for assigned-event valid tickets, nor a conflict-resolution UI for sync failures.

Required fix:

- Build an authenticated event ticket manifest preload.
- Cache only what is needed and protect it as much as browser storage allows.
- On reconnect, sync local scans and show conflicts: already redeemed online, wrong event, voided/refunded, unknown ticket.
- Add event-day offline drills.

### 10. Payment method toggles are exposed but not enforced server-side

Events have `enable_momo` and `enable_paystack`, and checkout uses them in UI, but `PaymentService.InitiatePayment` does not enforce whether the selected provider is enabled for the event.

Impact:

- A malicious or stale client can initiate a disabled provider.

Required fix:

- Fetch order event inside payment initiation.
- Reject disabled payment methods server-side.
- Add tests for event-level payment method policy.

### 11. Admin settings and some admin actions still have route drift

The admin settings page calls `/api/v1/admin/auth/totp/setup` and `/api/v1/admin/auth/totp/verify`, but backend routes are `/v1/admin/auth/2fa/enroll` and `/v1/admin/auth/2fa/verify-enroll`. Some admin actions use raw `fetch` without `adminFetch`, losing API origin normalization and Authorization headers.

Required fix:

- Centralize admin API calls through one client.
- Generate the client from an OpenAPI contract.
- Remove dead or wrong routes.

### 12. Seed/demo migrations are mixed with schema migrations

There are migrations with Davido, Burna Boy, E2E users, and fixed test/admin users. Recent startup logic skips these in production/staging, but the live database already appears to contain demo content.

Required fix:

- Separate schema migrations from dev seed scripts.
- Create a production data cleanup script.
- Ensure seed migrations are never part of production migration history.

### 13. CI exists but coverage is too shallow

CI runs Go lint/vet/build and frontend/scanner type/build. However, there are no first-party backend `_test.go` files under application code, and no frontend/scanner unit or E2E test suite in `src`.

Required fix:

- Add backend integration tests using a temporary PostgreSQL container.
- Add Playwright tests for public purchase, admin event creation, and scanner validation.
- Add contract tests for API route compatibility.
- Add migration dry-run in CI.

## Security Assessment

Strengths:

- Password hashing uses bcrypt.
- Production startup now requires `JWT_SECRET`.
- Ticket QR payloads use RS256 signing.
- Scanner redemption uses an atomic `WHERE status='active'` update.
- Paystack webhook signature verification exists.
- Basic security headers exist.

Gaps:

- Admin token exposure via browser-readable cookie.
- In-memory per-instance auth rate limiting is not enough for distributed production.
- CSP is too static and currently mismatched to the deployed API origin.
- No CSRF strategy is documented for cookie-backed flows.
- No central audit log for all sensitive admin/payment/order actions.
- No formal secret rotation process.
- No dependency vulnerability gate is visible.

## Data Model And Migration Assessment

Strengths:

- Core domains exist: events, tiers, orders, order lines, payments, tickets, scanner users, validations.
- Ticket status enum is reasonably constrained.
- Indexing has been added for common operational queries.

Gaps:

- Multiple migrations repair or realign earlier schema decisions, which signals drift.
- Runtime schema repair still exists and should be removed from the production path entirely.
- `OrderStatusConfirmed` remains in code even though the DB enum does not include `confirmed`.
- Some SQL still checks `confirmed`, which creates semantic drift.
- Inventory availability uses both materialized counters and hold rows, but lifecycle transitions are not fully coherent.

## Payments Assessment

Strengths:

- Payment initiation and order creation are now separate locally.
- Paystack and MoMo are abstracted.
- Paystack signature verification exists.
- Payment provider response is persisted.

Gaps:

- Idempotency and locking are insufficient.
- Provider retry/reconciliation workflow is missing.
- No daily settlement reconciliation or payment discrepancy dashboard.
- Paystack callback URL path in docs still references `/api/v1` in places.
- MoMo implementation needs live-provider validation before production.

## Ticketing And Scanner Assessment

Strengths:

- Tickets are generated per order line quantity.
- QR data is signed with RS256.
- Scanner validates the signed JWT and event ID.
- Redemption update is atomic.

Gaps:

- Ticket generation can race through duplicate payment verification.
- Paid holds need conversion/release in the same transaction.
- Scanner offline mode does not yet meet enterprise event-day requirements.
- `GetByQRCode` allows only event status `published`, while purchases can happen for `on_sale`; scanner validation mostly uses `GetByID`, but the inconsistent status policy should be unified.

## Frontend And UX Assessment

Strengths:

- The public site is visually polished and mobile-minded.
- The scanner app is operationally focused, with camera-first scanning and manual entry fallback.
- Checkout exposes a visible hold countdown.
- Admin portal has broad coverage of expected surfaces.

Gaps:

- Public homepage currently leans marketing-heavy. The first viewport should more directly expose real events, prices, stock, and trust/payment state.
- Many public cards use gradients/placeholders rather than real event images. Enterprise ticketing needs real media and clear event identity.
- Admin dashboard has or had static demo values in source and must be fully live-data-driven.
- Design system is inconsistent between public web, admin, and scanner.
- Admin settings asks for sensitive gateway/SMTP secrets in the browser UI; this is not appropriate unless backed by a secure secret-management flow.
- Accessibility has not been proven against WCAG 2.1 AA: focus management, keyboard navigation, contrast, form labels, error narration, and scanner feedback all need testing.

## Deployment And Operations Assessment

Strengths:

- Render blueprint exists.
- Vercel config exists.
- GitHub Actions CI/CD exists.
- Health endpoint exists.
- PostgreSQL is managed.

Gaps:

- Live deployment is behind local fixes.
- Render dashboard/env/logs still need direct inspection for final sign-off.
- No visible uptime monitor, error tracking, metrics dashboard, alerting, or SLOs.
- No documented backup restore drill or point-in-time recovery test.
- No rollback runbook.
- No production readiness checklist tied to release gates.
- Render starter plan may be insufficient for real launch load and uptime targets.

## Best-In-Class Target Architecture

Recommended production shape:

- API: Go service on Render or a container platform with at least two instances, structured logs, metrics, tracing, and distributed rate limiting.
- Database: Managed PostgreSQL with PITR, read replica for analytics if needed, and migrations run as a controlled deploy step.
- Cache/locks: Redis for rate limiting, idempotency keys, short-lived checkout state, and job coordination.
- Storage: S3/R2/GCS for media and PDF artifacts.
- Queue: Background jobs for emails, PDF generation, webhooks, reconciliation, and scanner sync processing.
- Payments: Idempotent provider integrations with webhook event ledger and reconciliation dashboard.
- Web: Next.js on Vercel with one canonical API origin, strict CSP generated from env, performance budgets, and Playwright smoke tests.
- Scanner: Separate PWA with preloaded event manifests, explicit offline sync status, conflict handling, and device-level operational checks.
- Observability: Sentry or equivalent, uptime checks, structured request IDs, business metrics, and payment/ticket audit trail.

## Required Roadmap

### Phase 1: Production Blocker Fixes

- Make order creation fully transactional.
- Fix paid hold conversion and `held_count` lifecycle.
- Make payment completion idempotent with row locks/conditional updates.
- Align SMTP env names and production email validation.
- Deploy API route compatibility and Vercel rewrites.
- Fix CSP API origin.
- Remove or quarantine seed/demo data from production.
- Enforce server-side payment method toggles.

### Phase 2: Security And Operations Hardening

- Mandatory admin 2FA.
- HttpOnly admin sessions or BFF session model.
- Distributed rate limiting.
- Audit logs for admin, payment, ticket, scanner actions.
- Object storage implementation.
- Error tracking, uptime monitoring, metrics, and alerts.
- Backup/restore drill and documented runbook.

### Phase 3: Test And Contract Coverage

- Backend integration tests for orders, payments, tickets, scanner.
- Payment webhook replay/concurrency tests.
- Playwright E2E for public checkout, admin event lifecycle, scanner validation.
- OpenAPI spec and generated/validated frontend clients.
- Migration dry-run in CI.

### Phase 4: UX And Enterprise Polish

- Replace placeholder/gradient event visuals with real media workflow.
- Redesign public first viewport around actual event discovery and trust.
- Make admin dashboard dense, live, and operational.
- Complete scanner offline UX and conflict states.
- WCAG 2.1 AA audit and fixes.
- Performance budget: public LCP under 2.5s, scanner validation p99 target under 100ms.

## Launch Readiness Score

Current estimated readiness:

- Architecture direction: 7/10
- Backend domain model: 6/10
- Payment safety: 4/10
- Inventory safety: 4/10
- Scanner online validation: 7/10
- Scanner offline operations: 3/10
- Security posture: 5/10
- Frontend UX polish: 6/10
- Admin operational readiness: 5/10
- CI/testing: 3/10
- Deployment/observability: 4/10

Overall: 4.8/10 for production launch, 7/10 as a staging prototype.

## Immediate Next Engineering Tasks

1. Write failing integration tests for multi-line order creation partial failure and paid hold conversion.
2. Patch order creation to run inside `UnitOfWork`.
3. Patch payment completion to lock/conditionally update payment and order rows.
4. Add hold conversion on paid completion.
5. Fix SMTP env names.
6. Fix frontend CSP and deploy rewrite compatibility.
7. Clean production DB demo data after a backup.
8. Add Playwright smoke test for deployed web/API route health.

## Verification Performed

- Backend `go test ./...` passed locally after using workspace-safe Go cache paths.
- `git diff --check` passed before this audit report was added.
- Live site and API endpoints were probed with bundled Python.
- Frontend/scanner local build verification is still blocked by npm filesystem/cache issues in this Windows sandbox, not by a confirmed TypeScript source error.

## Final Position

Do not launch uduXPass for real paid events yet. The foundation is promising, but the platform needs a production-hardening phase centered on transactionality, payment idempotency, deployment correctness, observability, and test coverage. Once those are fixed, this can become a serious, enterprise-grade ticketing platform rather than a fragile event demo.
