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

	// A provider that still reports pending after the configured age has
	// not rejected the original payment. Never authorize another POST.
	req.OrderID = reserve()
	mode.Store(1)
	before := posts.Load()
	_, err = svc("test-only").InitiatePayment(ctx, req)
	if !errors.Is(err, infra.ErrPaystackInitiationUncertain) {
		t.Fatalf("expected lost initiation acknowledgement: %v", err)
	}
	var agedID uuid.UUID
	if err = db.QueryRowContext(ctx, "UPDATE payments SET created_at=now()-interval '2 hours' WHERE order_id=$1 RETURNING id", req.OrderID).Scan(&agedID); err != nil {
		t.Fatal(err)
	}
	var verificationStatus = "pending"
	http.DefaultTransport = payerTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/transaction/verify/"+agedID.String() {
			return nil, fmt.Errorf("unexpected provider request: %s", r.Method)
		}
		body, _ := json.Marshal(map[string]any{"status": true, "data": map[string]any{"reference": agedID.String(), "status": verificationStatus, "amount": 250000, "currency": "NGN"}})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}, nil
	})
	aged, err := m.Payments().GetByID(ctx, agedID)
	if err != nil {
		t.Fatal(err)
	}
	svc("test-only").reconcilePayment(ctx, aged, time.Hour)
	aged, err = m.Payments().GetByID(ctx, agedID)
	if err != nil || aged.Status != entities.PaymentStatusPending {
		t.Fatalf("elapsed time incorrectly released financial custody: status=%v err=%v", aged.Status, err)
	}
	_, err = svc("test-only").InitiatePayment(ctx, req)
	rule(err, "payment_in_progress")
	if count(req.OrderID) != 1 || posts.Load() != before+1 {
		t.Fatal("aged pending payment allowed duplicate initiation")
	}
	recovery, err := svc("test-only").UnresolvedPaymentsForBuyer(ctx, req.OrderID, buyer.ID)
	if err != nil || len(recovery) != 1 || recovery[0].PaymentID != agedID || !recovery[0].Overdue || recovery[0].ResolutionRequired {
		t.Fatalf("incorrect buyer recovery projection: %+v %v", recovery, err)
	}
	if _, err = svc("test-only").UnresolvedPaymentsForBuyer(ctx, req.OrderID, uuid.New()); err == nil {
		t.Fatal("foreign buyer obtained payment recovery")
	}
	if aged.ReconciledAt == nil || aged.ReconcileAttempts < 1 {
		t.Fatal("pending reconciliation did not record a retry")
	}
	eligible, err := m.Payments().ListStalePending(ctx, time.Now().Add(-time.Minute), 500)
	if err != nil {
		t.Fatal(err)
	}
	for _, candidate := range eligible {
		if candidate.ID == agedID {
			t.Fatal("just-reconciled payment immediately reselected")
		}
	}
	// Explicit provider failure, not elapsed time, releases the pending fence.
	verificationStatus = "failed"
	svc("test-only").reconcilePayment(ctx, aged, time.Hour)
	aged, err = m.Payments().GetByID(ctx, agedID)
	if err != nil || aged.Status != entities.PaymentStatusFailed {
		t.Fatalf("verified failure not applied: %v", err)
	}
	// A later verified capture on that negative payment must block another
	// initiation until supervised financial resolution, even without a pending row.
	if _, _, _, err = svc("test-only").completeVerifiedPayment(ctx, agedID, map[string]interface{}{"status": "success"}); err != nil {
		t.Fatal(err)
	}
	recovery, err = svc("test-only").UnresolvedPaymentsForBuyer(ctx, req.OrderID, buyer.ID)
	if err != nil || len(recovery) != 1 || !recovery[0].ResolutionRequired {
		t.Fatalf("captured funds absent from recovery projection: %+v %v", recovery, err)
	}
	_, err = svc("test-only").InitiatePayment(ctx, req)
	rule(err, "payment_in_progress")
	if count(req.OrderID) != 1 {
		t.Fatal("unresolved captured funds allowed another payment row")
	}

	// MoMo discount and lost acknowledgement: inspect the committed row from
	// another connection at the instant the simulated provider receives the POST.
	if _, err = db.ExecContext(ctx, "UPDATE events SET momo_discount_enabled=true,momo_discount_percent=12.5 WHERE id=$1", event.ID); err != nil {
		t.Fatal(err)
	}
	req.OrderID = reserve()
	req.PaymentMethod = entities.PaymentMethodMoMo
	req.CustomerInfo.Phone = "2348098765432"
	var momoPosts int
	momoMode := 0
	var durableAmount, sentAmount float64
	var sentPhone, sentRef string
	http.DefaultTransport = payerTestTransport(func(r *http.Request) (*http.Response, error) {
		response := func(code int, body string) *http.Response {
			return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
		}
		switch {
		case r.URL.Path == "/collection/token/":
			return response(200, `{"access_token":"test-only","expires_in":3600}`), nil
		case strings.Contains(r.URL.Path, "/accountholder/"):
			if momoMode == 1 {
				return response(503, ""), nil
			}
			return response(200, `{"result":true}`), nil
		case r.URL.Path == "/collection/v1_0/requesttopay" && r.Method == "POST":
			momoPosts++
			var p struct {
				Amount     string
				Payer      struct{ PartyID string }
				ExternalID string
			}
			if e := json.NewDecoder(r.Body).Decode(&p); e != nil {
				return nil, e
			}
			if _, e := fmt.Sscan(p.Amount, &sentAmount); e != nil {
				return nil, e
			}
			sentPhone = p.Payer.PartyID
			sentRef = r.Header.Get("X-Reference-Id")
			if e := db.QueryRowContext(ctx, "SELECT amount FROM payments WHERE order_id=$1", req.OrderID).Scan(&durableAmount); e != nil {
				return nil, e
			}
			if momoMode == 2 {
				return response(503, ""), nil
			}
			if momoMode == 3 {
				return response(202, ""), nil
			}
			return nil, io.ErrUnexpectedEOF
		case r.Method == "GET" && r.URL.Path == "/collection/v1_0/requesttopay/"+sentRef:
			return response(200, fmt.Sprintf(`{"status":"SUCCESSFUL","amount":"%.2f","currency":"NGN","externalId":"%s"}`, sentAmount, sentRef)), nil
		default:
			return nil, fmt.Errorf("unexpected MoMo request: %s", r.URL.Path)
		}
	})
	momo := infra.NewMoMoProvider(infra.MoMoConfig{APIUser: "test", APIKey: "test", SubscriptionKey: "test"})
	ms := NewPaymentService(m.Payments(), m.Orders(), m.OrderLines(), m.Tickets(), m.InventoryHolds(), m.Events(), m.Users(), momo, *infra.NewPaystackProvider("test"), m.UnitOfWork(), nil, nil, nil)
	for _, quote := range []PaymentExpectation{
		{Currency: "NGN", AmountMinor: 250000},
		{Currency: "NGN", AmountMinor: 218749},
		{Currency: "USD", AmountMinor: 218750},
		{},
	} {
		req.ExpectedPayment = &quote
		_, err = ms.InitiatePayment(ctx, req)
		rule(err, "payment_offer_changed")
		if momoPosts != 0 || count(req.OrderID) != 0 {
			t.Fatal("changed offer created a payment or sent a wallet prompt")
		}
	}
	req.ExpectedPayment = &PaymentExpectation{Currency: "NGN", AmountMinor: 218750}
	_, err = ms.InitiatePayment(ctx, req)
	req.ExpectedPayment = nil
	if err == nil {
		t.Fatal("lost ACK should report uncertainty")
	}
	var state string
	var storedRef string
	if err = db.QueryRowContext(ctx, "SELECT status,provider_transaction_id FROM payments WHERE order_id=$1", req.OrderID).Scan(&state, &storedRef); err != nil {
		t.Fatal(err)
	}
	if state != "pending" || durableAmount != 2187.50 || durableAmount != sentAmount || sentPhone != req.CustomerInfo.Phone || storedRef != sentRef {
		t.Fatalf("MoMo initiation custody mismatch state=%s durable=%v sent=%v phoneMatches=%v refMatches=%v", state, durableAmount, sentAmount, sentPhone == req.CustomerInfo.Phone, storedRef == sentRef)
	}
	_, err = ms.InitiatePayment(ctx, req)
	rule(err, "payment_in_progress")
	if momoPosts != 1 || count(req.OrderID) != 1 {
		t.Fatal("MoMo retry duplicated initiation")
	}
	paymentID, err := uuid.Parse(storedRef)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := m.Payments().GetByID(ctx, paymentID)
	if err != nil {
		t.Fatal(err)
	}
	verified, _, err := ms.verifyMoMoPayment(ctx, stored)
	if err != nil || !verified {
		t.Fatalf("lost ACK cannot be verified against durable discount: %v", err)
	}
	// Eligibility outage must not create a payment or silently charge full price.
	momoMode = 1
	req.OrderID = reserve()
	_, err = ms.InitiatePayment(ctx, req)
	rule(err, "momo_eligibility_unavailable")
	if count(req.OrderID) != 0 || momoPosts != 1 {
		t.Fatal("eligibility outage mutated payment")
	}
	// Gateway failure is also ambiguous; the same order cannot initiate again.
	momoMode = 2
	req.OrderID = reserve()
	_, err = ms.InitiatePayment(ctx, req)
	if !errors.Is(err, infra.ErrMoMoInitiationUncertain) {
		t.Fatalf("gateway failure not uncertain: %v", err)
	}
	if err = db.QueryRowContext(ctx, "SELECT status FROM payments WHERE order_id=$1", req.OrderID).Scan(&state); err != nil || state != "pending" {
		t.Fatalf("gateway failure state %s %v", state, err)
	}
	_, err = ms.InitiatePayment(ctx, req)
	rule(err, "payment_in_progress")
	if momoPosts != 2 || count(req.OrderID) != 1 {
		t.Fatal("gateway failure retry duplicated payment")
	}
	// Normal ACK preserves the exact committed amount and selected wallet.
	momoMode = 3
	req.OrderID = reserve()
	init, err := ms.InitiatePayment(ctx, req)
	if err != nil || init.Amount != 2187.50 || durableAmount != 2187.50 || sentAmount != 2187.50 || momoPosts != 3 {
		t.Fatalf("normal MoMo ACK mismatch: %v", err)
	}
}
