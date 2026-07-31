package payments

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func validManualConfirmation() (*ConfirmPaymentManuallyRequest, *entities.Order) {
	return &ConfirmPaymentManuallyRequest{
			OrderID:          uuid.New(),
			AdminID:          uuid.New(),
			PaymentReference: "BANK-TRANSFER-123",
			Amount:           10500.25,
			Reason:           "Bank transfer independently verified by finance operations.",
			IPAddress:        "127.0.0.1",
			UserAgent:        "unit-test",
		}, &entities.Order{
			ID:          uuid.New(),
			Status:      entities.OrderStatusPending,
			TotalAmount: 10500.25,
			Currency:    "NGN",
			ExpiresAt:   time.Now().Add(time.Hour),
		}
}

func TestValidateManualPaymentConfirmation(t *testing.T) {
	t.Parallel()
	req, order := validManualConfirmation()
	if err := validateManualPaymentConfirmation(req, order); err != nil {
		t.Fatalf("valid confirmation rejected: %v", err)
	}
}

func TestValidateManualPaymentConfirmationRejectsAmountMismatch(t *testing.T) {
	t.Parallel()
	req, order := validManualConfirmation()
	req.Amount--
	if err := validateManualPaymentConfirmation(req, order); err == nil || !strings.Contains(err.Error(), "exactly match") {
		t.Fatalf("expected amount mismatch error, got %v", err)
	}
}

func TestValidateManualPaymentConfirmationRequiresEvidence(t *testing.T) {
	t.Parallel()
	req, order := validManualConfirmation()
	req.PaymentReference = " "
	if err := validateManualPaymentConfirmation(req, order); err == nil {
		t.Fatal("expected blank reference to be rejected")
	}
	req, order = validManualConfirmation()
	req.Reason = "too short"
	if err := validateManualPaymentConfirmation(req, order); err == nil {
		t.Fatal("expected short reason to be rejected")
	}
	req, order = validManualConfirmation()
	req.AdminID = uuid.Nil
	if err := validateManualPaymentConfirmation(req, order); err == nil {
		t.Fatal("expected missing admin to be rejected")
	}
}
