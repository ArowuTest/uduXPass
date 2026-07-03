-- 043_add_google_auth_provider.sql
-- Add 'google' to the auth_provider enum so Google Sign-In users can be created.
--
-- This runs in its OWN migration file (separate Exec = separate implicit transaction)
-- on purpose: a newly added enum value cannot be USED in the same transaction that
-- added it. The CHECK-constraint change that references 'google' lives in migration
-- 044, which runs after this one has committed.

ALTER TYPE public.auth_provider ADD VALUE IF NOT EXISTS 'google';
