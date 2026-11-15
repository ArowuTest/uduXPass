//go:build integration

package payments

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	provider "github.com/uduxpass/backend/internal/infrastructure/payments"
)

func TestPaystackRefundProcessedOnlyAfterVerifiedProviderStatusPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(15)
	var migration73 bool
	if err := raw.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='073')").Scan(&migration73); err != nil || !migration73 {
		t.Fatalf("strict refund migration 073 missing: %v", err)
	}
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	orgID, eventID, tierID, adminID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	providerRefundID := int64(binary.BigEndian.Uint64(eventID[:8]) >> 1)
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
			"VALUES($1,$2,'test-hash','Finance','Admin','super_admin','[]'::jsonb,true,false)",
		adminID, "refund-finance-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Refund "+suffix[:8], "refund-e2e-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Synthetic Venue','1 Test Way','Lagos','Nigeria',2)",
		eventID, orgID, "Refund Event "+suffix[:8], "refund-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count,seating_type) "+
			"VALUES($1,$2,'Assigned',2500,2,true,true,2,0,'assigned')",
		tierID, eventID); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(eventID.String(), "refund-synthetic@uduxpass.test")
	order.TotalAmount = 5000
	order.MarkPaid()
	if err := manager.Orders().Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	line := entities.NewOrderLine(order.ID, tierID, 2, 2500)
	if err := manager.OrderLines().Create(ctx, line); err != nil {
		t.Fatal(err)
	}
	first, second, seatFirst, seatSecond := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, record := range []struct {
		id, seat uuid.UUID
		status   string
		number   int
	}{
		{first, seatFirst, "active", 1}, {second, seatSecond, "redeemed", 2},
	} {
		if _, err := raw.ExecContext(ctx,
			"INSERT INTO seats(id,event_id,ticket_tier_id,section_label,row_label,seat_number,label,status,order_id) "+
				"VALUES($1,$2,$3,'A','A',$4,$5,'sold',$6)",
			record.seat, eventID, tierID, record.number, fmt.Sprintf("A-%d", record.number), order.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := raw.ExecContext(ctx,
			"INSERT INTO tickets(id,order_line_id,serial_number,qr_code_data,status,order_id,ticket_tier_id,seat_id,seat_label) "+
				"VALUES($1,$2,$3,$4,CAST($5 AS ticket_status),$6,$7,$8,$9)",
			record.id, line.ID, "TIX-RF-"+record.id.String()[:12], "signed-synthetic-"+record.id.String(),
			record.status, order.ID, tierID, record.seat, fmt.Sprintf("A-%d", record.number)); err != nil {
			t.Fatal(err)
		}
	}
	payment := entities.NewPayment(order.ID, entities.PaymentMethodPaystack, 5000, "NGN")
	payment.SetProviderTransactionID("charge-" + uuid.New().String())
	if err := payment.MarkCompleted(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, payment); err != nil {
		t.Fatal(err)
	}

	var posts atomic.Int32
	var ref string
	var status atomic.Value
	status.Store("pending")
	handler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/transaction/verify/"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": map[string]interface{}{
				"id": int64(55001), "status": "success", "reference": *payment.ProviderTransactionID,
				"amount": int64(500000), "currency": "NGN",
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/refund":
			posts.Add(1)
			var req struct {
				Reference   string `json:"reference"`
				Transaction string `json:"transaction"`
				Amount      int64  `json:"amount"`
				Currency    string `json:"currency"`
			}
			if e := json.NewDecoder(r.Body).Decode(&req); e != nil {
				t.Errorf("bad provider request %v", e)
			}
			if req.Reference != ref || req.Transaction != *payment.ProviderTransactionID || req.Amount != 500000 || req.Currency != "NGN" {
				t.Errorf("refund initiation did not retain immutable payment source %+v", req)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": map[string]interface{}{
				"id": providerRefundID, "reference": ref, "transaction": map[string]interface{}{
					"id": int64(55001), "reference": *payment.ProviderTransactionID,
				}, "amount": int64(500000), "currency": "NGN", "status": "pending",
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/refund":
			if r.URL.Query().Get("reference") != ref {
				t.Errorf("reconciled wrong refund reference")
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": []interface{}{
				map[string]interface{}{
					"id": providerRefundID, "reference": ref, "transaction": int64(55001),
					"amount": int64(500000), "currency": "NGN", "status": status.Load().(string),
				},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer handler.Close()
	client := handler.Client()
	s := NewPaymentService(manager.Payments(), manager.Orders(), manager.OrderLines(),
		manager.Tickets(), manager.InventoryHolds(), manager.Events(), manager.Users(),
		nil, provider.NewPaystackProviderForIntegration("synthetic-key", handler.URL, client),
		manager.UnitOfWork(), nil, nil, nil)
	var wg sync.WaitGroup
	results := make(chan uuid.UUID, 12)
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			op, e := s.RequestPaystackRefund(ctx, payment.ID, "Customer cancellation after payment", &adminID)
			if e != nil {
				errs <- e
				return
			}
			results <- op.ID
		}()
	}
	wg.Wait()
	close(results)
	if len(errs) > 0 {
		t.Fatal(<-errs)
	}
	var opID uuid.UUID
	for id := range results {
		if opID == uuid.Nil {
			opID = id
		}
		if id != opID {
			t.Fatalf("concurrent Admin calls created different operations %s %s", opID, id)
		}
	}
	op, err := manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	ref = op.ProviderReference
	if op.Status != entities.RefundOperationRequested || posts.Load() != 0 {
		t.Fatalf("provider contact before durable intent op=%+v POST=%d", op, posts.Load())
	}
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Another worker may see the initiating state before the provider POST
			// becomes visible. It must return retryable, never create another POST.
			if e := s.DrivePaystackRefund(ctx, payment.ID); e != nil {
				if !strings.Contains(e.Error(), "not yet visible") {
					errs <- e
				}
			}
		}()
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Fatal(<-errs)
	}
	if posts.Load() != 1 {
		t.Fatalf("12 workers issued %d Paystack refund POSTs", posts.Load())
	}
	op, err = manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.InitiationAttempts != 1 || op.ProviderTransactionID == nil || *op.ProviderTransactionID != 55001 {
		t.Fatalf("missing immutable provider source/one attempt: %+v", op)
	}
	var pStatus, oStatus string
	var tierSold, availableSeats int
	if err := raw.QueryRowContext(ctx, "SELECT status::text FROM payments WHERE id=$1", payment.ID).Scan(&pStatus); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, "SELECT status::text FROM orders WHERE id=$1", order.ID).Scan(&oStatus); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, "SELECT sold FROM ticket_tiers WHERE id=$1", tierID).Scan(&tierSold); err != nil {
		t.Fatal(err)
	}
	if pStatus != "completed" || oStatus != "paid" || tierSold != 2 {
		t.Fatalf("pending refund prematurely returned money/inventory payment=%s order=%s sold=%d", pStatus, oStatus, tierSold)
	}

	for _, intermediate := range []string{"pending", "processing", "needs-attention"} {
		status.Store(intermediate)
		if err := s.DrivePaystackRefund(ctx, payment.ID); err != nil {
			t.Fatalf("provider intermediate %s verification: %v", intermediate, err)
		}
		state, err := manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
		if err != nil {
			t.Fatal(err)
		}
		if string(state.Status) != intermediate {
			t.Fatalf("intermediate state lost: %+v", state)
		}
		if err := raw.QueryRowContext(ctx, "SELECT status::text FROM payments WHERE id=$1", payment.ID).Scan(&pStatus); err != nil {
			t.Fatal(err)
		}
		if err := raw.QueryRowContext(ctx, "SELECT status::text FROM orders WHERE id=$1", order.ID).Scan(&oStatus); err != nil {
			t.Fatal(err)
		}
		if pStatus != "completed" || oStatus != "paid" {
			t.Fatalf("provider %s prematurely finalised Payment=%s Order=%s", intermediate, pStatus, oStatus)
		}
	}
	// Signed lifecycle webhooks are hints; an independently fetched provider
	// source remains final authority for the transition.
	_, err = s.HandleWebhook(ctx, &WebhookRequest{
		Provider: entities.PaymentMethodPaystack, Event: "refund.processing",
		Data: map[string]interface{}{"data": map[string]interface{}{
			"transaction_reference": *payment.ProviderTransactionID,
			"refund_reference":      ref,
		}},
	})
	if err != nil {
		t.Fatalf("verified refund webhook failed to reconcile by reference: %v", err)
	}
	_, err = s.HandleWebhook(ctx, &WebhookRequest{
		Provider: entities.PaymentMethodPaystack, Event: "refund.processed",
		Data: map[string]interface{}{"data": map[string]interface{}{
			"transaction_reference": *payment.ProviderTransactionID,
			"refund_reference":      "forged-ref",
		}},
	})
	if err == nil {
		t.Fatal("mismatched webhook reference was accepted")
	}

	status.Store("processed")
	if err := s.DrivePaystackRefund(ctx, payment.ID); err != nil {
		t.Fatalf("verified provider processed refund not finalized: %v", err)
	}
	if err := s.DrivePaystackRefund(ctx, payment.ID); err != nil {
		t.Fatalf("duplicate provider observation changed finality: %v", err)
	}
	if posts.Load() != 1 {
		t.Fatalf("reconciliation re-POSTed refund: %d", posts.Load())
	}
	op, err = manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != entities.RefundOperationProcessed || op.ProviderRefundID == nil || *op.ProviderRefundID != providerRefundID {
		t.Fatalf("refund operation not provider-final: %+v", op)
	}
	if err := raw.QueryRowContext(ctx, "SELECT status::text FROM payments WHERE id=$1", payment.ID).Scan(&pStatus); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, "SELECT status::text FROM orders WHERE id=$1", order.ID).Scan(&oStatus); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, "SELECT sold FROM ticket_tiers WHERE id=$1", tierID).Scan(&tierSold); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM seats WHERE order_id IS NULL AND status='available' AND id=$1", seatFirst).Scan(&availableSeats); err != nil {
		t.Fatal(err)
	}
	var consumed int
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM seats WHERE id=$1 AND order_id=$2 AND status='sold'", seatSecond, order.ID).Scan(&consumed); err != nil {
		t.Fatal(err)
	}
	var voided int
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM tickets WHERE order_id=$1 AND status='voided'", order.ID).Scan(&voided); err != nil {
		t.Fatal(err)
	}
	var committed int64
	if err := raw.QueryRowContext(ctx, "SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1", eventID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if pStatus != "refunded" || oStatus != "refunded" || tierSold != 1 ||
		availableSeats != 1 || consumed != 1 || voided != 2 || committed != 1 {
		t.Fatalf("processed refund ledger mismatch p=%s o=%s sold=%d available=%d consumed=%d voided=%d committed=%d",
			pStatus, oStatus, tierSold, availableSeats, consumed, voided, committed)
	}
	// Every independently verified provider observation is append-only.
	// A processed refund must have an auditable trail of intermediate states.
	for _, providerState := range []string{"pending", "processing", "needs-attention", "processed"} {
		var observations int
		if err := raw.QueryRowContext(ctx,
			"SELECT count(*) FROM payment_refund_observations WHERE operation_id=$1 AND provider_state=$2",
			op.ID, providerState).Scan(&observations); err != nil {
			t.Fatal(err)
		}
		if observations < 1 {
			t.Fatalf("missing immutable provider observation state=%s", providerState)
		}
	}
	var auditID uuid.UUID
	if err := raw.QueryRowContext(ctx,
		"SELECT id FROM payment_refund_observations WHERE operation_id=$1 ORDER BY observed_at DESC,id DESC LIMIT 1", op.ID,
	).Scan(&auditID); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"UPDATE payment_refund_observations SET evidence=CAST('{}' AS jsonb) WHERE id=$1", auditID,
	); err == nil {
		t.Fatal("immutable refund observation history was rewritten")
	} else {
		var pge *pq.Error
		if !errors.As(err, &pge) || pge.Code != "23514" ||
			pge.Constraint != "payment_refund_observation_append_only" {
			t.Fatalf("unexpected refund audit immutability error: %v", err)
		}
	}
	// A completed refund cannot even accept a same-status rewrite that
	// changes provider evidence, amounts, or numeric reference lineage.
	if _, err := raw.ExecContext(ctx,
		"UPDATE payment_refund_operations SET evidence=CAST('{}' AS jsonb) WHERE id=$1", op.ID,
	); err == nil {
		t.Fatal("processed financial refund evidence was mutable")
	} else {
		var pge *pq.Error
		if !errors.As(err, &pge) || pge.Code != "23514" ||
			pge.Constraint != "payment_refund_operation_finality_immutable" {
			t.Fatalf("unexpected provider refund finality guard error: %v", err)
		}
	}
	t.Logf("PG17 verified pending->processed refund + immutable audit PASS operation=%s POST=%d", op.ID, posts.Load())
}
