-- Migration: 027_add_missing_columns_individually.sql
-- Purpose: Add each missing column as a SEPARATE ALTER TABLE statement.
-- A combined ALTER TABLE with multiple ADD COLUMN can fail entirely if one
-- column causes an issue; separate statements ensure partial success.

-- ── events: thumbnail_url ────────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE events ADD COLUMN thumbnail_url VARCHAR(500);
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── events: promo_video_url ──────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE events ADD COLUMN promo_video_url VARCHAR(500);
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── events: gallery_images ───────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE events ADD COLUMN gallery_images JSONB DEFAULT '[]'::jsonb;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- Make sure existing rows have a non-null gallery_images
UPDATE events SET gallery_images = '[]'::jsonb WHERE gallery_images IS NULL;

-- ── events: category_id ──────────────────────────────────────────────────────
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

DO $$ BEGIN
    ALTER TABLE events ADD COLUMN category_id UUID REFERENCES categories(id) ON DELETE SET NULL;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── events: enable_momo ──────────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE events ADD COLUMN enable_momo BOOLEAN NOT NULL DEFAULT true;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── events: enable_paystack ──────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE events ADD COLUMN enable_paystack BOOLEAN NOT NULL DEFAULT true;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── ticket_tiers: sold ───────────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE ticket_tiers ADD COLUMN sold INTEGER NOT NULL DEFAULT 0;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── ticket_tiers: held_count ─────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE ticket_tiers ADD COLUMN held_count INTEGER NOT NULL DEFAULT 0;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── ticket_tiers: is_on_sale ─────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE ticket_tiers ADD COLUMN is_on_sale BOOLEAN NOT NULL DEFAULT true;
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── ticket_tiers: image_url ──────────────────────────────────────────────────
DO $$ BEGIN
    ALTER TABLE ticket_tiers ADD COLUMN image_url VARCHAR(500);
EXCEPTION WHEN duplicate_column THEN NULL;
END $$;

-- ── Default categories ────────────────────────────────────────────────────────
INSERT INTO categories (name, slug, description, icon, color, display_order) VALUES
('Music',          'music',        'Concerts, festivals, and live music performances', '🎵', '#FF6B6B', 1),
('Sports',         'sports',       'Sporting events, matches, and tournaments',        '⚽', '#4ECDC4', 2),
('Arts & Theater', 'arts-theater', 'Theater, dance, opera, and performing arts',       '🎭', '#95E1D3', 3),
('Comedy',         'comedy',       'Stand-up comedy shows',                            '😂', '#FFE66D', 4),
('Conferences',    'conferences',  'Business conferences and workshops',               '💼', '#A8E6CF', 5),
('Festivals',      'festivals',    'Cultural festivals and celebrations',              '🎉', '#FFD3B6', 6),
('Nightlife',      'nightlife',    'Clubs, parties, and nightlife events',             '🌃', '#FF8B94', 7),
('Family',         'family',       'Family-friendly events and activities',            '👨‍👩‍👧‍👦', '#A8DADC', 8),
('Other',          'other',        'Other events and activities',                      '📅', '#B8B8D1', 9)
ON CONFLICT (slug) DO NOTHING;
