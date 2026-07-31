-- Security audit evidence is append-only. Retention must be implemented by an
-- explicit archive/export process, never by mutating or silently deleting the
-- primary evidence rows.

CREATE OR REPLACE FUNCTION public.reject_security_audit_mutation()
RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION '% is append-only; % is not permitted', TG_TABLE_NAME, TG_OP
        USING ERRCODE = '55000';
END;
$$;

-- Remove mutation rights inherited through PUBLIC. The production application
-- must also use a non-owner runtime role with explicit least-privilege grants;
-- table owners and superusers can alter or disable triggers by design.
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE public.admin_activity_log FROM PUBLIC;
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE public.scanner_audit_log FROM PUBLIC;

DROP TRIGGER IF EXISTS admin_activity_log_reject_update_delete ON public.admin_activity_log;
CREATE TRIGGER admin_activity_log_reject_update_delete
BEFORE UPDATE OR DELETE ON public.admin_activity_log
FOR EACH ROW
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS admin_activity_log_reject_truncate ON public.admin_activity_log;
CREATE TRIGGER admin_activity_log_reject_truncate
BEFORE TRUNCATE ON public.admin_activity_log
FOR EACH STATEMENT
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS scanner_audit_log_reject_update_delete ON public.scanner_audit_log;
CREATE TRIGGER scanner_audit_log_reject_update_delete
BEFORE UPDATE OR DELETE ON public.scanner_audit_log
FOR EACH ROW
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS scanner_audit_log_reject_truncate ON public.scanner_audit_log;
CREATE TRIGGER scanner_audit_log_reject_truncate
BEFORE TRUNCATE ON public.scanner_audit_log
FOR EACH STATEMENT
EXECUTE FUNCTION public.reject_security_audit_mutation();

-- The baseline routine previously deleted administrator audit evidence after
-- six months. Keep the function name for compatibility, but fail closed until a
-- governed archive-and-retention process is implemented.
CREATE OR REPLACE FUNCTION public.cleanup_admin_activity_log()
RETURNS void
LANGUAGE plpgsql
AS $$
BEGIN
    RAISE EXCEPTION 'admin_activity_log cleanup is disabled: archive evidence through the governed retention process'
        USING ERRCODE = '55000';
END;
$$;

COMMENT ON TABLE public.admin_activity_log IS
    'Append-only privileged administrator security audit evidence. Archive before any governed retention action.';

COMMENT ON TABLE public.scanner_audit_log IS
    'Append-only scanner security and event-entry audit evidence. Archive before any governed retention action.';
