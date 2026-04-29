package payments

import (
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestApplyProviderTerminalStatusMarksFailedPayments(t *testing.T) {
	payment := entities.NewPayment(uuid.New(), entities.PaymentMethodPaystack, 2500, "NGN")

	if err := applyProviderTerminalStatus(payment, "charge.failed", "failed"); err != nil {
		t.Fatalf("expected failed webhook to apply cleanly, got %v", err)
	}
	if payment.Status != entities.PaymentStatusFailed {
		t.Fatalf("expected payment status failed, got %s", payment.Status)
	}
}

func TestApplyProviderTerminalStatusMarksCancelledPayments(t *testing.T) {
	payment := entities.NewPayment(uuid.New(), entities.PaymentMethodPaystack, 2500, "NGN")

	if err := applyProviderTerminalStatus(payment, "charge.abandoned", "abandoned"); err != nil {
		t.Fatalf("expected abandoned webhook to apply cleanly, got %v", err)
	}
	if payment.Status != entities.PaymentStatusCancelled {
		t.Fatalf("expected payment status cancelled, got %s", payment.Status)
	}
}

func TestApplyProviderTerminalStatusLeavesCompletedPaymentsAlone(t *testing.T) {
	payment := entities.NewPayment(uuid.New(), entities.PaymentMethodPaystack, 2500, "NGN")
	if err := payment.MarkCompleted(); err != nil {
		t.Fatalf("expected payment setup to complete, got %v", err)
	}

	if err := applyProviderTerminalStatus(payment, "charge.failed", "failed"); err != nil {
		t.Fatalf("expected terminal webhook to ignore completed payment, got %v", err)
	}
	if payment.Status != entities.PaymentStatusCompleted {
		t.Fatalf("expected completed payment to remain completed, got %s", payment.Status)
	}
}
