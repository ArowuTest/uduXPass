-- Preserve pending financial custody while fairly scheduling verification.
BEGIN;
CREATE INDEX idx_payments_pending_reverification
    ON payments ((COALESCE(reconciled_at,created_at)), id)
    WHERE status = 'pending' AND resolution_required = false;
COMMIT;
