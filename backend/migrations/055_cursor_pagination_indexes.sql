-- Composite indexes for timestamp + UUID keyset pagination.
-- The UUID tie-breaker makes ordering deterministic when timestamps collide.

CREATE INDEX IF NOT EXISTS idx_events_public_cursor
    ON events (event_date, id)
    WHERE is_active = true AND status IN ('published', 'on_sale');

CREATE INDEX IF NOT EXISTS idx_orders_active_cursor
    ON orders (created_at DESC, id DESC)
    WHERE is_active = true;

CREATE INDEX IF NOT EXISTS idx_orders_user_cursor
    ON orders (user_id, created_at DESC, id DESC)
    WHERE is_active = true;

CREATE INDEX IF NOT EXISTS idx_tickets_created_cursor
    ON tickets (created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_ticket_validations_scanner_cursor
    ON ticket_validations (scanner_id, validation_timestamp DESC, id DESC);
