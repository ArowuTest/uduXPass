-- 047_indexing_fixes.sql
-- Closes indexing gaps found in a full query-pattern audit (Jul 2026).

-- events.organizer_id is a FK (Postgres never auto-indexes FK columns) used by
-- GetByOrganizer (organizer portal dashboard/events list) and the admin
-- organizer_id filter — highest-value addition given the new organizer-portal traffic.
CREATE INDEX IF NOT EXISTS idx_events_organizer_id ON events (organizer_id, created_at DESC);

-- ListPublic (homepage/browse hot path) filters status IN ('published','on_sale')
-- ORDER BY event_date, but idx_events_status_date (022) is a partial index that only
-- covers status='published' — on_sale events fall back to a sequential scan.
CREATE INDEX IF NOT EXISTS idx_events_status_date_onsale
    ON events (status, event_date)
    WHERE status = 'on_sale' AND is_active = true;

-- orders.customer_email has no index at all — full table scan on every guest
-- order lookup (order_repository.go List/GetByEmail).
CREATE INDEX IF NOT EXISTS idx_orders_customer_email
    ON orders (customer_email)
    WHERE is_active = true;

-- tickets.redeemed_at range filters (admin redemption reports) are unindexed.
CREATE INDEX IF NOT EXISTS idx_tickets_redeemed_at
    ON tickets (redeemed_at)
    WHERE status = 'redeemed';

-- Note: idx_orders_pending_expires_at (022) and idx_orders_user_id_status_created
-- (022) look superseded by 024's is_active-qualified versions of the same columns,
-- but their WHERE predicates aren't strictly identical (022 filters user_id IS NOT
-- NULL / status='pending' only, without is_active) — left in place rather than
-- guessing at drop-safety against a live production index.
