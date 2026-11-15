package payments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func paystackRefundTestProvider(t *testing.T, responder func(http.ResponseWriter, *http.Request)) *PaystackProvider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(responder))
	t.Cleanup(srv.Close)
	provider := NewPaystackProvider("synthetic-provider-test-secret")
	provider.baseURL = srv.URL
	provider.client = srv.Client()
	return provider
}

func TestPaystackRefundInitiationAndReferenceRecovery(t *testing.T) {
	const reference = "UDXR-1234567890abcdef1234567890abcdef"
	var posted atomic.Int32
	p := paystackRefundTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/refund":
			posted.Add(1)
			var data struct {
				Transaction string `json:"transaction"`
				Reference   string `json:"reference"`
				Amount      int64  `json:"amount"`
				Currency    string `json:"currency"`
			}
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Errorf("body: %v", err)
			}
			if data.Transaction != "charge-456" || data.Reference != reference ||
				data.Amount != 250000 || data.Currency != "NGN" {
				t.Errorf("Paystack initiation payload invalid: %+v", data)
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"status":  true,
				"message": "Refund has been queued for processing",
				"data": map[string]interface{}{
					"id": int64(901), "reference": reference, "status": "pending",
					"amount": int64(250000), "currency": "NGN",
					"transaction": map[string]interface{}{
						"id": int64(77), "reference": "charge-456",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	})
	ev, err := p.CreateRefundWithReference(context.Background(), "charge-456", reference, 250000, "NGN")
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != "pending" || ev.Reference != reference || ev.ID != 901 ||
		ev.TransactionID != 77 || ev.TransactionReference != "charge-456" || posted.Load() != 1 {
		t.Fatalf("initiation falsely finalized or lacked lineage: %+v POST=%d", ev, posted.Load())
	}
}

func TestPaystackReferenceConflictRecoversByFetchWithoutDuplicatePost(t *testing.T) {
	const reference = "UDXR-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	var posted atomic.Int32
	var fetched atomic.Int32
	p := paystackRefundTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST" && r.URL.Path == "/refund":
			posted.Add(1)
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": false, "message": "already exists"})
		case r.Method == "GET" && r.URL.Path == "/refund":
			fetched.Add(1)
			if r.URL.Query().Get("reference") != reference {
				t.Errorf("missing same reference in lookup")
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": []interface{}{
				map[string]interface{}{"id": int64(901), "reference": reference,
					"transaction": int64(77), "status": "processing",
					"amount": int64(250000), "currency": "NGN"},
			}})
		default:
			http.NotFound(w, r)
		}
	})
	ev, err := p.CreateRefundWithReference(context.Background(), "charge-456", reference, 250000, "NGN")
	if err != nil {
		t.Fatal(err)
	}
	if ev.Status != "processing" || ev.TransactionID != 77 || posted.Load() != 1 || fetched.Load() != 1 {
		t.Fatalf("duplicate reference recovery broke: %+v POST=%d GET=%d", ev, posted.Load(), fetched.Load())
	}
}

func TestPaystackRefundByReferenceFailClosedOnUnsafeEvidence(t *testing.T) {
	const reference = "UDXR-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	for _, tc := range []struct {
		name         string
		data         []interface{}
		wantNotFound bool
	}{
		{"missing", []interface{}{}, true},
		{"wrong reference", []interface{}{map[string]interface{}{"id": 1, "reference": "ANOTHER-REF", "transaction": 10, "status": "processed", "amount": 100, "currency": "NGN"}}, false},
		{"unknown status", []interface{}{map[string]interface{}{"id": 1, "reference": reference, "transaction": 10, "status": "complete", "amount": 100, "currency": "NGN"}}, false},
		{"no transaction lineage", []interface{}{map[string]interface{}{"id": 1, "reference": reference, "status": "processed", "amount": 100, "currency": "NGN"}}, false},
		{"zero amount", []interface{}{map[string]interface{}{"id": 1, "reference": reference, "transaction": 10, "status": "processed", "amount": 0, "currency": "NGN"}}, false},
		{"missing currency", []interface{}{map[string]interface{}{"id": 1, "reference": reference, "transaction": 10, "status": "processed", "amount": 100}}, false},
		{"multiple records", []interface{}{
			map[string]interface{}{"id": 1, "reference": reference, "transaction": 10, "status": "processed", "amount": 100, "currency": "NGN"},
			map[string]interface{}{"id": 2, "reference": reference, "transaction": 10, "status": "processed", "amount": 100, "currency": "NGN"},
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := paystackRefundTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]interface{}{"status": true, "data": tc.data})
			})
			ev, err := p.FetchRefundByReference(context.Background(), reference)
			if err == nil {
				t.Fatalf("unsafe provider evidence accepted: %+v", ev)
			}
			if tc.wantNotFound && !errors.Is(err, ErrRefundReferenceNotFound) {
				t.Fatalf("missing refund did not retain retryable signal: %v", err)
			}
		})
	}
}

func TestPaystackRefundReferenceValidationBlocksProviderIO(t *testing.T) {
	var calls atomic.Int32
	p := paystackRefundTestProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "should not call", 500)
	})
	for _, reference := range []string{"", "A_B", "reference space not allowed", "refund@12345678"} {
		if _, err := p.CreateRefundWithReference(context.Background(), "charge-456", reference, 250000, "NGN"); err == nil {
			t.Errorf("unsafe refund reference was accepted: %q", reference)
		}
	}
	if calls.Load() != 0 {
		t.Fatalf("unsafe references triggered %d provider network calls", calls.Load())
	}
}
