//go:build integration

package main

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
)

func TestPendingProviderEvidenceCannotClobberCompletedPaymentPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not set")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict migrations: %v", err)
	}

	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(6)
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	orgID, eventID := uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Payment Evidence "+suffix[:8], "payment-evidence-"+suffix[:12], suffix[:12]+"@uduxpass.test",
	); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Test Venue','1 Synthetic Way','Lagos','Nigeria',10)",
		eventID, orgID, "Payment Evidence "+suffix[:8], "payment-evidence-event-"+suffix[:12],
	); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = raw.Exec("DELETE FROM events WHERE id=$1", eventID)
		_, _ = raw.Exec("DELETE FROM organizers WHERE id=$1", orgID)
	})
	makePayment := func() *entities.Payment {
		t.Helper()
		order := entities.NewOrder(eventID.String(), "verification@uduxpass.test")
		if err := manager.Orders().Create(ctx, order); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = raw.Exec("DELETE FROM orders WHERE id=$1", order.ID) })
		payment := entities.NewPayment(order.ID, entities.PaymentMethodPaystack, 2500, "NGN")
		payment.SetProviderTransactionID("pays-" + uuid.New().String())
		if err := manager.Payments().Create(ctx, payment); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = raw.Exec("DELETE FROM payments WHERE id=$1", payment.ID) })
		return payment
	}

	// Adversarial negative webhook: JSONB evidence and terminal state must be
	// committed together and a duplicate may not rewrite the closed state.
	negative := makePayment()
	applied, err := manager.Payments().MarkTerminalStatusIfPending(ctx, negative.ID,
		entities.PaymentStatusFailed, map[string]interface{}{
			"event": "charge.failed", "provider_reference": *negative.ProviderTransactionID,
		})
	if err != nil || !applied {
		t.Fatalf("negative webhook failed to close pending payment: applied=%t err=%v", applied, err)
	}
	repeated, err := manager.Payments().MarkTerminalStatusIfPending(ctx, negative.ID,
		entities.PaymentStatusCancelled, map[string]interface{}{"event": "charge.abandoned"})
	if err != nil || repeated {
		t.Fatalf("duplicate negative webhook mutated closed payment: applied=%t err=%v", repeated, err)
	}
	var status, terminalEvidence string
	if err := raw.QueryRowContext(ctx,
		"SELECT status::text, provider_response->>'event' FROM payments WHERE id=$1",
		negative.ID).Scan(&status, &terminalEvidence); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || terminalEvidence != "charge.failed" {
		t.Fatalf("terminal webhook lost state/evidence: status=%s evidence=%s", status, terminalEvidence)
	}
	if _, err := manager.Payments().MarkTerminalStatusIfPending(ctx, negative.ID,
		entities.PaymentStatusCompleted, map[string]interface{}{}); err == nil {
		t.Fatal("terminal webhook route was permitted to complete a payment without provider verification")
	}

	// Positive provider settlement wins first while a slow negative network
	// verification is working from a previously fetched pending snapshot.
	winner := makePayment()
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE payments SET status='completed',provider_response=CAST($2 AS jsonb) WHERE id=$1",
		winner.ID, `{"settlement":"verified"}`); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	start := make(chan struct{})
	finished := make(chan struct{})
	var wg sync.WaitGroup
	var pendingEvidenceApplied bool
	var evidenceErr error
	wg.Add(1)
	go func() {
		defer wg.Done()
		close(start)
		pendingEvidenceApplied, evidenceErr = manager.Payments().UpdateProviderEvidenceIfPending(ctx,
			winner.ID, map[string]interface{}{"status": "pending", "negative_retry": true})
		close(finished)
	}()
	<-start
	// The two-connection write contends against tx's row lock.
	time.Sleep(100 * time.Millisecond)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	<-finished
	wg.Wait()
	if evidenceErr != nil || pendingEvidenceApplied {
		t.Fatalf("stale negative verification overwrote successful finality: applied=%t err=%v",
			pendingEvidenceApplied, evidenceErr)
	}
	var settlement string
	var stalePresent bool
	if err := raw.QueryRowContext(ctx,
		"SELECT status::text,provider_response->>'settlement',provider_response ? 'negative_retry' "+
			"FROM payments WHERE id=$1", winner.ID,
	).Scan(&status, &settlement, &stalePresent); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || settlement != "verified" || stalePresent {
		t.Fatalf("payment finality lost after negative verify: status=%s settlement=%s stale=%t",
			status, settlement, stalePresent)
	}

	// Pending evidence may be enriched safely, without changing financial
	// state or creating any Ticket.
	pending := makePayment()
	applied, err = manager.Payments().UpdateProviderEvidenceIfPending(ctx,
		pending.ID, map[string]interface{}{"provider_status": "pending", "attempt": 1})
	if err != nil || !applied {
		t.Fatalf("pending evidence update failed: applied=%t err=%v", applied, err)
	}
	var attempts int
	if err := raw.QueryRowContext(ctx,
		"SELECT status::text,(provider_response->>'attempt')::int FROM payments WHERE id=$1",
		pending.ID).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || attempts != 1 {
		t.Fatalf("pending verification changed money state or lost evidence: status=%s attempt=%d", status, attempts)
	}

	// Failed provider statuses must remain in a bounded recheck index: a
	// delayed success may later prove captured funds requiring Admin custody.
	candidates, err := manager.Payments().ListTerminalForReverification(
		ctx, time.Now().Add(-10*time.Minute), time.Now().Add(time.Minute), 100,
	)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, candidate := range candidates {
		if candidate.ID == negative.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("failed payment was lost from bounded provider re-verification")
	}
	rechecked, err := manager.Payments().RecordTerminalRecheck(ctx,
		negative.ID, map[string]interface{}{"provider_status": "failed", "recheck_source": "pg17_test"})
	if err != nil || !rechecked {
		t.Fatalf("could not record terminal reconciliation evidence: applied=%t err=%v", rechecked, err)
	}
	var terminalAttempts int
	var recheckSource string
	if err := raw.QueryRowContext(ctx,
		"SELECT status::text,reconcile_attempts,provider_response->>'recheck_source' FROM payments WHERE id=$1",
		negative.ID,
	).Scan(&status, &terminalAttempts, &recheckSource); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || terminalAttempts != 1 || recheckSource != "pg17_test" {
		t.Fatalf("terminal recheck changed provider finality: status=%s attempts=%d source=%s",
			status, terminalAttempts, recheckSource)
	}
	recent, err := manager.Payments().ListTerminalForReverification(
		ctx, time.Now().Add(-10*time.Minute), time.Now().Add(-time.Minute), 100,
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range recent {
		if item.ID == negative.ID {
			t.Fatal("terminal provider verification was selected again inside the retry backoff")
		}
	}
}
