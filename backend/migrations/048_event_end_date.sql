-- 048_event_end_date.sql
-- Adds a genuine event-end concept, previously entirely absent from the schema (the
-- admin Create Event form's "End Date & Time" field existed in the UI but was never
-- sent to the backend at all). Nullable: when unset, an event is treated as a
-- single-point occasion whose effective end equals event_date — the exact behavior
-- every existing row already has today. Explicitly set for multi-day events (e.g. a
-- 3-day festival) so past-event/archival logic doesn't mistake day 1 ending for the
-- whole event being over.

ALTER TABLE events ADD COLUMN IF NOT EXISTS event_end_date timestamptz;
CREATE INDEX IF NOT EXISTS idx_events_end_date ON events (event_end_date);
