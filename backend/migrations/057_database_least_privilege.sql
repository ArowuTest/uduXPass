-- Baseline database boundary hardening. Production migrations must run with
-- MIGRATION_DATABASE_URL; the API connects with a separate non-owner role.
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM PUBLIC;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM PUBLIC;
REVOKE ALL ON ALL FUNCTIONS IN SCHEMA public FROM PUBLIC;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'uduxpass_user') THEN
        -- Best-effort: strip elevated attributes from the runtime role.
        -- On some managed Postgres platforms (e.g. Render's Basic tier),
        -- even a CREATEROLE-holding migration role cannot ALTER a
        -- pre-existing role it didn't create and doesn't have ADMIN OPTION
        -- on — only the platform's own reserved superuser can (PG16
        -- tightened CREATEROLE semantics to require this). Degrade to a
        -- warning rather than aborting every migration after this one; the
        -- schema-level REVOKE/GRANT statements below and above are the
        -- actual privilege boundary and don't require this to succeed.
        BEGIN
            ALTER ROLE uduxpass_user NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
        EXCEPTION WHEN insufficient_privilege THEN
            RAISE WARNING 'could not strip privileged attributes from uduxpass_user (insufficient privilege — expected on managed Postgres platforms without direct superuser access); schema-level grants still apply';
        END;
        GRANT USAGE ON SCHEMA public TO uduxpass_user;
        GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO uduxpass_user;
        GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO uduxpass_user;
    END IF;
END $$;

-- Audit and grant-once ledgers are append-only from the runtime role's point
-- of view. Their trigger protections remain a second line of defence.
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE
    admin_activity_log, scanner_audit_logs, scanner_login_history,
    ticket_validations, manual_payment_confirmations, webhook_receipts
FROM PUBLIC;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'uduxpass_user') THEN
        REVOKE UPDATE, DELETE, TRUNCATE ON TABLE
            admin_activity_log, scanner_audit_logs, scanner_login_history,
            ticket_validations, manual_payment_confirmations, webhook_receipts
        FROM uduxpass_user;
    END IF;
END $$;
