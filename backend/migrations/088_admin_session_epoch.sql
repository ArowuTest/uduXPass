-- Require a fresh staff login after changes to identity, credentials or role.
-- Ordinary permission edits are checked live on every request.
ALTER TABLE admin_users ADD COLUMN session_epoch bigint NOT NULL DEFAULT 1 CHECK (session_epoch > 0);

CREATE FUNCTION advance_admin_session_epoch() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.session_epoch := OLD.session_epoch;
    IF NEW.role IS DISTINCT FROM OLD.role
       OR NEW.email IS DISTINCT FROM OLD.email
       OR NEW.password_hash IS DISTINCT FROM OLD.password_hash
       OR NEW.is_active IS DISTINCT FROM OLD.is_active
       OR NEW.must_change_password IS DISTINCT FROM OLD.must_change_password
       OR NEW.two_factor_enabled IS DISTINCT FROM OLD.two_factor_enabled
       OR (NEW.two_factor_enabled AND NEW.two_factor_secret IS DISTINCT FROM OLD.two_factor_secret)
       OR (NEW.locked_until IS DISTINCT FROM OLD.locked_until AND NEW.locked_until > now())
    THEN
        NEW.session_epoch := OLD.session_epoch + 1;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_admin_session_epoch BEFORE UPDATE ON admin_users
FOR EACH ROW EXECUTE FUNCTION advance_admin_session_epoch();
