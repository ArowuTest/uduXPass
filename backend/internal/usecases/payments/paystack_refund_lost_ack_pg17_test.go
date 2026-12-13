//go:build integration

package payments

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	provider "github.com/uduxpass/backend/internal/infrastructure/payments"
)

func TestPaystackRefundLostInitiationAckAndFailedProviderStatePG17(t *testing.T) {
	t.Run("lost POST acknowledgement", func(t *testing.T) { testRefundUnconfirmedProvider(t, false) })
	t.Run("processed POST but verification unavailable", func(t *testing.T) { testRefundUnconfirmedProvider(t, true) })
}
func testRefundUnconfirmedProvider(t *testing.T, processedAck bool) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	admin, org, event := uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(event.String(), "-", "")
	providerRefundID := int64(binary.BigEndian.Uint64(event[:8]) >> 1)
	if _, err := db.ExecContext(ctx,
		"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
			"VALUES($1,$2,'test-hash','Refund','Admin','super_admin','[]'::jsonb,true,false)",
		admin, "ack-refund-"+suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		org, "Refund ACK "+suffix[:8], "refund-ack-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Test Venue','1 Test Way','Lagos','Nigeria',10)",
		event, org, "Lost ACK "+suffix[:8], "lost-ack-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(event.String(), "refund-ack@uduxpass.test")
	order.TotalAmount = 2000
	order.MarkPaid()
	if err := manager.Orders().Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	payment := entities.NewPayment(order.ID, entities.PaymentMethodPaystack, 2000, "NGN")
	payment.SetProviderTransactionID("ack-" + uuid.New().String())
	if err := payment.MarkCompleted(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Payments().Create(ctx, payment); err != nil {
		t.Fatal(err)
	}
	var postCount atomic.Int32
	var visible atomic.Bool
	refundReference := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/transaction/verify/"):
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": map[string]interface{}{
				"id": int64(65003), "status": "success", "reference": *payment.ProviderTransactionID,
				"amount": int64(200000), "currency": "NGN",
			}})
		case r.Method == "POST" && r.URL.Path == "/refund":
			postCount.Add(1)
			if processedAck {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": map[string]interface{}{
					"id": providerRefundID, "reference": refundReference,
					"transaction": map[string]interface{}{"id": int64(65003), "reference": *payment.ProviderTransactionID},
					"amount":      int64(200000), "currency": "NGN", "status": "processed",
				}})
				return
			}
			// Provider accepted the request but the network response disappeared.
			if hijack, ok := w.(http.Hijacker); ok {
				conn, _, e := hijack.Hijack()
				if e == nil {
					_ = conn.Close()
					return
				}
			}
			http.Error(w, "provider accepted, caller lost reply", http.StatusBadGateway)
		case r.Method == "GET" && r.URL.Path == "/refund":
			if r.URL.Query().Get("reference") != refundReference {
				t.Errorf("reconciliation looked up a different provider reference")
			}
			data := []interface{}{}
			if visible.Load() {
				data = append(data, map[string]interface{}{
					"id": providerRefundID, "reference": refundReference,
					"transaction": int64(65003), "amount": int64(200000), "currency": "NGN",
					"status": "failed",
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": data})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	s := NewPaymentService(manager.Payments(), manager.Orders(), manager.OrderLines(),
		manager.Tickets(), manager.InventoryHolds(), manager.Events(), manager.Users(),
		nil, provider.NewPaystackProviderForIntegration("synthetic-key", server.URL, server.Client()),
		manager.UnitOfWork(), nil, nil, nil)
	op, err := s.RequestPaystackRefund(ctx, payment.ID, "Cancellation requested with lost provider reply", &admin)
	if err != nil {
		t.Fatal(err)
	}
	refundReference = op.ProviderReference
	err = s.DrivePaystackRefund(ctx, payment.ID)
	if err == nil {
		t.Fatal("simulated lost POST acknowledgement was incorrectly treated as confirmed")
	}
	if processedAck && !errors.Is(err, provider.ErrRefundReferenceNotFound) {
		t.Fatalf("processed POST without independent verification must preserve provider lookup error: %v", err)
	}
	if postCount.Load() != 1 {
		t.Fatalf("lost ACK triggered %d POSTs", postCount.Load())
	}
	op, err = manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != entities.RefundOperationInitiating ||
		op.InitiationAttempts != 1 || op.ProviderTransactionID == nil || *op.ProviderTransactionID != 65003 {
		t.Fatalf("lost ACK was not durably fenced before provider IO %+v", op)
	}
	err = s.DrivePaystackRefund(ctx, payment.ID)
	if !errors.Is(err, provider.ErrRefundReferenceNotFound) {
		t.Fatalf("missing provider record incorrectly finalized financial state: %v", err)
	}
	if postCount.Load() != 1 {
		t.Fatal("retry on ambiguous ACK issued a second refund POST")
	}
	if err := s.flagUnconfirmedRefundForReview(ctx, payment.ID, 0); err != nil {
		t.Fatal(err)
	}
	op, err = manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != entities.RefundOperationReviewRequired {
		t.Fatalf("unconfirmed provider acknowledgement not marked for Finance review: %+v", op)
	}
	visible.Store(true)
	if err := s.DrivePaystackRefund(ctx, payment.ID); err != nil {
		t.Fatalf("late provider status was not recovered using original refund reference: %v", err)
	}
	op, err = manager.Payments().GetRefundOperationByPayment(ctx, payment.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != entities.RefundOperationFailed || postCount.Load() != 1 {
		t.Fatalf("failed refund led to double POST or false refund: %+v POST=%d", op, postCount.Load())
	}
	var paymentStatus, orderStatus string
	if err := db.QueryRowContext(ctx, "SELECT status::text FROM payments WHERE id=$1",
		payment.ID).Scan(&paymentStatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT status::text FROM orders WHERE id=$1",
		order.ID).Scan(&orderStatus); err != nil {
		t.Fatal(err)
	}
	if paymentStatus != "completed" || orderStatus != "paid" {
		t.Fatalf("failed external refund incorrectly returned money: %s %s", paymentStatus, orderStatus)
	}
	if err := s.DrivePaystackRefund(ctx, payment.ID); err != nil {
		t.Fatal(err)
	}
	if postCount.Load() != 1 {
		t.Fatal("terminal failed refund was re-initiated")
	}
	t.Logf("PG17 lost ACK -> review -> late failed provider evidence PASS op=%s POST=1", op.ID)
}
