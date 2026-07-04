-- 046_event_submit_for_review.sql
-- Two-stage submit for the organizer portal: an organizer's event stays fully out of
-- admin's review queue until they explicitly submit it (not the instant it's created).
-- Nullable timestamp, not a new enum value — same reasoning as created_by_role
-- (migration 045): NULL = not yet submitted, set = submitted and awaiting admin review.

ALTER TABLE events ADD COLUMN IF NOT EXISTS submitted_for_review_at timestamptz;
CREATE INDEX IF NOT EXISTS idx_events_submitted_for_review_at ON events (submitted_for_review_at);
