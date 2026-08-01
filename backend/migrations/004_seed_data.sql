-- Seed Data for uduXPass Platform
-- Updated to match current schema (doors_open, event_image_url, thumbnail_url, etc.)

-- ============================================================================
-- ORGANIZERS
-- ============================================================================

-- 2026-08-01: organizers.slug has been NOT NULL since 000_baseline.sql, but this
-- INSERT never listed it — meaning this migration could never have succeeded
-- against the current schema (any fresh dev/test/CI database, or a production
-- database that ever attempted a real run, hits the same not-null violation).
-- Added slug (unique, kebab-case, matching the pattern used by tours/events below).
INSERT INTO organizers (id, name, slug, email, phone, website, description, logo_url, is_verified, is_active, created_at, updated_at)
VALUES
    ('a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid, 'Afro Nation Entertainment', 'afro-nation-entertainment', 'contact@afronation.com', '+234-803-123-4567', 'https://afronation.com', 'Leading African music festival organizer bringing world-class entertainment experiences', 'https://images.unsplash.com/photo-1493225457124-a3eb161ffa5f?w=200', true, true, NOW(), NOW()),
    ('b2c3d4e5-f6a7-5b6c-9d0e-1f2a3b4c5d6e'::uuid, 'Lagos Live Events', 'lagos-live-events', 'info@lagoslive.ng', '+234-805-234-5678', 'https://lagoslive.ng', 'Premier event production company specializing in concerts and festivals in Lagos', 'https://images.unsplash.com/photo-1514320291840-2e0a9bf2a9ae?w=200', true, true, NOW(), NOW()),
    ('c3d4e5f6-a7b8-6c7d-0e1f-2a3b4c5d6e7f'::uuid, 'Naija Vibes Productions', 'naija-vibes-productions', 'hello@naijavibes.com', '+234-807-345-6789', 'https://naijavibes.com', 'Innovative event organizers creating unforgettable music experiences across Nigeria', 'https://images.unsplash.com/photo-1501281668745-f7f57925c3b4?w=200', true, true, NOW(), NOW())
ON CONFLICT (id) DO NOTHING;

-- ============================================================================
-- TOURS
-- ============================================================================

INSERT INTO tours (id, organizer_id, name, slug, description, start_date, end_date, is_active, created_at, updated_at)
VALUES
    ('d4e5f6a7-b8c9-7d8e-1f2a-3b4c5d6e7f8a'::uuid, 'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid, 'Davido Timeless Tour 2026', 'davido-timeless-tour-2026', 'Davido brings his Timeless album to life across 5 major Nigerian cities', '2026-06-01', '2026-08-30', true, NOW(), NOW()),
    ('e5f6a7b8-c9d0-8e9f-2a3b-4c5d6e7f8a9b'::uuid, 'b2c3d4e5-f6a7-5b6c-9d0e-1f2a3b4c5d6e'::uuid, 'Burna Boy African Giant Experience', 'burna-boy-african-giant-2026', 'Burna Boy celebrates African music with exclusive performances', '2026-09-15', '2026-11-30', true, NOW(), NOW())
ON CONFLICT (id) DO NOTHING;

-- ============================================================================
-- EVENTS  (using current schema columns)
-- ============================================================================

INSERT INTO events (
    id, organizer_id, tour_id, name, slug, description,
    event_date, doors_open,
    venue_name, venue_address, venue_city, venue_state, venue_country, venue_capacity,
    event_image_url, thumbnail_url, promo_video_url, gallery_images,
    status, sale_start, sale_end,
    settings, is_active, created_at, updated_at
)
VALUES
    -- Davido Tour Events
    ('f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid,
     'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'd4e5f6a7-b8c9-7d8e-1f2a-3b4c5d6e7f8a'::uuid,
     'Davido Live in Lagos', 'davido-live-lagos-2026',
     'Experience Davido''s electrifying performance at Eko Atlantic. The Timeless album comes alive with special guest appearances.',
     '2026-07-15 20:00:00+01', '2026-07-15 18:00:00+01',
     'Eko Atlantic Energy City', 'Plot 1, Eko Atlantic City', 'Lagos', 'Lagos', 'Nigeria', 50000,
     'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=800',
     'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-05-01 00:00:00+01', '2026-07-15 18:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('a7b8c9d0-e1f2-0a1b-4c5d-6e7f8a9b0c1d'::uuid,
     'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'd4e5f6a7-b8c9-7d8e-1f2a-3b4c5d6e7f8a'::uuid,
     'Davido Live in Abuja', 'davido-live-abuja-2026',
     'The capital city gets ready for Davido! An epic night of Afrobeats at the iconic Abuja Stadium.',
     '2026-07-22 19:30:00+01', '2026-07-22 17:30:00+01',
     'Abuja National Stadium', 'Package B, Central Area', 'Abuja', 'FCT', 'Nigeria', 35000,
     'https://images.unsplash.com/photo-1540039155733-5bb30b4f5a1d?w=800',
     'https://images.unsplash.com/photo-1540039155733-5bb30b4f5a1d?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-05-01 00:00:00+01', '2026-07-22 17:30:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('b8c9d0e1-f2a3-1b2c-5d6e-7f8a9b0c1d2e'::uuid,
     'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'd4e5f6a7-b8c9-7d8e-1f2a-3b4c5d6e7f8a'::uuid,
     'Davido Live in Port Harcourt', 'davido-live-portharcourt-2026',
     'Port Harcourt, get ready to party! Davido brings the Timeless experience to the Garden City.',
     '2026-08-05 20:00:00+01', '2026-08-05 18:00:00+01',
     'Liberation Stadium', 'Elekahia, Port Harcourt', 'Port Harcourt', 'Rivers', 'Nigeria', 28000,
     'https://images.unsplash.com/photo-1516450360452-9312f5e86fc7?w=800',
     'https://images.unsplash.com/photo-1516450360452-9312f5e86fc7?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-05-15 00:00:00+01', '2026-08-05 18:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('c9d0e1f2-a3b4-2c3d-6e7f-8a9b0c1d2e3f'::uuid,
     'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'd4e5f6a7-b8c9-7d8e-1f2a-3b4c5d6e7f8a'::uuid,
     'Davido Live in Enugu', 'davido-live-enugu-2026',
     'The coal city lights up with Davido! An unforgettable night of music and celebration.',
     '2026-08-12 19:00:00+01', '2026-08-12 17:00:00+01',
     'Nnamdi Azikiwe Stadium', 'Okpara Avenue, Enugu', 'Enugu', 'Enugu', 'Nigeria', 22000,
     'https://images.unsplash.com/photo-1571019614242-c5c5dee9f50b?w=800',
     'https://images.unsplash.com/photo-1571019614242-c5c5dee9f50b?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-05-15 00:00:00+01', '2026-08-12 17:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('d0e1f2a3-b4c5-3d4e-7f8a-9b0c1d2e3f4a'::uuid,
     'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'd4e5f6a7-b8c9-7d8e-1f2a-3b4c5d6e7f8a'::uuid,
     'Davido Live in Ibadan', 'davido-live-ibadan-2026',
     'Ibadan, the ancient city, welcomes Davido for the grand finale of the Timeless Tour!',
     '2026-08-26 20:00:00+01', '2026-08-26 18:00:00+01',
     'Lekan Salami Stadium', 'Liberty Road, Ibadan', 'Ibadan', 'Oyo', 'Nigeria', 25000,
     'https://images.unsplash.com/photo-1429962714451-bb934ecdc4ec?w=800',
     'https://images.unsplash.com/photo-1429962714451-bb934ecdc4ec?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-05-15 00:00:00+01', '2026-08-26 18:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    -- Burna Boy Events
    ('e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid,
     'b2c3d4e5-f6a7-5b6c-9d0e-1f2a3b4c5d6e'::uuid,
     'e5f6a7b8-c9d0-8e9f-2a3b-4c5d6e7f8a9b'::uuid,
     'Burna Boy: African Giant Lagos', 'burna-boy-african-giant-lagos-2026',
     'Burna Boy brings his African Giant show to Lagos in an epic open-air concert experience.',
     '2026-09-20 21:00:00+01', '2026-09-20 19:00:00+01',
     'Tafawa Balewa Square', 'Race Course Road, Lagos Island', 'Lagos', 'Lagos', 'Nigeria', 60000,
     'https://images.unsplash.com/photo-1501386761578-eac5c94b800a?w=800',
     'https://images.unsplash.com/photo-1501386761578-eac5c94b800a?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-06-01 00:00:00+01', '2026-09-20 19:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('f2a3b4c5-d6e7-5f6a-9b0c-1d2e3f4a5b6c'::uuid,
     'c3d4e5f6-a7b8-6c7d-0e1f-2a3b4c5d6e7f'::uuid,
     NULL,
     'Naija Vibes Festival 2026', 'naija-vibes-festival-2026',
     'The biggest Afrobeats street festival in Lagos! 3 stages, 30+ artists, food vendors, and more.',
     '2026-10-01 14:00:00+01', '2026-10-01 12:00:00+01',
     'Balmoral Convention Center', 'Federal Palace Hotel, Victoria Island', 'Lagos', 'Lagos', 'Nigeria', 10000,
     'https://images.unsplash.com/photo-1459749411175-04bf5292ceea?w=800',
     'https://images.unsplash.com/photo-1459749411175-04bf5292ceea?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-06-01 00:00:00+01', '2026-10-01 12:00:00+01',
     '{}'::jsonb, true, NOW(), NOW())
ON CONFLICT (organizer_id, slug) DO NOTHING;

-- ============================================================================
-- TICKET TIERS (matching current schema: quota, sold, no quantity_sold/reserved)
-- ============================================================================

INSERT INTO ticket_tiers (id, event_id, name, description, price, quota, sale_start, sale_end, min_per_order, max_per_order, is_active, created_at, updated_at)
VALUES
    -- Davido Lagos
    (gen_random_uuid(), 'f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid, 'VIP Gold', 'Premium VIP experience with lounge access and gift bag', 150000.00, 200, '2026-05-01 00:00:00+01', '2026-07-15 18:00:00+01', 1, 6, true, NOW(), NOW()),
    (gen_random_uuid(), 'f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid, 'Regular',  'General admission standing area', 30000.00, 5000, '2026-05-01 00:00:00+01', '2026-07-15 18:00:00+01', 1, 10, true, NOW(), NOW()),
    (gen_random_uuid(), 'f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid, 'Table (10 Seats)', 'Reserved table for 10 people with bottle service', 800000.00, 20, '2026-05-01 00:00:00+01', '2026-07-15 18:00:00+01', 1, 1, true, NOW(), NOW()),

    -- Davido Abuja
    (gen_random_uuid(), 'a7b8c9d0-e1f2-0a1b-4c5d-6e7f8a9b0c1d'::uuid, 'VIP Gold', 'Premium VIP with exclusive backstage access', 120000.00, 150, '2026-05-01 00:00:00+01', '2026-07-22 17:30:00+01', 1, 6, true, NOW(), NOW()),
    (gen_random_uuid(), 'a7b8c9d0-e1f2-0a1b-4c5d-6e7f8a9b0c1d'::uuid, 'Regular', 'General admission', 25000.00, 3500, '2026-05-01 00:00:00+01', '2026-07-22 17:30:00+01', 1, 10, true, NOW(), NOW()),

    -- Burna Boy Lagos
    (gen_random_uuid(), 'e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid, 'Diamond VIP', 'Front row, meet & greet, exclusive merchandise', 250000.00, 100, '2026-06-01 00:00:00+01', '2026-09-20 19:00:00+01', 1, 4, true, NOW(), NOW()),
    (gen_random_uuid(), 'e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid, 'VIP', 'VIP section with bar access', 80000.00, 500, '2026-06-01 00:00:00+01', '2026-09-20 19:00:00+01', 1, 8, true, NOW(), NOW()),
    (gen_random_uuid(), 'e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid, 'Regular', 'General admission', 15000.00, 8000, '2026-06-01 00:00:00+01', '2026-09-20 19:00:00+01', 1, 10, true, NOW(), NOW()),

    -- Naija Vibes Festival
    (gen_random_uuid(), 'f2a3b4c5-d6e7-5f6a-9b0c-1d2e3f4a5b6c'::uuid, 'Early Bird', 'Limited early bird tickets at special price', 8000.00, 500, '2026-06-01 00:00:00+01', '2026-07-31 23:59:00+01', 1, 10, true, NOW(), NOW()),
    (gen_random_uuid(), 'f2a3b4c5-d6e7-5f6a-9b0c-1d2e3f4a5b6c'::uuid, 'Regular', 'General admission all day', 12000.00, 3000, '2026-08-01 00:00:00+01', '2026-10-01 12:00:00+01', 1, 10, true, NOW(), NOW()),
    (gen_random_uuid(), 'f2a3b4c5-d6e7-5f6a-9b0c-1d2e3f4a5b6c'::uuid, 'VIP Lounge', 'VIP lounge access with complimentary drinks', 50000.00, 200, '2026-06-01 00:00:00+01', '2026-10-01 12:00:00+01', 1, 6, true, NOW(), NOW())
ON CONFLICT DO NOTHING;
