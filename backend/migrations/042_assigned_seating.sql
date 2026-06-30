-- Assigned seating (Option 2): auto-allocated seats per assigned tier.
-- 100% ADDITIVE — every column is nullable or defaulted so existing GA events,
-- tiers, and tickets are completely unaffected. Seat logic only runs for tiers
-- whose seating_type = 'assigned'.

-- Per-tier seating mode. Default keeps every existing + future tier general
-- admission unless explicitly set to 'assigned'. VARCHAR (not an enum) on purpose
-- so new modes never require an ALTER TYPE inside the migration runner's tx.
ALTER TABLE ticket_tiers
    ADD COLUMN IF NOT EXISTS seating_type VARCHAR(20) NOT NULL DEFAULT 'general_admission';

-- Optional venue seating-chart image (orientation only; not interactive).
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS seating_chart_url TEXT;

-- Denormalized seat info on the ticket so display / email / scanner need no joins.
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS seat_id    uuid;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS seat_label VARCHAR(60);

-- One row per physical seat in an assigned tier. A "section" == an assigned tier.
CREATE TABLE IF NOT EXISTS seats (
    id             uuid PRIMARY KEY,
    event_id       uuid NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    ticket_tier_id uuid NOT NULL REFERENCES ticket_tiers(id) ON DELETE CASCADE,
    section_label  VARCHAR(60)  NOT NULL DEFAULT '',
    row_label      VARCHAR(20)  NOT NULL DEFAULT '',
    seat_number    INTEGER      NOT NULL DEFAULT 0,
    label          VARCHAR(60)  NOT NULL,                 -- buyer-facing, e.g. "VIP-A-7"
    status         VARCHAR(20)  NOT NULL DEFAULT 'available', -- available | sold | blocked
    order_id       uuid,
    ticket_id      uuid,
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT seats_event_label_unique UNIQUE (event_id, label)
);

-- Allocation hot path: "next available seats for this tier".
CREATE INDEX IF NOT EXISTS idx_seats_tier_status ON seats (ticket_tier_id, status);
CREATE INDEX IF NOT EXISTS idx_seats_order        ON seats (order_id);
