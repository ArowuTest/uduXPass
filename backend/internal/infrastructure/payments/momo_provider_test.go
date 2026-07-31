package payments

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
