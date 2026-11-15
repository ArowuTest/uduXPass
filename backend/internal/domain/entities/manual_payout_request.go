package entities

import (
	"github.com/google/uuid"
	"strings"
	"time"
)

// ManualPayoutRequest is an immutable request, NEVER proof of returned funds.
// Payment, Order and Tickets retain original state until independent payout
// settlement proof is available.
type ManualPayoutRequest struct {
	ID          uuid.UUID `json:"id" db:"id"`
	PaymentID   uuid.UUID `json:"payment_id" db:"payment_id"`
	OrderID     uuid.UUID `json:"order_id" db:"order_id"`
	RequestedBy uuid.UUID `json:"requested_by" db:"requested_by"`
	Amount      float64   `json:"amount" db:"amount"`
	Currency    string    `json:"currency" db:"currency"`
	Reason      string    `json:"reason" db:"reason"`
	RequestedAt time.Time `json:"requested_at" db:"requested_at"`
}

func NewManualPayoutRequest(payment *Payment, adminID uuid.UUID, reason string) (*ManualPayoutRequest, error) {
	if payment == nil || payment.Provider != PaymentMethodMoMo ||
		payment.ID == uuid.Nil || payment.OrderID == uuid.Nil ||
		adminID == uuid.Nil || payment.Amount <= 0 ||
		strings.TrimSpace(payment.Currency) == "" ||
		len(strings.TrimSpace(reason)) < 5 || len(reason) > 500 {
		return nil, NewValidationError("manual_payout", "valid payment, administrator and refund reason are required")
	}
	return &ManualPayoutRequest{
		ID: uuid.New(), PaymentID: payment.ID, OrderID: payment.OrderID,
		RequestedBy: adminID, Amount: payment.Amount,
		Currency: payment.Currency, Reason: strings.TrimSpace(reason),
		RequestedAt: time.Now().UTC(),
	}, nil
}
