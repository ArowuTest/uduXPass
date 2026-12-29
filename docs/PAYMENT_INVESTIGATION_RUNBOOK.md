# Finance investigation and payment custody operations

## Distinguish the two queues

The Admin > Resolutions page has two distinct populations:

- **Unconfirmed provider payments**: pending payments older than the configured escalation threshold, regardless of whether the reconciliation worker has ever observed them. Read-only. Age is not evidence of failure, capture or refund. The page shows the configured reconciliation switch, not a worker health guarantee.
- **Confirmed captured-funds exceptions**: independently verified captured funds requiring supervised financial resolution, including manual payout cases. Existing role, capacity and provider-finality guards remain mandatory.

Use payment ID, order ID, provider reference, exact amount/currency, creation time and last reconciliation attempt to investigate. Do not export raw provider responses or customer data. The investigation queue is paginated and changes as payments resolve; refresh from page one when investigating a changing backlog.

## Investigation procedure

1. Confirm the case in the investigation queue and the provider's authorised dashboard or support channel. Record the reference, timestamp, amount, currency and independent evidence in the approved restricted finance case record.
2. If provider reports pending, missing reference, timeout, or inconsistent evidence, retain custody. Do not request another payment, manually confirm a transfer on the same order, refund, or re-grant based on that evidence alone.
3. If automatic reconciliation is disabled, escalate to the platform operator. Check worker health, provider connectivity, credentials, backlog and configuration before restoring service. Do not edit financial rows to clear a queue.
4. If provider independently confirms terminal failure, the existing verification service can apply that evidence. If provider confirms capture, the existing transactional completion service either fulfils the payable order or parks funds for supervised resolution. The queue itself does not execute any of these actions.
5. For captured funds, follow the existing re-grant/refund controls. Re-grant is capacity-checked. Paystack refund finality must be independently verified. MoMo payout request is not payout completion. Retain evidence and apply approved financial authorisation and segregation of duties.

## Deployment and acceptance

- Apply M086 after M085 using the strict migration runner. The new partial index supports oldest-first investigation; coordinate index creation with production database write-lock planning.
- Audit historical pending/negative payments and existing duplicate provider references before release. Never silently delete or reclassify payments.
- Verify permissions for finance viewers and deny unrelated roles; ensure no raw provider response or access code is returned by the new queue.
- Run the isolated API E2E and browser finance gate. The fixture disables charge reconciliation to prevent synthetic references reaching external providers. Never use the fixture against a deployed service.
- Complete provider sandbox certification (pending, missing reference, lost ACK, delayed success, verified failure, refund finality), existing database preflight and production worker monitoring before go-live.

This is a read-only investigation workflow, not a new case-management or maker/checker system. Assignment, SLA ownership, independently verified manual payout completion and external evidence retention require the approved finance operating process. No new force-fail or manual provider-state override is introduced.
