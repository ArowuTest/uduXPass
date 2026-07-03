-- 044_relax_auth_provider_check.sql
-- Allow password-less Google Sign-In users (auth_provider='google', email present,
-- no password/phone required). The original CHECK only permitted email/momo/phone
-- combinations, so a Google user would fail it even after the enum value is added.
--
-- Comparisons use ::text so this never depends on the 'google' enum value being
-- committed within this transaction (it was, in migration 043 — but the cast keeps
-- the statement order-independent and safe to re-run).

ALTER TABLE users DROP CONSTRAINT IF EXISTS users_auth_provider_check;

ALTER TABLE users ADD CONSTRAINT users_auth_provider_check CHECK (
  (auth_provider::text = 'email'  AND email IS NOT NULL AND password_hash IS NOT NULL) OR
  (auth_provider::text = 'google' AND email IS NOT NULL) OR
  (auth_provider::text = 'momo'   AND phone IS NOT NULL AND momo_id IS NOT NULL) OR
  (auth_provider::text = 'phone'  AND phone IS NOT NULL)
);
