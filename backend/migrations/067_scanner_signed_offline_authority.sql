-- uduXPass signed Scanner offline authority.
-- Offline admission is never authorized by browser state alone: the server issues
-- a short-lived Ed25519-signed lease over an immutable frozen ticket manifest,
-- and every reconciliation is bound to the original evidence and current staff
-- authority epoch.
BEGIN;

ALTER TABLE scanner_users
    ADD COLUMN IF NOT EXISTS offline_authority_epoch BIGINT NOT NULL DEFAULT 1
    CHECK (offline_authority_epoch > 0);

CREATE TABLE IF NOT EXISTS scanner_offline_leases (
    id UUID PRIMARY KEY,
    scanner_id UUID NOT NULL REFERENCES scanner_users(id) ON DELETE RESTRICT,
    session_id UUID NOT NULL REFERENCES scanner_sessions(id) ON DELETE RESTRICT,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    manifest_id UUID NOT NULL UNIQUE,
    authority_epoch BIGINT NOT NULL CHECK (authority_epoch > 0),
    policy_version INTEGER NOT NULL CHECK (policy_version > 0),
    page_limit INTEGER NOT NULL CHECK (page_limit BETWEEN 1 AND 2000),
    ticket_count INTEGER NOT NULL CHECK (ticket_count BETWEEN 0 AND 12000),
    manifest_digest BYTEA NOT NULL CHECK (octet_length(manifest_digest) = 32),
    signature BYTEA NOT NULL CHECK (octet_length(signature) = 64),
    issued_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK (expires_at > issued_at AND expires_at <= issued_at + INTERVAL '15 minutes')
);
CREATE INDEX IF NOT EXISTS idx_scanner_offline_leases_session_latest
    ON scanner_offline_leases(scanner_id, session_id, event_id, issued_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_scanner_offline_leases_expiry
    ON scanner_offline_leases(expires_at);

CREATE TABLE IF NOT EXISTS scanner_offline_manifest_tickets (
    lease_id UUID NOT NULL REFERENCES scanner_offline_leases(id) ON DELETE RESTRICT,
    ordinal INTEGER NOT NULL CHECK (ordinal >= 0),
    ticket_id UUID NOT NULL REFERENCES tickets(id) ON DELETE RESTRICT,
    serial_number VARCHAR(50) NOT NULL,
    status VARCHAR(20) NOT NULL CHECK (status IN ('active', 'redeemed', 'voided')),
    PRIMARY KEY (lease_id, ordinal),
    UNIQUE (lease_id, ticket_id)
);
CREATE INDEX IF NOT EXISTS idx_scanner_offline_manifest_ticket_lookup
    ON scanner_offline_manifest_tickets(lease_id, ticket_id);

CREATE TABLE IF NOT EXISTS scanner_offline_reconciliations (
    client_validation_id VARCHAR(64) PRIMARY KEY,
    semantic_hash BYTEA NOT NULL CHECK (octet_length(semantic_hash) = 32),
    scanner_id UUID NOT NULL REFERENCES scanner_users(id) ON DELETE RESTRICT,
    session_id UUID NOT NULL REFERENCES scanner_sessions(id) ON DELETE RESTRICT,
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    lease_id UUID NOT NULL REFERENCES scanner_offline_leases(id) ON DELETE RESTRICT,
    manifest_id UUID NOT NULL,
    ticket_id UUID REFERENCES tickets(id) ON DELETE RESTRICT,
    observed_at TIMESTAMPTZ,
    reconciled_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    result VARCHAR(32) NOT NULL CHECK (result IN (
        'PENDING', 'ACCEPTED', 'ALREADY_ADMITTED', 'EXPIRED_LEASE',
        'REVOKED_SCANNER', 'STALE_EPOCH', 'EVENT_UNASSIGNED',
        'INVALID_MANIFEST', 'INVALID_TICKET', 'UNAVAILABLE'
    )),
    reason VARCHAR(120) NOT NULL DEFAULT '',
    CHECK (result = 'PENDING' OR length(reason) > 0)
);
CREATE INDEX IF NOT EXISTS idx_scanner_offline_reconciliations_lease
    ON scanner_offline_reconciliations(lease_id, reconciled_at);
CREATE INDEX IF NOT EXISTS idx_scanner_offline_reconciliations_ticket
    ON scanner_offline_reconciliations(ticket_id, reconciled_at);

CREATE OR REPLACE FUNCTION scanner_offline_immutable_record()
RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'scanner offline evidence is immutable' USING ERRCODE = '23514';
    END IF;

    IF TG_TABLE_NAME = 'scanner_offline_reconciliations'
       AND OLD.result = 'PENDING'
       AND NEW.result <> 'PENDING'
       AND NEW.client_validation_id = OLD.client_validation_id
       AND NEW.semantic_hash = OLD.semantic_hash
       AND NEW.scanner_id = OLD.scanner_id
       AND NEW.session_id = OLD.session_id
       AND NEW.event_id = OLD.event_id
       AND NEW.lease_id = OLD.lease_id
       AND NEW.manifest_id = OLD.manifest_id
       AND NEW.observed_at IS NOT DISTINCT FROM OLD.observed_at
       AND NEW.reconciled_at = OLD.reconciled_at THEN
        RETURN NEW;
    END IF;

    RAISE EXCEPTION 'scanner offline evidence is immutable' USING ERRCODE = '23514';
END;
$$;

DROP TRIGGER IF EXISTS trg_scanner_offline_lease_immutable ON scanner_offline_leases;
CREATE TRIGGER trg_scanner_offline_lease_immutable
BEFORE UPDATE OR DELETE ON scanner_offline_leases
FOR EACH ROW EXECUTE FUNCTION scanner_offline_immutable_record();

DROP TRIGGER IF EXISTS trg_scanner_offline_manifest_immutable ON scanner_offline_manifest_tickets;
CREATE TRIGGER trg_scanner_offline_manifest_immutable
BEFORE UPDATE OR DELETE ON scanner_offline_manifest_tickets
FOR EACH ROW EXECUTE FUNCTION scanner_offline_immutable_record();

DROP TRIGGER IF EXISTS trg_scanner_offline_reconcile_immutable ON scanner_offline_reconciliations;
CREATE TRIGGER trg_scanner_offline_reconcile_immutable
BEFORE UPDATE OR DELETE ON scanner_offline_reconciliations
FOR EACH ROW EXECUTE FUNCTION scanner_offline_immutable_record();

-- Any staff-authority mutation fences every previously issued offline lease.
CREATE OR REPLACE FUNCTION scanner_offline_bump_on_staff_change()
RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NEW.status IS DISTINCT FROM OLD.status
       OR NEW.role IS DISTINCT FROM OLD.role
       OR NEW.permissions IS DISTINCT FROM OLD.permissions
       OR NEW.permissions_explicit IS DISTINCT FROM OLD.permissions_explicit
       OR NEW.password_hash IS DISTINCT FROM OLD.password_hash
       OR NEW.must_change_password IS DISTINCT FROM OLD.must_change_password
       OR NEW.locked_until IS DISTINCT FROM OLD.locked_until THEN
        NEW.offline_authority_epoch := OLD.offline_authority_epoch + 1;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_scanner_offline_staff_epoch ON scanner_users;
CREATE TRIGGER trg_scanner_offline_staff_epoch
BEFORE UPDATE ON scanner_users
FOR EACH ROW EXECUTE FUNCTION scanner_offline_bump_on_staff_change();

-- Event assignment is existing source-of-truth. Changes bump the same epoch.
CREATE OR REPLACE FUNCTION scanner_offline_bump_on_assignment_change()
RETURNS trigger
LANGUAGE plpgsql
SET search_path = pg_catalog, public
AS $$
DECLARE
    account UUID;
BEGIN
    IF TG_OP = 'INSERT' THEN
        account := NEW.scanner_id;
    ELSIF TG_OP = 'DELETE' THEN
        account := OLD.scanner_id;
    ELSE
        account := NEW.scanner_id;
    END IF;

    UPDATE public.scanner_users
       SET offline_authority_epoch = offline_authority_epoch + 1
     WHERE id = account;

    IF TG_OP = 'UPDATE' AND OLD.scanner_id IS DISTINCT FROM NEW.scanner_id THEN
        UPDATE public.scanner_users
           SET offline_authority_epoch = offline_authority_epoch + 1
         WHERE id = OLD.scanner_id;
    END IF;

    IF TG_OP = 'DELETE' THEN
        RETURN OLD;
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_scanner_offline_assignment_insert ON scanner_event_assignments;
CREATE TRIGGER trg_scanner_offline_assignment_insert
AFTER INSERT ON scanner_event_assignments
FOR EACH ROW EXECUTE FUNCTION scanner_offline_bump_on_assignment_change();

DROP TRIGGER IF EXISTS trg_scanner_offline_assignment_delete ON scanner_event_assignments;
CREATE TRIGGER trg_scanner_offline_assignment_delete
AFTER DELETE ON scanner_event_assignments
FOR EACH ROW EXECUTE FUNCTION scanner_offline_bump_on_assignment_change();

DROP TRIGGER IF EXISTS trg_scanner_offline_assignment_update ON scanner_event_assignments;
CREATE TRIGGER trg_scanner_offline_assignment_update
AFTER UPDATE OF is_active, event_id, scanner_id ON scanner_event_assignments
FOR EACH ROW
WHEN (
    OLD.is_active IS DISTINCT FROM NEW.is_active
    OR OLD.event_id IS DISTINCT FROM NEW.event_id
    OR OLD.scanner_id IS DISTINCT FROM NEW.scanner_id
)
EXECUTE FUNCTION scanner_offline_bump_on_assignment_change();

-- Evidence tables have narrower runtime privileges than ordinary mutable data.
REVOKE UPDATE, DELETE, TRUNCATE ON scanner_offline_leases, scanner_offline_manifest_tickets FROM PUBLIC;
REVOKE DELETE, TRUNCATE ON scanner_offline_reconciliations FROM PUBLIC;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'uduxpass_user') THEN
        REVOKE UPDATE, DELETE, TRUNCATE ON scanner_offline_leases, scanner_offline_manifest_tickets FROM uduxpass_user;
        REVOKE UPDATE, DELETE, TRUNCATE ON scanner_offline_reconciliations FROM uduxpass_user;
        GRANT UPDATE (result, reason, ticket_id) ON scanner_offline_reconciliations TO uduxpass_user;
    END IF;
END;
$$;

COMMIT;
