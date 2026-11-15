-- Independent, append-only evidence of independently verified provider refund
-- observations. One atomic UPDATE + audit INSERT prevents "processed" finality
-- without a corresponding immutable observation record.
BEGIN;
CREATE TABLE payment_refund_observations (
 id UUID PRIMARY KEY,
 operation_id UUID NOT NULL REFERENCES payment_refund_operations(id) ON DELETE RESTRICT,
 provider_state VARCHAR(24) NOT NULL CHECK(
  provider_state IN ('pending','processing','needs-attention','failed','processed','review_required')
 ),
 provider_refund_id BIGINT CHECK(provider_refund_id IS NULL OR provider_refund_id>0),
 provider_transaction_id BIGINT CHECK(provider_transaction_id IS NULL OR provider_transaction_id>0),
 evidence JSONB NOT NULL,
 observed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX idx_payment_refund_observations_operation
 ON payment_refund_observations(operation_id, observed_at DESC, id);

-- Preserve the last known legacy observation of operations already written
-- before this migration; never manufacture an earlier chronological history.
INSERT INTO payment_refund_observations(
 id,operation_id,provider_state,provider_refund_id,
 provider_transaction_id,evidence,observed_at
)
SELECT public.uuid_generate_v4(),id,status,provider_refund_id,
       provider_transaction_id,evidence,COALESCE(checked_at,updated_at)
FROM payment_refund_operations
WHERE status IN ('pending','processing','needs-attention','failed','processed','review_required');

CREATE OR REPLACE FUNCTION payment_refund_observation_append_only()
RETURNS TRIGGER LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 RAISE EXCEPTION 'provider refund observation history is append-only'
  USING ERRCODE='23514',CONSTRAINT='payment_refund_observation_append_only';
END $$;
CREATE TRIGGER trg_payment_refund_observation_immutable
 BEFORE UPDATE OR DELETE ON payment_refund_observations
 FOR EACH ROW EXECUTE FUNCTION payment_refund_observation_append_only();

-- Strengthen original M073 authority without mutating that historical source:
-- even a same-status UPDATE cannot revise financial finality, numeric source
-- identity, cryptographic reference, or one-time provider initiation evidence.
CREATE OR REPLACE FUNCTION refund_operation_identity_immutable()
RETURNS TRIGGER LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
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
     USING ERRCODE='23514',CONSTRAINT='payment_refund_operation_identity_immutable';
 END IF;
 IF OLD.provider_transaction_id IS NOT NULL
    AND NEW.provider_transaction_id IS DISTINCT FROM OLD.provider_transaction_id THEN
   RAISE EXCEPTION 'verified charge transaction identity cannot change'
     USING ERRCODE='23514',CONSTRAINT='payment_refund_source_identity_immutable';
 END IF;
 IF OLD.provider_refund_id IS NOT NULL
    AND NEW.provider_refund_id IS DISTINCT FROM OLD.provider_refund_id THEN
   RAISE EXCEPTION 'provider refund identity cannot change'
     USING ERRCODE='23514',CONSTRAINT='payment_refund_provider_identity_immutable';
 END IF;
 IF NEW.initiation_attempts < OLD.initiation_attempts OR
    (OLD.initiated_at IS NOT NULL AND NEW.initiated_at IS DISTINCT FROM OLD.initiated_at) THEN
   RAISE EXCEPTION 'provider refund initiation cannot be replayed or reset'
     USING ERRCODE='23514',CONSTRAINT='payment_refund_initiation_immutable';
 END IF;
 IF OLD.status IN ('failed','processed') AND NEW IS DISTINCT FROM OLD THEN
   RAISE EXCEPTION 'terminal refund operation is immutable'
     USING ERRCODE='23514',CONSTRAINT='payment_refund_operation_finality_immutable';
 END IF;
 RETURN NEW;
END $$;

REVOKE UPDATE,DELETE,TRUNCATE ON payment_refund_observations FROM PUBLIC;
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
  GRANT SELECT,INSERT ON payment_refund_observations TO uduxpass_user;
  REVOKE UPDATE,DELETE,TRUNCATE ON payment_refund_observations FROM uduxpass_user;
 END IF;
END $$;
COMMIT;
