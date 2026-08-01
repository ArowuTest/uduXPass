-- The admin auth middleware falls back to role-default permissions whenever
-- admin_users.permissions is empty, so that seed/e2e admin rows created
-- without an explicit permissions array (see 014_e2e_test_seed_data.sql,
-- 025_ensure_seed_data.sql) still authenticate with usable permissions in
-- dev/test. But that fallback can't distinguish "never explicitly set" from
-- "deliberately emptied via UpdatePermissions" (e.g. locking a compromised
-- admin account down to zero permissions without deactivating it) — an empty
-- JSONB array looks identical either way, so a deliberate lockdown was
-- silently undone on the account's very next authenticated request.
--
-- permissions_explicit records whether the application has ever written this
-- row's permissions (at creation, role change, or an explicit permissions
-- update). Only rows where it is still false get the role-default fallback.
ALTER TABLE admin_users
    ADD COLUMN IF NOT EXISTS permissions_explicit boolean NOT NULL DEFAULT false;

-- Backfill only rows that already carry a non-empty permissions array: those
-- unambiguously reflect a real, intentional permission set (role default at
-- creation, or a prior customization), so marking them explicit here changes
-- nothing about how they behave. Rows with an EMPTY array are left at false
-- (i.e. current fallback behavior is preserved for them) because an empty
-- array is genuinely ambiguous with existing data alone — it could be a
-- never-populated legacy/seed row or a deliberate zero-permission lockdown,
-- and guessing wrong in either direction has a real downside (silently
-- de-privileging a working dev/e2e admin, or silently re-privileging an
-- admin someone locked down on purpose). Going forward this is no longer
-- ambiguous: Create/UpdateRole/UpdatePermissions now always set this flag,
-- so any UpdatePermissions(id, []) lockdown from this point on is marked
-- explicit immediately and the fallback correctly never re-applies to it.
UPDATE admin_users
SET permissions_explicit = true
WHERE jsonb_array_length(permissions) > 0;
