//go:build integration

package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
)

func TestTicketEmailRecipientReceiptsPartialRetryPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("isolated PostgreSQL17 not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("M082 strict migrations: %v", err)
	}
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("M082 checksum replay: %v", err)
	}
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	first := entities.NewGoogleUser("receipt-"+uuid.NewString()+"@uduxpass.test", "Delivery", "First")
	second := entities.NewGoogleUser("receipt-"+uuid.NewString()+"@uduxpass.test", "Delivery", "Second")
	for _, user := range []*entities.User{first, second} {
		if err := manager.Users().Create(ctx, user); err != nil {
			t.Fatal(err)
		}
	}
	job := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, uuid.New())
	if err := manager.DeliveryJobs().Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	claimed, err := manager.DeliveryJobs().ClaimAvailable(ctx, "delivery-worker-A", 10, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var leased *entities.DeliveryJob
	for _, entry := range claimed {
		if entry.ID == job.ID {
			leased = entry
			break
		}
	}
	if leased == nil {
		t.Fatal("new pending email job was not durably leased")
	}
	if err := manager.DeliveryJobs().RecordRecipientSent(ctx, job.ID, first.ID, "stolen-worker", leased.Attempts, *first.Email); err == nil {
		t.Fatal("wrong worker was able to forge recipient email receipt")
	}
	if err := manager.DeliveryJobs().RecordRecipientSent(ctx, job.ID, first.ID, "delivery-worker-A", leased.Attempts+1, *first.Email); err == nil {
		t.Fatal("wrong claim attempt was able to forge receipt")
	}
	if err := manager.DeliveryJobs().RecordRecipientSent(ctx, job.ID, first.ID, "delivery-worker-A", leased.Attempts, *first.Email); err != nil {
		t.Fatal(err)
	}
	if err := manager.DeliveryJobs().RecordRecipientSent(ctx, job.ID, first.ID, "delivery-worker-A", leased.Attempts, *first.Email); err != nil {
		t.Fatalf("same receipt replay must be idempotent: %v", err)
	}
	seen, err := manager.DeliveryJobs().ListRecipientReceipts(ctx, job.ID)
	if err != nil || len(seen) != 1 || !seen[first.ID] || seen[second.ID] {
		t.Fatalf("partial acceptance not durable: %+v %v", seen, err)
	}
	if err := manager.DeliveryJobs().MarkRetry(ctx, job.ID, "delivery-worker-A", time.Now().Add(-time.Second), "second recipient offline", false); err != nil {
		t.Fatal(err)
	}
	next, err := manager.DeliveryJobs().ClaimAvailable(ctx, "delivery-worker-B", 10, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var resumed *entities.DeliveryJob
	for _, entry := range next {
		if entry.ID == job.ID {
			resumed = entry
			break
		}
	}
	if resumed == nil || resumed.Attempts != leased.Attempts+1 {
		t.Fatalf("recipient retry lease mismatch %+v", resumed)
	}
	if err := manager.DeliveryJobs().RecordRecipientSent(ctx, job.ID, second.ID, "delivery-worker-A", leased.Attempts, *second.Email); err == nil {
		t.Fatal("stale claim recorded recipient after lease was reclaimed")
	}
	seen, err = manager.DeliveryJobs().ListRecipientReceipts(ctx, job.ID)
	if err != nil || len(seen) != 1 || !seen[first.ID] {
		t.Fatal("retry lost prior recipient SMTP acceptance")
	}
	if err := manager.DeliveryJobs().RecordRecipientSent(ctx, job.ID, second.ID, "delivery-worker-B", resumed.Attempts, *second.Email); err != nil {
		t.Fatal(err)
	}
	if err := manager.DeliveryJobs().MarkCompleted(ctx, job.ID, "delivery-worker-B"); err != nil {
		t.Fatal(err)
	}
	seen, err = manager.DeliveryJobs().ListRecipientReceipts(ctx, job.ID)
	if err != nil || len(seen) != 2 || !seen[first.ID] || !seen[second.ID] {
		t.Fatalf("two recipients did not converge %+v %v", seen, err)
	}
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var digest []byte
	if err := raw.QueryRowContext(ctx, "SELECT address_sha256 FROM ticket_delivery_recipient_receipts WHERE job_id=$1 AND recipient_user_id=$2", job.ID, first.ID).Scan(&digest); err != nil {
		t.Fatal(err)
	}
	want := sha256.Sum256([]byte(strings.ToLower(*first.Email)))
	if len(digest) != 32 || string(digest) != string(want[:]) {
		t.Fatal("recipient email not stored as one-way digest")
	}
	for _, query := range []string{
		"UPDATE ticket_delivery_recipient_receipts SET accepted_at=now() WHERE job_id=$1",
		"DELETE FROM ticket_delivery_recipient_receipts WHERE job_id=$1",
	} {
		_, err := raw.ExecContext(ctx, query, job.ID)
		var pgErr *pq.Error
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.Constraint != "ticket_delivery_recipient_receipts_immutable" {
			t.Fatalf("recipient delivery audit unexpectedly mutable: %v", err)
		}
	}
	t.Log("PG17 M082 recipient receipt dedup, partial failure/retry, claim fencing and immutable privacy audit PASS")
}
