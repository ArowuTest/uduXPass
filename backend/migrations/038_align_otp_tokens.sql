-- Migration 038: align otp_tokens with the OTPToken entity / repository.
-- Migration 001 created otp_tokens with an older shape (token, attempts, ...) that
-- is missing the columns the active OTP code reads/writes (code, status,
-- attempt_count, max_attempts, email, updated_at, ip_address, user_agent). On a
-- FRESH database this made phone/email OTP creation fail with a 500. Prod already
-- had these columns from its history, so all statements are idempotent (no-ops there).
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS code          VARCHAR(10);
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS email         VARCHAR(255);
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS status        VARCHAR(20) NOT NULL DEFAULT 'pending';
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS attempt_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS max_attempts  INTEGER NOT NULL DEFAULT 5;
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS updated_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW();
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS ip_address    VARCHAR(64);
ALTER TABLE otp_tokens ADD COLUMN IF NOT EXISTS user_agent    TEXT;
-- The legacy NOT NULL `token` column is not managed by the active flow; make it
-- nullable/defaulted so inserts that omit it succeed.
ALTER TABLE otp_tokens ALTER COLUMN token DROP NOT NULL;
ALTER TABLE otp_tokens ALTER COLUMN token SET DEFAULT '';
-- Helpful index for the scoped lookup (phone + purpose, newest first).
CREATE INDEX IF NOT EXISTS idx_otp_tokens_phone_purpose_created ON otp_tokens (phone, purpose, created_at DESC);
