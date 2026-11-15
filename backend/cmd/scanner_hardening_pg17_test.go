//go:build integration

package main

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

func TestStrictMigrationsScannerHardeningPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("first strict migration replay: %v", err)
	}
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("second strict migration replay must be idempotent/checksum-clean: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var applied int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version='066'`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("migration 066 ledger rows=%d, want 1", applied)
	}

	var explicit, revision, lease bool
	if err := db.QueryRowContext(ctx, `
		SELECT
		  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='scanner_users' AND column_name='permissions_explicit'),
		  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='scanner_users' AND column_name='authority_revision'),
		  EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema='public' AND table_name='scanner_sessions' AND column_name='offline_authority_expires_at')
	`).Scan(&explicit, &revision, &lease); err != nil {
		t.Fatal(err)
	}
	if !explicit || !revision || !lease {
		t.Fatalf("scanner authority schema missing: permissions_explicit=%v authority_revision=%v offline_lease=%v", explicit, revision, lease)
	}

	var checkDef string
	if err := db.QueryRowContext(ctx, `
		SELECT pg_get_constraintdef(oid)
		FROM pg_constraint
		WHERE conrelid='public.ticket_validations'::regclass
		  AND conname='ticket_validations_validation_result_check'
	`).Scan(&checkDef); err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"scanner_inactive", "no_active_session", "event_not_assigned"} {
		if !strings.Contains(checkDef, reason) {
			t.Fatalf("scanner rejection reason %q missing from closed CHECK: %s", reason, checkDef)
		}
	}

	var uniqueValid bool
	if err := db.QueryRowContext(ctx, `
		SELECT EXISTS(
		  SELECT 1 FROM pg_indexes
		  WHERE schemaname='public'
		    AND tablename='ticket_validations'
		    AND indexname='ux_scanner_ticket_one_accepted_admission'
		)
	`).Scan(&uniqueValid); err != nil {
		t.Fatal(err)
	}
	if !uniqueValid {
		t.Fatal("accepted-admission uniqueness backstop is missing")
	}
}
