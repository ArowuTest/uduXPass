-- Distinct payer and attendee identities for new paid Orders.
-- Historical paid/complimentary Tickets remain readable with nullable
-- beneficiary fields; absence of an entry is never silently "verified".
BEGIN;
CREATE TABLE order_line_beneficiaries(
 order_line_id UUID NOT NULL REFERENCES order_lines(id) ON DELETE RESTRICT,
 beneficiary_ordinal INTEGER NOT NULL CHECK(beneficiary_ordinal>0),
 beneficiary_user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 assigned_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
 PRIMARY KEY(order_line_id,beneficiary_ordinal),
 UNIQUE(order_line_id,beneficiary_ordinal,beneficiary_user_id)
);
CREATE INDEX idx_order_line_beneficiaries_user ON order_line_beneficiaries(beneficiary_user_id,order_line_id);
ALTER TABLE tickets
 ADD COLUMN beneficiary_user_id UUID REFERENCES users(id) ON DELETE RESTRICT,
 ADD COLUMN beneficiary_ordinal INTEGER,
 ADD CONSTRAINT tickets_beneficiary_pair CHECK (
 (beneficiary_user_id IS NULL AND beneficiary_ordinal IS NULL)
 OR (beneficiary_user_id IS NOT NULL AND beneficiary_ordinal IS NOT NULL AND beneficiary_ordinal>0)
 ),
 ADD CONSTRAINT tickets_beneficiary_source FOREIGN KEY(
  order_line_id,beneficiary_ordinal,beneficiary_user_id
 ) REFERENCES order_line_beneficiaries(
  order_line_id,beneficiary_ordinal,beneficiary_user_id
 ) DEFERRABLE INITIALLY DEFERRED;
CREATE UNIQUE INDEX idx_tickets_beneficiary_ordinal
 ON tickets(order_line_id,beneficiary_ordinal) WHERE beneficiary_ordinal IS NOT NULL;

-- Beneficiary declarations for a pending commercial purchase are immutable
-- even across payment retries: a payer cannot secretly swap recipients after
-- provider settlement while the Scanner still trusts an earlier entitlement.
CREATE OR REPLACE FUNCTION reject_beneficiary_mapping_mutation()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 RAISE EXCEPTION 'ticket beneficiary assignment is immutable'
 USING ERRCODE='23514',CONSTRAINT='order_line_beneficiaries_immutable';
END $$;
CREATE TRIGGER trg_beneficiary_mapping_immutable
 BEFORE UPDATE OR DELETE ON order_line_beneficiaries
 FOR EACH ROW EXECUTE FUNCTION reject_beneficiary_mapping_mutation();

-- A ticket's beneficiary identity may not be rewritten after it is issued;
-- its admission lifecycle (active -> redeemed/voided) is still independently
-- governed by Scanner/Refund repositories.
CREATE OR REPLACE FUNCTION ticket_beneficiary_immutable()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF NEW.beneficiary_user_id IS DISTINCT FROM OLD.beneficiary_user_id
  OR NEW.beneficiary_ordinal IS DISTINCT FROM OLD.beneficiary_ordinal THEN
  RAISE EXCEPTION 'issued ticket beneficiary cannot change'
   USING ERRCODE='23514',CONSTRAINT='tickets_beneficiary_immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_ticket_beneficiary_immutable
 BEFORE UPDATE OF beneficiary_user_id,beneficiary_ordinal ON tickets
 FOR EACH ROW EXECUTE FUNCTION ticket_beneficiary_immutable();

REVOKE ALL ON order_line_beneficiaries FROM PUBLIC;
DO $$
BEGIN
 IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
  GRANT SELECT,INSERT ON order_line_beneficiaries TO uduxpass_user;
  REVOKE UPDATE,DELETE,TRUNCATE ON order_line_beneficiaries FROM uduxpass_user;
 END IF;
END $$;
COMMIT;
