-- Defense-in-depth for new per-Ticket beneficiary contracts.
-- Historical Tickets/Orders with no beneficiary declaration remain compatible.
-- Existing Event, OrderLine, Ticket repository and UoW stay authoritative.
BEGIN;

CREATE OR REPLACE FUNCTION enforce_new_ticket_beneficiary_source()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path=pg_catalog,public
AS $$
DECLARE
  source_line RECORD;
BEGIN
 SELECT ol.quantity,o.meta_info,o.status
   INTO source_line
   FROM order_lines ol
   JOIN orders o ON o.id=ol.order_id
  WHERE ol.id=NEW.order_line_id;

 IF NOT FOUND THEN
   -- The order_line FK will reject missing lineage without disclosing PII.
   RETURN NEW;
 END IF;

 IF NEW.beneficiary_ordinal IS NOT NULL AND
    (NEW.beneficiary_ordinal<1 OR NEW.beneficiary_ordinal>source_line.quantity) THEN
   RAISE EXCEPTION 'Ticket beneficiary position exceeds purchased OrderLine'
    USING ERRCODE='23514',CONSTRAINT='ticket_beneficiary_ordinal_within_line';
 END IF;

 IF source_line.meta_info->>'beneficiary_contract_version'='1' THEN
   IF NEW.beneficiary_user_id IS NULL OR NEW.beneficiary_ordinal IS NULL OR
      source_line.status<>'paid' OR
      (SELECT count(*) FROM order_line_beneficiaries b
        WHERE b.order_line_id=NEW.order_line_id)<>source_line.quantity THEN
     RAISE EXCEPTION 'New beneficiary-aware Order cannot issue an anonymous or partial Ticket'
      USING ERRCODE='23514',CONSTRAINT='tickets_new_beneficiary_source_required';
   END IF;
 END IF;
 RETURN NEW;
END $$;

CREATE TRIGGER trg_new_ticket_beneficiary_source
BEFORE INSERT ON tickets
FOR EACH ROW EXECUTE FUNCTION enforce_new_ticket_beneficiary_source();

-- Do not permit additional beneficiaries to be backfilled after any Ticket
-- for the relevant OrderLine is already issued. An Admin must use an audited
-- replacement/transfer workflow, not a direct late recipient rewrite.
CREATE OR REPLACE FUNCTION prevent_late_beneficiary_assignment()
RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path=pg_catalog,public
AS $$
BEGIN
 IF EXISTS(SELECT 1 FROM tickets t WHERE t.order_line_id=NEW.order_line_id) THEN
   RAISE EXCEPTION 'Cannot add beneficiary after Ticket issuance'
    USING ERRCODE='23514',CONSTRAINT='beneficiary_assignment_after_issuance';
 END IF;
 IF NEW.beneficiary_ordinal >
    (SELECT quantity FROM order_lines WHERE id=NEW.order_line_id) THEN
   RAISE EXCEPTION 'Beneficiary position exceeds purchased quantity'
    USING ERRCODE='23514',CONSTRAINT='beneficiary_ordinal_within_order_line';
 END IF;
 RETURN NEW;
END $$;

CREATE TRIGGER trg_beneficiary_source_before_insert
BEFORE INSERT ON order_line_beneficiaries
FOR EACH ROW EXECUTE FUNCTION prevent_late_beneficiary_assignment();

COMMIT;
