-- Reconcile the stateful refresh-session ledger on legacy/incremental databases.
--
-- The hardened login flow persists a hash of every issued refresh token. A legacy
-- database can have migration 053 recorded while the physical refresh_sessions
-- relation is absent, causing otherwise-valid admin/user/organizer/scanner logins
-- to fail with HTTP 500 when the session is issued. This fresh, checksum-tracked
-- migration safely restores the canonical relation and indexes.

CREATE TABLE IF NOT EXISTS refresh_sessions (
    id UUID PRIMARY KEY,
    family_id UUID NOT NULL,
    principal_type VARCHAR(32) NOT NULL
        CHECK (principal_type IN ('user', 'admin', 'organizer', 'scanner')),
    principal_id UUID NOT NULL,
    token_hash CHAR(64) NOT NULL UNIQUE,
    expires_at TIMESTAMP WITH TIME ZONE NOT NULL,
    used_at TIMESTAMP WITH TIME ZONE,
    revoked_at TIMESTAMP WITH TIME ZONE,
    reuse_detected_at TIMESTAMP WITH TIME ZONE,
    replaced_by_hash CHAR(64),
    ip_address INET,
    user_agent TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_refresh_sessions_family
    ON refresh_sessions (family_id);

CREATE INDEX IF NOT EXISTS idx_refresh_sessions_principal
    ON refresh_sessions (principal_type, principal_id);

CREATE INDEX IF NOT EXISTS idx_refresh_sessions_active_expiry
    ON refresh_sessions (expires_at)
    WHERE revoked_at IS NULL;
