# uduXPass production-hardening checkpoint — 15 November 2026

## Source and scope

- Repository: `ArowuTest/uduXPass` (private).
- Original baseline: `fa67040ab88d38572fafbfd02e02857479ab8d1d` (`main`, 3 August 2026).
- Working branch: `feat/uduxpass-production-hardening-20261115`.
- Prior committed hardening: `03d93b1`.
- Dedicated local worktree: `C:\Users\sanus\VibeTide\uduxpass-seed\.worktrees\uduxpass-production-hardening-20261115`.
- The upstream `main` and VibeTide-modified `feat/yellovibetide-demo-20261016` worktrees are **not** changed by these engineering tranches.

uduxPass remains the commercial platform. Preserve the existing `internal/domain/entities`, `internal/domain/repositories`, `internal/infrastructure/database/postgres`, `internal/usecases`, HTTP adapter, and `UnitOfWork` boundaries. SQL belongs in PostgreSQL adapters/migrations, not handlers or use cases.

## Tranche 1 — committed as 03d93b1

- Ticket serials: current `TIX-` codes use a full compact UUID suffix (128-bit). The prior six-character `TIX-` and `UDUX-` variants remain recognized. Ticket UUID remains authoritative for redemption; unique serial constraint remains a backstop.
- Paid and complimentary settlement: convert a valid tier hold to sold inventory in one PostgreSQL statement. No transient double committed count at the last finite seat.
- Migration 068: venue-wide committed capacity ledger across tiers. Physical venue cap reductions below held+sold inventory and concurrent cross-tier oversell fail closed.
- Scanner: current account/role/permission/assignment/session check under transaction; successful redeem, immutable validation audit and session stats atomically commit. Idempotency-key reuse for a different Ticket is rejected, and rejected scan audit write failures propagate rather than pretending persistence.
- Offline: short-lived signed Ed25519 manifest/lease, immutable frozen membership, paging/digest, authority-epoch fencing, provisional client capture and server-final reconciliation.
- Scanner PWA dependency updates: earlier audited 18 vulnerabilities reduced to zero in the subsequently verified lockfile.
- Exact RS256 ticket algorithm, issuer and subject claims are verified.

## Tranche 2 — device proof and approval

Migration 069 adds device registration/immutable Ed25519 public key, SHA-256 fingerprint, lifecycle `PENDING / ACTIVE / REVOKED`, durable nonce replay guard, and ties signed offline leases to device ID + fingerprint. Approval and revocation bump Scanner offline-authority epoch via the database. Device private keys remain local to IndexedDB and are not sent to the API.

Scanner PWA generates a non-exportable Ed25519 private key, registers the public key as PENDING, waits for Admin approval and signs a canonical request proof over Scanner ID, device ID, request type, subject, timestamp and nonce. Manifest page acquisition and reconciliation require fresh proof. The backend verifies proof and checks current device authority inside its admission/manifest transaction; stale/revoked keys fail closed. The signed lease V2 includes device identity/fingerprint and the entire signed ticket manifest is verified before activating offline authority.

Admin Scanner-management page exposes the existing Scanner account's devices and current fingerprint. Only existing Scanner-management permission may approve/revoke. Revoke is irreversible for that key; a newly generated key requires new approval. API responses expose metadata/fingerprint but never private-key material.

Scanner logout now invokes the server logout/revocation endpoint. The UI counts pending local receipts, requires confirmation before logging out with unsynced entries and distinguishes confirmed server revocation from local-only sign-out. Unsynced local evidence is not deleted.

### Runtime configuration

- `SCANNER_OFFLINE_ED25519_SEED_B64`: base64 of a persistent 32-byte server signing seed; absence keeps offline issuance unavailable, not insecurely ephemeral.
- `SCANNER_OFFLINE_LEASE_SECONDS`: optional 30..900 seconds (default five minutes); absolute maximum fifteen minutes.
- Ticket public and private keys follow existing uduXPass RS256 configuration.
- For offline operation, a Scanner role must have `scan_tickets` and `bulk_scan`, current Event assignment and session; device must have Admin status ACTIVE.
- Offline manual serial is intentionally prohibited. Online manual entry still has a separate permission.
- Device approval uses the existing Admin principal/RBAC/CSRF governance, not a separate admin identity.
- Server-side ticket status/epoch/assignment remain final. All offline decisions displayed by a disconnected PWA are provisional.

## Tranche 3 — complimentary allocation integrity (migration 070)

A durable `ComplimentaryAllocation` entity and `OrderRepository.ClaimComplimentaryAllocation` now replace the unbounded/racy `GetByUserID(...,200,0)` duplicate check. PostgreSQL `complimentary_allocations` enforces one grant per Event/recipient with a primary key, a deferred Order FK, an append-only trigger, and preserved issuing Admin/tier/creation evidence. The claim, inventory conversion, zero-value Order/OrderLine, assigned seat (where applicable) and RS256 Ticket share the existing canonical UoW transaction. Historical zero-value paid tickets are backfilled without assuming the older Order repository persisted `meta_info`.

The `UserRepository.GetOrCreatePhoneIdentity` port resolves concurrent recipient creation via `users(phone)` uniqueness and never sets `phone_verified=true` for an Admin-created recipient. OTP verification remains separate. `OrderRepository.Create` now persists `meta_info`, `booking_fee`, `paid_at`, and `confirmed_at`, and canonical Order reads return the preserved metadata. No SQL moved into the Comp use case or HTTP handlers.

**Evidence:** isolated PG17 database `uduxpass_hardening_comps_20261115`: strict migrations 000–070 applied and verified again; `TestComplimentaryAllocationConcurrentReplayPG17` PASS, including two concurrent allocation requests (one issue/one skip), repeat-upload skip, verified RS256 QR, full recipient/Admin metadata, unverified new recipient and rollback of new user+claim on full venue. This synthetic database should be dropped after capturing evidence; the immutable grant trigger deliberately forbids row deletion.

## Verified evidence and boundaries

- Linux Go **1.25.12**, isolated WSL `B8PG17Labs`: `go test ./... -short -count=1` PASS, `go vet ./...` PASS, `go build ./...` PASS after the device tranche. Tests are not a substitute for PostgreSQL or browser E2E.
- Scanner Vitest **28/28 PASS** after device and explicit logout tests; `npm run check` TypeScript PASS. Scanner production build previously passed and `npm audit --audit-level=high` previously reported zero vulnerabilities; rerun at release candidate.
- uduXPass Web Admin `npx tsc --noEmit` PASS; `npm run lint` PASS with one existing unrelated unused-eslint-disable warning in `admin/settings/page.tsx`; Next.js production build PASS (39 pages). The Admin page was subsequently re-edited with a narrowly scoped integration; final release must rerun its build.
- Dedicated PostgreSQL 17.11 cluster: `127.0.0.1:55731`, separate synthetic database `uduxpass_hardening_03d93b1_device`. **Strict migrations 000–069 applied and verified on second checksum replay**. `TestScannerDeviceProofPG17` PASS: immutable device identity, nonce replay, device/lease binding, approval/revocation epoch fencing. Separate earlier `TestEventVenueCapacityAuthorityPG17` PASS: two-connection cross-tier last seat, capacity reductions, release and held→sold.
- No payment provider sandbox, full signed-in browser multi-app E2E, production infrastructure, physical offline two-device conflict or 200k-seat HTTP lost-ACK recovery has been accepted for this source.
- Do not infer new tests have passed unless they were run and their exact exit codes recorded.

## Tranche 4 — order references and financial verification (candidate)

- New Order references retain the `UDX-` prefix within the existing `VARCHAR(16)` schema, but use 60 random bits encoded as 12 unambiguous Base32 characters. Initial insertion retries conflicting references at the PostgreSQL unique index without replacing the Order UUID/secret or poisoning the UnitOfWork transaction. Historical `UDX-` eight-hex references remain valid.
- `TestOrderReferenceUniqueCollisionRecoveryPG17` PASS twice in the disposable PG17 lab, including an explicitly forced collision with an old reference. 25,000-reference unit test PASS. Committed as `7884ac0`.
- Settlement verification is being hardened to reject missing/zero/nonfinite settled amounts, currency mismatch or missing currency; MoMo status provider now parses the entire decimal and validates its external reference; Paystack verification requires HTTP 200 and exact local provider reference. Provider tests use real httptest HTTP adapters, not trusted webhook payloads.
- `PaymentRepository.UpdateProviderEvidenceIfPending` is a conditional PostgreSQL UPDATE that only merges negative verification evidence while `status='pending'`. It replaces the stale whole-row Payment update following network verification. `MarkTerminalStatusIfPending` now serializes provider webhook evidence as JSONB in the PostgreSQL adapter rather than sending a raw Go map to the driver.
- `TestPendingProviderEvidenceCannotClobberCompletedPaymentPG17` PASS: two independent DB connections show negative evidence cannot downgrade committed successful settlement; duplicates cannot overwrite terminal status. No tickets were minted by any negative evidence path.
- Contradictory provider success AFTER a terminal failure and the Admin regrant conversion path are still under hardening. Do not promote those to release acceptance until checked against live PG and simulated provider events.

## Tranche 5 — late provider success and supervised re-grant (migration 071)

- `Payment.ParkVerifiedCapture` preserves the original failed/cancelled/pending status when independently verified provider settlement arrives after a prior negative webhook, Order expiry or cancellation. `resolution_required=true` holds real captured funds for an authorised decision; the webhook does **not** automatically mint tickets. Public payment verification includes the resolution flag.
- A bounded, configurable terminal recheck window (`payment_terminal_recheck_window_seconds`; operational default 72 hours) revisits failed/cancelled payments. The PostgreSQL repository uses a partial index and conditional recheck evidence writes; duplicate negative responses cannot downgrade completed financial finality.
- `ResolveExpiredPayment` requires an authenticated Admin principal, checks current locked Payment and Order state, forbids re-grant on cancelled/paid/refunded Orders or where any tickets already exist, and sorts tier claims canonically to avoid cross-tier deadlocks. An existing active hold is converted to sold in one statement; if the expiry worker released the hold, a new claim is required. Partial/unmatched holds fail closed. Signed ticket mint, Payment/Order transition and durable email delivery job commit in one UoW.
- A MoMo refund instruction with no actual payout is not recorded as a successful refund in this resolution route. Captured funds remain in financial custody with an explicit manual-payout-required status; actual manual payout confirmation is a separate release gate.
- **PG17 evidence:** `TestVerifiedTerminalCaptureAndRegrantPG17` PASS: failed → independently verified → custody with zero Tickets → authorised Admin re-grant → exactly one signed Ticket, sold=1/held=0/event commitment=1, repeat Admin action rejected. In the same test, a second expired Order on a physically full Event remains in captured-funds custody with zero Tickets when re-grant fails. `TestPendingProviderEvidenceCannotClobberCompletedPaymentPG17` PASS: two-connection finality race, negative webhook idempotence, terminal recheck eligibility/cooldown and unchanged closed states. Both use isolated synthetic PostgreSQL 17.
- Still required: independent real-provider negative→positive webhook/reconciliation browser proof, definitive MoMo manual payout governance, duplicate provider refund/DB failure replay, financial maker/checker and deployment NFR.

## Tranche 6 — assigned-seat refunds and Scanner concurrency

- Existing `TicketRepository.GetByOrderForUpdate` now locks each Ticket in the order, independently of Event/Tier soft-active flags, as financial refunds must never hide a valid issued ticket because an event was later unpublished or disabled.
- `SeatRepository.ReleaseByIDsForOrder` releases *only* the specific seats belonging to Tickets that remained active immediately before refund voiding; redeemed physical seats remain sold/consumed and cannot be resold.
- Refund UoW takes Ticket row locks, snapshots active counts by OrderLine, voids existing Tickets, decrements tier sold counts for unredeemed Tickets only, and selectively returns assigned seat rows in the same transaction. A competing Scanner conditional active→redeemed update must lose after the refund commits.
- Isolated PG17 test `TestAssignedSeatRefundNeverReopensRedeemedSeatPG17` PASS, including two connections racing a Scanner redemption against refund, deliberately inactive Event/Tier, exactly one seat reopened and one already-redeemed seat remaining consumed, tier sold=1/held=0 and Event committed=1. No external provider refund was issued in this synthetic inventory race.
- Open: MoMo manual payout must be represented honestly, and Paystack concurrent provider refund requests require independent financial-custody/duplicate-provider-call acceptance.

## Tranche 7 — manual MoMo payout custody (migration 072)

- The old paid-Order refund path could mark a MoMo payment `refunded` with a literal `MANUAL` reference despite no transfer having occurred, voiding tickets and freeing capacity prematurely. **This is a confirmed source-level financial-finality defect.**
- The new `ManualPayoutRequest` domain entity, `PaymentRepository.ClaimManualPayoutRequest` port and PostgreSQL adapter now write one immutable, unique-per-payment payout request. The same UoW locks current Order/Payment and records `resolution_required` custody. No new SQL appears in use cases or HTTP handlers.
- **For completed MoMo payments:** a SuperAdmin refund request returns HTTP **202** with `status=manual_payout_pending` and `refund_completed=false`; Order remains paid, Payment completed, all Ticket statuses and seat/inventory commitments stay unchanged. Repeats cannot mint additional payout requests or claim refunds.
- **For late-captured/expired MoMo payments:** the existing Admin resolution action uses the same immutable payout-request authority; Payment remains failed/pending with `resolution_required=true`, and no automatic ticket or refund finality is claimed.
- Migration `072_manual_momo_payout_requests.sql` creates the append-only payout-request ledger and `payment_legacy_manual_payout_review` view to identify historical `refunded`/literal-`MANUAL` cases for Finance investigation. Historical money and ticket records are **not automatically rewritten**, as doing so would be unsafe without independent settlement evidence.
- The Admin Orders and Payment Resolution screens explicitly distinguish pending external payout from completed refund. Entries already awaiting payout cannot be re-granted or falsely marked refunded through the legacy UI.
- **PG17 evidence:** fresh isolated PostgreSQL 17 migration 000–072 and strict checksum replay PASS; `TestManualMoMoRefundRequestDoesNotPretendPayoutPG17` PASS, including paid MoMo request/repeat, immutable audit trigger, late-captured funds path, original Ticket unchanged, financial status unchanged and committed capacity unchanged.
- **External dependency remains:** actual payout instruction execution, provider/bank settlement evidence, independent checker verification, and final payout-confirmation workflow have not been integrated. The platform deliberately does not mark a refund completed without those dependencies.

## P0 financial release hold — Paystack asynchronous refund finality

Source review against Paystack's current official Refunds API confirms `RefundOrder` incorrectly treats `POST /refund` acceptance as completed settlement, even though Paystack returns pending/processing/needs-attention/failed/processed states. Existing provider HTTP initiation must not be used as a release-ready refund finalizer.

Exact design and acceptance task: `docs/product/2026-11-15_UDUXPASS_PAYSTACK_REFUND_P0_PROTOCOL.md`. The current branch adds fail-closed handling for `refund.*` webhook receipts (distinct lifecycle event keys and rejection until provider-verification consumer exists). The two legacy Paystack refund commands are also **blocked before provider I/O**, preventing unsafe refund initiation or false Order/Payment/ticket finality. The complete idempotent async refund saga remains **NOT IMPLEMENTED / P0 HOLD**.

## Tranche 8 — provider-verified Paystack refund workflow (M073/074)

Source candidate includes one durable `RefundOperation` per Payment, a one-time POST claim under unique PostgreSQL authority, verified source transaction ID, mandatory provider refund reference/amount/currency matching, fail-closed ambiguous initiation recovery and a separate retryable reconciler. `paystack_refund_enabled` is registered **default false**; disabling new refund initiation does not abandon previously created operations. Only a later independently fetched Paystack `processed` state authorizes an atomic Order/Payment/Ticket/Seat/venue commitment change, while pending/processing/needs-attention/failed retain original financial and ticket status.

Isolated PostgreSQL17 tests PASS for 12 simultaneous Admin/worker requests→one POST, pending→processed financial settlement, consumed assigned-seat retention, signed webhook reference mismatch, lost HTTP acknowledgement→single reference lookup/no duplicate POST, eventual failed refund with intact paid Order. M073 strict 000–073 replay PASS, M074 settings migration PASS. Exact design and remaining release HOLD: `docs/product/2026-11-15_UDUXPASS_PAYSTACK_REFUND_P0_PROTOCOL.md`.

## Tranche 9 — immutable Paystack refund evidence (M075)

A new append-only `payment_refund_observations` PostgreSQL ledger records each independently verified refund status with provider refund/transaction IDs, JSONB evidence and timestamp. The original M073 refund-operation identity trigger was strengthened (without rewriting old migrations) to reject even same-status mutation of terminal `processed`/`failed` records, provider identities and initiation evidence. The Payment repository's `UpdateRefundOperation` executes one atomic UPDATE+INSERT CTE; a failed observation insert therefore rolls back the provider-state update.

**PG17 evidence:** strict migration 000–075 checksum replay PASS; pending,processing,needs-attention,processed each have append-only evidence; attempted audit UPDATE and processed-refund evidence mutation rejected by SQLSTATE23514; deliberate fault-injected audit INSERT rejection rolls back the operation status completely. Both targeted integration tests PASS. The separate Paystack operational release flag remains default OFF pending provider sandbox and independent signoff.

## Tranche 10 — Event transaction rollback and inventory aggregate corrections

- `EventService.CreateEvent` now uses unconditional deferred UoW rollback. A rejected assigned layout previously returned through a shadowed error, potentially leaving its PostgreSQL transaction unclosed. A committed operation is unaffected by the harmless post-commit Rollback.
- `TicketTier.HeldCount` is now a first-class canonical entity field sourced from existing PostgreSQL `held_count` in the tier repository's detail/list/active projections; no parallel capacity model or handler SQL introduced.
- `Event.GetAvailableTickets` subtracts both Sold and Held counts for loaded active tiers rather than treating held inventory as immediately sellable. `Event.GetSoldTickets` no longer returns placeholder zero; it aggregates sold across loaded tiers, including retired tiers that can still hold valid issued tickets. Full unbounded database figures remain the EventStats repository's authority.
- Isolated PG17 `TestRejectedAssignedSeatLayoutRollsBackEventCreationPG17` PASS with pool MaxOpenConns=1, verifying rejected layout leaves no Event/ledger row, the same connection immediately creates a valid Event, and active held_count=2 is read correctly through canonical TicketTierRepository. Unit tests and full Go short suite/vet/build PASS.
- Next high-priority security scope: public Event creation/update status must not bypass dedicated `event_publish` permission. The published state must use a conditional transaction rather than a stale read→write.

## Tranche 11 — Event publication TOCTOU, authorization and sales lifecycle (M076)

- **Canonical source:** `EventService.CreateEvent` creates draft-only and rejects attempts to embed a public lifecycle status in the generic creation payload. Admin generic `PUT /events/:id` rejects status changes even when the caller has ordinary `event_edit` permission. Admin `POST /events/:id/publish` is the sole draft→public endpoint and requires `event_publish`; new `POST /events/:id/start-sale` uses the same permission for published→on_sale or sold_out→on_sale with capacity recheck. The Admin Event detail UI has distinct Publish and Start/Reopen Sales controls.
- **Single transaction:** `EventService.PublishEvent` locks current Event (including Organizer provenance and review submission) and current eligible ticket-tier source inside one existing UoW, uses `PublishIfEligible` conditional compare-and-set, then commits before sending best-effort notification. `StartSale` likewise locks Event, live uncommitted tier inventory and conditionally sets on_sale. No handler or use case added direct SQL.
- **Generic repository safety:** `EventRepository.Update` no longer writes lifecycle `status`; a stale Event edit must match current status or updates zero rows. `submitted_for_review_at` is monotonic under generic edits (COALESCE), and deprecated direct `UpdateStatus` fails closed. Ordinary Admin tier-capacity edits no longer silently reopen sold-out public sales.
- **Organizer review:** the obsolete `organizer_auto_publish` shortcut was retired because an Organizer principal could publish before an eligible tier/review existed. Registry no longer exposes the unsafe toggle; M076 explicitly resets historical database value to false without deleting audit history.
- **Database defense:** M076 adds an independent PostgreSQL trigger rejecting invalid draft→published and published/sold_out→on_sale transitions when source submission, Event date, tier activity or free inventory is ineligible. Application RBAC remains the permission authority; database trigger is a separate consistency guard, not a substitute for identity authorization.
- **PG17 evidence:** fresh disposable DB strict baseline through M076 PASS. `TestEventPublicationCurrentSourceAndConcurrencyPG17` PASS: unsubmitted Organizer and tierless Event rejected, live-tier withdrawal wins over stale approval, 16 racing checker requests produce **exactly one successful publication**, a stale generic edit/direct status repo cannot undo approval, full-held inventory refuses sale reactivation, released inventory permits it, committed Organizer submission permits publication. Direct raw SQL bypass attempts are rejected by named SQLSTATE23514 constraints.
- **Permission tests:** `TestEventPublicationAndSalePermissionNotInheritedFromEventEdit` proves `event_create`, `event_edit` and `event_delete` cannot authorize the two lifecycle routes. `TestGenericEventUpdateCannotBypassPublication` and draft-only use-case tests PASS.
- **Compatibility note:** original uduXPass Orders still permits checkout when an Event is `published` **or** `on_sale`. Therefore `start-sale` is an authorised Event status operation and sold-out reopening gate, **not yet** an independently enforced switch that forbids checkout while published. Changing this underlying commercial policy must be a separate deliberate, tested product decision, not a hidden side effect of security refactoring.
- **Release HOLD:** the same exact source has not yet passed real signed-in independent Admin checker / Organizer / Customer public-discovery browser E2E, approval actor separation (maker/checker), production NFR or security-source mutation replay. Do not infer release acceptance from PG source tests.

## Tranche 12 — bounded-memory physical assigned-seat generation (200K)

- Original `EventService.CreateEvent` built each full physical seat pool into one `[]*Seat` and rejected tiers above a fixed 100,000 seats. Both have been retired. `assignedSeatPlan` validates seat counts against the authoritative PostgreSQL INTEGER representation rather than an arbitrary ticket-product cap, checks mutually exclusive layouts, duplicate/blank row identifiers, UTF-8/column lengths, and detects duplicate physical section prefixes across tiers before beginning a UoW.
- The feature streams physical `Seat` entities in **1,000-row maximum batches** into the existing UoW-bound `SeatRepository.CreateBatch`, and sets `TicketTier.Quota` to the exact validated physical seat count. Any repository failure or context cancellation rolls back Event, Tiers, prior seat batches and related PostgreSQL authority in one transaction. A specified Event venue capacity cannot be lower than the count of distinct physical assigned seats.
- **Unit evidence:** `TestAssignedSeatLayoutStreamsTwoHundredThousandWithoutFullHeapSlice` PASS for both a 200K flat layout and 1,000 rows × 200 seats, exactly 200 bounded batches with stable first/last labels and unique UUID identities. Contradictory layouts, duplicate rows, blank rows, overflow, column-length violations, cancelled context and failing repository callback PASS negative tests.
- **PG17 evidence:** `TestAssignedTierPhysicalTwoHundredThousandSeatsPG17` PASS on the disposable isolated PostgreSQL17 lab. It committed exactly **200,000 unique seat rows** with matching tier quota, sold=0, held=0, Event committed=0 and draft status. The physical transaction completed in approximately **21.7 seconds**; no production NFR is inferred. `TestRejectedAssignedSeatLayoutRollsBackEventCreationPG17` PASS with duplicate section and over-capacity preflight checks and a one-connection PG pool.
- **P0 HOLD:** the current Admin CreateEvent HTTP path remains synchronous. A 200K transaction can exceed client/proxy timeouts, and the platform does not yet provide a durable HTTP202/idempotency-key operation, actor-scoped polling, process-loss retry and lost-ACK recovery on the same source. This must be fixed before claiming large-event browser/release readiness. Do not treat the physical PG test as proof of asynchronous HTTP operational safety.

## Tranche 13 — unbounded attendee CSV with bounded audit pagination

- The original Admin attendee CSV used `TicketRepository.GetByEvent(... Limit:100000)`, silently truncating events above 100,000 tickets and allocating up to 100,000 enriched Ticket structs in memory. It also used public discovery filtering, which erased legitimate historical/financial audit records when an Event, tier or Order was soft-disabled.
- Added `TicketRepository.ListEventAuditAfter` to the **existing** domain repository port and canonical PostgreSQL adapter: a bounded 1–2,000 Ticket UUID-keyset page, sorted by `t.id`, joining existing OrderLine/Tier/Event/Order records regardless of `is_active`. This is a privileged reporting method, never a Customer or Scanner authority; no direct SQL added in use cases or handlers.
- The Admin `ExportTickets` handler now preflights the first bounded page before sending HTTP CSV headers; `streamEventTicketAuditCSV` writes 1,000-row maximum pages until exhaustion. CSV fields are RFC4180 quoted with formula-injection shielding for attacker-controlled email/tier/serial fields. Response includes `Cache-Control: private, no-store` and `X-Export-Status` trailer marking complete versus interrupted streaming. No arbitrary attendee count cutoff.
- **Tests:** `TestHistoricalTicketCSVStreamsOver100KWithoutMemoryCap` PASS: 100,017 synthetic Tickets exported in 101 keyset fetches with a peak 1,000-row page. Spreadsheet formula-injection and database-read failure propagation PASS. `TestHistoricalTicketAuditKeysetIncludesInactiveRecordsPG17` PASS on isolated PostgreSQL17: 357 issued Tickets, Event/Tier/Order deactivated, 29-row pages; exactly 357 unique Tickets, one redeemed, no missing historical email/tier identity.
- **Operational qualification:** UUID-keyset reporting gives stable progression and bounded memory, not a single immutable point-in-time database snapshot if other systems modify Tickets while exporting. For regulatory point-in-time snapshots or very large audit trails, introduce a durable background export job with snapshot/custody evidence. Ordinary CSV download may still terminate on network disconnect, signaled as incomplete.

## Open acceptance gates / next engineering

1. Independently replay two-connection Scanner authorization/revocation and device nonce concurrency in PG17 with adverse scheduling. Execute real browser Admin approve→Scanner lease→offline capture→reconcile/revoke.
2. Review offline timestamp backdating, tampered browser storage and disconnected multi-device duplicate physical-admission risk. Signed leases authenticate issuance but do not make browser time/OS trusted. High-risk venues require online authority or inventory sharding/supervisor SOP.
3. Paid group beneficiary ownership and final ticket issuance verification must be explicit; payer must not silently equal every attendee. Keep identities and per-Event beneficiary policy configurable, not MTN-specific.
4. Complimentary issuance (migration 070): source and PG17 concurrency/replay/rollback PASS; continue with adversarial two-Admin browser and operational void/reissue governance. Do not silently reissue an immutable grant.
5. Financial settlement/refund adversarial cases: contradictory provider webhooks, failed→success transitions, lost acknowledgment and provider/DB crash boundaries, safe manual custody/reconciliation. Never treat a webhook alone as financial finality.
6. Large assigned-seat creation: bounded asynchronous idempotent HTTP 202/status/worker creation, physically verified exact row count and lost-completion-ACK recovery under current uduXPass entity/repository/UoW ownership.
7. Full frontend/browser and load/chaos gates, accessibility/performance and operational rollout/migration plan. Scanner PWA offline manifest currently caps at 12,000 tickets; larger Events require online scanning or intentional sharding, not an implied global offline guarantee.

## Resumption

Read this checkpoint **and actual Git HEAD/status/diff**, not README. Do not overwrite uncommitted work or preserve obsolete duplicated authority. Keep a local commit for every green coherent tranche; do not push/merge into `main` without release review.
