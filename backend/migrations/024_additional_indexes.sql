-- Migration: 024_additional_indexes.sql
-- Description: Additional critical indexes not covered by 022_performance_indexes.sql
-- Resolves: ISSUE-021 (code review) — second pass covering OTP tokens, order expiry,
--           ticket tier availability, and scan log tables
-- Created: 2026

BEGIN;

-- ============================================================================
-- OTP TOKENS TABLE — auth performance (ISSUE-021)
-- ============================================================================

-- token: queried on every OTP verify call
CREATE INDEX IF NOT EXISTS idx_otp_tokens_code
    ON otp_tokens (code)
    WHERE used_at IS NULL;  -- partial: only unused tokens need fast lookup

-- email + purpose: queried when resending OTP / checking for recent OTP
CREATE INDEX IF NOT EXISTS idx_otp_tokens_email_purpose
    ON otp_tokens (email, purpose, created_at DESC)
    WHERE used_at IS NULL;

-- expires_at: used by cleanup job to delete expired tokens
CREATE INDEX IF NOT EXISTS idx_otp_tokens_expires_at
    ON otp_tokens (expires_at)
    WHERE used_at IS NULL;

-- ============================================================================
-- ORDERS TABLE — expiry job + user timeline (ISSUE-021)
-- ============================================================================

-- expires_at: the background expiry job (PF-02) queries pending orders past expires_at
CREATE INDEX IF NOT EXISTS idx_orders_expires_at_pending
    ON orders (expires_at)
    WHERE status = 'pending' AND is_active = true;

-- user_id + status: user order history page
CREATE INDEX IF NOT EXISTS idx_orders_user_id_status_active
    ON orders (user_id, status, created_at DESC)
    WHERE is_active = true;

-- event_id: admin event-specific order reports
CREATE INDEX IF NOT EXISTS idx_orders_event_id_active
    ON orders (event_id, created_at DESC)
    WHERE is_active = true;

-- ============================================================================
-- TICKET TIERS TABLE — availability query + atomic claim (ISSUE-021)
-- ============================================================================

-- event_id + is_on_sale: the public event page availability query
CREATE INDEX IF NOT EXISTS idx_ticket_tiers_event_on_sale
    ON ticket_tiers (event_id, is_on_sale, position)
    WHERE is_active = true;

-- AtomicClaimCapacity UPDATE uses: WHERE id = $2 AND is_active = true AND is_on_sale = true
-- The primary key already covers id; the partial index below helps the planner
-- confirm the is_active/is_on_sale filter without a table scan.
CREATE INDEX IF NOT EXISTS idx_ticket_tiers_id_active_onsale
    ON ticket_tiers (id)
    WHERE is_active = true AND is_on_sale = true;

-- ============================================================================
-- INVENTORY HOLDS TABLE — expiry and capacity calculations (ISSUE-021)
-- ============================================================================

-- ticket_tier_id + expires_at: used in GetAvailability to sum active holds
CREATE INDEX IF NOT EXISTS idx_inventory_holds_tier_expires
    ON inventory_holds (ticket_tier_id, expires_at)
    WHERE status = 'active';

-- order_id: used when releasing holds after order expiry
CREATE INDEX IF NOT EXISTS idx_inventory_holds_order_id
    ON inventory_holds (order_id);

-- ============================================================================
-- TICKETS TABLE — additional (supplement 022)
-- ============================================================================

DO $$
BEGIN
    -- user_id: user "My Tickets" page. Some deployments derive user ownership
    -- through orders rather than a denormalised tickets.user_id column.
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'tickets' AND column_name = 'user_id'
    ) THEN
        EXECUTE '
            CREATE INDEX IF NOT EXISTS idx_tickets_user_id_status
                ON tickets (user_id, status, created_at DESC)
                WHERE status != ''voided''';
    END IF;

    -- event_id: admin event-specific ticket reports and gate scanner pre-load.
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'tickets' AND column_name = 'event_id'
    ) THEN
        EXECUTE '
            CREATE INDEX IF NOT EXISTS idx_tickets_event_id
                ON tickets (event_id)';
    END IF;
END$$;

-- qr_token / qr_code_data: scanner validation (each scan does this lookup)
CREATE INDEX IF NOT EXISTS idx_tickets_qr_code_data
    ON tickets (qr_code_data)
    WHERE qr_code_data IS NOT NULL AND status = 'active';

-- ============================================================================
-- SCAN_LOGS / TICKET_SCANS — gate scanner performance (ISSUE-021)
-- Wrapped in DO block because table names vary by deployment
-- ============================================================================
DO $$
BEGIN
    -- scan_logs variant
    IF EXISTS (
        SELECT 1 FROM information_schema.tables WHERE table_name = 'scan_logs'
    ) THEN
        EXECUTE '
            CREATE INDEX IF NOT EXISTS idx_scan_logs_ticket_id
                ON scan_logs (ticket_id, scanned_at DESC)';
        EXECUTE '
            CREATE INDEX IF NOT EXISTS idx_scan_logs_event_id_scanned_at
                ON scan_logs (event_id, scanned_at DESC)';
    END IF;

    -- ticket_scans variant
    IF EXISTS (
        SELECT 1 FROM information_schema.tables WHERE table_name = 'ticket_scans'
    ) THEN
        EXECUTE '
            CREATE INDEX IF NOT EXISTS idx_ticket_scans_ticket_id
                ON ticket_scans (ticket_id, scanned_at DESC)';
        EXECUTE '
            CREATE INDEX IF NOT EXISTS idx_ticket_scans_event_scanner
                ON ticket_scans (event_id, scanner_user_id, scanned_at DESC)';
    END IF;
END$$;

COMMIT;
