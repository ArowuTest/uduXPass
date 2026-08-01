-- Rebuild the refresh-session ledger only when its physical schema is not the
-- canonical hardened shape. Refresh sessions are revocable authentication state,
-- not business records; discarding an unusable legacy ledger safely forces a new
-- login while preserving users, orders, payments and tickets.
--
-- Migration 061 proved only that the relation existed. A partial/legacy relation
-- can still make every valid login fail at the INSERT boundary. This migration
-- validates the required columns and PostgreSQL types before deciding whether a
-- rebuild is necessary.

DO $$
DECLARE
    canonical_columns INTEGER;
BEGIN
    IF to_regclass('public.refresh_sessions') IS NOT NULL THEN
        SELECT COUNT(*) INTO canonical_columns
        FROM information_schema.columns
        WHERE table_schema = 'public'
          AND table_name = 'refresh_sessions'
          AND (
              (column_name = 'id' AND data_type = 'uuid') OR
              (column_name = 'family_id' AND data_type = 'uuid') OR
              (column_name = 'principal_type' AND data_type = 'character varying') OR
              (column_name = 'principal_id' AND data_type = 'uuid') OR
              (column_name = 'token_hash' AND data_type = 'character') OR
              (column_name = 'expires_at' AND data_type = 'timestamp with time zone') OR
              (column_name = 'used_at' AND data_type = 'timestamp with time zone') OR
              (column_name = 'revoked_at' AND data_type = 'timestamp with time zone') OR
              (column_name = 'reuse_detected_at' AND data_type = 'timestamp with time zone') OR
              (column_name = 'replaced_by_hash' AND data_type = 'character') OR
              (column_name = 'ip_address' AND data_type = 'inet') OR
              (column_name = 'user_agent' AND data_type = 'text') OR
              (column_name = 'created_at' AND data_type = 'timestamp with time zone')
          );

        IF canonical_columns <> 13 THEN
            DROP TABLE public.refresh_sessions;
        END IF;
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS public.refresh_sessions (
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
    ON public.refresh_sessions (family_id);

CREATE INDEX IF NOT EXISTS idx_refresh_sessions_principal
    ON public.refresh_sessions (principal_type, principal_id);

CREATE INDEX IF NOT EXISTS idx_refresh_sessions_active_expiry
    ON public.refresh_sessions (expires_at)
    WHERE revoked_at IS NULL;
