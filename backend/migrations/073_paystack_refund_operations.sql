-- Paystack asynchronous refund operation authority (generic commercial ticketing).
-- One durable operation per Payment; never initiate another refund on ACK loss.
BEGIN;
CREATE TABLE payment_refund_operations (
 id UUID PRIMARY KEY,
 payment_id UUID NOT NULL UNIQUE REFERENCES payments(id) ON DELETE RESTRICT,
 order_id UUID NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
 actor_admin_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
 provider_reference VARCHAR(64) NOT NULL UNIQUE CHECK(provider_reference ~ '^[A-Za-z0-9_-]{8,64}$'),
 payment_reference VARCHAR(255) NOT NULL,
 amount_minor BIGINT NOT NULL CHECK(amount_minor > 0),
 currency VARCHAR(3) NOT NULL CHECK(length(currency)=3),
 status VARCHAR(24) NOT NULL DEFAULT 'requested' CHECK(
   status IN ('requested','initiating','pending','processing','needs-attention','failed','processed','review_required')
 ),
 provider_refund_id BIGINT UNIQUE CHECK(provider_refund_id IS NULL OR provider_refund_id>0),
 provider_transaction_id BIGINT CHECK(provider_transaction_id IS NULL OR provider_transaction_id>0),
 reason VARCHAR(500) NOT NULL,
 evidence JSONB NOT NULL DEFAULT '{}'::jsonb,
 initiation_attempts INTEGER NOT NULL DEFAULT 0 CHECK(initiation_attempts BETWEEN 0 AND 1),
 initiated_at TIMESTAMPTZ,
 checked_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 CHECK(status <> 'processed' OR (provider_refund_id IS NOT NULL AND provider_transaction_id IS NOT NULL)),
 CHECK(status <> 'requested' OR initiation_attempts=0)
);
CREATE INDEX idx_refund_operations_reconcile
 ON payment_refund_operations(status,checked_at,created_at)
 WHERE status <> 'processed';

CREATE OR REPLACE FUNCTION refund_operation_identity_immutable()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.payment_id IS DISTINCT FROM OLD.payment_id
    OR NEW.order_id IS DISTINCT FROM OLD.order_id
    OR NEW.actor_admin_id IS DISTINCT FROM OLD.actor_admin_id
    OR NEW.provider_reference IS DISTINCT FROM OLD.provider_reference
    OR NEW.payment_reference IS DISTINCT FROM OLD.payment_reference
    OR NEW.amount_minor IS DISTINCT FROM OLD.amount_minor
    OR NEW.currency IS DISTINCT FROM OLD.currency
    OR NEW.reason IS DISTINCT FROM OLD.reason
    OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
   RAISE EXCEPTION 'refund operation identity is immutable'
      USING ERRCODE='23514', CONSTRAINT='payment_refund_operation_identity_immutable';
 END IF;
 IF OLD.status='processed' AND NEW.status IS DISTINCT FROM OLD.status THEN
   RAISE EXCEPTION 'processed refund finality is immutable'
      USING ERRCODE='23514', CONSTRAINT='payment_refund_operation_finality_immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_refund_operation_identity_immutable
 BEFORE UPDATE ON payment_refund_operations FOR EACH ROW
 EXECUTE FUNCTION refund_operation_identity_immutable();

REVOKE ALL ON payment_refund_operations FROM PUBLIC;
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
   GRANT SELECT,INSERT,UPDATE ON payment_refund_operations TO uduxpass_user;
   REVOKE DELETE,TRUNCATE ON payment_refund_operations FROM uduxpass_user;
 END IF;
END $$;
COMMIT;
