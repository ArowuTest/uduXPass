# uduXPass release review - 29 December 2026

Reviewed against 6107025 and the working changes in this batch. The previous commit passed five workflows and twelve jobs. Recheck after every push. A named test covers only the stated behaviour. A decision or a lab result does not constitute production acceptance. No live permissions, payments, deployments or schema changes were made.

## Release foundations

| ID | Evidence and remaining work |
| --- | --- |
| A01 | CI passed at 6107025. Require the same checks on the new head. |
| A02 | Browser and Docker jobs passed. Verify the images actually deployed before release. |
| A03 | TestUnverifiedBuyerCannotReserve and TestOrderAppliesBookingFee passed in the isolated lab. Refresh sale windows during test setup. Historical UUIDs in SQL fixtures still require a compatible cross-app test dataset. |
| A04 | Dependency checks passed on the PR. Recheck production dependency trees at release. |
| A05 | Disposable PostgreSQL 17 and append-only audit checks passed. Verify existing M083 duplicates, M087/M088 preflight, runtime role grants and upgrade parity before cutover. |
| A06 | Local services and simulations are partial evidence. Joined staging acceptance remains open. |

## Scanner and admission

| ID | Evidence and remaining work |
| --- | --- |
| B01 | Stale bearer after logout fixed in 481217a. TestScannerLogoutRevokesBearer covers both routes. |
| B02 | Explicit empty grants retained in bb8f511. TestScannerGrantLifecycle passed. |
| B03 | Same suite verifies incompatible role changes are rejected. |
| B04 | Reused receipt and concurrent recovery checks in 7014de5. Legacy orphan and conflicting replies reproduced and corrected in 6107025. |
| B05 | TestScannerTwoGatesOneAdmission passed online. Verify operator refusal reports on site. |
| B06 | Pinned trust controls in dc0d259. Verify release keys and rotation on physical devices. |
| B07 | Operator binding and replacement-device retention tested. Check stale leases, revoked devices and loss of connectivity on hardware. |
| B08 | Offline admission is provisional. Two isolated gates can both provisionally admit the same code. Require a venue procedure, supervisor review and preserved receipts. Never sign old evidence with replacement keys. |
| B09 | First-install Chrome offline reload failed before the shell fix. After the fix the sign-in form rendered from the cached build. Recheck on installed Android and iOS, including camera and low-light use. |
| B10 | TestAdminProtectedRouteInventory and TestAdminGrantMatrix cover the configured admin actions. Exercise organizer and scanner boundaries separately in end-to-end tests. |

## Sales and finance

| ID | Evidence and remaining work |
| --- | --- |
| C01 | FIFO and admission credit tests passed at 29ee157. Cluster behaviour remains open. |
| C02 | Stale promotion reproduced. f9f1558 denies unconfirmed writes in strict mode. Require provider fencing and a failover drill. |
| C03 | Sale windows, holds, replay and capacity checks passed. Verify inventory after real refund and reversal. |
| C04 | PostgreSQL 17 HTTP handler and worker tests passed. Expired attempts cannot complete or defer. After a simulated interruption the initial 1,000 seats rolled back and a retry created 200,000. Lost completion recovered the same 33 seat IDs. Process-kill and hosted load drills remain open. |
| C05 | Per-order limits are distinct from cumulative recipient caps. Decide how holds, complimentary tickets and refunds count before enforcing caps. |
| C06 | Decide free registration and waitlist invitation rules independently of the traffic queue. |
| D01 | Payer binding in d56a451. Confirm verified email and phone-only policy with payment provider. |
| D02 | Payment uniqueness and custody in d56a451 and 3ee86a9. Inspect existing records before production migration. |
| D03 | Overdue investigation in d1db669. Provider sandbox settlement, refund and contradictory callbacks remain open. |
| D04 | Define organizer settlement, reconciliation and exception ownership. |

## Customer experience and delivery

| ID | Evidence and remaining work |
| --- | --- |
| E01 | Receipt and wallet separation in 6584e25. Verify real delivery and schedule consistency. |
| E02 | Mobile beneficiary and payment-return changes passed hosted builds. Verify on handsets. |
| E03 | 796b8da WAT/UTC and doors, 95f4de9 tier price review, 447859b payment amount and currency checks. Explicit venue zones and device acceptance remain open. |
| E04 | TestCompAllocation and deduplication at 6c6af80. Prove bulk quotas, CSV and retry outcomes. |
| E05 | Decide invitations, transfer, gifting and replacement rules. Keep beneficiary history. |
| E06 | Confirm SMS and email retry and delivery through approved providers. |

## Administration and operations

| ID | Evidence and remaining work |
| --- | --- |
| F01 | Session revocation, role refresh and restricted UI covered by 091d5f0, 0c6d9ae, d010747 and 2405a7d. Compare actual accounts to intended access. |
| F02 | Visibility and sale window tests passed. Verify maker/checker, cancellation and tier withdrawal decisions. |
| F03 | GCS adapter implemented for public media. Mocked OAuth, upload and delete contracts passed. Verify actual upload and retrieval, storage permissions, lifecycle and restore before release. |
| F04 | Review keyboard and assistive access, discovery and mobile seat selection. |
| F05 | 78 admin routes and 1,716 action/grant combinations checked at middleware level. Five registered operations return HTTP 501. Buyer create, update, delete and admin ticket update, validate require explicit scope. |
| G01 | Review 26 historic findings individually, production role separation, origins and rotation. Validate all truthy maintenance switches before startup. |
| G02 | Confirm monitoring, thresholds, dashboards, alert ownership and incident drills. |
| G03 | Isolated 100k queue and 200k seat evidence does not establish sustained mixed sale and scanner performance. |
| G04 | Provider failover, database point-in-time recovery, object restoration and incident rehearsal remain open. |
| G05 | Require exact release acceptance across customer, admin, organizer, scanner and mobile with provider evidence. No production go-ahead. |

## Proposed account recovery policy for owner review

Keep self-registration and verified ownership as the normal path. Allow scoped staff to correct non-identity details with a reason and a durable audit. Suspend a compromised account and revoke sessions together. Preserve valid tickets and transaction history. Route privacy erasure through a separate reviewed workflow.

Verify new contact ownership before switching a phone or email. If the former channel is lost, require independent evidence and a second reviewer. Notify the previous channel where safe. Never use a profile change to move a ticket between people.

For damaged codes, use an authenticated, event-assigned scanner with server validation and the same redemption ledger. During outages retain provisional evidence. For disputes and revoked devices, record the receipt identifier and supervisor decision separately. Never override prior admission, transfer ownership or discard a receipt solely to clear a queue.

## Event creation and storage follow-up

The PostgreSQL regression first demonstrated that an expired worker could extend its retry or record success before the event existed. The worker now checks its original attempt, administrator, organizer, reserved event and lease inside the event transaction. It locks the operation through seat insertion and checks the database clock again before committing. A stale completion must be recovered from the reserved event and tiers. Keep the same idempotency key when recovering a lost HTTP response.

For the existing GCS production option, use a dedicated public event media bucket and a service account scoped to that bucket. Supply GCS_BUCKET and either GCS_CREDENTIALS_FILE or GCS_CREDENTIALS_JSON using the deployment secret manager. Inline credentials take precedence. GCS_BASE_URL optionally sets the HTTPS public delivery prefix. The adapter writes only under public-media/ and does not configure public access. Keep ticket codes, identity documents and receipts outside this bucket.

Before enabling the adapter in a hosted environment, verify a test image upload through the admin portal, fetch the returned URL without staff authentication, verify delivery through the intended CDN, delete the test object and check cache expiry. Confirm that other prefixes remain private. Test restoration with a disposable object and document retention and recovery times. An upload with an uncertain outcome may leave an orphaned object. Reconcile objects against references before any cleanup.
