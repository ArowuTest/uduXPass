# uduXPass Architecture Review

Date: 2026-04-26

## Executive Summary

uduXPass has the right high-level shape for the product: a Go API, PostgreSQL-backed domain model, Next.js web app, and dedicated scanner PWA. The current codebase is not yet production-grade, but it is salvageable. The largest risks are not the framework choices; they are contract drift, production/demo coupling, weak deployment reproducibility, and missing tests around money, inventory, and entry validation.

This review treats Davido/5ive references as stale launch context. The enduring platform requirement is a reusable multi-event ticketing system.

## What Was Fixed In This Pass

- Normalized the API contract around `/v1`.
  - The deployed Render API serves `/v1/*`.
  - The Vercel config previously rewrote `/api/v1/*` to a backend path that returned 404.
  - The backend now accepts old `/api/v1/*` requests by normalizing them to `/v1/*`.
  - The frontend now uses a canonical `/v1` API base helper.
- Fixed order checkout flow.
  - `POST /v1/orders` no longer starts a hidden default Paystack payment.
  - This lets checkout create the hold first, then explicitly initiate the selected MoMo or Paystack payment.
  - The frontend now sends `order_lines`, matching the backend request shape.
  - The frontend now reads `authorization_url`, matching the backend payment response.
- Fixed payment verification route usage.
  - Frontend now calls `GET /v1/payments/:id/verify`, matching backend routes.
- Fixed invalid ticket voiding status.
  - The database enum uses `voided`, but repository code attempted to write `cancelled`.
- Reduced production seed/demo risk.
  - Production/staging skips seed/demo/E2E migrations.
  - Runtime schema repair is now disabled in production/staging by default.
  - Render explicitly sets `ENABLE_SCHEMA_REPAIR=false`.
- Hardened backend startup.
  - Production now requires `JWT_SECRET`; it no longer falls back to a default shared secret.
  - JWT access/refresh TTLs now honor `JWT_ACCESS_TTL` and `JWT_REFRESH_TTL`.
  - Production migration failure now stops startup instead of silently continuing.
- Removed hard-coded Google Maps key from the event detail page.
  - Added `NEXT_PUBLIC_GOOGLE_MAPS_EMBED_API_KEY` as optional frontend config.

## Critical Findings

1. API contract drift existed between frontend, Vercel, and backend.
   - Backend: `/v1/*`.
   - Frontend/Vercel: mixed `/api/v1/*` and `/v1/*`.
   - Impact: live pages and admin calls can fail depending on environment configuration.

2. Checkout had duplicated payment initiation.
   - Order creation silently initiated Paystack even when the user chose MoMo later.
   - Impact: duplicate payment records, wrong payment method, confusing failed holds.

3. Production startup had demo/schema-repair coupling.
   - Runtime schema repair inserted fixed admin/scanner accounts.
   - Seed migrations included E2E data and stale Davido records.
   - Impact: unsafe production posture and polluted platform data.

4. Critical money/inventory/scanning flows lack automated tests.
   - Backend currently compiles, but there are no meaningful test files for order holds, payment webhooks, ticket generation, or scan redemption.
   - Impact: regressions can reach production unnoticed.

5. Frontend/scanner verification is blocked locally by npm filesystem/cache failures in this Windows sandbox.
   - Backend `go test ./...` passes.
   - Node dependency installation fails before lint/build because npm cannot create/write its cache and leaves partial `node_modules`.

## High-Priority Next Work

1. Add integration tests for:
   - order creation and capacity holds,
   - hold expiry/release,
   - Paystack webhook idempotency,
   - ticket generation,
   - scanner validation and duplicate scan race behavior.

2. Split migrations into:
   - schema migrations,
   - reference data migrations,
   - local/dev seed scripts.

3. Replace runtime schema repair with explicit migrations only.

4. Add a single generated API contract.
   - OpenAPI would be enough.
   - Generate or validate frontend client paths against backend routes.

5. Add CI gates:
   - backend test,
   - frontend lint/build,
   - scanner lint/build,
   - migration lint or dry-run,
   - dependency/security scan.

6. Move uploads off local Render disk.
   - Use GCS/S3/R2 for event media and ticket PDFs.

7. Add observability.
   - Structured logs, request IDs, webhook audit events, payment reconciliation dashboard, uptime checks, and error tracking.

8. Review auth/session model.
   - Admin token storage still uses browser-accessible state/session storage in places.
   - Admin 2FA exists but should be enforced consistently before production.

9. Remove stale/demo records from production DB manually.
   - Code now avoids new production seed/demo insertion, but existing rows may already exist.

10. Add deployment runbooks.
   - Vercel envs, Render envs, database backup/restore, key rotation, webhook configuration, rollback steps.

## Verification

- Backend: `go test ./...` passed.
- Live API probe:
  - `https://uduxpass-api.onrender.com/health` returned 200.
  - `https://uduxpass-api.onrender.com/v1/events` returned 200.
  - `https://uduxpass-api.onrender.com/api/v1/events` returned 404 before this compatibility fix is deployed.
- Frontend/scanner local build: blocked by npm cache/filesystem errors in this workspace, not by a confirmed source-level TypeScript error.

