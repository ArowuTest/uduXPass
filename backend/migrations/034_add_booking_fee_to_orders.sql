-- Fix #4: add booking_fee column to orders table.
-- Stores the platform fee applied at order creation time so it is auditable
-- and does not need to be re-derived from settings at query time.
ALTER TABLE orders ADD COLUMN IF NOT EXISTS booking_fee DECIMAL(10,2) NOT NULL DEFAULT 0;
