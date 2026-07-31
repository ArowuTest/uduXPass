-- Stateful, one-time refresh-token rotation ledger.
-- Raw JWTs are never stored; token_hash is SHA-256 of the presented token.
CREATE TABLE refresh_sessions (
    id UUID PRIMARY KEY,
    family_id UUID NOT NULL,
    principal_type VARCHAR(32) NOT NULL CHECK (principal_type IN ('user','admin','organizer','scanner')),
    principal_id UUID NOT NULL,
    token_hash CHAR(64) NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL,
    used_at TIMESTAMPTZ,
    revoked_at TIMESTAMPTZ,
    reuse_detected_at TIMESTAMPTZ,
    replaced_by_hash CHAR(64),
    ip_address INET,
    user_agent TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_refresh_sessions_family ON refresh_sessions(family_id);
CREATE INDEX idx_refresh_sessions_principal ON refresh_sessions(principal_type, principal_id);
CREATE INDEX idx_refresh_sessions_active_expiry ON refresh_sessions(expires_at) WHERE revoked_at IS NULL;
