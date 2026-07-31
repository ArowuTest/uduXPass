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

-- The active repository uses scanner_audit_logs (plural). Some older schema
-- snapshots contained a log_scanner_activity() function pointing at the
-- nonexistent singular scanner_audit_log table. Ensure the authoritative table
-- exists for upgraded databases and repair the function to use it.
CREATE TABLE IF NOT EXISTS public.scanner_audit_logs (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL PRIMARY KEY,
    scanner_id uuid NOT NULL REFERENCES public.scanner_users(id) ON DELETE CASCADE,
    session_id uuid REFERENCES public.scanner_sessions(id) ON DELETE SET NULL,
    action character varying(100) NOT NULL,
    resource_type character varying(50),
    resource_id uuid,
    details jsonb DEFAULT '{}'::jsonb,
    ip_address character varying(45),
    user_agent text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_scanner_audit_logs_scanner_id
    ON public.scanner_audit_logs (scanner_id);
CREATE INDEX IF NOT EXISTS idx_scanner_audit_logs_session_id
    ON public.scanner_audit_logs (session_id);
CREATE INDEX IF NOT EXISTS idx_scanner_audit_logs_action
    ON public.scanner_audit_logs (action);
CREATE INDEX IF NOT EXISTS idx_scanner_audit_logs_created_at
    ON public.scanner_audit_logs (created_at);

CREATE OR REPLACE FUNCTION public.log_scanner_activity(
    p_scanner_id uuid,
    p_action character varying,
    p_session_id uuid DEFAULT NULL::uuid,
    p_resource_type character varying DEFAULT NULL::character varying,
    p_resource_id uuid DEFAULT NULL::uuid,
    p_details jsonb DEFAULT NULL::jsonb,
    p_ip_address inet DEFAULT NULL::inet,
    p_user_agent text DEFAULT NULL::text
) RETURNS void
LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO public.scanner_audit_logs (
        scanner_id,
        session_id,
        action,
        resource_type,
        resource_id,
        details,
        ip_address,
        user_agent,
        created_at
    ) VALUES (
        p_scanner_id,
        p_session_id,
        p_action,
        p_resource_type,
        p_resource_id,
        COALESCE(p_details, '{}'::jsonb),
        CASE WHEN p_ip_address IS NULL THEN NULL ELSE p_ip_address::text END,
        p_user_agent,
        NOW()
    );
END;
$$;

-- Remove mutation rights inherited through PUBLIC. The production application
-- must also use a non-owner runtime role with explicit least-privilege grants;
-- table owners and superusers can alter or disable triggers by design.
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE public.admin_activity_log FROM PUBLIC;
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE public.scanner_audit_logs FROM PUBLIC;
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE public.scanner_login_history FROM PUBLIC;
REVOKE UPDATE, DELETE, TRUNCATE ON TABLE public.ticket_validations FROM PUBLIC;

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

DROP TRIGGER IF EXISTS scanner_audit_logs_reject_update_delete ON public.scanner_audit_logs;
CREATE TRIGGER scanner_audit_logs_reject_update_delete
BEFORE UPDATE OR DELETE ON public.scanner_audit_logs
FOR EACH ROW
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS scanner_audit_logs_reject_truncate ON public.scanner_audit_logs;
CREATE TRIGGER scanner_audit_logs_reject_truncate
BEFORE TRUNCATE ON public.scanner_audit_logs
FOR EACH STATEMENT
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS scanner_login_history_reject_update_delete ON public.scanner_login_history;
CREATE TRIGGER scanner_login_history_reject_update_delete
BEFORE UPDATE OR DELETE ON public.scanner_login_history
FOR EACH ROW
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS scanner_login_history_reject_truncate ON public.scanner_login_history;
CREATE TRIGGER scanner_login_history_reject_truncate
BEFORE TRUNCATE ON public.scanner_login_history
FOR EACH STATEMENT
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS ticket_validations_reject_update_delete ON public.ticket_validations;
CREATE TRIGGER ticket_validations_reject_update_delete
BEFORE UPDATE OR DELETE ON public.ticket_validations
FOR EACH ROW
EXECUTE FUNCTION public.reject_security_audit_mutation();

DROP TRIGGER IF EXISTS ticket_validations_reject_truncate ON public.ticket_validations;
CREATE TRIGGER ticket_validations_reject_truncate
BEFORE TRUNCATE ON public.ticket_validations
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

COMMENT ON TABLE public.scanner_audit_logs IS
    'Append-only scanner activity security audit evidence. Archive before any governed retention action.';

COMMENT ON TABLE public.scanner_login_history IS
    'Append-only scanner authentication evidence. Archive before any governed retention action.';

COMMENT ON TABLE public.ticket_validations IS
    'Append-only event-entry validation ledger. Archive before any governed retention action.';
