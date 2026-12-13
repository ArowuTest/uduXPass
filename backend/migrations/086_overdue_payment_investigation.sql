-- Investigation by creation age, independent of worker scheduling.
BEGIN;
CREATE INDEX idx_payments_overdue_investigation
 ON payments (created_at, id)
 WHERE status = 'pending' AND resolution_required = false;
COMMIT;
