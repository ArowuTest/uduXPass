-- Migration: 014_e2e_test_seed_data.sql
-- Description: Seed data for E2E testing (Admin Setup → User Purchase → Gate Validation)
-- Updated to match current schema

BEGIN;

-- ============================================================================
-- ADMIN USERS
-- ============================================================================
-- tunde@uduxpass.com / Admin@123
INSERT INTO admin_users (id, email, password_hash, first_name, last_name, role, is_active, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'tunde@uduxpass.com', '$2a$10$rKqZ8vHxH9YjH6xH9YjH6.eKqZ8vHxH9YjH6xH9YjH6eKqZ8vHxH9Y', 'Tunde', 'Adeyemi', 'super_admin', true, NOW(), NOW())
ON CONFLICT (email) DO NOTHING;

-- ============================================================================
-- SCANNER USERS
-- ============================================================================
-- bisi / Scanner@123  (hash: $2a$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK)
-- bisi / Scanner@123  (hash: $2a$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK)
INSERT INTO scanner_users (id, username, password_hash, name, email, role, status, created_at, updated_at)
VALUES 
    (gen_random_uuid(), 'bisi',        '$2a$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK', 'Bisi Okafor',    'bisi@uduxpass.com',        'scanner_operator', 'active', NOW(), NOW()),
    (gen_random_uuid(), 'scanner2',    '$2a$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK', 'Chinedu Eze',    'scanner2@uduxpass.com',    'scanner_operator', 'active', NOW(), NOW()),
    (gen_random_uuid(), 'supervisor1', '$2a$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK', 'Amaka Nwosu',    'supervisor1@uduxpass.com', 'supervisor',       'active', NOW(), NOW())
ON CONFLICT (username) DO NOTHING;

-- ============================================================================
-- E2E TEST ORGANIZER
-- ============================================================================
INSERT INTO organizers (id, name, email, phone, website, description, logo_url, is_verified, is_active, created_at, updated_at)
VALUES
    ('11111111-1111-1111-1111-111111111111'::uuid, 'E2E Test Organizer', 'organizer@e2etest.com', '+234-803-000-0000',
     'https://e2etest.com', 'Test organizer for E2E testing',
     'https://images.unsplash.com/photo-1540039155733-5bb30b4f5a1d?w=200', true, true, NOW(), NOW())
ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, updated_at = NOW();

-- ============================================================================
-- E2E TEST EVENT  (current schema: doors_open, event_image_url, thumbnail_url, gallery_images, settings)
-- ============================================================================
INSERT INTO events (
    id, organizer_id, tour_id, name, slug, description,
    event_date, doors_open,
    venue_name, venue_address, venue_city, venue_state, venue_country, venue_capacity,
    event_image_url, thumbnail_url, promo_video_url, gallery_images,
    status, sale_start, sale_end,
    settings, is_active, created_at, updated_at
)
VALUES (
    '22222222-2222-2222-2222-222222222222'::uuid,
    '11111111-1111-1111-1111-111111111111'::uuid,
    NULL,
    'Davido Timeless Lagos — E2E Test',
    'davido-timeless-lagos-e2e-test',
    'E2E test event: Davido Timeless performance at Eko Atlantic.',
    '2026-12-31 20:00:00+01', '2026-12-31 18:00:00+01',
    'Eko Atlantic Energy City', 'Plot 1, Eko Atlantic City', 'Lagos', 'Lagos', 'Nigeria', 50000,
    'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=800',
    'https://images.unsplash.com/photo-1470229722913-7c0e2dbbafd3?w=400',
    NULL, '[]'::jsonb,
    'published', '2026-01-01 00:00:00+01', '2026-12-31 18:00:00+01',
    '{}'::jsonb, true, NOW(), NOW()
)
ON CONFLICT (organizer_id, slug) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description,
    updated_at = NOW();

-- ============================================================================
-- TICKET TIERS FOR E2E TEST EVENT
-- (current schema: quota col; sold added later by migration 016)
-- ============================================================================
INSERT INTO ticket_tiers (
    id, event_id, name, description, price, quota,
    sale_start, sale_end, min_per_order, max_per_order, is_active, created_at, updated_at
)
VALUES
    ('33333333-3333-3333-3333-333333333333'::uuid,
     '22222222-2222-2222-2222-222222222222'::uuid,
     'VIP Gold', 'Premium VIP experience with exclusive access and amenities',
     150000.00, 100,
     '2026-01-01 00:00:00+01', '2026-12-31 18:00:00+01', 1, 10, true, NOW(), NOW()),

    ('44444444-4444-4444-4444-444444444444'::uuid,
     '22222222-2222-2222-2222-222222222222'::uuid,
     'Regular', 'General admission with great views of the stage',
     30000.00, 1000,
     '2026-01-01 00:00:00+01', '2026-12-31 18:00:00+01', 1, 10, true, NOW(), NOW())
ON CONFLICT (id) DO UPDATE SET
    name = EXCLUDED.name,
    price = EXCLUDED.price,
    quota = EXCLUDED.quota,
    updated_at = NOW();

COMMIT;
