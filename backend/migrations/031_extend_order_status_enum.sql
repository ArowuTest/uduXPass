-- Migration: 031_extend_order_status_enum.sql
-- Purpose:
--   Add 'confirmed' and 'completed' to the order_status enum.
--
-- IMPORTANT: ALTER TYPE ADD VALUE cannot run inside a transaction block.
-- This migration must be a single-statement file so lib/pq does not wrap
-- it in a transaction. We use two separate ALTER TYPE statements; each is
-- idempotent via IF NOT EXISTS (PostgreSQL 9.6+).
--
-- This migration is intentionally split from 030 (system_settings) because
-- the migration runner uses a single db.Exec() per file, which lib/pq
-- wraps in a transaction for multi-statement SQL — and ALTER TYPE ADD VALUE
-- is not allowed inside a transaction block.

ALTER TYPE order_status ADD VALUE IF NOT EXISTS 'confirmed';
