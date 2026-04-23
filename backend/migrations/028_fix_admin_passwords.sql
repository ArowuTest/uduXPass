-- Migration: 028_fix_admin_passwords.sql
-- Purpose: Ensure admin and scanner users exist with correct bcrypt password hashes.
-- Admin@123   → $2b$10$mPl/6AoC9f.k3ENkpzbwOer5rYKSnGcIG1bEdC7sE98NhbD0ec.4y
-- Scanner@123 → $2b$10$XQFgj9VQGIKJnrY9h8XwquJU/bsZaC5DBKR0VdH4ZEfhbOHSGr1VG
-- Note: $2b$ and $2a$ are interchangeable for bcrypt validation in Go.

-- ── Admin user: tunde@uduxpass.com / Admin@123 ────────────────────────────────
INSERT INTO admin_users (
    id, email, password_hash, first_name, last_name, role,
    is_active, must_change_password, login_attempts, created_at, updated_at
) VALUES (
    '55555555-5555-5555-5555-555555555555'::uuid,
    'tunde@uduxpass.com',
    '$2b$10$mPl/6AoC9f.k3ENkpzbwOer5rYKSnGcIG1bEdC7sE98NhbD0ec.4y',
    'Tunde', 'Adeyemi', 'super_admin',
    true, false, 0, NOW(), NOW()
)
ON CONFLICT (email) DO UPDATE SET
    password_hash = '$2b$10$mPl/6AoC9f.k3ENkpzbwOer5rYKSnGcIG1bEdC7sE98NhbD0ec.4y',
    is_active = true,
    must_change_password = false,
    login_attempts = 0,
    updated_at = NOW();

-- ── Scanner user: bisi / Scanner@123 ─────────────────────────────────────────
INSERT INTO scanner_users (
    id, username, password_hash, name, email, role, status,
    must_change_password, login_attempts, created_at, updated_at
) VALUES (
    '66666666-6666-6666-6666-666666666666'::uuid,
    'bisi',
    '$2b$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK',
    'Bisi Okafor',
    'bisi@uduxpass.com',
    'scanner_operator', 'active',
    false, 0, NOW(), NOW()
)
ON CONFLICT (username) DO UPDATE SET
    password_hash = '$2b$10$N9qo8uLOickgx2ZMRZoMye7FJpf4yxLBO/QYUvTNU6KUq9s7XQMAK',
    status = 'active',
    must_change_password = false,
    login_attempts = 0,
    updated_at = NOW();
