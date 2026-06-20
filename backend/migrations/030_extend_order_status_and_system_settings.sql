-- Migration: 030_extend_order_status_and_system_settings.sql
-- Purpose:
--   Create the system_settings table required by SystemSettingsRepository.
--
-- Note: The order_status enum extension ('confirmed', 'completed') is handled
-- separately in migration 031 because ALTER TYPE ADD VALUE cannot run inside
-- a transaction block (which lib/pq uses for multi-statement migrations).
-- The analytics queries use status::text casting as a safe interim workaround.

CREATE TABLE IF NOT EXISTS system_settings (
    key         VARCHAR(255) PRIMARY KEY,
    value       TEXT         NOT NULL DEFAULT '',
    description TEXT,
    updated_at  TIMESTAMP WITH TIME ZONE DEFAULT NOW()
);

INSERT INTO system_settings (key, value, description) VALUES
    ('maintenance_mode',          'false',                'Set to true to enable maintenance mode'),
    ('max_tickets_per_order',     '10',                   'Maximum tickets a single user can buy per order'),
    ('booking_fee_percentage',    '2.5',                  'Platform booking fee as a percentage of order total'),
    ('support_email',             'support@uduxpass.com', 'Customer support email address'),
    ('currency',                  'NGN',                  'Default currency for all transactions'),
    ('paystack_enabled',          'true',                 'Enable Paystack payment gateway'),
    ('momo_enabled',              'true',                 'Enable MoMo payment gateway')
ON CONFLICT (key) DO NOTHING;
