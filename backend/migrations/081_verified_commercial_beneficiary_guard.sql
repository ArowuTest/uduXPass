-- Defense-in-depth: all new beneficiary-aware commercial purchases require
-- active verified attendee identities at the database INSERT boundary.
-- Complimentary Admin allocation is a distinct, pre-OTP workflow: orders
-- without a paid beneficiary contract remain eligible for its claim flow.
BEGIN;

CREATE OR REPLACE FUNCTION verify_paid_beneficiary_source_on_insert()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
DECLARE
  contract_version TEXT;
  identity_eligible BOOLEAN;
BEGIN
  SELECT o.meta_info->>'beneficiary_contract_version',
         (u.is_active AND (u.email_verified OR u.phone_verified))
    INTO contract_version,identity_eligible
    FROM order_lines ol
    JOIN orders o ON o.id=ol.order_id
    JOIN users u ON u.id=NEW.beneficiary_user_id
   WHERE ol.id=NEW.order_line_id
   -- A simultaneous verification revocation cannot pass the INSERT check
   -- before committing a different user identity state.
   FOR SHARE OF u;

  IF contract_version IS NOT NULL AND identity_eligible IS DISTINCT FROM TRUE THEN
    RAISE EXCEPTION 'Paid-ticket beneficiary identity must be active and verified'
     USING ERRCODE='23514',CONSTRAINT='paid_beneficiary_verified_identity_required';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER trg_verified_commercial_beneficiary_insert
BEFORE INSERT ON order_line_beneficiaries
FOR EACH ROW EXECUTE FUNCTION verify_paid_beneficiary_source_on_insert();

COMMIT;
