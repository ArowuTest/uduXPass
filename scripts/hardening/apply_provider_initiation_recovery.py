from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:180]!r}")
    file.write_text(text.replace(old, new, 1))


# MoMo's provider idempotency key is now the already-persisted payment UUID.
momo = "backend/internal/infrastructure/payments/momo_provider.go"
replace_once(momo, '\t"net/http"\n\t"sync"', '\t"net/http"\n\t"strings"\n\t"sync"')
replace_once(
    momo,
    '''\treferenceID := uuid.New().String()
\tcurrency := request.Currency''',
    '''\t// Use the caller's payment UUID as MTN's idempotency key whenever it is
\t// valid. The payment row persists this value before the network call, so a
\t// process/database failure can retry without issuing a second request-to-pay.
\treferenceID := strings.TrimSpace(request.ExternalID)
\tif _, err := uuid.Parse(referenceID); err != nil {
\t\treferenceID = uuid.New().String()
\t}
\tcurrency := request.Currency''',
)
replace_once(
    momo,
    '''\tif resp.StatusCode != http.StatusAccepted {
\t\trespBody, _ := io.ReadAll(resp.Body)
\t\treturn nil, fmt.Errorf("requesttopay returned %d: %s", resp.StatusCode, string(respBody))
\t}

\tnow := time.Now()''',
    '''\tif resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusConflict {
\t\trespBody, _ := io.ReadAll(resp.Body)
\t\treturn nil, fmt.Errorf("requesttopay returned %d: %s", resp.StatusCode, string(respBody))
\t}

\t// MTN returns 409 when this X-Reference-Id already exists. Because the
\t// reference is our persisted payment UUID, that is a safe idempotent replay,
\t// not a new charge. Return the existing pending reference for status polling.
\tmessage := "Payment request sent — approve it on your phone to complete."
\tif resp.StatusCode == http.StatusConflict {
\t\tmessage = "An existing payment request was resumed; approve it on your phone or check its status."
\t}
\tnow := time.Now()''',
)
replace_once(
    momo,
    '''\t\tMessage:       "Payment request sent — approve it on your phone to complete.",''',
    '''\t\tMessage:       message,''',
)

momo_test = r'''package payments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func testMoMoProvider(t *testing.T, requestStatus int, observedReference *string) *MoMoProvider {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/collection/token/":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "token", "expires_in": 3600})
		case "/collection/v1_0/requesttopay":
			*observedReference = r.Header.Get("X-Reference-Id")
			w.WriteHeader(requestStatus)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return &MoMoProvider{
		apiUser:         "user",
		apiKey:          "key",
		subscriptionKey: "subscription",
		environment:     "sandbox",
		baseURL:         server.URL,
		client:          server.Client(),
	}
}

func TestRequestToPayUsesExternalPaymentUUIDAsReference(t *testing.T) {
	var observed string
	provider := testMoMoProvider(t, http.StatusAccepted, &observed)
	paymentID := uuid.New().String()
	response, err := provider.RequestToPay(context.Background(), MoMoPaymentRequest{
		Amount:     100,
		Currency:   "NGN",
		ExternalID: paymentID,
		Phone:      "2348012345678",
	})
	if err != nil {
		t.Fatalf("request to pay: %v", err)
	}
	if observed != paymentID || response.TransactionID != paymentID {
		t.Fatalf("reference mismatch: header=%q response=%q want=%q", observed, response.TransactionID, paymentID)
	}
}

func TestRequestToPayTreatsDuplicateReferenceAsResume(t *testing.T) {
	var observed string
	provider := testMoMoProvider(t, http.StatusConflict, &observed)
	paymentID := uuid.New().String()
	response, err := provider.RequestToPay(context.Background(), MoMoPaymentRequest{
		Amount:     100,
		Currency:   "NGN",
		ExternalID: paymentID,
		Phone:      "2348012345678",
	})
	if err != nil {
		t.Fatalf("duplicate request should resume safely: %v", err)
	}
	if response.TransactionID != paymentID {
		t.Fatalf("resumed reference=%q want=%q", response.TransactionID, paymentID)
	}
}
'''
Path("backend/internal/infrastructure/payments/momo_provider_test.go").write_text(momo_test)

# Payment service persists the deterministic reference before the provider call
# and distinguishes provider rejection from local persistence failure afterward.
payment = "backend/internal/usecases/payments/payment_service.go"
replace_once(
    payment,
    '''// PaymentService handles payment processing use cases// PaymentService handles payment processing use cases
type PaymentService struct {''',
    '''// errProviderAcceptedStateNotPersisted means the external provider accepted
// the deterministic reference but the enriched response could not be written
// locally. The pending row must remain pending and must never be marked failed:
// verification/webhooks can recover it by the already-persisted payment UUID.
var errProviderAcceptedStateNotPersisted = errors.New("provider accepted payment initiation but local response persistence failed")

// PaymentService handles payment processing use cases.
type PaymentService struct {''',
)
replace_once(
    payment,
    '''\t// Create payment entity
\tpayment := entities.NewPayment(order.ID, req.PaymentMethod, order.TotalAmount, order.Currency)

\t// Validate payment''',
    '''\t// Create payment entity and persist a deterministic provider reference
\t// before making any external call. Both Paystack's reference and MTN MoMo's
\t// X-Reference-Id use this UUID, allowing webhooks and verification to recover
\t// a provider-accepted request even if the later response update fails.
\tpayment := entities.NewPayment(order.ID, req.PaymentMethod, order.TotalAmount, order.Currency)
\tpayment.SetProviderTransactionID(payment.ID.String())

\t// Validate payment''',
)
old_error = r'''		// ISSUE-023 fix: MarkFailed() return value was silently discarded
		if markErr := payment.MarkFailed(); markErr != nil {
			// Payment may already be non-pending (e.g., retried) — log and continue
			log.Printf("warn: mark payment failed id=%s status=%s err=%v",
				payment.ID, payment.Status, markErr)
		} else if updateErr := s.paymentRepo.Update(ctx, payment); updateErr != nil {
			log.Printf("warn: persist failed payment id=%s err=%v",
				payment.ID, updateErr)
		}
		return nil, fmt.Errorf("failed to initiate payment: %w", err)'''
new_error = r'''		if errors.Is(err, errProviderAcceptedStateNotPersisted) {
			// The provider may already be presenting a charge/request to the buyer.
			// Keep the deterministic pending row intact; marking it failed would let
			// a retry create another payment and risk a duplicate charge.
			log.Printf("CRITICAL: provider accepted initiation but response persistence failed payment=%s reference=%s err=%v",
				payment.ID, payment.ID, err)
		} else if markErr := payment.MarkFailed(); markErr != nil {
			log.Printf("warn: mark payment failed id=%s status=%s err=%v",
				payment.ID, payment.Status, markErr)
		} else if updateErr := s.paymentRepo.Update(ctx, payment); updateErr != nil {
			log.Printf("warn: persist failed payment id=%s err=%v",
				payment.ID, updateErr)
		}
		return nil, fmt.Errorf("failed to initiate payment: %w", err)'''
replace_once(payment, old_error, new_error)
replace_once(
    payment,
    '''\t// Update payment with provider transaction ID
\tpayment.SetProviderTransactionID(momoResp.TransactionID)
\tpayment.UpdateProviderResponse''',
    '''\tif momoResp.TransactionID != payment.ID.String() {
\t\treturn nil, fmt.Errorf("MoMo returned unexpected reference %q for payment %s", momoResp.TransactionID, payment.ID)
\t}
\t// The deterministic reference was persisted before the network call; only
\t// provider response details need enriching now.
\tpayment.UpdateProviderResponse''',
)
replace_once(
    payment,
    '''\tif err := s.paymentRepo.Update(ctx, payment); err != nil {
\t\treturn nil, fmt.Errorf("failed to update payment: %w", err)
\t}

\tinstructions := "Please approve the payment request on your mobile phone"''',
    '''\tif err := s.paymentRepo.Update(ctx, payment); err != nil {
\t\treturn nil, fmt.Errorf("%w: momo payment %s: %v", errProviderAcceptedStateNotPersisted, payment.ID, err)
\t}

\tinstructions := "Please approve the payment request on your mobile phone"''',
)
replace_once(
    payment,
    '''\t// Update payment with provider transaction ID
\tpayment.SetProviderTransactionID(paystackResp.Reference)
\tpayment.UpdateProviderResponse''',
    '''\tif paystackResp.Reference != payment.ID.String() {
\t\treturn nil, fmt.Errorf("paystack returned unexpected reference %q for payment %s", paystackResp.Reference, payment.ID)
\t}
\t// The deterministic reference was persisted before the network call; only
\t// the authorization URL/access code need enriching now.
\tpayment.UpdateProviderResponse''',
)
# Replace the second identical update block (Paystack) only; the MoMo block was
# already changed above and no longer matches this exact text.
replace_once(
    payment,
    '''\tif err := s.paymentRepo.Update(ctx, payment); err != nil {
\t\treturn nil, fmt.Errorf("failed to update payment: %w", err)
\t}

\treturn &InitiatePaymentResponse{''',
    '''\tif err := s.paymentRepo.Update(ctx, payment); err != nil {
\t\treturn nil, fmt.Errorf("%w: paystack payment %s: %v", errProviderAcceptedStateNotPersisted, payment.ID, err)
\t}

\treturn &InitiatePaymentResponse{''',
)

recovery_test = r'''package payments

import (
	"errors"
	"testing"
)

func TestProviderAcceptedPersistenceErrorIsDistinguishable(t *testing.T) {
	wrapped := errors.Join(errProviderAcceptedStateNotPersisted, errors.New("database unavailable"))
	if !errors.Is(wrapped, errProviderAcceptedStateNotPersisted) {
		t.Fatal("provider-accepted persistence error must remain detectable through wrapping")
	}
}
'''
Path("backend/internal/usecases/payments/provider_initiation_recovery_test.go").write_text(recovery_test)
