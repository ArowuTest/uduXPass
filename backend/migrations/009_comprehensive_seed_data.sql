-- Migration: 009_comprehensive_seed_data.sql
-- Purpose: Additional seed data for E2E flow testing
-- Updated to match current schema

-- ============================================================================
-- USERS (Test Users)
-- ============================================================================

INSERT INTO users (id, email, phone, first_name, last_name, password_hash, auth_provider, is_active, created_at, updated_at)
VALUES
  (gen_random_uuid(), 'john.doe@test.com',     '+2348012345678', 'John',  'Doe',     '$2a$10$rKqZ8vHxH9YjH6xH9YjH6.eKqZ8vHxH9YjH6xH9YjH6eKqZ8vHxH9Y', 'email', true, NOW(), NOW()),
  (gen_random_uuid(), 'jane.smith@test.com',   '+2348023456789', 'Jane',  'Smith',   '$2a$10$rKqZ8vHxH9YjH6xH9YjH6.eKqZ8vHxH9YjH6xH9YjH6eKqZ8vHxH9Y', 'email', true, NOW(), NOW()),
  (gen_random_uuid(), 'mike.johnson@test.com', '+2348034567890', 'Mike',  'Johnson', '$2a$10$rKqZ8vHxH9YjH6xH9YjH6.eKqZ8vHxH9YjH6xH9YjH6eKqZ8vHxH9Y', 'email', true, NOW(), NOW())
ON CONFLICT (email) DO NOTHING;

-- ============================================================================
-- ADDITIONAL EVENTS (using current schema columns)
-- ============================================================================

DO $$
DECLARE
  org1_id UUID;
  org2_id UUID;
  event1_id UUID;
  event2_id UUID;
  event3_id UUID;
BEGIN
  SELECT id INTO org1_id FROM organizers ORDER BY created_at LIMIT 1;
  SELECT id INTO org2_id FROM organizers ORDER BY created_at OFFSET 1 LIMIT 1;

  IF org1_id IS NULL THEN
    RETURN; -- No organizers yet, skip
  END IF;

  -- Event 1: Burna Boy Live in Lagos
  event1_id := gen_random_uuid();
  INSERT INTO events (
    id, organizer_id, name, slug, description, event_date, doors_open,
    venue_name, venue_address, venue_city, venue_state, venue_country,
    venue_capacity, event_image_url, thumbnail_url, gallery_images,
    sale_start, sale_end, status, settings, is_active, created_at, updated_at
  ) VALUES (
    event1_id, org1_id,
    'Burna Boy Live in Lagos (Comprehensive)', 'burna-boy-lagos-comp-2026',
    'Experience the African Giant live in concert! An unforgettable night of Afrobeats.',
    '2026-09-15 20:00:00+01', '2026-09-15 18:00:00+01',
    'Eko Convention Centre', '1-2 Eko Hotel Roundabout, Victoria Island', 'Lagos', 'Lagos', 'Nigeria',
    15000,
    'https://images.unsplash.com/photo-1501386761578-eac5c94b800a?w=800',
    'https://images.unsplash.com/photo-1501386761578-eac5c94b800a?w=400',
    '[]'::jsonb,
    NOW(), '2026-09-14 23:59:59+01', 'published', '{}'::jsonb, true, NOW(), NOW()
  ) ON CONFLICT (organizer_id, slug) DO NOTHING;

  -- Ticket Tiers for Event 1 (no 'sold' col yet — added by migration 016)
  INSERT INTO ticket_tiers (
    id, event_id, name, description, price, quota,
    min_per_order, max_per_order, sale_start, sale_end, is_active, created_at, updated_at
  ) VALUES
    (gen_random_uuid(), event1_id, 'Early Bird', 'Limited early bird tickets',      15000.00, 500,  1, 10, NOW(), '2026-05-01 23:59:59+01', true, NOW(), NOW()),
    (gen_random_uuid(), event1_id, 'Regular',    'Standard admission',              25000.00, 8000, 1, 10, NOW(), '2026-09-14 23:59:59+01', true, NOW(), NOW()),
    (gen_random_uuid(), event1_id, 'VIP',        'VIP access with premium seating', 50000.00, 1000, 1, 5,  NOW(), '2026-09-14 23:59:59+01', true, NOW(), NOW()),
    (gen_random_uuid(), event1_id, 'VVIP',       'Exclusive backstage access',     150000.00, 100,  1, 2,  NOW(), '2026-09-14 23:59:59+01', true, NOW(), NOW());

  -- Event 2: Wizkid — Made in Lagos Tour
  event2_id := gen_random_uuid();
  INSERT INTO events (
    id, organizer_id, name, slug, description, event_date, doors_open,
    venue_name, venue_address, venue_city, venue_state, venue_country,
    venue_capacity, event_image_url, thumbnail_url, gallery_images,
    sale_start, sale_end, status, settings, is_active, created_at, updated_at
  ) VALUES (
    event2_id, org1_id,
    'Wizkid - Made in Lagos Tour', 'wizkid-mil-abuja-2026',
    'Starboy brings the Made in Lagos experience to Abuja!',
    '2026-10-20 21:00:00+01', '2026-10-20 19:00:00+01',
    'Abuja Stadium', 'Area 10, Garki, Abuja', 'Abuja', 'FCT', 'Nigeria',
    25000,
    'https://images.unsplash.com/photo-1493225457124-a3eb161ffa5f?w=800',
    'https://images.unsplash.com/photo-1493225457124-a3eb161ffa5f?w=400',
    '[]'::jsonb,
    NOW(), '2026-10-19 23:59:59+01', 'published', '{}'::jsonb, true, NOW(), NOW()
  ) ON CONFLICT (organizer_id, slug) DO NOTHING;

  INSERT INTO ticket_tiers (
    id, event_id, name, description, price, quota,
    min_per_order, max_per_order, sale_start, sale_end, is_active, created_at, updated_at
  ) VALUES
    (gen_random_uuid(), event2_id, 'General Admission', 'Standing room',                        10000.00, 15000, 1, 10, NOW(), '2026-10-19 23:59:59+01', true, NOW(), NOW()),
    (gen_random_uuid(), event2_id, 'Premium',           'Reserved seating',                     30000.00, 5000,  1, 8,  NOW(), '2026-10-19 23:59:59+01', true, NOW(), NOW()),
    (gen_random_uuid(), event2_id, 'VIP Lounge',        'VIP lounge with complimentary drinks', 75000.00, 500,   1, 4,  NOW(), '2026-10-19 23:59:59+01', true, NOW(), NOW());

  -- Event 3: Davido — Timeless Concert (Port Harcourt)
  event3_id := gen_random_uuid();
  IF org2_id IS NOT NULL THEN
    INSERT INTO events (
      id, organizer_id, name, slug, description, event_date, doors_open,
      venue_name, venue_address, venue_city, venue_state, venue_country,
      venue_capacity, event_image_url, thumbnail_url, gallery_images,
      sale_start, sale_end, status, settings, is_active, created_at, updated_at
    ) VALUES (
      event3_id, org2_id,
      'Davido - Timeless Concert PH', 'davido-timeless-ph-2026',
      'OBO brings the Timeless album to life in Port Harcourt!',
      '2026-11-10 20:00:00+01', '2026-11-10 18:30:00+01',
      'Port Harcourt Pleasure Park', 'Aba Road, Port Harcourt', 'Port Harcourt', 'Rivers', 'Nigeria',
      20000,
      'https://images.unsplash.com/photo-1429962714451-bb934ecdc4ec?w=800',
      'https://images.unsplash.com/photo-1429962714451-bb934ecdc4ec?w=400',
      '[]'::jsonb,
      NOW(), '2026-11-09 23:59:59+01', 'published', '{}'::jsonb, true, NOW(), NOW()
    ) ON CONFLICT (organizer_id, slug) DO NOTHING;

    INSERT INTO ticket_tiers (
      id, event_id, name, description, price, quota,
      min_per_order, max_per_order, sale_start, sale_end, is_active, created_at, updated_at
    ) VALUES
      (gen_random_uuid(), event3_id, 'Student Ticket', 'Valid student ID required',            8000.00,   2000, 1, 4,  NOW(), '2026-11-09 23:59:59+01', true, NOW(), NOW()),
      (gen_random_uuid(), event3_id, 'Regular',        'Standard admission',                   20000.00, 12000, 1, 10, NOW(), '2026-11-09 23:59:59+01', true, NOW(), NOW()),
      (gen_random_uuid(), event3_id, 'VIP',            'VIP section with premium view',        60000.00,  1500, 1, 6,  NOW(), '2026-11-09 23:59:59+01', true, NOW(), NOW()),
      (gen_random_uuid(), event3_id, 'Diamond',        'Ultimate VIP with backstage access',  200000.00,   50,  1, 2,  NOW(), '2026-11-09 23:59:59+01', true, NOW(), NOW());
  END IF;

END $$;
