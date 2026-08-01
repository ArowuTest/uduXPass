-- Role and permission changes are exceptional privileged operations. Ordinary
-- UPDATE statements, including accidental mass-assignment paths in the API,
-- must not be able to alter them. The repository enables this transaction-local
-- capability only in its dedicated UpdateRole/UpdatePermissions methods.
CREATE OR REPLACE FUNCTION guard_admin_privilege_changes()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    IF (NEW.role IS DISTINCT FROM OLD.role OR NEW.permissions IS DISTINCT FROM OLD.permissions)
       AND COALESCE(current_setting('app.admin_privilege_change', true), '') <> 'true' THEN
        RAISE EXCEPTION 'admin privilege changes require the dedicated privileged transaction';
    END IF;
    RETURN NEW;
END;
$$;

DROP TRIGGER IF EXISTS trg_guard_admin_privilege_changes ON admin_users;
CREATE TRIGGER trg_guard_admin_privilege_changes
BEFORE UPDATE OF role, permissions ON admin_users
FOR EACH ROW EXECUTE FUNCTION guard_admin_privilege_changes();
