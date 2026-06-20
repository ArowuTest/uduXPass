-- Migration: 030_extend_order_status_and_system_settings.sql
-- Purpose:
--   1. Add 'confirmed' and 'completed' to the order_status enum so that
--      analytics queries that filter on these values do not fail with
--      "invalid input value for enum order_status".
--   2. Create the system_settings table required by SystemSettingsRepository.

-- ── 1. Extend order_status enum ───────────────────────────────────────────────
-- PostgreSQL does not support removing enum values, but adding is safe and
-- idempotent via DO $$ ... $$ blocks that check pg_enum first.

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_enum
        WHERE enumlabel = 'confirmed'
          AND enumtypid = (SELECT oid FROM pg_type WHERE typname = 'order_status')
    ) THEN
        ALTER TYPE order_status ADD VALUE 'confirmed';
    END IF;
END$$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_enum
        WHERE enumlabel = 'completed'
          AND enumtypid = (SELECT oid FROM pg_type WHERE typname = 'order_status')
    ) THEN
        ALTER TYPE order_status ADD VALUE 'completed';
    END IF;
END$$;

-- ── 2. Create system_settings table ───────────────────────────────────────────
CREATE TABLE IF NOT EXISTS system_settings (
    key         VARCHAR(255) PRIMARY KEY,
    value       TEXT         NOT NULL DEFAULT '',
    description TEXT,
    updated_at  TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

-- Seed a minimal set of default settings so GetAll always returns something useful.
INSERT INTO system_settings (key, value, description) VALUES
    ('maintenance_mode',          'false',           'Set to true to enable maintenance mode'),
    ('max_tickets_per_order',     '10',              'Maximum tickets a single user can buy per order'),
    ('booking_fee_percentage',    '2.5',             'Platform booking fee as a percentage of order total'),
    ('support_email',             'support@uduxpass.com', 'Customer support email address'),
    ('currency',                  'NGN',             'Default currency for all transactions'),
    ('paystack_enabled',          'true',            'Enable Paystack payment gateway'),
    ('momo_enabled',              'true',            'Enable MoMo payment gateway')
ON CONFLICT (key) DO NOTHING;
