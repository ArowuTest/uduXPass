-- Migration 029: Ticketing counter integrity
-- Establishes application-owned inventory counters for high-concurrency sales.

BEGIN;

-- The payment service increments sold and releases held capacity in the same
-- transaction that issues tickets. Keeping the older order-status trigger would
-- double-count sales.
DROP TRIGGER IF EXISTS trg_update_ticket_tier_sold ON orders;
DROP FUNCTION IF EXISTS update_ticket_tier_sold_count();

ALTER TABLE inventory_holds
    ADD COLUMN IF NOT EXISTS status VARCHAR(20) NOT NULL DEFAULT 'active';

ALTER TABLE ticket_tiers
    ADD COLUMN IF NOT EXISTS sold INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS held_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS is_on_sale BOOLEAN NOT NULL DEFAULT true;

ALTER TABLE tickets
    ALTER COLUMN qr_code_data TYPE TEXT,
    ALTER COLUMN qr_code_image_url TYPE TEXT;

-- Reconcile counters from canonical order and hold state. This is safe to run
-- repeatedly and corrects historical drift from partial deploys or trigger bugs.
UPDATE ticket_tiers tt
SET sold = COALESCE((
    SELECT SUM(ol.quantity)
    FROM order_lines ol
    JOIN orders o ON o.id = ol.order_id
    WHERE ol.ticket_tier_id = tt.id
      AND o.status = 'paid'
      AND o.is_active = true
), 0);

UPDATE ticket_tiers tt
SET held_count = COALESCE((
    SELECT SUM(ih.quantity)
    FROM inventory_holds ih
    JOIN orders o ON o.id = ih.order_id
    WHERE ih.ticket_tier_id = tt.id
      AND ih.status = 'active'
      AND ih.expires_at > NOW()
      AND o.status = 'pending'
      AND o.is_active = true
), 0);

CREATE INDEX IF NOT EXISTS idx_ticket_tiers_sale_capacity
    ON ticket_tiers (is_active, is_on_sale, id);

CREATE INDEX IF NOT EXISTS idx_inventory_holds_active_expiry
    ON inventory_holds (ticket_tier_id, expires_at)
    WHERE status = 'active';

COMMIT;
