package payments

import (
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// ─── translatePaymentCreateError (idempotency-lock translation) ─────────────

func TestTranslatePaymentCreateError_TranslatesAlreadyInProgress(t *testing.T) {
	err := translatePaymentCreateError(entities.ErrPaymentAlreadyInProgress)
	if err == nil {
		t.Fatal("expected a translated business error, got nil")
	}
	if errors.Is(err, entities.ErrPaymentAlreadyInProgress) {
		t.Fatal("expected the translated error to be a clean business error, not the raw sentinel")
	}
}

func TestTranslatePaymentCreateError_SeesThroughWrappedError(t *testing.T) {
	wrapped := fmt.Errorf("driver: %w", entities.ErrPaymentAlreadyInProgress)

	if err := translatePaymentCreateError(wrapped); err == nil {
		t.Fatal("expected translation to see through a %w-wrapped ErrPaymentAlreadyInProgress")
	}
}

func TestTranslatePaymentCreateError_NilForUnrelatedError(t *testing.T) {
	if err := translatePaymentCreateError(errors.New("connection refused")); err != nil {
		t.Fatalf("expected nil (unclassified) for an unrelated error, got %v", err)
	}
}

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
