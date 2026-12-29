-- Freeze the reservation identity and request fingerprint after creation.
BEGIN;
CREATE FUNCTION reject_reservation_source_mutation()
RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 IF (NEW.meta_info->'reservation_request_fingerprint') IS DISTINCT FROM (OLD.meta_info->'reservation_request_fingerprint')
 OR (OLD.meta_info ? 'reservation_request_fingerprint' AND
     (NEW.id IS DISTINCT FROM OLD.id OR NEW.user_id IS DISTINCT FROM OLD.user_id OR NEW.event_id IS DISTINCT FROM OLD.event_id)) THEN
  RAISE EXCEPTION 'Reservation source cannot be rewritten'
   USING ERRCODE='23514',CONSTRAINT='reservation_source_immutable';
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER trg_reservation_source_immutable
BEFORE UPDATE OF id,user_id,event_id,meta_info ON orders
FOR EACH ROW EXECUTE FUNCTION reject_reservation_source_mutation();
COMMIT;
