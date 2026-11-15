-- uduXPass event-wide venue capacity authority.
--
-- Ticket-tier quota protects one tier. This ledger protects the physical event:
-- every sold/reserved delta across every tier serializes on one event row, so
-- concurrent purchases in different tiers cannot collectively exceed venue
-- capacity. Capacity edits are fenced against already committed inventory.
BEGIN;

-- Refuse to install authority on top of invalid historical data.
DO $$
DECLARE
    bad_event UUID;
BEGIN
    SELECT e.id
      INTO bad_event
      FROM events e
      LEFT JOIN ticket_tiers tt ON tt.event_id = e.id
     WHERE e.venue_capacity IS NOT NULL
     GROUP BY e.id, e.venue_capacity
    HAVING COALESCE(SUM(tt.sold + COALESCE(tt.held_count, 0)), 0) > e.venue_capacity
     LIMIT 1;

    IF bad_event IS NOT NULL THEN
        RAISE EXCEPTION 'existing event % exceeds configured venue capacity', bad_event
            USING ERRCODE = '23514',
                  CONSTRAINT = 'events_venue_capacity_commitment_floor';
    END IF;
END
$$;

-- Tier-local counters must also remain internally coherent.
ALTER TABLE ticket_tiers
    ADD CONSTRAINT ticket_tiers_sold_nonnegative
        CHECK (sold >= 0),
    ADD CONSTRAINT ticket_tiers_held_nonnegative
        CHECK (held_count >= 0),
    ADD CONSTRAINT ticket_tiers_commitment_floor
        CHECK (quota IS NULL OR sold + held_count <= quota);

CREATE TABLE uduxpass_event_capacity_authority (
    event_id UUID PRIMARY KEY REFERENCES events(id) ON DELETE CASCADE,
    capacity INTEGER,
    committed BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK (capacity IS NULL OR capacity > 0),
    CHECK (committed >= 0),
    CHECK (capacity IS NULL OR committed <= capacity)
);

INSERT INTO uduxpass_event_capacity_authority(event_id, capacity, committed)
SELECT e.id,
       e.venue_capacity,
       COALESCE(SUM(tt.sold + COALESCE(tt.held_count, 0)), 0)
  FROM events e
  LEFT JOIN ticket_tiers tt ON tt.event_id = e.id
 GROUP BY e.id, e.venue_capacity;

-- Runtime roles may inspect this ledger but never mutate it directly. Only the
-- SECURITY DEFINER trigger functions below own authoritative writes.
REVOKE INSERT, UPDATE, DELETE, TRUNCATE
    ON uduxpass_event_capacity_authority FROM PUBLIC;

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'uduxpass_user') THEN
        REVOKE INSERT, UPDATE, DELETE, TRUNCATE
            ON uduxpass_event_capacity_authority FROM uduxpass_user;
        GRANT SELECT ON uduxpass_event_capacity_authority TO uduxpass_user;
    END IF;
END
$$;

CREATE OR REPLACE FUNCTION uduxpass_event_capacity_after_insert()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, public
AS $$
BEGIN
    INSERT INTO public.uduxpass_event_capacity_authority(event_id, capacity, committed)
    VALUES (NEW.id, NEW.venue_capacity, 0);
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION uduxpass_event_capacity_before_update()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, public
AS $$
DECLARE
    changed INTEGER;
BEGIN
    IF NEW.venue_capacity IS NOT DISTINCT FROM OLD.venue_capacity THEN
        RETURN NEW;
    END IF;

    IF NEW.venue_capacity IS NOT NULL AND NEW.venue_capacity <= 0 THEN
        RAISE EXCEPTION 'venue capacity must be positive'
            USING ERRCODE = '23514',
                  CONSTRAINT = 'events_venue_capacity_commitment_floor';
    END IF;

    UPDATE public.uduxpass_event_capacity_authority
       SET capacity = NEW.venue_capacity,
           updated_at = clock_timestamp()
     WHERE event_id = NEW.id
       AND (NEW.venue_capacity IS NULL OR committed <= NEW.venue_capacity);

    GET DIAGNOSTICS changed = ROW_COUNT;
    IF changed <> 1 THEN
        RAISE EXCEPTION 'venue capacity is below currently sold or reserved inventory'
            USING ERRCODE = '23514',
                  CONSTRAINT = 'events_venue_capacity_commitment_floor';
    END IF;
    RETURN NEW;
END
$$;

CREATE OR REPLACE FUNCTION uduxpass_ticket_tier_capacity_delta()
RETURNS trigger
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = pg_catalog, public
AS $$
DECLARE
    old_commit BIGINT := 0;
    new_commit BIGINT := 0;
    delta BIGINT := 0;
    changed INTEGER := 0;
BEGIN
    IF TG_OP <> 'INSERT' THEN
        old_commit := OLD.sold + COALESCE(OLD.held_count, 0);
    END IF;
    IF TG_OP <> 'DELETE' THEN
        new_commit := NEW.sold + COALESCE(NEW.held_count, 0);
    END IF;

    IF TG_OP = 'UPDATE' AND OLD.event_id IS DISTINCT FROM NEW.event_id THEN
        -- Deterministic lock order prevents opposite-direction tier-move deadlocks.
        PERFORM 1
          FROM public.uduxpass_event_capacity_authority
         WHERE event_id IN (OLD.event_id, NEW.event_id)
         ORDER BY event_id
         FOR UPDATE;

        UPDATE public.uduxpass_event_capacity_authority
           SET committed = committed - old_commit,
               updated_at = clock_timestamp()
         WHERE event_id = OLD.event_id
           AND committed >= old_commit;
        GET DIAGNOSTICS changed = ROW_COUNT;
        IF changed <> 1 THEN
            RAISE EXCEPTION 'event capacity ledger drift on tier move'
                USING ERRCODE = '23514',
                      CONSTRAINT = 'events_venue_capacity_commitment_floor';
        END IF;

        UPDATE public.uduxpass_event_capacity_authority
           SET committed = committed + new_commit,
               updated_at = clock_timestamp()
         WHERE event_id = NEW.event_id
           AND (capacity IS NULL OR committed + new_commit <= capacity);
        GET DIAGNOSTICS changed = ROW_COUNT;
        IF changed <> 1 THEN
            RAISE EXCEPTION 'event venue capacity exceeded by tier move'
                USING ERRCODE = '23514',
                      CONSTRAINT = 'events_venue_capacity_commitment_floor';
        END IF;
        RETURN NEW;
    END IF;

    IF TG_OP = 'DELETE' THEN
        UPDATE public.uduxpass_event_capacity_authority
           SET committed = committed - old_commit,
               updated_at = clock_timestamp()
         WHERE event_id = OLD.event_id
           AND committed >= old_commit;
        GET DIAGNOSTICS changed = ROW_COUNT;
        IF changed <> 1 THEN
            RAISE EXCEPTION 'event capacity ledger drift on tier delete'
                USING ERRCODE = '23514',
                      CONSTRAINT = 'events_venue_capacity_commitment_floor';
        END IF;
        RETURN OLD;
    END IF;

    delta := new_commit;
    IF TG_OP = 'UPDATE' THEN
        delta := new_commit - old_commit;
    END IF;

    UPDATE public.uduxpass_event_capacity_authority
       SET committed = committed + delta,
           updated_at = clock_timestamp()
     WHERE event_id = NEW.event_id
       AND committed + delta >= 0
       AND (delta <= 0 OR capacity IS NULL OR committed + delta <= capacity);
    GET DIAGNOSTICS changed = ROW_COUNT;

    IF changed <> 1 THEN
        RAISE EXCEPTION 'event venue capacity exceeded or ledger drift detected'
            USING ERRCODE = '23514',
                  CONSTRAINT = 'events_venue_capacity_commitment_floor';
    END IF;
    RETURN NEW;
END
$$;

CREATE TRIGGER trg_uduxpass_event_capacity_insert
AFTER INSERT ON events
FOR EACH ROW EXECUTE FUNCTION uduxpass_event_capacity_after_insert();

CREATE TRIGGER trg_uduxpass_event_capacity_update
BEFORE UPDATE OF venue_capacity ON events
FOR EACH ROW EXECUTE FUNCTION uduxpass_event_capacity_before_update();

CREATE TRIGGER trg_uduxpass_tier_capacity_insert
AFTER INSERT ON ticket_tiers
FOR EACH ROW EXECUTE FUNCTION uduxpass_ticket_tier_capacity_delta();

CREATE TRIGGER trg_uduxpass_tier_capacity_update
AFTER UPDATE OF sold, held_count, event_id ON ticket_tiers
FOR EACH ROW EXECUTE FUNCTION uduxpass_ticket_tier_capacity_delta();

CREATE TRIGGER trg_uduxpass_tier_capacity_delete
AFTER DELETE ON ticket_tiers
FOR EACH ROW EXECUTE FUNCTION uduxpass_ticket_tier_capacity_delta();

COMMIT;
