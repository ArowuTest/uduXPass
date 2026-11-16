-- Durable Admin assigned-seat Event creation (idempotent actor-scoped HTTP202).
-- Event + Tier + physical Seat rows remain owned solely by canonical EventService
-- and its existing UnitOfWork. This table stores operations, not a second Event.
BEGIN;
CREATE TABLE event_creation_operations (
 id UUID PRIMARY KEY,
 admin_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
 organizer_id UUID NOT NULL REFERENCES organizers(id) ON DELETE RESTRICT,
 event_id UUID NOT NULL UNIQUE,
 idempotency_key VARCHAR(128) NOT NULL CHECK(idempotency_key ~ '^[A-Za-z0-9_-]{16,128}$'),
 payload_hash CHAR(64) NOT NULL CHECK(payload_hash ~ '^[a-f0-9]{64}$'),
 request_json JSONB NOT NULL,
 tier_ids_json JSONB NOT NULL,
 status VARCHAR(24) NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','processing','created','review_required')),
 attempts INTEGER NOT NULL DEFAULT 0 CHECK(attempts >= 0),
 lease_until TIMESTAMPTZ,
 error_code VARCHAR(80),
 created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(admin_id,idempotency_key),
 CHECK(jsonb_typeof(request_json)='object'),
 CHECK(jsonb_typeof(tier_ids_json)='array'),
 CHECK(status <> 'created' OR (attempts>0 AND error_code IS NULL))
);
CREATE INDEX idx_event_creation_pending
 ON event_creation_operations(status,lease_until,created_at,id)
 WHERE status IN ('queued','processing');

CREATE OR REPLACE FUNCTION event_creation_immutable_identity()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF NEW.id IS DISTINCT FROM OLD.id OR NEW.admin_id IS DISTINCT FROM OLD.admin_id
 OR NEW.organizer_id IS DISTINCT FROM OLD.organizer_id
 OR NEW.event_id IS DISTINCT FROM OLD.event_id
 OR NEW.idempotency_key IS DISTINCT FROM OLD.idempotency_key
 OR NEW.payload_hash IS DISTINCT FROM OLD.payload_hash
 OR NEW.request_json IS DISTINCT FROM OLD.request_json
 OR NEW.tier_ids_json IS DISTINCT FROM OLD.tier_ids_json
 OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
  RAISE EXCEPTION 'Event creation operation identity is immutable'
   USING ERRCODE='23514',CONSTRAINT='event_creation_operation_identity_immutable';
 END IF;
 IF OLD.status IN ('created','review_required') AND NEW IS DISTINCT FROM OLD THEN
  RAISE EXCEPTION 'terminal Event creation operation is immutable'
   USING ERRCODE='23514',CONSTRAINT='event_creation_operation_terminal_immutable';
 END IF;
 IF NEW.attempts < OLD.attempts THEN
  RAISE EXCEPTION 'Event creation attempt counter cannot go backwards'
   USING ERRCODE='23514',CONSTRAINT='event_creation_attempts_monotonic';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_event_creation_immutable
 BEFORE UPDATE ON event_creation_operations
 FOR EACH ROW EXECUTE FUNCTION event_creation_immutable_identity();

REVOKE ALL ON event_creation_operations FROM PUBLIC;
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
  GRANT SELECT,INSERT,UPDATE ON event_creation_operations TO uduxpass_user;
  REVOKE DELETE,TRUNCATE ON event_creation_operations FROM uduxpass_user;
 END IF;
END $$;
COMMIT;