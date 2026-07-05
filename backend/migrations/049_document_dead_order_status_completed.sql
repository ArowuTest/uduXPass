-- Migration: 049_document_dead_order_status_completed.sql
-- Purpose: No-op, comment-only. Documents a deliberate decision, not a fix.
--
-- The order_status Postgres enum has included 'completed' since migration 032,
-- but no Go code path ever sets it (see internal/domain/entities/order.go —
-- OrderStatus constants are pending/paid/confirmed/expired/cancelled/refunded
-- only). This mirrors the events.status 'completed' value, which also has no
-- automatic transition (Event.Complete() exists but is never called).
--
-- Decision (audit follow-up, 2026-07): leave both as-is. Past-event display/
-- archival (migration 048, EffectiveEndDate()) is intentionally a date-driven
-- VIEW state, not a stored status mutation — avoids an exhaustive audit of
-- every place order/event status is read for a change with no user-facing
-- benefit. Revisit only if a real requirement for a stored "completed" state
-- emerges (e.g. reconciliation reporting keyed off order status rather than
-- event date).

COMMENT ON TYPE order_status IS 'Order lifecycle. Note: ''completed'' is a defined enum value with no code path that sets it — see migration 049 for rationale.';
