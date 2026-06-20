-- Migration 033: Idempotency constraints and performance tuning
-- ============================================================================
-- IDEMPOTENCY: Unique partial index on payments to prevent duplicate pending
-- payment records for the same order. A single order may have at most one
-- pending payment at a time. Completed/failed/cancelled payments are excluded
-- so historical records are preserved.
-- ============================================================================

-- Prevent two concurrent InitiatePayment calls from creating duplicate pending
-- payment rows for the same order.
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_one_pending_per_order
    ON payments (order_id)
    WHERE status = 'pending';

-- ============================================================================
-- IDEMPOTENCY: Unique partial index on provider_transaction_id to prevent
-- double-processing of the same Paystack/MoMo webhook reference.
-- ============================================================================
CREATE UNIQUE INDEX IF NOT EXISTS idx_payments_unique_provider_tx
    ON payments (provider, provider_transaction_id)
    WHERE provider_transaction_id IS NOT NULL;

-- ============================================================================
-- PERFORMANCE: Composite index on orders for the GetDashboard revenue query.
-- The dashboard fetches all paid orders to sum TotalAmount — this covering
-- index lets PostgreSQL satisfy the query from the index alone (index-only scan).
-- ============================================================================
CREATE INDEX IF NOT EXISTS idx_orders_paid_revenue
    ON orders (status, event_id, created_at DESC)
    INCLUDE (total_amount)
    WHERE status = 'paid' AND is_active = true;

-- ============================================================================
-- PERFORMANCE: Covering index on order_lines for the per-event revenue
-- aggregation in GetDashboard (avoids a heap fetch for quantity + subtotal).
-- ============================================================================
CREATE INDEX IF NOT EXISTS idx_order_lines_tier_covering
    ON order_lines (ticket_tier_id, order_id)
    INCLUDE (quantity, unit_price);

-- ============================================================================
-- PERFORMANCE: Partial index on inventory_holds for the expiry background job.
-- The job queries: WHERE status = 'active' AND expires_at < NOW()
-- ============================================================================
CREATE INDEX IF NOT EXISTS idx_inventory_holds_active_expired
    ON inventory_holds (expires_at)
    WHERE status = 'active';

-- ============================================================================
-- PERFORMANCE: Index on payments for the webhook lookup path.
-- Paystack webhook calls GetByProviderTransactionID — the existing non-unique
-- index covers this but the new unique index above supersedes it.
-- ============================================================================
-- (covered by idx_payments_unique_provider_tx above)
