# uduXPass P0 — Paystack refund finality and durable recovery protocol

**Status:** DESIGN / RELEASE HOLD. This file does not certify implementation.
**Source examined:** `feat/uduxpass-production-hardening-20261115` at `b01f434`.
**Baseline:** original uduXPass `fa67040`, updated through migration 072.
**References:** Paystack Refunds API https://paystack.com/docs/api/refund/ ; refund lifecycle https://paystack.com/docs/payments/refunds/ ; webhook events https://paystack.com/docs/payments/webhooks/.

## Confirmed failure mechanism

1. `internal/infrastructure/payments/paystack_provider.go:Refund` performs `POST /refund` and returns the transaction reference or refund ID as a string when the API accepts the request. The parsed provider data already includes `Data.Status`, but it is not used to gate finality.
2. `internal/usecases/payments/refund.go:RefundOrder` treats that initiation as a completed refund, marking Payment/Order refunded, voiding Tickets and freeing unredeemed seats.
3. The provider's documented lifecycle is **pending → processing / needs-attention → processed OR failed**. A successful initiation is not proof of processed refund; a failed refund reverses the attempt to return money.
4. `internal/interfaces/http/server/webhook_receipts.go` currently deduplicates by `(provider,event_key)`. `server.go:handlePaystackWebhook` derives the key from `data.reference` / `data.id`. Different refund status events for the same refund can therefore collide and be dropped as duplicates.
5. `PaymentService.handlePaystackWebhook` currently only completes charges. It does not settle `refund.processed` through provider fetch and a row-locked refund transaction.
6. There is no durable unique refund-operation claim before provider network I/O, permitting concurrent Admin requests or lost-initiation acknowledgements to create financial uncertainty.

**Ruling:** Paystack automated refunds remain P0 HOLD. Do not tell customers a refund completed solely on POST acceptance, provider refund initiation or a signed but unverified webhook. Do not automatically void Tickets or free inventory until verified provider refund completion.

## Canonical correction — preserve existing architecture

No second Order/Payment system. Add a typed `RefundOperation` entity, `PaymentRepository` port/PG adapter, and existing Payment use case methods inside canonical UnitOfWork boundaries.

1. **Claim intent.** SuperAdmin/permission/CSRF-verified request locks current Order and completed Payment and atomically creates a unique `payment_refund_operations` row keyed by Payment ID. Persist a cryptographically generated provider refund reference compliant with Paystack's documented 8–64 character format. Restrict to the product's existing **full Order** refund; do not infer partial refunds.
2. **Initiate provider.** Outside database locks, issue `POST /refund` with original transaction reference, exact canonical amount in currency minor units and the persisted refund reference. Do not call again with a new reference when HTTP acknowledgement is lost. Capture provider refund ID, reference, status and amount/currency. Unknown responses remain `REVIEW_REQUIRED` until queried.
3. **Reconcile.** Verify `GET /refund/:id` against the original transaction identity, refund reference, amount and currency. Signed `refund.pending`, `refund.processing`, `refund.needs-attention`, `refund.failed` and `refund.processed` webhooks are **signals**; each status transition must be confirmed with Paystack's authoritative API.
4. **Finalise.** On provider-verified `processed`, lock RefundOperation, Payment, Order and all Tickets; transition payment/order to refunded; void Tickets; decrement sold only for formerly ACTIVE unredeemed Tickets; release only their specifically assigned seats; append immutable audit and commit once. Redeemed physical attendance remains consumed.
5. **Unsuccessful refund.** `pending`, `processing`, `needs-attention` and unclear states leave Payment/Order and Tickets in appropriately governed pending/refund-review custody, not `refunded`. `failed` must not void tickets or release inventory. Avoid double refund or automatic reissue without approved re-evaluation.
6. **Webhook uniqueness.** Dedupe refund lifecycle events by stable provider refund ID + event type (and safely record every status observation), not by charge transaction reference alone. Move existing raw webhook receipt SQL from server into one Payment/Inbox repository adapter as an architectural cleanup.
7. **Historical reconciliation.** Existing records marked refunded from refund initiation must be screened against provider records. Never automatically unvoid/mint old Tickets or rewrite historical finance status without separately verified settlement.

## Acceptance matrix (must be real, not mock-only)

- PostgreSQL17 strict migration replay; two-connection Admin refund-intent claim; only one upstream refund initiation under 16+ simultaneous requests
- Provider HTTP test: initiation returns `pending` → HTTP202 with `refund_completed=false`, zero ticket void and unchanged venue commitments
- Provider HTTP test: `processing` and `needs-attention` do not finalise money or seats
- Provider `processed` → authenticated, source/amount/currency-verified, exactly one financial transaction and idempotent Ticket void + assigned-seat release
- Provider `failed` after initiation → recoverable, no fraudulent "refunded" assertion
- Lost initiation ACK, server crash between provider acceptance and local update, delayed/reordered events, duplicate receipts, conflicting payloads and two separate instances
- Race with Scanner admission: only unredeemed seats released; consumed seats remain unavailable, including on inactive Event/Tier
- Exact signed-in Admin request/status UI and Customer Order state reflect *processing vs processed*, not just HTTP200
- Provider sandbox/test credential verification; independent security/financial release acceptance; production API configuration and operations/alerting

## Incremental fail-closed mitigation (not full acceptance)

The current hardening branch includes an incremental route fix:

- `server/paystack_webhook_key.go` gives every cryptographically signed `refund.*` webhook a receipt key made from its event type and raw-body SHA-256. This prevents a `refund.pending` event for a transaction from suppressing a later `refund.processed` event in the existing provider/event-key unique inbox. Ordinary `charge.success` keeps its original transaction reference idempotency key.
- `PaymentService.handlePaystackWebhook` explicitly rejects all `refund.*` callbacks while provider-status reconciliation is unavailable, rather than silently returning HTTP200 or writing false refund state. The existing webhook receipt remains retryable/failed. This is intentionally a **safe-off**, not a complete refund processor.
- Both legacy Paystack refund entrypoints (`RefundOrder` for paid Orders, `ResolveExpiredPayment(...,refund)` for captured funds) explicitly return `refund_finality_unavailable` **before any provider refund call**. This is an intentional runtime fail-closed release guard, not a delivered refund feature. The refund operation protocol in this document is still required before re-enabling the feature.
- No automatic Paystack refund finality claim is made by this mitigation. External Paystack refunds initiated outside uduXPass must be reconciled manually by Finance; no automatic financial or ticket status change is authorized until independent provider-finality verification is implemented.

## Implemented engineering candidate — migrations 073/074

- `94fa2a3` created the generic `RefundOperation` entity, canonical PaymentRepository persistence/unique claim, exact one-time provider initiation claim and typed Paystack refund initiation/fetch adapter. PostgreSQL17 strict M073 replay and 12-way concurrent Admin/worker collision tests PASS.
- M074 registers four typed Admin settings under the existing configuration registry, with `paystack_refund_enabled=false` by default. Request creation is disabled until explicit release approval; settlement checks continue for previously issued operations regardless of later disabling new requests.
- Migration 075 adds immutable `payment_refund_observations` history, keyed to the existing refund operation, and upgrades the terminal-state trigger to reject even same-status replays or evidence changes after `processed`/`failed`. The existing PaymentRepository adapter performs the provider-state UPDATE and audit INSERT in **one PostgreSQL statement**, so lost audit persistence rolls back the provider observation. Strict PG17 replay and audit fault-injection passed.
- The canonical Payment use case's `RequestPaystackRefund` now locks Order/Payment, writes exactly one operation and commits before provider I/O. `DrivePaystackRefund` verifies the original Paystack charge's amount/currency/numeric transaction ID, claims a single POST right and always uses the persisted refund reference. Ambiguous POST acknowledgements are reconciled by GET only; unresolved references become `review_required` after the configured interval.
- Provider `pending`, `processing`, `needs-attention` and `failed` update only the refund-operation observation. The original Payment/Order/Tickets/venue commitment remain unchanged. Only independently fetched `processed` with matching payment identity, numeric charge ID, amount and currency invokes the canonical locked Order→Payment→RefundOperation→Tickets UoW; it voids tickets, releases only never-redeemed assigned seats, and commits payment/order finality once.
- The existing Admin refund and captured-funds resolution routes use the typed release gate and return **HTTP202 `refund_processing`** for a durable operation—not `refund_completed`. A permission-checked GET `/v1/admin/orders/:id/refund-operation` exposes the actual current state and reference. The Admin Orders/Resolution screens show pending and provider outcomes without reporting an unverified refund as success.
- Signed Paystack `refund.*` callbacks are signals. They identify the original Payment and durable refund operation; an independent Paystack status fetch, not a callback payload, decides finality. Unknown or mismatched refund references fail closed.
- The obsolete synchronous Paystack `Refund` adapter method and the dead legacy refund-finality code inside `RefundOrder` / `ResolveExpiredPayment` have been retired. New Paystack provider refunds have **one** implementation path, the persisted operation and its source-verified worker. MoMo retains the independent, correctly non-final manual payout request.
- PG17 integration `TestPaystackRefundProcessedOnlyAfterVerifiedProviderStatusPG17` PASS: 12 concurrent Admin requests and 12 workers, exactly one upstream POST; pending/processing/needs-attention with Payment/Order still paid, signed webhook reconciliation, independently fetched processed, exactly-once refund/Ticket void and correct consumed-vs-released assigned-seat ledger.
- PG17 `TestPaystackRefundLostInitiationAckAndFailedProviderStatePG17` PASS: POST accepted/lost acknowledgement, no second POST, Finance review after absent provider reference, late failed provider lookup and no false refund or ticket change.
- Remaining release gates: approved Paystack test/live credentials, independent signed-in browser/Admin and actual provider sandbox replay, provider status polling and receipt audit under two application instances, genuine external refund bank settlement tests, operational alerts, refund-request maker/checker, and historical previously-marked-refunded review. **This is a source-and-isolated-lab candidate, not production acceptance.**

## Implementation hold

Do not merge this worktree to `main`, or deploy existing Paystack `RefundOrder` as trusted refund finality, until the above correction is implemented and independently tested. Current MoMo manual request handling in migration 072 is a separate, correctly safe-off workflow.
