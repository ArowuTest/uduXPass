-- Migration 057 granted SELECT/INSERT/UPDATE/DELETE on every table and
-- USAGE/SELECT on every sequence that existed in schema public at the time it
-- ran, but had no ALTER DEFAULT PRIVILEGES clause — so any table a *future*
-- migration adds is invisible to the runtime role until someone remembers to
-- grant it explicitly, and the app would start failing with "permission
-- denied for table X" at runtime instead of at migration time.
--
-- ALTER DEFAULT PRIVILEGES only affects objects subsequently created by the
-- role that runs this statement, i.e. whichever role future migrations
-- connect as (MIGRATION_DATABASE_URL) — exactly the role that will be
-- creating those future tables.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'uduxpass_user') THEN
        EXECUTE format(
            'ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO uduxpass_user',
            current_user
        );
        EXECUTE format(
            'ALTER DEFAULT PRIVILEGES FOR ROLE %I IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO uduxpass_user',
            current_user
        );
    END IF;
END $$;
