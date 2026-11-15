package payments

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPaystackVerifyPaymentProviderStatusAndReference(t *testing.T) {
	for _, tc := range []struct {
		name        string
		statusCode  int
		response    map[string]interface{}
		wantError   bool
		expectedRef string
	}{
		{"confirmed successful amount", 200, map[string]interface{}{"status": true, "message": "ok", "data": map[string]interface{}{"id": 123, "status": "success", "reference": "pays-123", "amount": 123450, "currency": "NGN"}}, false, "pays-123"},
		{"non-200 with success-shaped body", 502, map[string]interface{}{"status": true, "message": "ok", "data": map[string]interface{}{"id": 123, "status": "success", "reference": "pays-123", "amount": 123450, "currency": "NGN"}}, true, ""},
		{"provider-level error", 200, map[string]interface{}{"status": false, "message": "missing", "data": map[string]interface{}{}}, true, ""},
		{"invalid JSON", 200, nil, true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/transaction/verify/pays-123" {
					http.NotFound(w, r)
					return
				}
				w.WriteHeader(tc.statusCode)
				if tc.response == nil {
					_, _ = w.Write([]byte("not-json"))
					return
				}
				_ = json.NewEncoder(w).Encode(tc.response)
			}))
			defer endpoint.Close()
			provider := NewPaystackProvider("test-key")
			provider.baseURL = endpoint.URL
			provider.client = endpoint.Client()
			response, err := provider.VerifyPayment("pays-123")
			if tc.wantError {
				if err == nil {
					t.Fatalf("unexpected provider success with invalid evidence: %+v", response)
				}
				return
			}
			if err != nil {
				t.Fatalf("provider verify failed: %v", err)
			}
			if response.Reference != tc.expectedRef || response.Amount != 1234.50 || response.Currency != "NGN" || response.Status != PaymentStatusSuccess {
				t.Fatalf("misinterpreted provider settlement: %+v", response)
			}
		})
	}
}
