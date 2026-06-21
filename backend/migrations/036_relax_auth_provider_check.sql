-- Migration 036: allow phone-identity users in the auth_provider check constraint.
-- The original constraint (migration 001) only permitted:
--   email  -> requires email + password_hash
--   momo   -> requires phone + momo_id
-- A phone+OTP user has neither a password nor a momo_id, so it needs its own arm.
-- Kept separate from 035 because the new enum value must be committed before it
-- can be referenced here.
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_auth_provider_check;
ALTER TABLE users ADD CONSTRAINT users_auth_provider_check CHECK (
    (auth_provider = 'email' AND email IS NOT NULL AND password_hash IS NOT NULL) OR
    (auth_provider = 'momo'  AND phone IS NOT NULL AND momo_id IS NOT NULL) OR
    (auth_provider = 'phone' AND phone IS NOT NULL)
);
