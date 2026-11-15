-- uduXPass Scanner authority hardening.
-- Existing application-created [] rows never persisted a permission choice.
-- Preserve that legacy mode explicitly; old requested subsets cannot be recovered.
-- Every new nonnil permission slice, including [], is written as explicit.
ALTER TABLE scanner_users
    ADD COLUMN IF NOT EXISTS permissions_explicit boolean NOT NULL DEFAULT false,
    ADD COLUMN IF NOT EXISTS authority_revision bigint NOT NULL DEFAULT 1;

-- Nonempty and malformed historical values are authoritative, never defaults.
-- In particular jsonb null/object/scalar must not become a fallback grant.
UPDATE scanner_users SET permissions_explicit = true
WHERE permissions IS DISTINCT FROM '[]'::jsonb AND permissions_explicit = false;

CREATE OR REPLACE FUNCTION bump_scanner_authority_revision()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.authority_revision := OLD.authority_revision + 1;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS scanner_users_authority_revision ON scanner_users;
CREATE TRIGGER scanner_users_authority_revision
BEFORE UPDATE ON scanner_users
FOR EACH ROW EXECUTE FUNCTION bump_scanner_authority_revision();

INSERT INTO system_settings (key, value, description)
VALUES ('scanner_offline_authorization_minutes', '5',
        'Offline scanner authority lease in minutes; application bounds validity to 1..15 minutes.')
ON CONFLICT (key) DO NOTHING;

COMMENT ON COLUMN scanner_users.permissions_explicit IS
'false with legacy [] permits current valid role defaults; true with [] denies all';
COMMENT ON COLUMN scanner_users.authority_revision IS
'Optimistic account revision; every UPDATE advances it to prevent stale security writes';

-- Existing sessions receive no offline authority. Online admission remains
-- subject to the current account/assignment/session checks. A newly issued
-- session records its own immutable deadline, so later configuration changes
-- cannot revive an expired five-minute manifest as a fifteen-minute lease.
ALTER TABLE scanner_sessions
    ADD COLUMN IF NOT EXISTS offline_authority_expires_at timestamptz;

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint
                   WHERE conrelid = 'scanner_sessions'::regclass
                     AND conname = 'scanner_sessions_offline_lease_bound') THEN
        ALTER TABLE scanner_sessions ADD CONSTRAINT scanner_sessions_offline_lease_bound
            CHECK (offline_authority_expires_at IS NULL OR
                   (offline_authority_expires_at > start_time AND
                    offline_authority_expires_at <= start_time + interval '15 minutes'));
    END IF;
END;
$$;

CREATE OR REPLACE FUNCTION guard_scanner_offline_lease()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.offline_authority_expires_at IS DISTINCT FROM OLD.offline_authority_expires_at
       OR NEW.start_time IS DISTINCT FROM OLD.start_time
       OR NEW.scanner_id IS DISTINCT FROM OLD.scanner_id
       OR NEW.event_id IS DISTINCT FROM OLD.event_id THEN
        RAISE EXCEPTION 'Scanner session offline lease and identity are immutable';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS scanner_session_offline_lease_immutable ON scanner_sessions;
CREATE TRIGGER scanner_session_offline_lease_immutable
BEFORE UPDATE OF offline_authority_expires_at, start_time, scanner_id, event_id
ON scanner_sessions FOR EACH ROW EXECUTE FUNCTION guard_scanner_offline_lease();

COMMENT ON COLUMN scanner_sessions.offline_authority_expires_at IS
'Immutable offline authority deadline fixed at new session creation; legacy NULL denies offline issuance and reconciliation';


-- uduXPass hardening: Scanner denials are security evidence, not best-effort logs.
-- Extend the closed reason vocabulary used by the application so these inserts
-- cannot fail merely because the account/session/assignment was revoked.
ALTER TABLE ticket_validations
    DROP CONSTRAINT IF EXISTS ticket_validations_validation_result_check;
ALTER TABLE ticket_validations
    ADD CONSTRAINT ticket_validations_validation_result_check CHECK (validation_result IN (
        'valid', 'invalid', 'duplicate', 'emergency_override',
        'already_redeemed', 'not_found', 'invalid_signature', 'malformed_claims',
        'wrong_event', 'voided', 'invalid_status', 'expired',
        'scanner_inactive', 'no_active_session', 'event_not_assigned'
    ));

-- Database backstop: only one authoritative successful admission exists per
-- ticket. If historical data violates this invariant the migration intentionally
-- fails so operators reconcile it rather than silently deleting audit evidence.
CREATE UNIQUE INDEX IF NOT EXISTS ux_scanner_ticket_one_accepted_admission
    ON ticket_validations(ticket_id)
    WHERE validation_result = 'valid' AND ticket_id IS NOT NULL;
