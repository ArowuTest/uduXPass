//go:build integration

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
)

func TestScannerDeviceProofPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict migrations including 069: %v", err)
	}
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("second strict migration replay: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()

	adminID := uuid.New()
	scannerID := uuid.New()
	organizerID := uuid.New()
	eventID := uuid.New()
	sessionID := uuid.New()
	deviceID := uuid.New()
	leaseID := uuid.New()
	manifestID := uuid.New()
	suffix := strings.ReplaceAll(scannerID.String(), "-", "")

	if _, err := tx.ExecContext(ctx,
		"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
			"VALUES($1,$2,'test-hash','Device','Admin','super_admin','[]'::jsonb,true,false)",
		adminID, "device-admin-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		organizerID, "Device Proof "+suffix[:8], "device-proof-"+suffix[:12],
		"device-org-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Gate Lab','1 Test Way','Lagos','Nigeria',100)",
		eventID, organizerID, "Device Event "+suffix[:8], "device-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_users(id,username,password_hash,name,email,role,permissions,permissions_explicit,authority_revision,offline_authority_epoch,status,must_change_password) "+
			"VALUES($1,$2,'test-hash','Device Scanner',$3,'lead_scanner','[\"scan_tickets\",\"bulk_scan\"]'::jsonb,true,1,1,'active',false)",
		scannerID, "devscan"+suffix[:8], "device-scanner-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_event_assignments(id,scanner_id,event_id,assigned_by,is_active) VALUES($1,$2,$3,$4,true)",
		uuid.New(), scannerID, eventID, adminID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_sessions(id,scanner_id,event_id,start_time,is_active,offline_authority_expires_at) "+
			"VALUES($1,$2,$3,clock_timestamp(),true,clock_timestamp()+interval '5 minutes')",
		sessionID, scannerID, eventID); err != nil {
		t.Fatal(err)
	}

	publicKey := make([]byte, 32)
	if _, err := rand.Read(publicKey); err != nil {
		t.Fatal(err)
	}
	fingerprint := sha256.Sum256(publicKey)
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_devices(id,scanner_id,public_key,fingerprint,label,status) VALUES($1,$2,$3,$4,'Gate A','PENDING')",
		deviceID, scannerID, publicKey, fingerprint[:]); err != nil {
		t.Fatal(err)
	}

	var epochBeforeApproval int64
	if err := tx.QueryRowContext(ctx,
		"SELECT offline_authority_epoch FROM scanner_users WHERE id=$1", scannerID).Scan(&epochBeforeApproval); err != nil {
		t.Fatal(err)
	}

	if _, err := tx.ExecContext(ctx,
		"UPDATE scanner_devices SET status='ACTIVE',approved_by=$3,approved_at=clock_timestamp() WHERE scanner_id=$1 AND id=$2",
		scannerID, deviceID, adminID); err != nil {
		t.Fatal(err)
	}
	var epochAfterApproval int64
	if err := tx.QueryRowContext(ctx,
		"SELECT offline_authority_epoch FROM scanner_users WHERE id=$1", scannerID).Scan(&epochAfterApproval); err != nil {
		t.Fatal(err)
	}
	if epochAfterApproval != epochBeforeApproval+1 {
		t.Fatalf("device approval did not fence prior leases: before=%d after=%d", epochBeforeApproval, epochAfterApproval)
	}

	manifestDigest := make([]byte, 32)
	signature := make([]byte, 64)
	if _, err := rand.Read(manifestDigest); err != nil {
		t.Fatal(err)
	}
	if _, err := rand.Read(signature); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_offline_leases(id,scanner_id,session_id,event_id,manifest_id,authority_epoch,policy_version,page_limit,ticket_count,manifest_digest,signature,issued_at,expires_at,device_id,device_key_fingerprint) "+
			"VALUES($1,$2,$3,$4,$5,$6,1,2000,0,$7,$8,clock_timestamp(),clock_timestamp()+interval '5 minutes',$9,$10)",
		leaseID, scannerID, sessionID, eventID, manifestID, epochAfterApproval,
		manifestDigest, signature, deviceID, fingerprint[:]); err != nil {
		t.Fatalf("device-bound lease insert failed: %v", err)
	}

	var boundDevice uuid.UUID
	var boundFingerprint []byte
	if err := tx.QueryRowContext(ctx,
		"SELECT device_id,device_key_fingerprint FROM scanner_offline_leases WHERE id=$1",
		leaseID).Scan(&boundDevice, &boundFingerprint); err != nil {
		t.Fatal(err)
	}
	if boundDevice != deviceID || !sameBytes(boundFingerprint, fingerprint[:]) {
		t.Fatalf("lease lost device binding: device=%s fingerprint=%x", boundDevice, boundFingerprint)
	}

	nonce := "nonce_1234567890abcdef"
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_device_nonces(device_id,nonce,expires_at) VALUES($1,$2,clock_timestamp()+interval '10 minutes')",
		deviceID, nonce); err != nil {
		t.Fatal(err)
	}
	// A deliberate SQL constraint violation aborts the current PG transaction.
	// Isolate the negative assertion in a savepoint so subsequent revocation
	// and epoch checks still exercise real database state.
	if _, err := tx.ExecContext(ctx, "SAVEPOINT nonce_replay_negative"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO scanner_device_nonces(device_id,nonce,expires_at) VALUES($1,$2,clock_timestamp()+interval '10 minutes')",
		deviceID, nonce); err == nil {
		t.Fatal("device nonce replay was accepted by PostgreSQL")
	} else {
		var pqErr *pq.Error
		if !errors.As(err, &pqErr) || pqErr.Code != "23505" {
			t.Fatalf("unexpected nonce replay rejection: %v", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT nonce_replay_negative"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT nonce_replay_negative"); err != nil {
		t.Fatal(err)
	}

	otherKey := make([]byte, 32)
	_, _ = rand.Read(otherKey)
	if _, err := tx.ExecContext(ctx, "SAVEPOINT device_identity_negative"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx,
		"UPDATE scanner_devices SET public_key=$2 WHERE id=$1", deviceID, otherKey); err == nil {
		t.Fatal("device public-key identity was mutable")
	} else {
		var pqErr *pq.Error
		if !errors.As(err, &pqErr) || pqErr.Code != "23514" || pqErr.Constraint != "scanner_device_identity_immutable" {
			t.Fatalf("unexpected device identity rejection: %v", err)
		}
	}
	if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT device_identity_negative"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT device_identity_negative"); err != nil {
		t.Fatal(err)
	}

	if _, err := tx.ExecContext(ctx,
		"UPDATE scanner_devices SET status='REVOKED',revoked_by=$3,revoked_at=clock_timestamp() WHERE scanner_id=$1 AND id=$2",
		scannerID, deviceID, adminID); err != nil {
		t.Fatal(err)
	}
	var epochAfterRevoke int64
	if err := tx.QueryRowContext(ctx,
		"SELECT offline_authority_epoch FROM scanner_users WHERE id=$1", scannerID).Scan(&epochAfterRevoke); err != nil {
		t.Fatal(err)
	}
	if epochAfterRevoke != epochAfterApproval+1 {
		t.Fatalf("device revocation did not advance authority epoch: approved=%d revoked=%d", epochAfterApproval, epochAfterRevoke)
	}

	var leaseEpoch int64
	if err := tx.QueryRowContext(ctx,
		"SELECT authority_epoch FROM scanner_offline_leases WHERE id=$1", leaseID).Scan(&leaseEpoch); err != nil {
		t.Fatal(err)
	}
	if leaseEpoch >= epochAfterRevoke {
		t.Fatalf("revoked device lease was not fenced: lease_epoch=%d current_epoch=%d", leaseEpoch, epochAfterRevoke)
	}

	var applied int
	if err := tx.QueryRowContext(ctx,
		"SELECT count(*) FROM schema_migrations WHERE version='069'").Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("migration 069 ledger rows=%d want 1", applied)
	}
}

func sameBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
