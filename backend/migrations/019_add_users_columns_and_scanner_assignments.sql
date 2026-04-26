-- Migration 019: Add missing users columns
-- Author: Enterprise schema alignment
-- Date: 2026-02-28

BEGIN;

-- ============================================================
-- 1. Add missing columns to users table
-- ============================================================
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS failed_login_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS locked_until TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_login_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_login_ip VARCHAR(45),
    ADD COLUMN IF NOT EXISTS email_verified BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS phone_verified BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS is_active BOOLEAN NOT NULL DEFAULT TRUE;

-- Scanner-event assignments are operational data and must be created through
-- admin workflows, not hard-coded production migrations. Historical demo event
-- IDs were removed here because they break real databases that do not contain
-- those stale launch-tour records.

COMMIT;
