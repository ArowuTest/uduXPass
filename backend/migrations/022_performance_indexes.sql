-- Migration: 022_performance_indexes.sql
-- Description: Add missing performance indexes on high-cardinality query paths
-- Resolves: ISSUE-021 (code review) — sequential scans identified on critical tables
-- Created: 2025

BEGIN;

-- ============================================================================
-- TICKETS TABLE
-- ============================================================================

-- order_id + status: queried heavily in scanner validation and order detail views
CREATE INDEX IF NOT EXISTS idx_tickets_order_id_status
    ON tickets (order_id, status);

-- serial_number: queried on every manual ticket entry in scanner
CREATE INDEX IF NOT EXISTS idx_tickets_serial_number
    ON tickets (serial_number);

-- status: queried in admin ticket management and bulk voiding operations
CREATE INDEX IF NOT EXISTS idx_tickets_status
    ON tickets (status)
    WHERE status != 'redeemed';  -- partial index: only non-redeemed tickets need fast lookup

-- ============================================================================
-- PAYMENTS TABLE
-- ============================================================================

-- provider_transaction_id: queried on every webhook receipt (Paystack + MoMo)
CREATE INDEX IF NOT EXISTS idx_payments_provider_transaction_id
    ON payments (provider_transaction_id)
    WHERE provider_transaction_id IS NOT NULL;

-- order_id: queried when verifying payment for an order
CREATE INDEX IF NOT EXISTS idx_payments_order_id
    ON payments (order_id);

-- status: queried in admin payment reconciliation
CREATE INDEX IF NOT EXISTS idx_payments_status
    ON payments (status);

-- ============================================================================
-- ORDERS TABLE
-- ============================================================================

-- user_id + status + created_at: queried for user order history with filtering
CREATE INDEX IF NOT EXISTS idx_orders_user_id_status_created
    ON orders (user_id, status, created_at DESC)
    WHERE user_id IS NOT NULL;

-- status + expires_at: queried by background job ProcessExpiredOrders
CREATE INDEX IF NOT EXISTS idx_orders_pending_expires_at
    ON orders (expires_at)
    WHERE status = 'pending';

-- event_id + status: queried for event sales reporting
CREATE INDEX IF NOT EXISTS idx_orders_event_id_status
    ON orders (event_id, status);

-- ============================================================================
-- INVENTORY_HOLDS TABLE
-- ============================================================================

-- ticket_tier_id + status + expires_at: queried on every order creation
-- AtomicClaimCapacity (ISSUE-013 fix) relies on efficient tier lookup
CREATE INDEX IF NOT EXISTS idx_inventory_holds_tier_status_expires
    ON inventory_holds (ticket_tier_id, status, expires_at);

-- order_id: queried when cancelling/confirming orders
CREATE INDEX IF NOT EXISTS idx_inventory_holds_order_id
    ON inventory_holds (order_id);

-- ============================================================================
-- OTP_TOKENS TABLE
-- ============================================================================

-- code: queried on every OTP verification (GetByCode)
CREATE INDEX IF NOT EXISTS idx_otp_tokens_code
    ON otp_tokens (code)
    WHERE status = 'pending';

-- email + purpose: queried to check for existing pending OTPs
CREATE INDEX IF NOT EXISTS idx_otp_tokens_email_purpose
    ON otp_tokens (email, purpose, status)
    WHERE email IS NOT NULL;

-- ============================================================================
-- SCANNER_USERS TABLE
-- ============================================================================

-- username: queried on every scanner login (GetByUsername)
CREATE INDEX IF NOT EXISTS idx_scanner_users_username
    ON scanner_users (username);

-- ============================================================================
-- TICKET_TIERS TABLE
-- ============================================================================

-- event_id + is_active: queried on event detail page load (GetActiveByEvent)
CREATE INDEX IF NOT EXISTS idx_ticket_tiers_event_id_active
    ON ticket_tiers (event_id, is_active)
    WHERE is_active = true;

-- ============================================================================
-- EVENTS TABLE
-- ============================================================================

-- status + event_date: queried for public event listings
CREATE INDEX IF NOT EXISTS idx_events_status_date
    ON events (status, event_date)
    WHERE status = 'published';

-- slug: queried for event URL resolution
CREATE INDEX IF NOT EXISTS idx_events_slug
    ON events (slug);

COMMIT;
