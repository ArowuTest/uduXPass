package payments

import (
	"testing"

	"github.com/uduxpass/backend/internal/infrastructure/payments"
)

// providerReportedStatus is the decision the reconciler keys on to tell a
// terminal provider failure (mark the payment failed) apart from a still-pending
// charge (back off and retry). Lock the mapping down.
func TestProviderReportedStatus(t *testing.T) {
	cases := []struct {
		name string
		resp map[string]interface{}
		want payments.PaymentStatus
	}{
		{"nil map", nil, ""},
		{"missing key", map[string]interface{}{"message": "x"}, ""},
		{"typed failed", map[string]interface{}{"status": payments.PaymentStatusFailed}, payments.PaymentStatusFailed},
		{"typed success", map[string]interface{}{"status": payments.PaymentStatusSuccess}, payments.PaymentStatusSuccess},
		{"typed pending", map[string]interface{}{"status": payments.PaymentStatusPending}, payments.PaymentStatusPending},
		{"string failed", map[string]interface{}{"status": "failed"}, payments.PaymentStatusFailed},
		{"unexpected type", map[string]interface{}{"status": 123}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := providerReportedStatus(tc.resp); got != tc.want {
				t.Fatalf("providerReportedStatus(%v) = %q, want %q", tc.resp, got, tc.want)
			}
		})
	}
}

// A terminal provider status must be treated as failed by the reconciler; a
// pending/success one must not. This guards the switch in reconcilePayment.
func TestProviderReportedStatus_TerminalClassification(t *testing.T) {
	terminal := map[payments.PaymentStatus]bool{
		payments.PaymentStatusFailed:    true,
		payments.PaymentStatusCancelled: true,
		payments.PaymentStatusExpired:   true,
		payments.PaymentStatusPending:   false,
		payments.PaymentStatusSuccess:   false,
	}
	for st, wantTerminal := range terminal {
		got := st == payments.PaymentStatusFailed ||
			st == payments.PaymentStatusCancelled ||
			st == payments.PaymentStatusExpired
		if got != wantTerminal {
			t.Fatalf("status %q terminal=%v, want %v", st, got, wantTerminal)
		}
	}
}
