//go:build integration

package payments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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
	infra "github.com/uduxpass/backend/internal/infrastructure/payments"
	"github.com/uduxpass/backend/internal/usecases/events"
	"github.com/uduxpass/backend/internal/usecases/orders"
)

type payerTestTransport func(*http.Request) (*http.Response, error)

func (f payerTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPaymentInitiationAuthorityPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	org := uuid.New()
	suffix := strings.ReplaceAll(org.String(), "-", "")[:12]
	if _, err = db.ExecContext(ctx, "INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)", org, "Payer Test "+suffix, "payer-"+suffix, suffix+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	event := entities.NewEvent(org, "Payer Event "+suffix, "payer-event-"+suffix, time.Now().UTC().Add(7*24*time.Hour), "Test Venue", "1 Test Way", "Lagos", "Nigeria")
	event.EnablePaystack = true
	event.EnableMomo = true
	if err = m.Events().Create(ctx, event); err != nil {
		t.Fatal(err)
	}
	tier := entities.NewTicketTier(event.ID, "General Admission", 2500)
	if err = tier.SetQuota(20); err != nil {
		t.Fatal(err)
	}
	if err = m.TicketTiers().Create(ctx, tier); err != nil {
		t.Fatal(err)
	}
	creator := events.NewEventService(m.Events(), m.Tours(), m.Organizers(), m.TicketTiers(), m.UnitOfWork(), nil)
	if _, err = creator.PublishEvent(ctx, &events.PublishEventRequest{EventID: event.ID}); err != nil {
		t.Fatal(err)
	}
	buyer := entities.NewGoogleUser("buyer-"+suffix+"@uduxpass.test", "Payer", "Test")
	if err = m.Users().Create(ctx, buyer); err != nil {
		t.Fatal(err)
	}
	// Simulate a phone-verified account with an unverified email, not an email-verified account.
	if _, err = db.ExecContext(ctx, "UPDATE users SET email_verified=false,phone_verified=true WHERE id=$1", buyer.ID); err != nil {
		t.Fatal(err)
	}
	osvc := orders.NewOrderService(m.Orders(), m.OrderLines(), m.InventoryHolds(), m.Events(), m.TicketTiers(), m.Users(), m.UnitOfWork(), nil)
	reserve := func() uuid.UUID {
		t.Helper()
		r, e := osvc.CreateOrder(ctx, &orders.CreateOrderRequest{UserID: buyer.ID, EventID: event.ID, OrderLines: []orders.CreateOrderLineItem{{TicketTierID: tier.ID, Quantity: 1, Beneficiaries: []orders.BeneficiaryReference{{Self: true}}}}})
		if e != nil {
			t.Fatal(e)
		}
		return r.Order.ID
	}
	id := reserve()
	svc := func(key string) *PaymentService {
		return NewPaymentService(m.Payments(), m.Orders(), m.OrderLines(), m.Tickets(), m.InventoryHolds(), m.Events(), m.Users(), nil, *infra.NewPaystackProvider(key), m.UnitOfWork(), nil, nil, nil)
	}
	count := func(id uuid.UUID) int {
		t.Helper()
		var n int
		if e := db.QueryRowContext(ctx, "SELECT count(*) FROM payments WHERE order_id=$1", id).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	req := &InitiatePaymentRequest{OrderID: id, UserID: buyer.ID, PaymentMethod: entities.PaymentMethodPaystack, CustomerInfo: PaymentCustomerInfo{Email: "attacker@example.test", FirstName: "Untrusted"}}
	rule := func(err error, want string) {
		t.Helper()
		var b *entities.BusinessRuleError
		if !errors.As(err, &b) || b.Rule != want {
			t.Fatalf("expected %s, got %v", want, err)
		}
	}
	// Replace the default transport only for this non-parallel integration test.
	// Every request is intercepted; no provider network access is possible.
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	var posts atomic.Int32
	var email atomic.Value
	var mode atomic.Int32
	http.DefaultTransport = payerTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.Path != "/transaction/initialize" {
			return nil, fmt.Errorf("unexpected provider request")
		}
		posts.Add(1)
		var p map[string]any
		if e := json.NewDecoder(r.Body).Decode(&p); e != nil {
			return nil, e
		}
		email.Store(p["email"])
		if mode.Load() == 1 {
			return nil, io.ErrUnexpectedEOF
		}
		if mode.Load() == 2 {
			p["reference"] = "wrong-provider-reference"
		}
		body, _ := json.Marshal(map[string]any{"status": true, "data": map[string]any{"reference": p["reference"], "authorization_url": "https://checkout.paystack.com/test-only", "access_code": "test-only"}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})
	_, err = svc("").InitiatePayment(ctx, req)
	rule(err, "payment_provider_unavailable")
	_, err = svc("test-only").InitiatePayment(ctx, req)
	rule(err, "payer_email_verification_required")
	if posts.Load() != 0 || count(id) != 0 {
		t.Fatal("rejected preflight persisted or called provider")
	}
	if _, err = db.ExecContext(ctx, "UPDATE users SET email_verified=true WHERE id=$1", buyer.ID); err != nil {
		t.Fatal(err)
	}
	// Separate service instances and connections compete for the same order.
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); _, e := svc("test-only").InitiatePayment(ctx, req); results <- e }()
	}
	wg.Wait()
	close(results)
	success := 0
	for e := range results {
		if e == nil {
			success++
		} else {
			rule(e, "payment_in_progress")
		}
	}
	if success != 1 || posts.Load() != 1 || count(id) != 1 || email.Load() != *buyer.Email {
		t.Fatalf("payment authority failed success=%d posts=%d rows=%d", success, posts.Load(), count(id))
	}
	// The actual verified buyer, not the client or attendee, reached Paystack.
	var ref string
	if err = db.QueryRowContext(ctx, "SELECT provider_transaction_id FROM payments WHERE order_id=$1", id).Scan(&ref); err != nil || ref == "" {
		t.Fatalf("missing deterministic provider reference: %v", err)
	}
	// Bypass the application: the physical database must independently deny
	// duplicate pending orders and duplicate provider references.
	for _, tc := range []struct{ status, ref, constraint string }{
		{"pending", uuid.NewString(), "idx_payments_one_pending_per_order"},
		{"failed", ref, "idx_payments_unique_provider_tx"},
	} {
		_, e := db.ExecContext(ctx, "INSERT INTO payments(id,order_id,provider,provider_transaction_id,amount,currency,status) VALUES($1,$2,'paystack',$3,2500,'NGN',$4)", uuid.New(), id, tc.ref, tc.status)
		var pqErr *pq.Error
		if !errors.As(e, &pqErr) || pqErr.Code != "23505" || pqErr.Constraint != tc.constraint {
			t.Fatalf("database failed to enforce %s: %v", tc.constraint, e)
		}
	}
	// A lost acknowledgement or wrong provider reference is not evidence
	// that no payment was initiated. Retrying must not create a second POST.
	for _, kind := range []int32{1, 2} {
		mode.Store(kind)
		req.OrderID = reserve()
		before := posts.Load()
		_, e := svc("test-only").InitiatePayment(ctx, req)
		if !errors.Is(e, infra.ErrPaystackInitiationUncertain) {
			t.Fatalf("uncertain initiation not detected: %v", e)
		}
		var state string
		if e = db.QueryRowContext(ctx, "SELECT status FROM payments WHERE order_id=$1", req.OrderID).Scan(&state); e != nil || state != "pending" {
			t.Fatalf("uncertain payment not preserved: %s %v", state, e)
		}
		_, e = svc("test-only").InitiatePayment(ctx, req)
		rule(e, "payment_in_progress")
		if posts.Load() != before+1 || count(req.OrderID) != 1 {
			t.Fatal("uncertain payment retry duplicated provider initiation")
		}
	}
}
