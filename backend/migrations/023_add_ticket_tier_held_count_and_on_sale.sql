-- Migration 023: Add held_count and is_on_sale to ticket_tiers
-- Required by AtomicClaimCapacity (PF-01/ISSUE-013 fix) and ReleaseCapacity.
--
-- held_count: number of tickets currently held in pending orders.
--   AtomicClaimCapacity increments this; ReleaseCapacity decrements it.
--   available = quota - sold - held_count
--
-- is_on_sale: computed boolean alias used in WHERE clause of AtomicClaimCapacity
--   so a single UPDATE atomically checks tier availability AND active/sale-window status.
--   We implement it as a generated column: is_on_sale = is_active AND sale window open.
--   Because PostgreSQL generated columns cannot reference NOW() directly, we use a
--   simple mutable column defaulting to true, kept in sync by the application layer.
--   Admins can set is_on_sale = false to pause a tier without deactivating it.

-- 1. Add held_count
ALTER TABLE ticket_tiers
    ADD COLUMN IF NOT EXISTS held_count INTEGER NOT NULL DEFAULT 0;

-- Backfill: count active (pending/confirmed) inventory holds per tier
UPDATE ticket_tiers tt
SET held_count = COALESCE((
    SELECT SUM(ih.quantity)
    FROM inventory_holds ih
    WHERE ih.ticket_tier_id = tt.id
      AND ih.status IN ('active', 'pending')
), 0);

-- 2. Add is_on_sale
ALTER TABLE ticket_tiers
    ADD COLUMN IF NOT EXISTS is_on_sale BOOLEAN NOT NULL DEFAULT true;

-- Backfill: sync is_on_sale from is_active and sale window
UPDATE ticket_tiers
SET is_on_sale = (
    is_active = true
    AND (sale_start IS NULL OR sale_start <= NOW())
    AND (sale_end   IS NULL OR sale_end   >= NOW())
);

-- 3. Indexes for atomic claim performance
CREATE INDEX IF NOT EXISTS idx_ticket_tiers_held_count ON ticket_tiers(held_count);
CREATE INDEX IF NOT EXISTS idx_ticket_tiers_is_on_sale ON ticket_tiers(is_on_sale) WHERE is_on_sale = true;
