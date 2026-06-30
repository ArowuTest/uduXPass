-- The active OTP flow uses purposes beyond the original enum
-- (login, registration, password_reset) — notably phone_verification and
-- email_verification, used by the profile email/phone change flows. Convert the
-- column from the otp_purpose enum to a plain VARCHAR so any current or future
-- purpose string is accepted. We do NOT use `ALTER TYPE ... ADD VALUE` because the
-- migration runner executes each file as a single implicit transaction, and enum
-- value additions cannot run inside a transaction block.
--
-- Idempotent: re-running on an already-converted (varchar) column simply re-applies
-- the same type and succeeds.
ALTER TABLE otp_tokens
    ALTER COLUMN purpose TYPE VARCHAR(40) USING purpose::text;
