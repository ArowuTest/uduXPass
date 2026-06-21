-- Migration: Add payment method toggles to events table
-- Created: 2026-02-22
-- Purpose: Allow admins to enable/disable specific payment methods per event

-- Add payment method toggle columns to events table (idempotent — these columns
-- may already exist via repairSchema or an earlier unrecorded run, so guard with
-- IF NOT EXISTS to keep re-runs from failing on a drifted migration ledger).
ALTER TABLE events
ADD COLUMN IF NOT EXISTS enable_momo BOOLEAN DEFAULT true,
ADD COLUMN IF NOT EXISTS enable_paystack BOOLEAN DEFAULT true;

-- Update existing events to have both payment methods enabled by default
UPDATE events 
SET enable_momo = true, enable_paystack = true
WHERE enable_momo IS NULL OR enable_paystack IS NULL;

-- Add comment for documentation
COMMENT ON COLUMN events.enable_momo IS 'Whether MoMo PSB payment is enabled for this event';
COMMENT ON COLUMN events.enable_paystack IS 'Whether Paystack payment is enabled for this event';
