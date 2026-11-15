-- Defense-in-depth guard for Event public lifecycle transitions.
-- Business authorization stays in Admin RBAC / Event use case; the database
-- refuses invalid state transitions even from a mistaken generic repository
-- write or a stale caller. No hardcoded ticket quantity policy is introduced.
BEGIN;

CREATE OR REPLACE FUNCTION enforce_event_publication_transition()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF OLD.status IS NOT DISTINCT FROM NEW.status THEN
   RETURN NEW;
 END IF;

 IF NEW.status = 'published' THEN
   IF OLD.status <> 'draft'
      OR (NEW.created_by_role = 'organizer' AND NEW.submitted_for_review_at IS NULL)
      OR NEW.event_date <= clock_timestamp()
      OR (NEW.sale_end IS NOT NULL AND NEW.sale_end < clock_timestamp())
      OR NOT EXISTS (
        SELECT 1 FROM ticket_tiers t WHERE t.event_id=NEW.id
         AND t.is_active=true AND t.quota>0
         AND (t.sale_end IS NULL OR t.sale_end>=clock_timestamp())
      ) THEN
      RAISE EXCEPTION 'Event cannot be published without current submission and ticket eligibility'
        USING ERRCODE='23514',CONSTRAINT='event_publication_current_source_guard';
   END IF;
 ELSIF NEW.status = 'on_sale' THEN
   IF OLD.status NOT IN ('published','sold_out')
      OR NEW.event_date <= clock_timestamp()
      OR (NEW.sale_end IS NOT NULL AND NEW.sale_end < clock_timestamp())
      OR NOT EXISTS (
        SELECT 1 FROM ticket_tiers t WHERE t.event_id=NEW.id
         AND t.is_active=true AND t.quota > t.sold+t.held_count
         AND (t.sale_end IS NULL OR t.sale_end>=clock_timestamp())
      ) THEN
      RAISE EXCEPTION 'Event cannot activate sales without current eligible inventory'
        USING ERRCODE='23514',CONSTRAINT='event_sale_current_inventory_guard';
   END IF;
 END IF;
 RETURN NEW;
END $$;

DROP TRIGGER IF EXISTS trg_event_public_lifecycle_guard ON events;
CREATE TRIGGER trg_event_public_lifecycle_guard
BEFORE UPDATE OF status ON events
FOR EACH ROW EXECUTE FUNCTION enforce_event_publication_transition();

-- Historical auto-publish configuration was an alternate Organizer-to-public
-- bypass. Preserve its audit record but explicitly disable it. The typed
-- Admin settings registry no longer exposes the unsafe legacy toggle.
UPDATE system_settings
   SET value='false',
       description='Retired: Organizer must submit and separate Admin must publish via authorised lifecycle route',
       updated_at=clock_timestamp()
 WHERE key='organizer_auto_publish';

COMMIT;
