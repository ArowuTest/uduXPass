-- Migration: 030_extend_order_status_and_system_settings.sql
-- Purpose:
--   1. Add 'confirmed' and 'completed' to the order_status enum (PostgreSQL 9.6+
--      supports ALTER TYPE ... ADD VALUE IF NOT EXISTS in a single DDL statement).
--   2. Create the system_settings table required by SystemSettingsRepository.

-- ── 1. Extend order_status enum ───────────────────────────────────────────────
ALTER TYPE order_status ADD VALUE IF NOT EXISTS 'confirmed';
ALTER TYPE order_status ADD VALUE IF NOT EXISTS 'completed';

-- ── 2. Create system_settings table ───────────────────────────────────────────
CREATE TABLE IF NOT EXISTS system_settings (
    key         VARCHAR(255) PRIMARY KEY,
    value       TEXT         NOT NULL DEFAULT '',
    description TEXT,
    updated_at  TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

-- Seed a minimal set of default settings so GetAll always returns something useful.
INSERT INTO system_settings (key, value, description) VALUES
    ('maintenance_mode',          'false',                'Set to true to enable maintenance mode'),
    ('max_tickets_per_order',     '10',                   'Maximum tickets a single user can buy per order'),
    ('booking_fee_percentage',    '2.5',                  'Platform booking fee as a percentage of order total'),
    ('support_email',             'support@uduxpass.com', 'Customer support email address'),
    ('currency',                  'NGN',                  'Default currency for all transactions'),
    ('paystack_enabled',          'true',                 'Enable Paystack payment gateway'),
    ('momo_enabled',              'true',                 'Enable MoMo payment gateway')
ON CONFLICT (key) DO NOTHING;
