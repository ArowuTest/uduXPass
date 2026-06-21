-- Migration 035: add 'phone' to the auth_provider enum.
-- Enables a generic mobile-number + OTP identity, decoupled from MoMo payment.
--
-- IMPORTANT: ALTER TYPE ADD VALUE cannot run inside a transaction block with
-- other statements, so this is a single-statement file (the runner executes one
-- Exec per file; a lone ADD VALUE runs in autocommit). Idempotent via IF NOT EXISTS.
ALTER TYPE auth_provider ADD VALUE IF NOT EXISTS 'phone';
