-- Durable MoMo manual payout *requests*, NOT settlement finality.
BEGIN;
CREATE TABLE payment_manual_payout_requests (
 id UUID PRIMARY KEY,
 payment_id UUID NOT NULL UNIQUE REFERENCES payments(id) ON DELETE RESTRICT,
 order_id UUID NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
 requested_by UUID NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
 amount NUMERIC(12,2) NOT NULL CHECK(amount > 0),
 currency VARCHAR(3) NOT NULL CHECK(length(currency)=3),
 reason TEXT NOT NULL CHECK(char_length(btrim(reason)) BETWEEN 5 AND 500),
 requested_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX idx_manual_payout_requested_at ON payment_manual_payout_requests(requested_at, payment_id);

-- Historical code treated a 'MANUAL' reference as though payout had happened.
-- Do not rewrite old financial records automatically; flag for Finance review.
CREATE VIEW payment_legacy_manual_payout_review AS
SELECT p.id AS payment_id, p.order_id, p.amount, p.currency,
       p.refund_reference, p.refund_reason, p.refunded_at, p.refunded_by
 FROM payments p
 WHERE p.provider='momo' AND p.status='refunded'
   AND (p.refund_reference='MANUAL' OR p.refund_reason LIKE 'MANUAL MoMo payout required.%');

REVOKE UPDATE, DELETE, TRUNCATE ON payment_manual_payout_requests FROM PUBLIC;
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
  GRANT SELECT, INSERT ON payment_manual_payout_requests TO uduxpass_user;
  REVOKE UPDATE, DELETE, TRUNCATE ON payment_manual_payout_requests FROM uduxpass_user;
  GRANT SELECT ON payment_legacy_manual_payout_review TO uduxpass_user;
 END IF;
END $$;
CREATE OR REPLACE FUNCTION reject_manual_payout_request_mutation()
RETURNS TRIGGER LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 RAISE EXCEPTION 'manual payout requests are immutable'
   USING ERRCODE='23514', CONSTRAINT='payment_manual_payout_requests_immutable';
END $$;
CREATE TRIGGER trg_manual_payout_request_immutable
BEFORE UPDATE OR DELETE ON payment_manual_payout_requests
FOR EACH ROW EXECUTE FUNCTION reject_manual_payout_request_mutation();
COMMIT;
