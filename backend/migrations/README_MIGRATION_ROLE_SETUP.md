# One-time setup: the migration database role

`MIGRATION_DATABASE_URL` (required by `cmd/production_guard.go` in staging and
production) must point at a *different* Postgres role than `DATABASE_URL`,
with real DDL rights — see `057_database_least_privilege.sql`, which uses it
to strip `CREATEDB`/`CREATEROLE`/etc from the runtime role and lock down
grants. This can't be a numbered migration itself: the migration runner needs
`MIGRATION_DATABASE_URL` already pointing at a role with sufficient
privileges before it can run anything, including this setup.

Run this once against a fresh database, connected as whatever role currently
owns the schema (on Render, that's the default role in `DATABASE_URL` — e.g.
`uduxpass_user`). Replace `<runtime_role>`, `<migrator_role>`, and
`<migrator_password>` (generate a strong random password, e.g.
`openssl rand -base64 24 | tr -d '+/='`).

```sql
-- 1. Create the migration role. It needs LOGIN to connect and CREATEROLE so
--    057_database_least_privilege.sql can ALTER the runtime role's attributes.
CREATE ROLE <migrator_role> LOGIN CREATEROLE PASSWORD '<migrator_password>';

-- 2. Make the *creating* role (the runtime role, run as) a member of the new
--    role — required so REASSIGN OWNED below has "privileges of" both the
--    source and target roles, per Postgres's REASSIGN OWNED requirements.
GRANT <migrator_role> TO <runtime_role>;

-- 3. Transfer object ownership to the migration role. The runtime role does
--    NOT lose access here — DML grants are restored in step 4-6. This is
--    what actually lets <migrator_role> run real schema changes (ALTER
--    TABLE, CREATE INDEX, etc.) — plain GRANTs on an object you don't own
--    cannot do that in Postgres, only ownership (or membership in the
--    owning role) can.
REASSIGN OWNED BY <runtime_role> TO <migrator_role>;

-- 4-6. Restore the runtime role's day-to-day read/write access.
GRANT USAGE ON SCHEMA public TO <runtime_role>;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO <runtime_role>;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO <runtime_role>;

-- 7-8. Make sure tables/sequences created by FUTURE migrations (which now
--    run as <migrator_role>) also auto-grant to the runtime role, so a new
--    migration doesn't silently break the app with "permission denied".
--    (064_default_privileges_uduxpass_user.sql does the equivalent for the
--    original runtime-role-as-owner setup; this covers the same need once
--    <migrator_role> is the actual object owner going forward.)
ALTER DEFAULT PRIVILEGES FOR ROLE <migrator_role> IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO <runtime_role>;
ALTER DEFAULT PRIVILEGES FOR ROLE <migrator_role> IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO <runtime_role>;
```

Then set `MIGRATION_DATABASE_URL=postgresql://<migrator_role>:<migrator_password>@<host>/<dbname>`
(use the internal Render hostname — no `.oregon-postgres.render.com` suffix,
no port — so the app connects over Render's private network rather than the
public internet) alongside the existing `DATABASE_URL`.

## Why this can't just be a migration

`057_database_least_privilege.sql` and everything after it in this
migration set assumes `MIGRATION_DATABASE_URL` already exists and has DDL
rights. A migration can't bootstrap the very role it needs to run as — this
has to happen once, out-of-band, before the first deploy against a given
database.

## Applied to

- `uduxpass-db` (Render, staging): done 2026-08-01. Role name `uduxpass_migrator`.
