package payments

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestMoMoTransactionStatusSettledEvidence(t *testing.T) {
	cases := []struct {
		name             string
		body             map[string]interface{}
		wantError        bool
		expectedAmount   float64
		expectedCurrency string
	}{
		{"complete evidence", map[string]interface{}{"status": "SUCCESSFUL", "amount": "2500.00", "currency": "NGN"}, false, 2500, "NGN"},
		{"missing amount", map[string]interface{}{"status": "SUCCESSFUL", "currency": "NGN"}, true, 0, ""},
		{"missing currency", map[string]interface{}{"status": "SUCCESSFUL", "amount": "2500.00"}, true, 0, ""},
		{"partially parsed amount", map[string]interface{}{"status": "SUCCESSFUL", "amount": "2500X", "currency": "NGN"}, true, 0, ""},
		{"negative amount", map[string]interface{}{"status": "SUCCESSFUL", "amount": "-2500", "currency": "NGN"}, true, 0, ""},
		{"not a number", map[string]interface{}{"status": "SUCCESSFUL", "amount": "NaN", "currency": "NGN"}, true, 0, ""},
		{"mismatched external ID", map[string]interface{}{"status": "SUCCESSFUL", "amount": "2500.00", "currency": "NGN", "externalId": uuid.New().String()}, true, 0, ""},
		{"pending no amount", map[string]interface{}{"status": "PENDING"}, false, 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ref := uuid.New().String()
			endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/collection/token/":
					_ = json.NewEncoder(w).Encode(map[string]interface{}{"access_token": "token", "expires_in": 3600})
				case "/collection/v1_0/requesttopay/" + ref:
					_ = json.NewEncoder(w).Encode(tc.body)
				default:
					http.NotFound(w, r)
				}
			}))
			defer endpoint.Close()
			provider := &MoMoProvider{
				apiUser: "user", apiKey: "key", subscriptionKey: "subscription",
				environment: "sandbox", baseURL: endpoint.URL, client: endpoint.Client(),
			}
			status, err := provider.GetTransactionStatus(context.Background(), ref)
			if tc.wantError {
				if err == nil {
					t.Fatalf("accepted insufficient provider evidence: %+v", status)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected status error: %v", err)
			}
			if status.Amount != tc.expectedAmount || status.Currency != tc.expectedCurrency || status.Reference != ref {
				t.Fatalf("provider evidence mismatch: %+v", status)
			}
		})
	}
}
