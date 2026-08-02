-- Payment reconciliation + refund support.
--
-- Adds the columns and indexes needed by (a) the background reconciliation
-- worker that re-verifies payments stuck in `pending` (lost-webhook recovery)
-- and (b) the admin-controlled refund/paid-after-expiry resolution flow.
--
-- Purely additive and idempotent: no enum changes, no data rewrite. The
-- payment/order status enums already contain 'refunded', so refunds reuse the
-- existing state machine; these columns only record audit + reconciliation
-- bookkeeping. A paid-after-expiry case is represented as a still-`pending`
-- payment with resolution_required=true (funds captured at the provider but not
-- yet reconciled into a ticket or a refund), surfaced to an admin queue.

ALTER TABLE payments ADD COLUMN IF NOT EXISTS reconciled_at TIMESTAMP WITH TIME ZONE;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS reconcile_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS resolution_required BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS resolution_note TEXT;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS refund_reference TEXT;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS refund_amount NUMERIC(10,2);
ALTER TABLE payments ADD COLUMN IF NOT EXISTS refunded_at TIMESTAMP WITH TIME ZONE;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS refund_reason TEXT;
ALTER TABLE payments ADD COLUMN IF NOT EXISTS refunded_by UUID;

-- Drives the reconciliation worker's stale-pending scan: only pending payments
-- that are not already parked for admin resolution, ordered oldest-first.
CREATE INDEX IF NOT EXISTS idx_payments_stale_pending
    ON payments (created_at)
    WHERE status = 'pending' AND resolution_required = false;

-- Drives the admin resolution queue (paid-after-expiry cases awaiting a
-- re-grant or refund decision).
CREATE INDEX IF NOT EXISTS idx_payments_resolution
    ON payments (created_at)
    WHERE resolution_required = true;
