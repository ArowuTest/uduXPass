-- Freeze purchaser/attendee contract source identity across settlement, refund,
-- retries and future order updates. Never silently downgrade a new verified-
-- beneficiary order into a historical anonymous Order by changing JSONB.
-- No status enum change or alternate ticketing repository is introduced.
BEGIN;

CREATE OR REPLACE FUNCTION reject_beneficiary_order_source_mutation()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF (COALESCE(NEW.meta_info, '{}'::jsonb)->'beneficiary_contract_version')
    IS DISTINCT FROM
    (COALESCE(OLD.meta_info, '{}'::jsonb)->'beneficiary_contract_version')
 OR (COALESCE(NEW.meta_info, '{}'::jsonb)->'beneficiary_input_fingerprint')
    IS DISTINCT FROM
    (COALESCE(OLD.meta_info, '{}'::jsonb)->'beneficiary_input_fingerprint') THEN
   RAISE EXCEPTION 'Order attendee contract source cannot be rewritten'
    USING ERRCODE='23514',CONSTRAINT='order_beneficiary_contract_immutable';
 END IF;
 RETURN NEW;
END $$;

CREATE TRIGGER trg_order_beneficiary_contract_immutable
BEFORE UPDATE OF meta_info ON orders
FOR EACH ROW EXECUTE FUNCTION reject_beneficiary_order_source_mutation();

-- An OrderLine's identity and purchased quantity back its immutable ordinal
-- recipient list. Once assigned, changing the line's parent, tier or quantity
-- could make paid Tickets appear to belong to another purchase.
CREATE OR REPLACE FUNCTION reject_allocated_order_line_identity_mutation()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF (NEW.order_id IS DISTINCT FROM OLD.order_id
     OR NEW.ticket_tier_id IS DISTINCT FROM OLD.ticket_tier_id
     OR NEW.quantity IS DISTINCT FROM OLD.quantity)
    AND EXISTS (
      SELECT 1 FROM order_line_beneficiaries b
       WHERE b.order_line_id=OLD.id
    ) THEN
   RAISE EXCEPTION 'Allocated OrderLine identity and quantity are immutable'
    USING ERRCODE='23514',CONSTRAINT='order_line_beneficiary_lineage_immutable';
 END IF;
 RETURN NEW;
END $$;

CREATE TRIGGER trg_order_line_beneficiary_lineage_immutable
BEFORE UPDATE OF order_id,ticket_tier_id,quantity ON order_lines
FOR EACH ROW EXECUTE FUNCTION reject_allocated_order_line_identity_mutation();

COMMIT;
