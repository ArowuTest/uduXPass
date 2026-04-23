-- Migration: 026_schema_column_fixes.sql
-- Purpose: Add all columns that the API queries expect but may be missing from the
-- live DB because earlier migrations were either skipped or recorded-but-failed.
-- ALL statements are IF NOT EXISTS — fully idempotent.

-- ── events table ─────────────────────────────────────────────────────────────

-- category_id (from add_categories.sql / 001b migration)
CREATE TABLE IF NOT EXISTS categories (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(100) NOT NULL UNIQUE,
    slug VARCHAR(100) NOT NULL UNIQUE,
    description TEXT,
    icon VARCHAR(50),
    color VARCHAR(20),
    is_active BOOLEAN DEFAULT true,
    display_order INTEGER DEFAULT 0,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);
ALTER TABLE events ADD COLUMN IF NOT EXISTS category_id UUID REFERENCES categories(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_events_category_id ON events(category_id);

-- media fields (from migration 021)
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS thumbnail_url    VARCHAR(500),
    ADD COLUMN IF NOT EXISTS promo_video_url  VARCHAR(500),
    ADD COLUMN IF NOT EXISTS gallery_images   JSONB NOT NULL DEFAULT '[]'::jsonb;

-- payment toggles (from migration 012)
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS enable_momo      BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN IF NOT EXISTS enable_paystack  BOOLEAN NOT NULL DEFAULT true;

-- ── ticket_tiers table ────────────────────────────────────────────────────────

-- sold count (from migration 016)
ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS sold        INTEGER NOT NULL DEFAULT 0;
-- held / on_sale (from migration 023)
ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS held_count  INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS is_on_sale  BOOLEAN NOT NULL DEFAULT true;
-- per-tier image (from migration 021)
ALTER TABLE ticket_tiers ADD COLUMN IF NOT EXISTS image_url   VARCHAR(500);

-- ── Default categories ────────────────────────────────────────────────────────
INSERT INTO categories (name, slug, description, icon, color, display_order) VALUES
('Music',         'music',         'Concerts, festivals, and live music performances',  '🎵', '#FF6B6B', 1),
('Sports',        'sports',        'Sporting events, matches, and tournaments',          '⚽', '#4ECDC4', 2),
('Arts & Theater','arts-theater',  'Theater, dance, opera, and performing arts',         '🎭', '#95E1D3', 3),
('Comedy',        'comedy',        'Stand-up comedy shows',                              '😂', '#FFE66D', 4),
('Conferences',   'conferences',   'Business conferences, seminars, and workshops',      '💼', '#A8E6CF', 5),
('Festivals',     'festivals',     'Cultural festivals and celebrations',                '🎉', '#FFD3B6', 6),
('Nightlife',     'nightlife',     'Clubs, parties, and nightlife events',               '🌃', '#FF8B94', 7),
('Family',        'family',        'Family-friendly events and activities',              '👨‍👩‍👧‍👦', '#A8DADC', 8),
('Other',         'other',         'Other events and activities',                        '📅', '#B8B8D1', 9)
ON CONFLICT (slug) DO NOTHING;
