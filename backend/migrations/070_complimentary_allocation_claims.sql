-- Generic uduXPass complimentary-allocation identity and concurrency guard.
-- An ordinary paid Order does not become a comp Order. One recipient may be
-- provisioned once per Event through the complimentary allocation use case.
-- A separate, audited replacement flow may be introduced in a future product
-- policy; blind re-upload must never mint extra inventory.
BEGIN;

CREATE TABLE complimentary_allocations (
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE RESTRICT,
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    ticket_tier_id UUID NOT NULL REFERENCES ticket_tiers(id) ON DELETE RESTRICT,
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE RESTRICT DEFERRABLE INITIALLY DEFERRED,
    issued_by UUID REFERENCES admin_users(id) ON DELETE SET NULL,
    allocated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(event_id,user_id),
    UNIQUE(order_id)
);
CREATE INDEX idx_complimentary_allocations_user ON complimentary_allocations(user_id,allocated_at DESC);

-- Existing paid-zero ticket orders are migration evidence even when the old
-- OrderRepository omitted the meta_info JSON from its initial INSERT. Do not
-- assume that every historically issued comp persisted a comp=true JSON flag.
INSERT INTO complimentary_allocations(event_id,user_id,ticket_tier_id,order_id,issued_by,allocated_at)
SELECT DISTINCT ON(o.event_id,o.user_id)
       o.event_id,o.user_id,ol.ticket_tier_id,o.id,
       CASE
         WHEN o.meta_info->>'comp_issued_by' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         THEN (o.meta_info->>'comp_issued_by')::uuid
         ELSE NULL
       END,
       o.created_at
  FROM orders o
  JOIN order_lines ol ON ol.order_id=o.id
  JOIN tickets t ON t.order_line_id=ol.id
 WHERE o.user_id IS NOT NULL
   AND o.status='paid'
   AND o.total_amount=0
   AND t.status IN ('active','redeemed')
 ORDER BY o.event_id,o.user_id,o.created_at,o.id,ol.id
ON CONFLICT (event_id,user_id) DO NOTHING;

-- Runtime repository may claim and read but must not revise immutable grants.
REVOKE ALL ON complimentary_allocations FROM PUBLIC;
DO $$
BEGIN
  IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
    GRANT SELECT,INSERT ON complimentary_allocations TO uduxpass_user;
  END IF;
END $$;

CREATE OR REPLACE FUNCTION complimentary_allocation_immutable()
RETURNS trigger
LANGUAGE plpgsql
SET search_path=pg_catalog,public
AS $$
BEGIN
  RAISE EXCEPTION 'complimentary allocation authority is immutable'
    USING ERRCODE='23514', CONSTRAINT='complimentary_allocation_immutable';
END $$;
CREATE TRIGGER trg_complimentary_allocation_immutable
BEFORE UPDATE OR DELETE ON complimentary_allocations
FOR EACH ROW EXECUTE FUNCTION complimentary_allocation_immutable();

COMMIT;
