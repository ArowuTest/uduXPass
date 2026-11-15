-- Bounded re-verification of negative provider outcomes.
-- A later confirmed capture must be parked in existing resolution_required
-- custody, never silently dropped or allowed to mint without supervisory review.
BEGIN;

CREATE INDEX idx_payments_terminal_reverification
    ON payments ((COALESCE(reconciled_at,created_at)), created_at, id)
    WHERE status IN ('failed','cancelled') AND resolution_required=false;

COMMIT;
