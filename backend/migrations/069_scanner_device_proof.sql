-- Scanner device proof-of-possession.
-- An offline lease is only useful when it is cryptographically bound to one
-- Admin-approved device key. Revoking that device advances the Scanner's
-- offline_authority_epoch and invalidates every older lease.
BEGIN;

CREATE TABLE scanner_devices (
  id UUID PRIMARY KEY,
  scanner_id UUID NOT NULL REFERENCES scanner_users(id) ON DELETE RESTRICT,
  public_key BYTEA NOT NULL CHECK(octet_length(public_key)=32),
  fingerprint BYTEA NOT NULL CHECK(octet_length(fingerprint)=32),
  label VARCHAR(80) NOT NULL DEFAULT '',
  status VARCHAR(16) NOT NULL DEFAULT 'PENDING'
    CHECK(status IN ('PENDING','ACTIVE','REVOKED')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  approved_by UUID REFERENCES admin_users(id) ON DELETE SET NULL,
  approved_at TIMESTAMPTZ,
  revoked_by UUID REFERENCES admin_users(id) ON DELETE SET NULL,
  revoked_at TIMESTAMPTZ,
  UNIQUE(scanner_id,fingerprint),
  CHECK(
    (status='PENDING' AND approved_at IS NULL AND revoked_at IS NULL) OR
    (status='ACTIVE' AND approved_at IS NOT NULL AND revoked_at IS NULL) OR
    (status='REVOKED' AND revoked_at IS NOT NULL)
  )
);
CREATE INDEX idx_scanner_devices_scanner_status
  ON scanner_devices(scanner_id,status,created_at DESC);

CREATE TABLE scanner_device_nonces (
  device_id UUID NOT NULL REFERENCES scanner_devices(id) ON DELETE CASCADE,
  nonce VARCHAR(64) NOT NULL,
  observed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
  expires_at TIMESTAMPTZ NOT NULL,
  PRIMARY KEY(device_id,nonce),
  CHECK(expires_at > observed_at)
);
CREATE INDEX idx_scanner_device_nonces_expiry ON scanner_device_nonces(expires_at);

ALTER TABLE scanner_offline_leases
  ADD COLUMN device_id UUID REFERENCES scanner_devices(id) ON DELETE RESTRICT,
  ADD COLUMN device_key_fingerprint BYTEA;

ALTER TABLE scanner_offline_leases
  ADD CONSTRAINT scanner_offline_lease_device_binding
  CHECK(
    (device_id IS NULL AND device_key_fingerprint IS NULL) OR
    (device_id IS NOT NULL AND octet_length(device_key_fingerprint)=32)
  );
CREATE INDEX idx_scanner_offline_leases_device
  ON scanner_offline_leases(device_id,issued_at DESC)
  WHERE device_id IS NOT NULL;

-- Device key identity is immutable. Only lifecycle status/audit fields can move.
CREATE OR REPLACE FUNCTION scanner_device_identity_immutable()
RETURNS trigger
LANGUAGE plpgsql
SET search_path=pg_catalog,public
AS $$
BEGIN
  IF NEW.scanner_id IS DISTINCT FROM OLD.scanner_id
     OR NEW.public_key IS DISTINCT FROM OLD.public_key
     OR NEW.fingerprint IS DISTINCT FROM OLD.fingerprint
     OR NEW.created_at IS DISTINCT FROM OLD.created_at THEN
    RAISE EXCEPTION 'scanner device identity is immutable'
      USING ERRCODE='23514', CONSTRAINT='scanner_device_identity_immutable';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER trg_scanner_device_identity_immutable
BEFORE UPDATE ON scanner_devices
FOR EACH ROW EXECUTE FUNCTION scanner_device_identity_immutable();

-- Any lifecycle change fences previously issued offline authority.
CREATE OR REPLACE FUNCTION scanner_device_bump_authority_epoch()
RETURNS trigger
LANGUAGE plpgsql
SET search_path=pg_catalog,public
AS $$
BEGIN
  IF NEW.status IS DISTINCT FROM OLD.status THEN
    UPDATE public.scanner_users
       SET offline_authority_epoch=offline_authority_epoch+1
     WHERE id=NEW.scanner_id;
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER trg_scanner_device_status_epoch
AFTER UPDATE OF status ON scanner_devices
FOR EACH ROW
WHEN(NEW.status IS DISTINCT FROM OLD.status)
EXECUTE FUNCTION scanner_device_bump_authority_epoch();

COMMIT;
