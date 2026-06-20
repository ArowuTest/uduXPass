-- Migration: 032_extend_order_status_enum_completed.sql
-- Purpose:
--   Add 'completed' to the order_status enum.
--   Kept as a separate file from 031 because ALTER TYPE ADD VALUE
--   cannot be combined with other statements in the same transaction.

ALTER TYPE order_status ADD VALUE IF NOT EXISTS 'completed';
