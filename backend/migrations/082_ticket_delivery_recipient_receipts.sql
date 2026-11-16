-- Per-recipient SMTP acceptance evidence for the established ticket_email
-- delivery_jobs outbox. The existing job kind/status enums, aggregate_id=order,
-- leasing/retry model and financial ticketing UoW remain unchanged.
-- A failed later recipient cannot cause previously accepted emails to be
-- blindly re-sent on the next job attempt.
BEGIN;

CREATE TABLE ticket_delivery_recipient_receipts (
    job_id UUID NOT NULL REFERENCES delivery_jobs(id) ON DELETE RESTRICT,
    recipient_user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    address_sha256 BYTEA NOT NULL CHECK (octet_length(address_sha256)=32),
    accepted_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(job_id, recipient_user_id)
);
CREATE INDEX idx_ticket_delivery_recipient_user
    ON ticket_delivery_recipient_receipts(recipient_user_id,accepted_at DESC);

CREATE OR REPLACE FUNCTION reject_ticket_delivery_receipt_mutation()
RETURNS TRIGGER LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
  RAISE EXCEPTION 'accepted ticket email evidence is append-only'
    USING ERRCODE='23514',CONSTRAINT='ticket_delivery_recipient_receipts_immutable';
END $$;
CREATE TRIGGER trg_ticket_delivery_receipts_immutable
BEFORE UPDATE OR DELETE ON ticket_delivery_recipient_receipts
FOR EACH ROW EXECUTE FUNCTION reject_ticket_delivery_receipt_mutation();

REVOKE ALL ON ticket_delivery_recipient_receipts FROM PUBLIC;
DO $$
BEGIN
 IF EXISTS(SELECT 1 FROM pg_roles WHERE rolname='uduxpass_user') THEN
   GRANT SELECT,INSERT ON ticket_delivery_recipient_receipts TO uduxpass_user;
   REVOKE UPDATE,DELETE,TRUNCATE ON ticket_delivery_recipient_receipts FROM uduxpass_user;
 END IF;
END $$;
COMMIT;
