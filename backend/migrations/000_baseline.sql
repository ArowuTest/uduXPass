-- =============================================================================
-- 000_baseline.sql — canonical full schema (single source of truth).
--
-- Generated from the real application code path (all incremental migrations +
-- ensureSchema) so a FRESH database is provisioned in one deterministic step.
-- The migration runner applies this first; on an EXISTING database every object
-- already exists, so it errors with a duplicate/"already exists" code which the
-- runner treats as benign (marks applied and continues) — a safe no-op there.
--
-- pg_dump's session SET/search_path preamble is stripped (not needed; the dump is
-- schema-qualified) so it applies on PostgreSQL 16+ regardless of client version.
--
-- Regenerate after schema changes:
--   1. run the backend against an empty DB (applies migrations + ensureSchema)
--   2. pg_dump --schema-only --no-owner --no-privileges --exclude-table=schema_migrations
--   3. strip `^SET ` and `^SELECT pg_catalog.set_config` lines; replace body below
-- =============================================================================

--
-- PostgreSQL database dump
--

-- Dumped from database version 16.14 (Debian 16.14-1.pgdg13+1)
-- Dumped by pg_dump version 17.5


--
-- Name: btree_gin; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS btree_gin WITH SCHEMA public;


--
-- Name: EXTENSION btree_gin; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION btree_gin IS 'support for indexing common datatypes in GIN';


--
-- Name: uuid-ossp; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS "uuid-ossp" WITH SCHEMA public;


--
-- Name: EXTENSION "uuid-ossp"; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION "uuid-ossp" IS 'generate universally unique identifiers (UUIDs)';


--
-- Name: admin_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.admin_role AS ENUM (
    'super_admin',
    'admin',
    'event_manager',
    'support',
    'analyst'
);


--
-- Name: auth_provider; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.auth_provider AS ENUM (
    'email',
    'momo',
    'phone'
);


--
-- Name: event_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.event_status AS ENUM (
    'draft',
    'published',
    'on_sale',
    'sold_out',
    'cancelled',
    'completed'
);


--
-- Name: order_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.order_status AS ENUM (
    'pending',
    'paid',
    'expired',
    'cancelled',
    'refunded',
    'confirmed',
    'completed'
);


--
-- Name: otp_purpose; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.otp_purpose AS ENUM (
    'login',
    'registration',
    'password_reset'
);


--
-- Name: payment_method; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.payment_method AS ENUM (
    'momo',
    'paystack'
);


--
-- Name: payment_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.payment_status AS ENUM (
    'pending',
    'completed',
    'failed',
    'cancelled',
    'refunded'
);


--
-- Name: scanner_role; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.scanner_role AS ENUM (
    'scanner_operator',
    'lead_scanner',
    'scanner_supervisor'
);


--
-- Name: scanner_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.scanner_status AS ENUM (
    'active',
    'inactive',
    'locked',
    'suspended'
);


--
-- Name: ticket_status; Type: TYPE; Schema: public; Owner: -
--

CREATE TYPE public.ticket_status AS ENUM (
    'active',
    'redeemed',
    'voided'
);


--
-- Name: cleanup_admin_activity_log(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.cleanup_admin_activity_log() RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    DELETE FROM admin_activity_log
    WHERE created_at < NOW() - INTERVAL '6 months';
END;
$$;


--
-- Name: cleanup_admin_login_history(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.cleanup_admin_login_history() RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    DELETE FROM admin_login_history
    WHERE id NOT IN (
        SELECT id FROM (
            SELECT id, ROW_NUMBER() OVER (PARTITION BY admin_id ORDER BY login_at DESC) as rn
            FROM admin_login_history
        ) ranked
        WHERE rn <= 1000
    );
END;
$$;


--
-- Name: cleanup_expired_data(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.cleanup_expired_data() RETURNS integer
    LANGUAGE plpgsql
    AS $$
DECLARE
    expired_count INTEGER := 0;
BEGIN
    -- Clean up expired inventory holds
    DELETE FROM inventory_holds WHERE expires_at <= NOW();
    GET DIAGNOSTICS expired_count = ROW_COUNT;
    
    -- Clean up expired OTP tokens
    DELETE FROM otp_tokens WHERE expires_at <= NOW();
    
    -- Mark expired orders
    UPDATE orders 
    SET status = 'expired', updated_at = NOW()
    WHERE status = 'pending' AND expires_at <= NOW();
    
    RETURN expired_count;
END;
$$;


--
-- Name: create_default_super_admin(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.create_default_super_admin() RETURNS void
    LANGUAGE plpgsql
    AS $_$
DECLARE
    super_admin_permissions JSONB;
BEGIN
    -- Define super admin permissions
    super_admin_permissions := '[
        "system_settings",
        "user_management", 
        "admin_management",
        "event_create",
        "event_edit",
        "event_delete",
        "event_publish",
        "organizer_create",
        "organizer_edit",
        "organizer_delete",
        "organizer_approve",
        "order_view",
        "order_edit",
        "order_refund",
        "order_cancel",
        "payment_view",
        "payment_process",
        "payment_refund",
        "support_tickets",
        "customer_view",
        "customer_edit",
        "analytics_view",
        "reports_generate",
        "reports_export",
        "scanner_manage",
        "scanner_view"
    ]'::JSONB;
    
    -- Insert super admin if not exists
    INSERT INTO admin_users (
        email,
        password_hash,
        first_name,
        last_name,
        role,
        permissions,
        is_active,
        must_change_password,
        created_at,
        updated_at
    ) VALUES (
        'admin@uduxpass.com',
        '$argon2id$v=19$m=65536,t=3,p=4$YWJjZGVmZ2hpams$+DhQmGspZct+3jqQMz+QOQ',  -- Password: Admin123!
        'Super',
        'Administrator',
        'super_admin',
        super_admin_permissions,
        true,
        true,  -- Must change password on first login
        NOW(),
        NOW()
    ) ON CONFLICT (email) DO NOTHING;
    
    -- Create additional test admin accounts
    INSERT INTO admin_users (
        email,
        password_hash,
        first_name,
        last_name,
        role,
        permissions,
        is_active,
        must_change_password,
        created_at,
        updated_at
    ) VALUES 
    (
        'eventmanager@uduxpass.com',
        '$argon2id$v=19$m=65536,t=3,p=4$YWJjZGVmZ2hpams$+DhQmGspZct+3jqQMz+QOQ',  -- Password: Admin123!
        'Event',
        'Manager',
        'event_manager',
        '["event_create", "event_edit", "event_publish", "organizer_edit", "order_view", "order_edit", "analytics_view", "reports_generate", "scanner_view"]'::JSONB,
        true,
        true,
        NOW(),
        NOW()
    ),
    (
        'support@uduxpass.com',
        '$argon2id$v=19$m=65536,t=3,p=4$YWJjZGVmZ2hpams$+DhQmGspZct+3jqQMz+QOQ',  -- Password: Admin123!
        'Support',
        'Agent',
        'support',
        '["support_tickets", "customer_view", "customer_edit", "order_view", "order_refund", "analytics_view"]'::JSONB,
        true,
        true,
        NOW(),
        NOW()
    ),
    (
        'analyst@uduxpass.com',
        '$argon2id$v=19$m=65536,t=3,p=4$YWJjZGVmZ2hpams$+DhQmGspZct+3jqQMz+QOQ',  -- Password: Admin123!
        'Data',
        'Analyst',
        'analyst',
        '["analytics_view", "reports_generate", "reports_export", "order_view", "customer_view", "scanner_view"]'::JSONB,
        true,
        true,
        NOW(),
        NOW()
    )
    ON CONFLICT (email) DO NOTHING;
END;
$_$;


--
-- Name: end_scanner_session(uuid); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.end_scanner_session(p_session_id uuid) RETURNS void
    LANGUAGE plpgsql
    AS $$
DECLARE
    scanner_id UUID;
BEGIN
    -- Get scanner_id and update session
    UPDATE scanner_sessions 
    SET 
        end_time = NOW(),
        is_active = false
    WHERE id = p_session_id AND is_active = true
    RETURNING scanner_id INTO scanner_id;
    
    -- Log the activity if session was found
    IF scanner_id IS NOT NULL THEN
        PERFORM log_scanner_activity(
            scanner_id,
            'session_end',
            p_session_id,
            'scanner_session',
            p_session_id
        );
    END IF;
END;
$$;


--
-- Name: get_default_scanner_permissions(public.scanner_role); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.get_default_scanner_permissions(p_role public.scanner_role) RETURNS jsonb
    LANGUAGE plpgsql
    AS $$
BEGIN
    CASE p_role
        WHEN 'scanner_operator' THEN
            RETURN '["scan_tickets", "manual_entry"]'::JSONB;
        WHEN 'lead_scanner' THEN
            RETURN '["scan_tickets", "manual_entry", "bulk_scan", "view_reports"]'::JSONB;
        WHEN 'scanner_supervisor' THEN
            RETURN '["scan_tickets", "manual_entry", "emergency_override", "bulk_scan", "view_reports", "manage_settings"]'::JSONB;
        ELSE
            RETURN '["scan_tickets"]'::JSONB;
    END CASE;
END;
$$;


--
-- Name: get_scanner_assigned_events(uuid); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.get_scanner_assigned_events(p_scanner_id uuid) RETURNS TABLE(event_id uuid, event_name character varying, event_date timestamp with time zone, venue_name character varying, venue_city character varying, status public.event_status, assigned_at timestamp with time zone)
    LANGUAGE plpgsql
    AS $$
BEGIN
    RETURN QUERY
    SELECT 
        e.id,
        e.name,
        e.event_date,
        e.venue_name,
        e.venue_city,
        e.status,
        sea.assigned_at
    FROM scanner_event_assignments sea
    JOIN events e ON sea.event_id = e.id
    WHERE sea.scanner_id = p_scanner_id 
    AND sea.is_active = true
    AND e.is_active = true
    ORDER BY e.event_date ASC;
END;
$$;


--
-- Name: get_ticket_tier_availability(uuid); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.get_ticket_tier_availability(tier_id uuid) RETURNS TABLE(available_quantity integer, total_sold integer, total_held integer)
    LANGUAGE plpgsql
    AS $$
BEGIN
    RETURN QUERY
    WITH tier_info AS (
        SELECT quota FROM ticket_tiers WHERE id = tier_id
    ),
    sold_count AS (
        SELECT COALESCE(SUM(ol.quantity), 0)::INTEGER as sold
        FROM order_lines ol
        JOIN orders o ON ol.order_id = o.id
        WHERE ol.ticket_tier_id = tier_id 
        AND o.status = 'paid'
    ),
    held_count AS (
        SELECT COALESCE(SUM(quantity), 0)::INTEGER as held
        FROM inventory_holds
        WHERE ticket_tier_id = tier_id 
        AND expires_at > NOW()
    )
    SELECT 
        CASE 
            WHEN ti.quota IS NULL THEN 999999
            ELSE GREATEST(0, ti.quota - sc.sold - hc.held)
        END as available_quantity,
        sc.sold as total_sold,
        hc.held as total_held
    FROM tier_info ti, sold_count sc, held_count hc;
END;
$$;


--
-- Name: log_admin_activity(uuid, character varying, character varying, uuid, jsonb, inet, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.log_admin_activity(p_admin_id uuid, p_action character varying, p_resource_type character varying DEFAULT NULL::character varying, p_resource_id uuid DEFAULT NULL::uuid, p_details jsonb DEFAULT NULL::jsonb, p_ip_address inet DEFAULT NULL::inet, p_user_agent text DEFAULT NULL::text) RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO admin_activity_log (
        admin_id,
        action,
        resource_type,
        resource_id,
        details,
        ip_address,
        user_agent,
        created_at
    ) VALUES (
        p_admin_id,
        p_action,
        p_resource_type,
        p_resource_id,
        p_details,
        p_ip_address,
        p_user_agent,
        NOW()
    );
END;
$$;


--
-- Name: log_scanner_activity(uuid, character varying, uuid, character varying, uuid, jsonb, inet, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.log_scanner_activity(p_scanner_id uuid, p_action character varying, p_session_id uuid DEFAULT NULL::uuid, p_resource_type character varying DEFAULT NULL::character varying, p_resource_id uuid DEFAULT NULL::uuid, p_details jsonb DEFAULT NULL::jsonb, p_ip_address inet DEFAULT NULL::inet, p_user_agent text DEFAULT NULL::text) RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO scanner_audit_log (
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
        COALESCE(p_details, '{}'::JSONB),
        p_ip_address,
        p_user_agent,
        NOW()
    );
END;
$$;


--
-- Name: record_admin_login(uuid, inet, text, boolean); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.record_admin_login(p_admin_id uuid, p_ip_address inet DEFAULT NULL::inet, p_user_agent text DEFAULT NULL::text, p_success boolean DEFAULT true) RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO admin_login_history (
        admin_id,
        ip_address,
        user_agent,
        success,
        login_at
    ) VALUES (
        p_admin_id,
        p_ip_address,
        p_user_agent,
        p_success,
        NOW()
    );
    
    -- Update last_login if successful
    IF p_success THEN
        UPDATE admin_users 
        SET 
            last_login = NOW(),
            login_attempts = 0,
            locked_until = NULL,
            updated_at = NOW()
        WHERE id = p_admin_id;
    ELSE
        -- Increment login attempts and potentially lock account
        UPDATE admin_users 
        SET 
            login_attempts = login_attempts + 1,
            locked_until = CASE 
                WHEN login_attempts + 1 >= 5 THEN NOW() + INTERVAL '30 minutes'
                ELSE locked_until
            END,
            updated_at = NOW()
        WHERE id = p_admin_id;
    END IF;
END;
$$;


--
-- Name: record_scanner_login(uuid, inet, text, boolean); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.record_scanner_login(p_scanner_id uuid, p_ip_address inet DEFAULT NULL::inet, p_user_agent text DEFAULT NULL::text, p_success boolean DEFAULT true) RETURNS void
    LANGUAGE plpgsql
    AS $$
BEGIN
    INSERT INTO scanner_login_history (
        scanner_id,
        ip_address,
        user_agent,
        success,
        login_at
    ) VALUES (
        p_scanner_id,
        p_ip_address,
        p_user_agent,
        p_success,
        NOW()
    );
    
    -- Update last_login if successful
    IF p_success THEN
        UPDATE scanner_users 
        SET 
            last_login = NOW(),
            login_attempts = 0,
            locked_until = NULL,
            updated_at = NOW()
        WHERE id = p_scanner_id;
    ELSE
        -- Increment login attempts and potentially lock account
        UPDATE scanner_users 
        SET 
            login_attempts = login_attempts + 1,
            locked_until = CASE 
                WHEN login_attempts + 1 >= 5 THEN NOW() + INTERVAL '30 minutes'
                ELSE locked_until
            END,
            updated_at = NOW()
        WHERE id = p_scanner_id;
    END IF;
END;
$$;


--
-- Name: start_scanner_session(uuid, uuid); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.start_scanner_session(p_scanner_id uuid, p_event_id uuid) RETURNS uuid
    LANGUAGE plpgsql
    AS $$
DECLARE
    session_id UUID;
BEGIN
    -- End any active sessions for this scanner
    UPDATE scanner_sessions 
    SET 
        end_time = NOW(),
        is_active = false
    WHERE scanner_id = p_scanner_id AND is_active = true;
    
    -- Create new session
    INSERT INTO scanner_sessions (
        scanner_id,
        event_id,
        start_time,
        is_active
    ) VALUES (
        p_scanner_id,
        p_event_id,
        NOW(),
        true
    ) RETURNING id INTO session_id;
    
    -- Log the activity
    PERFORM log_scanner_activity(
        p_scanner_id,
        'session_start',
        session_id,
        'scanner_session',
        session_id,
        jsonb_build_object('event_id', p_event_id)
    );
    
    RETURN session_id;
END;
$$;


--
-- Name: update_admin_users_updated_at(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.update_admin_users_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$;


--
-- Name: update_updated_at_column(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.update_updated_at_column() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$;


--
-- Name: validate_and_record_ticket(uuid, uuid, uuid, character varying, text); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.validate_and_record_ticket(p_ticket_id uuid, p_scanner_id uuid, p_session_id uuid, p_validation_result character varying, p_notes text DEFAULT NULL::text) RETURNS boolean
    LANGUAGE plpgsql
    AS $$
DECLARE
    ticket_exists BOOLEAN := false;
    already_validated BOOLEAN := false;
    ticket_price DECIMAL(10, 2) := 0;
BEGIN
    -- Check if ticket exists and get price
    SELECT 
        EXISTS(SELECT 1 FROM tickets WHERE id = p_ticket_id AND status = 'active'),
        COALESCE(tt.price, 0)
    INTO ticket_exists, ticket_price
    FROM tickets t
    JOIN order_lines ol ON t.order_line_id = ol.id
    JOIN ticket_tiers tt ON ol.ticket_tier_id = tt.id
    WHERE t.id = p_ticket_id;
    
    -- Check if already validated
    SELECT EXISTS(SELECT 1 FROM ticket_validations WHERE ticket_id = p_ticket_id)
    INTO already_validated;
    
    -- If ticket doesn't exist or already validated, return false
    IF NOT ticket_exists OR already_validated THEN
        RETURN false;
    END IF;
    
    -- Record the validation
    INSERT INTO ticket_validations (
        ticket_id,
        scanner_id,
        session_id,
        validation_result,
        notes
    ) VALUES (
        p_ticket_id,
        p_scanner_id,
        p_session_id,
        p_validation_result,
        p_notes
    );
    
    -- Update ticket status if valid
    IF p_validation_result = 'valid' THEN
        UPDATE tickets 
        SET 
            status = 'redeemed',
            redeemed_at = NOW(),
            updated_at = NOW()
        WHERE id = p_ticket_id;
    END IF;
    
    -- Update session statistics
    UPDATE scanner_sessions
    SET 
        scans_count = scans_count + 1,
        valid_scans = CASE WHEN p_validation_result = 'valid' THEN valid_scans + 1 ELSE valid_scans END,
        invalid_scans = CASE WHEN p_validation_result = 'invalid' THEN invalid_scans + 1 ELSE invalid_scans END,
        total_revenue = CASE WHEN p_validation_result = 'valid' THEN total_revenue + ticket_price ELSE total_revenue END
    WHERE id = p_session_id;
    
    -- Log the activity
    PERFORM log_scanner_activity(
        p_scanner_id,
        'ticket_validation',
        p_session_id,
        'ticket',
        p_ticket_id,
        jsonb_build_object(
            'validation_result', p_validation_result,
            'ticket_price', ticket_price,
            'notes', p_notes
        )
    );
    
    RETURN true;
END;
$$;




--
-- Name: admin_activity_log; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.admin_activity_log (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    admin_id uuid NOT NULL,
    action character varying(100) NOT NULL,
    resource_type character varying(50),
    resource_id uuid,
    details jsonb,
    ip_address inet,
    user_agent text,
    created_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: TABLE admin_activity_log; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.admin_activity_log IS 'Activity log for admin actions and changes';


--
-- Name: admin_login_history; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.admin_login_history (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    admin_id uuid NOT NULL,
    ip_address inet,
    user_agent text,
    success boolean NOT NULL,
    login_at timestamp with time zone DEFAULT now() NOT NULL,
    logout_at timestamp with time zone
);


--
-- Name: TABLE admin_login_history; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.admin_login_history IS 'Login history tracking for admin users';


--
-- Name: admin_users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.admin_users (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    email character varying(255) NOT NULL,
    password_hash character varying(255) NOT NULL,
    first_name character varying(100) NOT NULL,
    last_name character varying(100) NOT NULL,
    role public.admin_role DEFAULT 'admin'::public.admin_role NOT NULL,
    permissions jsonb DEFAULT '[]'::jsonb NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    last_login timestamp with time zone,
    login_attempts integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    must_change_password boolean DEFAULT true NOT NULL,
    two_factor_enabled boolean DEFAULT false NOT NULL,
    two_factor_secret character varying(255),
    created_by uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_admin_users_email_format CHECK (((email)::text ~* '^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$'::text)),
    CONSTRAINT chk_admin_users_login_attempts CHECK (((login_attempts >= 0) AND (login_attempts <= 10))),
    CONSTRAINT chk_admin_users_names_not_empty CHECK (((length(TRIM(BOTH FROM first_name)) > 0) AND (length(TRIM(BOTH FROM last_name)) > 0)))
);


--
-- Name: TABLE admin_users; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.admin_users IS 'Administrative users with role-based access control';


--
-- Name: COLUMN admin_users.permissions; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.admin_users.permissions IS 'JSON array of specific permissions for this admin user';


--
-- Name: COLUMN admin_users.locked_until; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.admin_users.locked_until IS 'Account lock expiration timestamp after failed login attempts';


--
-- Name: COLUMN admin_users.must_change_password; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.admin_users.must_change_password IS 'Forces password change on next login';


--
-- Name: COLUMN admin_users.two_factor_enabled; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.admin_users.two_factor_enabled IS 'Whether two-factor authentication is enabled';


--
-- Name: COLUMN admin_users.two_factor_secret; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.admin_users.two_factor_secret IS 'TOTP secret for two-factor authentication';


--
-- Name: categories; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.categories (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    name character varying(100) NOT NULL,
    slug character varying(100) NOT NULL,
    description text,
    icon character varying(50),
    color character varying(20),
    is_active boolean DEFAULT true,
    display_order integer DEFAULT 0,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP
);


--
-- Name: events; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.events (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    organizer_id uuid NOT NULL,
    tour_id uuid,
    name character varying(255) NOT NULL,
    slug character varying(100) NOT NULL,
    description text,
    event_date timestamp with time zone NOT NULL,
    doors_open timestamp with time zone,
    venue_name character varying(255) NOT NULL,
    venue_address text NOT NULL,
    venue_city character varying(100) NOT NULL,
    venue_state character varying(100),
    venue_country character varying(100) DEFAULT 'Nigeria'::character varying NOT NULL,
    venue_capacity integer,
    venue_latitude numeric(10,8),
    venue_longitude numeric(11,8),
    event_image_url character varying(500),
    status public.event_status DEFAULT 'draft'::public.event_status NOT NULL,
    sale_start timestamp with time zone,
    sale_end timestamp with time zone,
    is_active boolean DEFAULT true NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    category_id uuid,
    enable_momo boolean DEFAULT true NOT NULL,
    enable_paystack boolean DEFAULT true NOT NULL,
    thumbnail_url character varying(500),
    promo_video_url character varying(500),
    gallery_images jsonb DEFAULT '[]'::jsonb NOT NULL
);


--
-- Name: COLUMN events.event_image_url; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.event_image_url IS 'Hero/banner image URL (full resolution, 1200x630 recommended)';


--
-- Name: COLUMN events.category_id; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.category_id IS 'Foreign key reference to categories table';


--
-- Name: COLUMN events.enable_momo; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.enable_momo IS 'Whether MoMo PSB payment is enabled for this event';


--
-- Name: COLUMN events.enable_paystack; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.enable_paystack IS 'Whether Paystack payment is enabled for this event';


--
-- Name: COLUMN events.thumbnail_url; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.thumbnail_url IS 'Card thumbnail URL (400x250 recommended). Falls back to event_image_url if null.';


--
-- Name: COLUMN events.promo_video_url; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.promo_video_url IS 'Promotional video URL. Supports YouTube, Vimeo embed URLs or direct MP4 CDN links.';


--
-- Name: COLUMN events.gallery_images; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.events.gallery_images IS 'JSON array of up to 8 additional image URLs for the event gallery. Example: ["https://cdn.../img1.jpg", "https://cdn.../img2.jpg"]';


--
-- Name: inventory_holds; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.inventory_holds (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    ticket_tier_id uuid NOT NULL,
    quantity integer NOT NULL,
    session_id character varying(255),
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    order_id uuid,
    status character varying(20) DEFAULT 'active'::character varying NOT NULL,
    CONSTRAINT inventory_holds_quantity_check CHECK ((quantity > 0))
);


--
-- Name: COLUMN inventory_holds.session_id; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.inventory_holds.session_id IS 'Session ID for temporary holds before order creation (nullable)';


--
-- Name: COLUMN inventory_holds.order_id; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.inventory_holds.order_id IS 'References the order that created this inventory hold';


--
-- Name: order_lines; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.order_lines (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    order_id uuid NOT NULL,
    ticket_tier_id uuid NOT NULL,
    quantity integer NOT NULL,
    unit_price numeric(10,2) NOT NULL,
    total_price numeric(10,2) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    subtotal numeric(10,2) DEFAULT 0 NOT NULL,
    fees numeric(10,2) DEFAULT 0 NOT NULL,
    taxes numeric(10,2) DEFAULT 0 NOT NULL,
    discount_amount numeric(10,2) DEFAULT 0 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT order_lines_price_check CHECK (((unit_price >= (0)::numeric) AND (total_price >= (0)::numeric))),
    CONSTRAINT order_lines_quantity_check CHECK ((quantity > 0))
);


--
-- Name: orders; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.orders (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    code character varying(16) NOT NULL,
    event_id uuid NOT NULL,
    user_id uuid,
    email character varying(255) NOT NULL,
    phone character varying(20),
    first_name character varying(100),
    last_name character varying(100),
    status public.order_status DEFAULT 'pending'::public.order_status NOT NULL,
    total_amount numeric(10,2) DEFAULT 0 NOT NULL,
    currency character varying(3) DEFAULT 'NGN'::character varying NOT NULL,
    payment_method public.payment_method,
    expires_at timestamp with time zone NOT NULL,
    secret character varying(128) NOT NULL,
    locale character varying(10) DEFAULT 'en'::character varying NOT NULL,
    comment text,
    meta_info jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    booking_fee numeric(10,2) DEFAULT 0 NOT NULL,
    customer_email character varying(255),
    customer_phone character varying(20),
    customer_first_name character varying(100),
    customer_last_name character varying(100),
    payment_id character varying(255),
    payment_reference character varying(255),
    paid_at timestamp with time zone,
    notes text,
    confirmed_at timestamp with time zone,
    cancelled_at timestamp with time zone,
    is_active boolean DEFAULT true NOT NULL
);


--
-- Name: organizers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.organizers (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    name character varying(255) NOT NULL,
    slug character varying(100) NOT NULL,
    email character varying(255) NOT NULL,
    phone character varying(20),
    website_url character varying(500),
    logo_url character varying(500),
    description text,
    address text,
    city character varying(100),
    state character varying(100),
    country character varying(100) DEFAULT 'Nigeria'::character varying NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    website character varying(500),
    banner_url text,
    postal_code character varying(20),
    timezone character varying(100) DEFAULT 'Africa/Lagos'::character varying,
    currency character varying(3) DEFAULT 'NGN'::character varying,
    is_verified boolean DEFAULT false
);


--
-- Name: TABLE organizers; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.organizers IS 'Stores information about event organizers who can create and manage events';


--
-- Name: COLUMN organizers.slug; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.organizers.slug IS 'URL-friendly unique identifier for the organizer';


--
-- Name: COLUMN organizers.settings; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.organizers.settings IS 'JSON object storing organizer-specific settings and preferences';


--
-- Name: COLUMN organizers.is_verified; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.organizers.is_verified IS 'Indicates if the organizer has been verified by platform administrators';


--
-- Name: otp_tokens; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.otp_tokens (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    phone character varying(20) NOT NULL,
    token character varying(6) DEFAULT ''::character varying,
    purpose public.otp_purpose NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    used_at timestamp with time zone,
    attempts integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    code character varying(10),
    email character varying(255),
    status character varying(20) DEFAULT 'pending'::character varying NOT NULL,
    attempt_count integer DEFAULT 0 NOT NULL,
    max_attempts integer DEFAULT 5 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    ip_address character varying(64),
    user_agent text,
    CONSTRAINT otp_tokens_attempts_check CHECK (((attempts >= 0) AND (attempts <= 10)))
);


--
-- Name: payments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.payments (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    order_id uuid NOT NULL,
    provider public.payment_method NOT NULL,
    provider_transaction_id character varying(255),
    amount numeric(10,2) NOT NULL,
    currency character varying(3) DEFAULT 'NGN'::character varying NOT NULL,
    status public.payment_status DEFAULT 'pending'::public.payment_status NOT NULL,
    provider_response jsonb DEFAULT '{}'::jsonb NOT NULL,
    webhook_received_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: tours; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.tours (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    organizer_id uuid NOT NULL,
    name character varying(255) NOT NULL,
    slug character varying(100) NOT NULL,
    artist_name character varying(255) NOT NULL,
    description text,
    tour_image_url character varying(500),
    start_date date,
    end_date date,
    is_active boolean DEFAULT true NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL
);


--
-- Name: public_events; Type: VIEW; Schema: public; Owner: -
--

CREATE VIEW public.public_events AS
 SELECT e.id,
    e.name,
    e.slug,
    e.description,
    e.event_date,
    e.doors_open,
    e.venue_name,
    e.venue_address,
    e.venue_city,
    e.venue_state,
    e.venue_country,
    e.venue_capacity,
    e.venue_latitude,
    e.venue_longitude,
    e.event_image_url,
    e.status,
    e.sale_start,
    e.sale_end,
    e.created_at,
    o.name AS organizer_name,
    o.slug AS organizer_slug,
    t.name AS tour_name,
    t.artist_name
   FROM ((public.events e
     JOIN public.organizers o ON ((e.organizer_id = o.id)))
     LEFT JOIN public.tours t ON ((e.tour_id = t.id)))
  WHERE ((e.status = ANY (ARRAY['published'::public.event_status, 'on_sale'::public.event_status])) AND (e.is_active = true) AND (o.is_active = true));


--
-- Name: scanner_event_assignments; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scanner_event_assignments (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    scanner_id uuid NOT NULL,
    event_id uuid NOT NULL,
    assigned_by uuid NOT NULL,
    assigned_at timestamp with time zone DEFAULT now() NOT NULL,
    is_active boolean DEFAULT true NOT NULL
);


--
-- Name: TABLE scanner_event_assignments; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.scanner_event_assignments IS 'Assignment of scanners to specific events';


--
-- Name: scanner_login_history; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scanner_login_history (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    scanner_id uuid NOT NULL,
    ip_address inet,
    user_agent text,
    success boolean NOT NULL,
    login_at timestamp with time zone DEFAULT now() NOT NULL,
    logout_at timestamp with time zone
);


--
-- Name: TABLE scanner_login_history; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.scanner_login_history IS 'Login history for scanner users';


--
-- Name: scanner_sessions; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scanner_sessions (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    scanner_id uuid NOT NULL,
    event_id uuid NOT NULL,
    start_time timestamp with time zone DEFAULT now() NOT NULL,
    end_time timestamp with time zone,
    scans_count integer DEFAULT 0 NOT NULL,
    valid_scans integer DEFAULT 0 NOT NULL,
    invalid_scans integer DEFAULT 0 NOT NULL,
    total_revenue numeric(10,2) DEFAULT 0 NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    notes text
);


--
-- Name: TABLE scanner_sessions; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.scanner_sessions IS 'Active scanning sessions for tracking performance';


--
-- Name: scanner_users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.scanner_users (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    username character varying(50) NOT NULL,
    password_hash character varying(255) NOT NULL,
    name character varying(100) NOT NULL,
    email character varying(255) NOT NULL,
    role public.scanner_role DEFAULT 'scanner_operator'::public.scanner_role NOT NULL,
    permissions jsonb DEFAULT '[]'::jsonb NOT NULL,
    status public.scanner_status DEFAULT 'active'::public.scanner_status NOT NULL,
    last_login timestamp with time zone,
    login_attempts integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    must_change_password boolean DEFAULT true NOT NULL,
    created_by uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT chk_scanner_users_email_format CHECK (((email)::text ~* '^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$'::text)),
    CONSTRAINT chk_scanner_users_login_attempts CHECK (((login_attempts >= 0) AND (login_attempts <= 10))),
    CONSTRAINT chk_scanner_users_name_not_empty CHECK ((length(TRIM(BOTH FROM name)) > 0)),
    CONSTRAINT chk_scanner_users_username_length CHECK (((length(TRIM(BOTH FROM username)) >= 3) AND (length(TRIM(BOTH FROM username)) <= 50)))
);


--
-- Name: TABLE scanner_users; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.scanner_users IS 'Scanner operators with role-based access control';


--
-- Name: system_settings; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.system_settings (
    key character varying(255) NOT NULL,
    value text DEFAULT ''::text NOT NULL,
    description text,
    updated_at timestamp with time zone DEFAULT now()
);


--
-- Name: ticket_tiers; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ticket_tiers (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    event_id uuid NOT NULL,
    name character varying(255) NOT NULL,
    description text,
    price numeric(10,2) DEFAULT 0 NOT NULL,
    currency character varying(3) DEFAULT 'NGN'::character varying NOT NULL,
    quota integer,
    max_per_order integer DEFAULT 10 NOT NULL,
    min_per_order integer DEFAULT 1 NOT NULL,
    sale_start timestamp with time zone,
    sale_end timestamp with time zone,
    "position" integer DEFAULT 0 NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    image_url character varying(500),
    sold integer DEFAULT 0 NOT NULL,
    held_count integer DEFAULT 0 NOT NULL,
    is_on_sale boolean DEFAULT true NOT NULL,
    meta_info jsonb DEFAULT '{}'::jsonb NOT NULL,
    CONSTRAINT ticket_tiers_order_limits_check CHECK (((min_per_order <= max_per_order) AND (min_per_order > 0))),
    CONSTRAINT ticket_tiers_quota_check CHECK (((quota IS NULL) OR (quota > 0)))
);


--
-- Name: COLUMN ticket_tiers.image_url; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.ticket_tiers.image_url IS 'Ticket tier artwork URL. Displayed on the checkout page and on the digital ticket PDF.';


--
-- Name: ticket_validations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.ticket_validations (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    ticket_id uuid,
    scanner_id uuid NOT NULL,
    session_id uuid NOT NULL,
    validation_result character varying(20) NOT NULL,
    validation_timestamp timestamp with time zone DEFAULT now() NOT NULL,
    notes text,
    device_info jsonb DEFAULT '{}'::jsonb,
    is_offline boolean DEFAULT false NOT NULL,
    client_validation_id character varying(64),
    created_at timestamp without time zone DEFAULT CURRENT_TIMESTAMP,
    updated_at timestamp without time zone DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT ticket_validations_validation_result_check CHECK (((validation_result)::text = ANY ((ARRAY['valid'::character varying, 'invalid'::character varying, 'duplicate'::character varying, 'emergency_override'::character varying, 'already_redeemed'::character varying, 'not_found'::character varying, 'invalid_signature'::character varying, 'malformed_claims'::character varying, 'wrong_event'::character varying, 'voided'::character varying, 'invalid_status'::character varying, 'expired'::character varying])::text[])))
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_ticket_validations_client_id
    ON public.ticket_validations (client_validation_id)
    WHERE client_validation_id IS NOT NULL;


--
-- Name: TABLE ticket_validations; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON TABLE public.ticket_validations IS 'Enterprise-grade ticket validation tracking with full audit trail';


--
-- Name: COLUMN ticket_validations.scanner_id; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.ticket_validations.scanner_id IS 'ID of the scanner who validated the ticket';


--
-- Name: COLUMN ticket_validations.session_id; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.ticket_validations.session_id IS 'ID of the scanning session';


--
-- Name: COLUMN ticket_validations.validation_result; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.ticket_validations.validation_result IS 'Result of validation: valid, invalid, expired, used, etc.';


--
-- Name: COLUMN ticket_validations.notes; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.ticket_validations.notes IS 'Additional notes about the validation';


--
-- Name: COLUMN ticket_validations.device_info; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.ticket_validations.device_info IS 'JSON object containing device information';


--
-- Name: tickets; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.tickets (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    order_line_id uuid NOT NULL,
    serial_number character varying(50) NOT NULL,
    qr_code_data text NOT NULL,
    status public.ticket_status DEFAULT 'active'::public.ticket_status NOT NULL,
    redeemed_at timestamp with time zone,
    redeemed_by character varying(255),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    qr_code_image_url text,
    order_id uuid,
    ticket_tier_id uuid,
    code character varying(50),
    qr_code text,
    attendee_name character varying(255),
    attendee_email character varying(255),
    attendee_phone character varying(50),
    meta_info jsonb
);


--
-- Name: COLUMN tickets.qr_code_image_url; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.tickets.qr_code_image_url IS 'URL to pre-generated QR code image (optional, falls back to client-side generation)';


--
-- Name: users; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.users (
    id uuid DEFAULT public.uuid_generate_v4() NOT NULL,
    email character varying(255),
    phone character varying(20),
    password_hash character varying(255),
    first_name character varying(100),
    last_name character varying(100),
    auth_provider public.auth_provider NOT NULL,
    momo_id character varying(100),
    email_verified boolean DEFAULT false NOT NULL,
    phone_verified boolean DEFAULT false NOT NULL,
    is_active boolean DEFAULT true NOT NULL,
    last_login timestamp with time zone,
    settings jsonb DEFAULT '{}'::jsonb NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    failed_login_attempts integer DEFAULT 0 NOT NULL,
    locked_until timestamp with time zone,
    last_login_at timestamp with time zone,
    last_login_ip character varying(45),
    CONSTRAINT users_auth_provider_check CHECK ((((auth_provider = 'email'::public.auth_provider) AND (email IS NOT NULL) AND (password_hash IS NOT NULL)) OR ((auth_provider = 'momo'::public.auth_provider) AND (phone IS NOT NULL) AND (momo_id IS NOT NULL)) OR ((auth_provider = 'phone'::public.auth_provider) AND (phone IS NOT NULL))))
);


--
-- Name: admin_activity_log admin_activity_log_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_activity_log
    ADD CONSTRAINT admin_activity_log_pkey PRIMARY KEY (id);


--
-- Name: admin_login_history admin_login_history_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_login_history
    ADD CONSTRAINT admin_login_history_pkey PRIMARY KEY (id);


--
-- Name: admin_users admin_users_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_users
    ADD CONSTRAINT admin_users_email_key UNIQUE (email);


--
-- Name: admin_users admin_users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_users
    ADD CONSTRAINT admin_users_pkey PRIMARY KEY (id);


--
-- Name: categories categories_name_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.categories
    ADD CONSTRAINT categories_name_key UNIQUE (name);


--
-- Name: categories categories_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.categories
    ADD CONSTRAINT categories_pkey PRIMARY KEY (id);


--
-- Name: categories categories_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.categories
    ADD CONSTRAINT categories_slug_key UNIQUE (slug);


--
-- Name: events events_organizer_id_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_organizer_id_slug_key UNIQUE (organizer_id, slug);


--
-- Name: events events_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_pkey PRIMARY KEY (id);


--
-- Name: inventory_holds inventory_holds_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inventory_holds
    ADD CONSTRAINT inventory_holds_pkey PRIMARY KEY (id);


--
-- Name: order_lines order_lines_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.order_lines
    ADD CONSTRAINT order_lines_pkey PRIMARY KEY (id);


--
-- Name: orders orders_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT orders_code_key UNIQUE (code);


--
-- Name: orders orders_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT orders_pkey PRIMARY KEY (id);


--
-- Name: organizers organizers_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organizers
    ADD CONSTRAINT organizers_email_key UNIQUE (email);


--
-- Name: organizers organizers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organizers
    ADD CONSTRAINT organizers_pkey PRIMARY KEY (id);


--
-- Name: organizers organizers_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.organizers
    ADD CONSTRAINT organizers_slug_key UNIQUE (slug);


--
-- Name: otp_tokens otp_tokens_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.otp_tokens
    ADD CONSTRAINT otp_tokens_pkey PRIMARY KEY (id);


--
-- Name: payments payments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payments
    ADD CONSTRAINT payments_pkey PRIMARY KEY (id);


--
-- Name: scanner_event_assignments scanner_event_assignments_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_event_assignments
    ADD CONSTRAINT scanner_event_assignments_pkey PRIMARY KEY (id);


--
-- Name: scanner_event_assignments scanner_event_assignments_scanner_id_event_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_event_assignments
    ADD CONSTRAINT scanner_event_assignments_scanner_id_event_id_key UNIQUE (scanner_id, event_id);


--
-- Name: scanner_login_history scanner_login_history_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_login_history
    ADD CONSTRAINT scanner_login_history_pkey PRIMARY KEY (id);


--
-- Name: scanner_sessions scanner_sessions_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_sessions
    ADD CONSTRAINT scanner_sessions_pkey PRIMARY KEY (id);


--
-- Name: scanner_users scanner_users_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_users
    ADD CONSTRAINT scanner_users_email_key UNIQUE (email);


--
-- Name: scanner_users scanner_users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_users
    ADD CONSTRAINT scanner_users_pkey PRIMARY KEY (id);


--
-- Name: scanner_users scanner_users_username_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_users
    ADD CONSTRAINT scanner_users_username_key UNIQUE (username);


--
-- Name: system_settings system_settings_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.system_settings
    ADD CONSTRAINT system_settings_pkey PRIMARY KEY (key);


--
-- Name: ticket_tiers ticket_tiers_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ticket_tiers
    ADD CONSTRAINT ticket_tiers_pkey PRIMARY KEY (id);


--
-- Name: ticket_validations ticket_validations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ticket_validations
    ADD CONSTRAINT ticket_validations_pkey PRIMARY KEY (id);


--
-- Name: tickets tickets_code_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tickets
    ADD CONSTRAINT tickets_code_key UNIQUE (code);


--
-- Name: tickets tickets_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tickets
    ADD CONSTRAINT tickets_pkey PRIMARY KEY (id);


--
-- Name: tickets tickets_serial_number_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tickets
    ADD CONSTRAINT tickets_serial_number_key UNIQUE (serial_number);


--
-- Name: tours tours_organizer_id_slug_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tours
    ADD CONSTRAINT tours_organizer_id_slug_key UNIQUE (organizer_id, slug);


--
-- Name: tours tours_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tours
    ADD CONSTRAINT tours_pkey PRIMARY KEY (id);


--
-- Name: users users_email_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_email_key UNIQUE (email);


--
-- Name: users users_momo_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_momo_id_key UNIQUE (momo_id);


--
-- Name: users users_phone_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_phone_key UNIQUE (phone);


--
-- Name: users users_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);


--
-- Name: idx_admin_activity_log_action; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_activity_log_action ON public.admin_activity_log USING btree (action);


--
-- Name: idx_admin_activity_log_admin_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_activity_log_admin_id ON public.admin_activity_log USING btree (admin_id);


--
-- Name: idx_admin_activity_log_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_activity_log_created_at ON public.admin_activity_log USING btree (created_at);


--
-- Name: idx_admin_activity_log_resource_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_activity_log_resource_id ON public.admin_activity_log USING btree (resource_id);


--
-- Name: idx_admin_activity_log_resource_type; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_activity_log_resource_type ON public.admin_activity_log USING btree (resource_type);


--
-- Name: idx_admin_login_history_admin_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_login_history_admin_id ON public.admin_login_history USING btree (admin_id);


--
-- Name: idx_admin_login_history_ip_address; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_login_history_ip_address ON public.admin_login_history USING btree (ip_address);


--
-- Name: idx_admin_login_history_login_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_login_history_login_at ON public.admin_login_history USING btree (login_at);


--
-- Name: idx_admin_login_history_success; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_login_history_success ON public.admin_login_history USING btree (success);


--
-- Name: idx_admin_users_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_users_created_at ON public.admin_users USING btree (created_at);


--
-- Name: idx_admin_users_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_users_email ON public.admin_users USING btree (email);


--
-- Name: idx_admin_users_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_users_is_active ON public.admin_users USING btree (is_active);


--
-- Name: idx_admin_users_last_login; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_users_last_login ON public.admin_users USING btree (last_login);


--
-- Name: idx_admin_users_locked_until; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_users_locked_until ON public.admin_users USING btree (locked_until);


--
-- Name: idx_admin_users_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_admin_users_role ON public.admin_users USING btree (role);


--
-- Name: idx_events_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_active ON public.events USING btree (is_active);


--
-- Name: idx_events_category_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_category_id ON public.events USING btree (category_id);


--
-- Name: idx_events_city; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_city ON public.events USING btree (venue_city);


--
-- Name: idx_events_country; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_country ON public.events USING btree (venue_country);


--
-- Name: idx_events_date; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_date ON public.events USING btree (event_date);


--
-- Name: idx_events_organizer_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_organizer_id ON public.events USING btree (organizer_id);


--
-- Name: idx_events_public; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_public ON public.events USING btree (status, is_active, event_date) WHERE (status = ANY (ARRAY['published'::public.event_status, 'on_sale'::public.event_status]));


--
-- Name: idx_events_sale_period; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_sale_period ON public.events USING btree (sale_start, sale_end);


--
-- Name: idx_events_slug; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_slug ON public.events USING btree (organizer_id, slug);


--
-- Name: idx_events_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_status ON public.events USING btree (status);


--
-- Name: idx_events_tour_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_events_tour_id ON public.events USING btree (tour_id);


--
-- Name: idx_inventory_holds_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_inventory_holds_expires_at ON public.inventory_holds USING btree (expires_at);


--
-- Name: idx_inventory_holds_order_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_inventory_holds_order_id ON public.inventory_holds USING btree (order_id);


--
-- Name: idx_inventory_holds_session_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_inventory_holds_session_id ON public.inventory_holds USING btree (session_id);


--
-- Name: idx_inventory_holds_ticket_tier_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_inventory_holds_ticket_tier_id ON public.inventory_holds USING btree (ticket_tier_id);


--
-- Name: idx_order_lines_order_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_order_lines_order_id ON public.order_lines USING btree (order_id);


--
-- Name: idx_order_lines_ticket_tier_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_order_lines_ticket_tier_id ON public.order_lines USING btree (ticket_tier_id);


--
-- Name: idx_orders_code; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_code ON public.orders USING btree (code);


--
-- Name: idx_orders_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_created_at ON public.orders USING btree (created_at);


--
-- Name: idx_orders_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_email ON public.orders USING btree (email);


--
-- Name: idx_orders_event_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_event_id ON public.orders USING btree (event_id);


--
-- Name: idx_orders_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_expires_at ON public.orders USING btree (expires_at);


--
-- Name: idx_orders_secret; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_secret ON public.orders USING btree (secret);


--
-- Name: idx_orders_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_status ON public.orders USING btree (status);


--
-- Name: idx_orders_user_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_orders_user_id ON public.orders USING btree (user_id);


--
-- Name: idx_organizers_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_organizers_active ON public.organizers USING btree (is_active);


--
-- Name: idx_organizers_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_organizers_created_at ON public.organizers USING btree (created_at);


--
-- Name: idx_organizers_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_organizers_email ON public.organizers USING btree (email);


--
-- Name: idx_organizers_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_organizers_is_active ON public.organizers USING btree (is_active);


--
-- Name: idx_organizers_is_verified; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_organizers_is_verified ON public.organizers USING btree (is_verified);


--
-- Name: idx_organizers_slug; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_organizers_slug ON public.organizers USING btree (slug);


--
-- Name: idx_otp_tokens_expires_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_otp_tokens_expires_at ON public.otp_tokens USING btree (expires_at);


--
-- Name: idx_otp_tokens_phone_purpose; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_otp_tokens_phone_purpose ON public.otp_tokens USING btree (phone, purpose);


--
-- Name: idx_otp_tokens_phone_purpose_created; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_otp_tokens_phone_purpose_created ON public.otp_tokens USING btree (phone, purpose, created_at DESC);


--
-- Name: idx_payments_order_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_payments_order_id ON public.payments USING btree (order_id);


--
-- Name: idx_payments_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_payments_provider ON public.payments USING btree (provider);


--
-- Name: idx_payments_provider_transaction_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_payments_provider_transaction_id ON public.payments USING btree (provider, provider_transaction_id);


--
-- Name: idx_payments_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_payments_status ON public.payments USING btree (status);


--
-- Name: idx_scanner_event_assignments_assigned_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_event_assignments_assigned_at ON public.scanner_event_assignments USING btree (assigned_at);


--
-- Name: idx_scanner_event_assignments_event_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_event_assignments_event_id ON public.scanner_event_assignments USING btree (event_id);


--
-- Name: idx_scanner_event_assignments_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_event_assignments_is_active ON public.scanner_event_assignments USING btree (is_active);


--
-- Name: idx_scanner_event_assignments_scanner_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_event_assignments_scanner_id ON public.scanner_event_assignments USING btree (scanner_id);


--
-- Name: idx_scanner_login_history_login_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_login_history_login_at ON public.scanner_login_history USING btree (login_at);


--
-- Name: idx_scanner_login_history_scanner_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_login_history_scanner_id ON public.scanner_login_history USING btree (scanner_id);


--
-- Name: idx_scanner_login_history_success; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_login_history_success ON public.scanner_login_history USING btree (success);


--
-- Name: idx_scanner_sessions_event_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_sessions_event_id ON public.scanner_sessions USING btree (event_id);


--
-- Name: idx_scanner_sessions_is_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_sessions_is_active ON public.scanner_sessions USING btree (is_active);


--
-- Name: idx_scanner_sessions_scanner_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_sessions_scanner_id ON public.scanner_sessions USING btree (scanner_id);


--
-- Name: idx_scanner_sessions_start_time; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_sessions_start_time ON public.scanner_sessions USING btree (start_time);


--
-- Name: idx_scanner_users_created_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_users_created_at ON public.scanner_users USING btree (created_at);


--
-- Name: idx_scanner_users_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_users_email ON public.scanner_users USING btree (email);


--
-- Name: idx_scanner_users_last_login; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_users_last_login ON public.scanner_users USING btree (last_login);


--
-- Name: idx_scanner_users_role; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_users_role ON public.scanner_users USING btree (role);


--
-- Name: idx_scanner_users_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_users_status ON public.scanner_users USING btree (status);


--
-- Name: idx_scanner_users_username; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_scanner_users_username ON public.scanner_users USING btree (username);


--
-- Name: idx_ticket_tiers_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_tiers_active ON public.ticket_tiers USING btree (is_active);


--
-- Name: idx_ticket_tiers_event_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_tiers_event_id ON public.ticket_tiers USING btree (event_id);


--
-- Name: idx_ticket_tiers_position; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_tiers_position ON public.ticket_tiers USING btree (event_id, "position");


--
-- Name: idx_ticket_tiers_sale_period; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_tiers_sale_period ON public.ticket_tiers USING btree (sale_start, sale_end);


--
-- Name: idx_ticket_validations_result; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_result ON public.ticket_validations USING btree (validation_result);


--
-- Name: idx_ticket_validations_scanner; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_scanner ON public.ticket_validations USING btree (scanner_id);


--
-- Name: idx_ticket_validations_scanner_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_scanner_id ON public.ticket_validations USING btree (scanner_id);


--
-- Name: idx_ticket_validations_session; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_session ON public.ticket_validations USING btree (session_id);


--
-- Name: idx_ticket_validations_session_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_session_id ON public.ticket_validations USING btree (session_id);


--
-- Name: idx_ticket_validations_ticket_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_ticket_id ON public.ticket_validations USING btree (ticket_id);


--
-- Name: idx_ticket_validations_validation_result; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_validation_result ON public.ticket_validations USING btree (validation_result);


--
-- Name: idx_ticket_validations_validation_timestamp; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_ticket_validations_validation_timestamp ON public.ticket_validations USING btree (validation_timestamp);


--
-- Name: idx_tickets_attendee_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_attendee_email ON public.tickets USING btree (attendee_email);


--
-- Name: idx_tickets_code; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_code ON public.tickets USING btree (code);


--
-- Name: idx_tickets_order_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_order_id ON public.tickets USING btree (order_id);


--
-- Name: idx_tickets_order_line_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_order_line_id ON public.tickets USING btree (order_line_id);


--
-- Name: idx_tickets_qr_code_data; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_qr_code_data ON public.tickets USING hash (qr_code_data);


--
-- Name: idx_tickets_serial_number; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_serial_number ON public.tickets USING btree (serial_number);


--
-- Name: idx_tickets_status; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_status ON public.tickets USING btree (status);


--
-- Name: idx_tickets_ticket_tier_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tickets_ticket_tier_id ON public.tickets USING btree (ticket_tier_id);


--
-- Name: idx_tours_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tours_active ON public.tours USING btree (is_active);


--
-- Name: idx_tours_dates; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tours_dates ON public.tours USING btree (start_date, end_date);


--
-- Name: idx_tours_organizer_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tours_organizer_id ON public.tours USING btree (organizer_id);


--
-- Name: idx_tours_slug; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_tours_slug ON public.tours USING btree (organizer_id, slug);


--
-- Name: idx_users_active; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_users_active ON public.users USING btree (is_active);


--
-- Name: idx_users_auth_provider; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_users_auth_provider ON public.users USING btree (auth_provider);


--
-- Name: idx_users_email; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_users_email ON public.users USING btree (email);


--
-- Name: idx_users_momo_id; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_users_momo_id ON public.users USING btree (momo_id);


--
-- Name: idx_users_phone; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX idx_users_phone ON public.users USING btree (phone);


--
-- Name: tickets_qr_code_data_unique; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX tickets_qr_code_data_unique ON public.tickets USING btree (md5(qr_code_data));


--
-- Name: admin_users trigger_admin_users_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER trigger_admin_users_updated_at BEFORE UPDATE ON public.admin_users FOR EACH ROW EXECUTE FUNCTION public.update_admin_users_updated_at();


--
-- Name: events update_events_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_events_updated_at BEFORE UPDATE ON public.events FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: orders update_orders_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_orders_updated_at BEFORE UPDATE ON public.orders FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: organizers update_organizers_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_organizers_updated_at BEFORE UPDATE ON public.organizers FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: payments update_payments_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_payments_updated_at BEFORE UPDATE ON public.payments FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: scanner_users update_scanner_users_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_scanner_users_updated_at BEFORE UPDATE ON public.scanner_users FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: ticket_tiers update_ticket_tiers_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_ticket_tiers_updated_at BEFORE UPDATE ON public.ticket_tiers FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: tickets update_tickets_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_tickets_updated_at BEFORE UPDATE ON public.tickets FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: tours update_tours_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_tours_updated_at BEFORE UPDATE ON public.tours FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: users update_users_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER update_users_updated_at BEFORE UPDATE ON public.users FOR EACH ROW EXECUTE FUNCTION public.update_updated_at_column();


--
-- Name: admin_activity_log admin_activity_log_admin_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_activity_log
    ADD CONSTRAINT admin_activity_log_admin_id_fkey FOREIGN KEY (admin_id) REFERENCES public.admin_users(id) ON DELETE CASCADE;


--
-- Name: admin_login_history admin_login_history_admin_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_login_history
    ADD CONSTRAINT admin_login_history_admin_id_fkey FOREIGN KEY (admin_id) REFERENCES public.admin_users(id) ON DELETE CASCADE;


--
-- Name: admin_users admin_users_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.admin_users
    ADD CONSTRAINT admin_users_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.admin_users(id) ON DELETE SET NULL;


--
-- Name: events events_category_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_category_id_fkey FOREIGN KEY (category_id) REFERENCES public.categories(id) ON DELETE SET NULL;


--
-- Name: events events_organizer_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_organizer_id_fkey FOREIGN KEY (organizer_id) REFERENCES public.organizers(id) ON DELETE CASCADE;


--
-- Name: events events_tour_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.events
    ADD CONSTRAINT events_tour_id_fkey FOREIGN KEY (tour_id) REFERENCES public.tours(id) ON DELETE SET NULL;


--
-- Name: inventory_holds inventory_holds_order_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inventory_holds
    ADD CONSTRAINT inventory_holds_order_id_fkey FOREIGN KEY (order_id) REFERENCES public.orders(id) ON DELETE CASCADE;


--
-- Name: inventory_holds inventory_holds_ticket_tier_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.inventory_holds
    ADD CONSTRAINT inventory_holds_ticket_tier_id_fkey FOREIGN KEY (ticket_tier_id) REFERENCES public.ticket_tiers(id) ON DELETE CASCADE;


--
-- Name: order_lines order_lines_order_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.order_lines
    ADD CONSTRAINT order_lines_order_id_fkey FOREIGN KEY (order_id) REFERENCES public.orders(id) ON DELETE CASCADE;


--
-- Name: order_lines order_lines_ticket_tier_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.order_lines
    ADD CONSTRAINT order_lines_ticket_tier_id_fkey FOREIGN KEY (ticket_tier_id) REFERENCES public.ticket_tiers(id) ON DELETE CASCADE;


--
-- Name: orders orders_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT orders_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.events(id) ON DELETE CASCADE;


--
-- Name: orders orders_user_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.orders
    ADD CONSTRAINT orders_user_id_fkey FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL;


--
-- Name: payments payments_order_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.payments
    ADD CONSTRAINT payments_order_id_fkey FOREIGN KEY (order_id) REFERENCES public.orders(id) ON DELETE CASCADE;


--
-- Name: scanner_event_assignments scanner_event_assignments_assigned_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_event_assignments
    ADD CONSTRAINT scanner_event_assignments_assigned_by_fkey FOREIGN KEY (assigned_by) REFERENCES public.admin_users(id) ON DELETE CASCADE;


--
-- Name: scanner_event_assignments scanner_event_assignments_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_event_assignments
    ADD CONSTRAINT scanner_event_assignments_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.events(id) ON DELETE CASCADE;


--
-- Name: scanner_event_assignments scanner_event_assignments_scanner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_event_assignments
    ADD CONSTRAINT scanner_event_assignments_scanner_id_fkey FOREIGN KEY (scanner_id) REFERENCES public.scanner_users(id) ON DELETE CASCADE;


--
-- Name: scanner_login_history scanner_login_history_scanner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_login_history
    ADD CONSTRAINT scanner_login_history_scanner_id_fkey FOREIGN KEY (scanner_id) REFERENCES public.scanner_users(id) ON DELETE CASCADE;


--
-- Name: scanner_sessions scanner_sessions_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_sessions
    ADD CONSTRAINT scanner_sessions_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.events(id) ON DELETE CASCADE;


--
-- Name: scanner_sessions scanner_sessions_scanner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_sessions
    ADD CONSTRAINT scanner_sessions_scanner_id_fkey FOREIGN KEY (scanner_id) REFERENCES public.scanner_users(id) ON DELETE CASCADE;


--
-- Name: scanner_users scanner_users_created_by_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.scanner_users
    ADD CONSTRAINT scanner_users_created_by_fkey FOREIGN KEY (created_by) REFERENCES public.admin_users(id) ON DELETE SET NULL;


--
-- Name: ticket_tiers ticket_tiers_event_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ticket_tiers
    ADD CONSTRAINT ticket_tiers_event_id_fkey FOREIGN KEY (event_id) REFERENCES public.events(id) ON DELETE CASCADE;


--
-- Name: ticket_validations ticket_validations_scanner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ticket_validations
    ADD CONSTRAINT ticket_validations_scanner_id_fkey FOREIGN KEY (scanner_id) REFERENCES public.scanner_users(id) ON DELETE CASCADE;


--
-- Name: ticket_validations ticket_validations_session_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ticket_validations
    ADD CONSTRAINT ticket_validations_session_id_fkey FOREIGN KEY (session_id) REFERENCES public.scanner_sessions(id) ON DELETE CASCADE;


--
-- Name: ticket_validations ticket_validations_ticket_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.ticket_validations
    ADD CONSTRAINT ticket_validations_ticket_id_fkey FOREIGN KEY (ticket_id) REFERENCES public.tickets(id) ON DELETE CASCADE;


--
-- Name: tickets tickets_order_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tickets
    ADD CONSTRAINT tickets_order_id_fkey FOREIGN KEY (order_id) REFERENCES public.orders(id) ON DELETE CASCADE;


--
-- Name: tickets tickets_order_line_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tickets
    ADD CONSTRAINT tickets_order_line_id_fkey FOREIGN KEY (order_line_id) REFERENCES public.order_lines(id) ON DELETE CASCADE;


--
-- Name: tickets tickets_ticket_tier_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tickets
    ADD CONSTRAINT tickets_ticket_tier_id_fkey FOREIGN KEY (ticket_tier_id) REFERENCES public.ticket_tiers(id) ON DELETE CASCADE;


--
-- Name: tours tours_organizer_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.tours
    ADD CONSTRAINT tours_organizer_id_fkey FOREIGN KEY (organizer_id) REFERENCES public.organizers(id) ON DELETE CASCADE;



-- =============================================================================
-- Canonical baseline compatibility through migration 039
-- =============================================================================
-- The historical schema accumulated a small number of objects through repair
-- scripts and additive migrations that were absent from the original pg_dump.
-- Fresh databases use this baseline instead of replaying those legacy files, so
-- these definitions must be present here. Migrations 040 and later are executed
-- normally by the strict migration runner.

ALTER TABLE public.admin_users
    ADD COLUMN IF NOT EXISTS failed_login_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_login_at timestamp with time zone;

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

--
-- PostgreSQL database dump complete
--

