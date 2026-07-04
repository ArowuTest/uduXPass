-- 045_organizer_portal.sql
-- Organizer self-service portal: login accounts for existing `organizers` records,
-- plus a way to tell admin- vs organizer-created events apart.
--
-- Both new columns/tables use plain VARCHAR (not a Postgres ENUM type) deliberately —
-- an ENUM value can't be added and used in the same migration transaction (bit us on
-- the Google-auth auth_provider fix), and this project already prefers VARCHAR for
-- exactly this reason (see ticket_tiers.seating_type in migration 042).

CREATE TABLE IF NOT EXISTS organizer_users (
    id                    uuid PRIMARY KEY,
    organizer_id          uuid NOT NULL REFERENCES organizers(id) ON DELETE CASCADE,
    email                 varchar(255) NOT NULL,
    password_hash         varchar(255) NOT NULL,
    name                  varchar(100) NOT NULL,
    -- 'active' | 'inactive' | 'locked'
    status                varchar(20) NOT NULL DEFAULT 'active',
    must_change_password  boolean NOT NULL DEFAULT true,
    login_attempts        integer NOT NULL DEFAULT 0,
    locked_until          timestamptz,
    last_login            timestamptz,
    created_by            uuid,
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chk_organizer_users_email_format
        CHECK (email ~* '^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$'),
    CONSTRAINT chk_organizer_users_name_not_empty
        CHECK (length(trim(name)) > 0),
    CONSTRAINT chk_organizer_users_login_attempts
        CHECK (login_attempts >= 0 AND login_attempts <= 10)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_organizer_users_email ON organizer_users (lower(email));
CREATE INDEX IF NOT EXISTS idx_organizer_users_organizer_id ON organizer_users (organizer_id);
CREATE INDEX IF NOT EXISTS idx_organizer_users_status ON organizer_users (status);

-- Provenance flag: was this event created by the organizer portal or by an admin?
-- Existing rows default to 'admin' (correct — organizer self-service didn't exist before).
ALTER TABLE events ADD COLUMN IF NOT EXISTS created_by_role varchar(20) NOT NULL DEFAULT 'admin';
CREATE INDEX IF NOT EXISTS idx_events_created_by_role ON events (created_by_role);
