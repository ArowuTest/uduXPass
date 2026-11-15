package payments

import (
	"context"
	"errors"
	"fmt"
	"math"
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

// ─── amountMatches (webhook/verify amount-tampering guard) ──────────────────

func TestAmountMatches(t *testing.T) {
	cases := []struct {
		name   string
		expAmt float64
		expCur string
		setAmt float64
		setCur string
		want   bool
	}{
		{"exact match", 5000.00, "NGN", 5000.00, "NGN", true},
		{"partial capture rejected", 5000.00, "NGN", 2500.00, "NGN", false},
		{"overpay rejected", 5000.00, "NGN", 5000.01, "NGN", false},
		{"currency mismatch rejected", 5000.00, "NGN", 5000.00, "USD", false},
		{"blank settled currency denied", 5000.00, "NGN", 5000.00, "", false},
		{"blank expected currency denied", 5000.00, "", 5000.00, "NGN", false},
		{"zero settled amount denied", 5000.00, "NGN", 0, "NGN", false},
		{"zero expected amount denied", 0, "NGN", 0, "NGN", false},
		{"negative settled amount denied", 5000.00, "NGN", -5000.00, "NGN", false},
		{"NaN settled amount denied", 5000.00, "NGN", math.NaN(), "NGN", false},
		{"NaN expected amount denied", math.NaN(), "NGN", 5000.00, "NGN", false},
		{"infinite settled amount denied", 5000.00, "NGN", math.Inf(1), "NGN", false},
		{"overlong amount denied", math.MaxFloat64, "NGN", math.MaxFloat64, "NGN", false},
		{"case-insensitive currency", 5000.00, "ngn", 5000.00, "NGN", true},
		{"float drift within a kobo tolerated", 1999.99, "NGN", 1999.99, "NGN", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := amountMatches(c.expAmt, c.expCur, c.setAmt, c.setCur); got != c.want {
				t.Errorf("amountMatches(%.2f %s, %.2f %s) = %v, want %v", c.expAmt, c.expCur, c.setAmt, c.setCur, got, c.want)
			}
		})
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

func TestPaystackRefundEventsFailClosedUntilProviderFinalityConsumerExists(t *testing.T) {
	service := &PaymentService{}
	for _, event := range []string{
		"refund.pending", "refund.processing", "refund.needs-attention",
		"refund.failed", "refund.processed",
	} {
		t.Run(event, func(t *testing.T) {
			_, err := service.HandleWebhook(context.Background(), &WebhookRequest{
				Provider: entities.PaymentMethodPaystack,
				Event:    event,
				Data: map[string]interface{}{"data": map[string]interface{}{
					"transaction_reference": "charge-123",
				}},
			})
			var business *entities.BusinessRuleError
			if !errors.As(err, &business) || business.Rule != "refund_finality_unavailable" {
				t.Fatalf("unverified Paystack refund webhook was acknowledged/finalised event=%s err=%v", event, err)
			}
		})
	}
}
