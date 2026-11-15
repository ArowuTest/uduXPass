//go:build integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	pgadapters "github.com/uduxpass/backend/internal/infrastructure/database/postgres"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPaystackRefundUniqueClaimAndInitiationPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL missing")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(12)
	// The Admin release switch must default OFF even when a fresh schema is
	// fully migrated and a refund operation can be stored safely.
	var releaseFlag string
	if err := db.QueryRowContext(ctx,
		"SELECT value FROM system_settings WHERE key='paystack_refund_enabled'").Scan(&releaseFlag); err != nil {
		t.Fatalf("missing Paystack refund release policy: %v", err)
	}
	if releaseFlag != "false" {
		t.Fatalf("Paystack refunds were enabled before independent acceptance: %q", releaseFlag)
	}
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	orgID, eventID, adminID := uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	if _, err := db.ExecContext(ctx,
		"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
			"VALUES($1,$2,'test-hash','Refund','Admin','super_admin','[]'::jsonb,true,false)",
		adminID, "refund-op-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Refund Op "+suffix[:8], "refund-op-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Synthetic','1 Test Way','Lagos','Nigeria',20)",
		eventID, orgID, "Refund Op "+suffix[:8], "refund-op-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(eventID.String(), "paystack-refund@uduxpass.test")
	order.TotalAmount = 2500
	order.MarkPaid()
	if err := manager.Orders().Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	p := entities.NewPayment(order.ID, entities.PaymentMethodPaystack, 2500, "NGN")
	p.SetProviderTransactionID("pays-" + uuid.New().String())
	if err := p.MarkCompleted(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, p); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	results := make(chan bool, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			op, e := entities.NewRefundOperation(p, adminID, "Customer cancellation confirmed by Admin")
			if e != nil {
				errs <- e
				return
			}
			actual, created, e := manager.Payments().ClaimRefundOperation(ctx, op)
			if e != nil {
				errs <- e
				return
			}
			if actual.PaymentID != p.ID || actual.PaymentReference != *p.ProviderTransactionID {
				errs <- errors.New("refund operation source identity changed")
				return
			}
			results <- created
		}()
	}
	wg.Wait()
	close(results)
	if len(errs) > 0 {
		t.Fatal(<-errs)
	}
	created := 0
	for ok := range results {
		if ok {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("12 concurrent refund claims created %d operations, want exactly one", created)
	}
	op, err := manager.Payments().GetRefundOperationByPayment(ctx, p.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != entities.RefundOperationRequested || op.InitiationAttempts != 0 {
		t.Fatalf("refund claim premature provider finality: %+v", op)
	}
	initiated := make(chan bool, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			claimed, e := manager.Payments().ClaimRefundInitiation(ctx, op.ID, 123456)
			if e != nil {
				errs <- e
				return
			}
			initiated <- claimed
		}()
	}
	wg.Wait()
	close(initiated)
	if len(errs) > 0 {
		t.Fatal(<-errs)
	}
	count := 0
	for claimed := range initiated {
		if claimed {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("12 concurrent workers gained %d refund POST rights, want exactly one", count)
	}
	op, err = manager.Payments().GetRefundOperationByPayment(ctx, p.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.InitiationAttempts != 1 || op.Status != entities.RefundOperationInitiating ||
		op.ProviderTransactionID == nil || *op.ProviderTransactionID != 123456 {
		t.Fatalf("verified payment source wasn't durably pinned before provider IO: %+v", op)
	}
	stale, err := manager.Payments().ListRefundOperationsForCheck(ctx, time.Now().Add(time.Minute), 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range stale {
		if row.ID == op.ID {
			found = true
		}
	}
	if !found {
		t.Fatal("initiating refund lost from post-ACK reconciliation queue")
	}
	// Fault-injection: an audit INSERT failure must roll back the same
	// provider-state UPDATE, never silently leaving a changed refund state
	// without immutable evidence. Create the rejecting constraint inside
	// this one disposable test transaction and roll the DDL back afterward.
	testTx, err := manager.GetDB().BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testTx.ExecContext(ctx,
		"ALTER TABLE payment_refund_observations ADD CONSTRAINT test_reject_refund_observation CHECK (false) NOT VALID"); err != nil {
		_ = testTx.Rollback()
		t.Fatal(err)
	}
	locked, err := pgadapters.NewPaymentRepositoryWithTx(testTx).
		GetRefundOperationByPayment(ctx, p.ID, true)
	if err != nil {
		_ = testTx.Rollback()
		t.Fatal(err)
	}
	locked.Status = entities.RefundOperationPending
	locked.Evidence = entities.JSONB{"provider_state": "pending", "source": "audit-fault-injection"}
	if err := pgadapters.NewPaymentRepositoryWithTx(testTx).
		UpdateRefundOperation(ctx, locked); err == nil {
		_ = testTx.Rollback()
		t.Fatal("refund state changed without successful immutable audit insertion")
	}
	if err := testTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	current, err := manager.Payments().GetRefundOperationByPayment(ctx, p.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != entities.RefundOperationInitiating {
		t.Fatalf("failed audit write left changed provider refund state: %+v", current)
	}
	var unexpected int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM payment_refund_observations WHERE operation_id=$1", op.ID,
	).Scan(&unexpected); err != nil {
		t.Fatal(err)
	}
	if unexpected != 0 {
		t.Fatalf("failed audit write persisted %d partial refund observations", unexpected)
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx,
		"UPDATE payment_refund_operations SET provider_reference='forged-reference' WHERE id=$1", op.ID)
	var pe *pq.Error
	if !errors.As(err, &pe) || pe.Code != "23514" || pe.Constraint != "payment_refund_operation_identity_immutable" {
		t.Fatalf("refund reference could be mutated: %v", err)
	}
	t.Logf("PG17 refund operation claim/POST-once and identity fence PASS id=%s", op.ID)
}
