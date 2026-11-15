package entities

import (
	"github.com/google/uuid"
	"testing"
)

func TestManualPayoutRequestRequiresEvidenceNotRefundFinality(t *testing.T) {
	mo := NewPayment(uuid.New(), PaymentMethodMoMo, 2500, "NGN")
	admin := uuid.New()
	req, err := NewManualPayoutRequest(mo, admin, "Requested by verified customer")
	if err != nil {
		t.Fatal(err)
	}
	if req.Amount != 2500 || req.Currency != "NGN" || req.PaymentID != mo.ID ||
		req.OrderID != mo.OrderID || req.RequestedBy != admin {
		t.Fatalf("manual payout request identity invalid: %+v", req)
	}
	if mo.Status != PaymentStatusPending || mo.RefundedAt != nil || mo.ResolutionRequired {
		t.Fatal("creating an external payout request modified payment finality")
	}
	for _, item := range []struct {
		name   string
		p      *Payment
		id     uuid.UUID
		reason string
	}{
		{"nil payment", nil, admin, "Requested by customer"},
		{"wrong provider", NewPayment(uuid.New(), PaymentMethodPaystack, 2500, "NGN"), admin, "Requested by customer"},
		{"missing admin", mo, uuid.Nil, "Requested by customer"},
		{"short reason", mo, admin, "x"},
	} {
		t.Run(item.name, func(t *testing.T) {
			if _, err := NewManualPayoutRequest(item.p, item.id, item.reason); err == nil {
				t.Fatal("invalid manual payout request accepted")
			}
		})
	}
}
