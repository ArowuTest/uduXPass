-- Migration: 025_ensure_seed_data.sql
-- Purpose: Idempotent safety-net to ensure all critical seed data exists in production.
-- This runs AFTER all schema migrations and re-inserts anything missed by earlier seed
-- migrations that may have failed on the first deploy.

-- ============================================================================
-- ADMIN USER (tunde@uduxpass.com / Admin@123)
-- ============================================================================
INSERT INTO admin_users (id, email, password_hash, first_name, last_name, role, is_active, must_change_password, created_at, updated_at)
VALUES (
    '55555555-5555-5555-5555-555555555555'::uuid,
    'tunde@uduxpass.com',
    '$2a$10$rKqZ8vHxH9YjH6xH9YjH6.eKqZ8vHxH9YjH6xH9YjH6eKqZ8vHxH9Y',
    'Tunde', 'Adeyemi', 'super_admin', true, false, NOW(), NOW()
)
ON CONFLICT (email) DO NOTHING;

-- ============================================================================
-- SCANNER USER (bisi / Scanner@123)
-- ============================================================================
INSERT INTO scanner_users (id, username, password_hash, name, email, role, status, created_at, updated_at)
VALUES (
    '66666666-6666-6666-6666-666666666666'::uuid,
    'bisi',
    '$2a$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK',
    'Bisi Okafor', 'bisi@uduxpass.com', 'scanner_operator', 'active', NOW(), NOW()
)
ON CONFLICT (username) DO NOTHING;

-- ============================================================================
-- ORGANIZERS
-- ============================================================================
INSERT INTO organizers (id, name, email, phone, website, description, logo_url, is_verified, is_active, created_at, updated_at)
VALUES
    ('a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'Afro Nation Entertainment', 'contact@afronation.com', '+234-803-123-4567',
     'https://afronation.com', 'Leading African music festival organizer',
     'https://images.unsplash.com/photo-1493225457124-a3eb161ffa5f?w=200', true, true, NOW(), NOW()),
    ('b2c3d4e5-f6a7-5b6c-9d0e-1f2a3b4c5d6e'::uuid,
     'Lagos Live Events', 'info@lagoslive.ng', '+234-805-234-5678',
     'https://lagoslive.ng', 'Premier event production in Lagos',
     'https://images.unsplash.com/photo-1514320291840-2e0a9bf2a9ae?w=200', true, true, NOW(), NOW()),
    ('11111111-1111-1111-1111-111111111111'::uuid,
     'E2E Test Organizer', 'organizer@e2etest.com', '+234-803-000-0000',
     'https://e2etest.com', 'Test organizer for E2E testing',
     'https://images.unsplash.com/photo-1540039155733-5bb30b4f5a1d?w=200', true, true, NOW(), NOW())
ON CONFLICT (id) DO NOTHING;

-- ============================================================================
-- SAMPLE EVENTS (idempotent via ON CONFLICT on organizer_id+slug)
-- ============================================================================
INSERT INTO events (
    id, organizer_id, name, slug, description,
    event_date, doors_open,
    venue_name, venue_address, venue_city, venue_state, venue_country, venue_capacity,
    event_image_url, thumbnail_url, promo_video_url, gallery_images,
    status, sale_start, sale_end,
    settings, is_active, created_at, updated_at
) VALUES
    ('f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid,
     'a1b2c3d4-e5f6-4a5b-8c9d-0e1f2a3b4c5d'::uuid,
     'Davido Live in Lagos', 'davido-live-lagos-2026',
     'Experience Davido''s electrifying performance at Eko Atlantic.',
     '2026-07-15 20:00:00+01', '2026-07-15 18:00:00+01',
     'Eko Atlantic Energy City', 'Plot 1, Eko Atlantic City', 'Lagos', 'Lagos', 'Nigeria', 50000,
     'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=800',
     'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-05-01 00:00:00+01', '2026-07-15 18:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid,
     'b2c3d4e5-f6a7-5b6c-9d0e-1f2a3b4c5d6e'::uuid,
     'Burna Boy: African Giant Lagos', 'burna-boy-african-giant-lagos-2026',
     'Burna Boy brings his African Giant show to Lagos.',
     '2026-09-20 21:00:00+01', '2026-09-20 19:00:00+01',
     'Tafawa Balewa Square', 'Race Course Road, Lagos Island', 'Lagos', 'Lagos', 'Nigeria', 60000,
     'https://images.unsplash.com/photo-1501386761578-eac5c94b800a?w=800',
     'https://images.unsplash.com/photo-1501386761578-eac5c94b800a?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-06-01 00:00:00+01', '2026-09-20 19:00:00+01',
     '{}'::jsonb, true, NOW(), NOW()),

    ('22222222-2222-2222-2222-222222222222'::uuid,
     '11111111-1111-1111-1111-111111111111'::uuid,
     'Davido Timeless Lagos — E2E Test', 'davido-timeless-lagos-e2e-test',
     'E2E test event: Davido Timeless performance at Eko Atlantic.',
     '2026-12-31 20:00:00+01', '2026-12-31 18:00:00+01',
     'Eko Atlantic Energy City', 'Plot 1, Eko Atlantic City', 'Lagos', 'Lagos', 'Nigeria', 50000,
     'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=800',
     'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=400',
     NULL, '[]'::jsonb,
     'published', '2026-01-01 00:00:00+01', '2026-12-31 18:00:00+01',
     '{}'::jsonb, true, NOW(), NOW())
ON CONFLICT (organizer_id, slug) DO NOTHING;

-- ============================================================================
-- TICKET TIERS for seed events
-- (ON CONFLICT DO NOTHING prevents duplicates on re-run)
-- ============================================================================
INSERT INTO ticket_tiers (event_id, name, description, price, quota, min_per_order, max_per_order, sale_start, sale_end, is_active, created_at, updated_at)
SELECT * FROM (VALUES
    -- Davido Lagos
    ('f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid, 'VIP Gold',       'Premium VIP experience',        150000.00, 200, 1, 6,  '2026-05-01'::timestamptz, '2026-07-15 18:00:00+01'::timestamptz, true, NOW(), NOW()),
    ('f6a7b8c9-d0e1-9f0a-3b4c-5d6e7f8a9b0c'::uuid, 'Regular',        'General admission',              30000.00, 5000, 1, 10, '2026-05-01'::timestamptz, '2026-07-15 18:00:00+01'::timestamptz, true, NOW(), NOW()),
    -- Burna Boy Lagos
    ('e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid, 'Diamond VIP',    'Front row, meet & greet',       250000.00, 100, 1, 4,  '2026-06-01'::timestamptz, '2026-09-20 19:00:00+01'::timestamptz, true, NOW(), NOW()),
    ('e1f2a3b4-c5d6-4e5f-8a9b-0c1d2e3f4a5b'::uuid, 'Regular',        'General admission',              15000.00, 8000, 1, 10, '2026-06-01'::timestamptz, '2026-09-20 19:00:00+01'::timestamptz, true, NOW(), NOW()),
    -- E2E Test event
    ('22222222-2222-2222-2222-222222222222'::uuid,  'VIP Gold',       'Premium VIP exclusive access',  150000.00, 100, 1, 10, '2026-01-01'::timestamptz, '2026-12-31 18:00:00+01'::timestamptz, true, NOW(), NOW()),
    ('22222222-2222-2222-2222-222222222222'::uuid,  'Regular',        'General admission',              30000.00, 1000, 1, 10, '2026-01-01'::timestamptz, '2026-12-31 18:00:00+01'::timestamptz, true, NOW(), NOW())
) AS v(event_id, name, description, price, quota, min_per_order, max_per_order, sale_start, sale_end, is_active, created_at, updated_at)
WHERE NOT EXISTS (
    SELECT 1 FROM ticket_tiers tt WHERE tt.event_id = v.event_id AND tt.name = v.name
);
