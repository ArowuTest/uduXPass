package entities

import (
	"time"

	"github.com/google/uuid"
)

// ManualPaymentConfirmation is immutable evidence that a privileged operator
// bypassed the external payment provider and confirmed an order manually.
// It is inserted in the same database transaction as the paid order and tickets.
type ManualPaymentConfirmation struct {
	ID               uuid.UUID `json:"id" db:"id"`
	OrderID          uuid.UUID `json:"order_id" db:"order_id"`
	AdminID          uuid.UUID `json:"admin_id" db:"admin_id"`
	PaymentReference string    `json:"payment_reference" db:"payment_reference"`
	Amount           float64   `json:"amount" db:"amount"`
	Currency         string    `json:"currency" db:"currency"`
	Reason           string    `json:"reason" db:"reason"`
	IPAddress        string    `json:"ip_address" db:"ip_address"`
	UserAgent        string    `json:"user_agent" db:"user_agent"`
	CreatedAt        time.Time `json:"created_at" db:"created_at"`
}

func NewManualPaymentConfirmation(
	orderID uuid.UUID,
	adminID uuid.UUID,
	paymentReference string,
	amount float64,
	currency string,
	reason string,
	ipAddress string,
	userAgent string,
) *ManualPaymentConfirmation {
	return &ManualPaymentConfirmation{
		ID:               uuid.New(),
		OrderID:          orderID,
		AdminID:          adminID,
		PaymentReference: paymentReference,
		Amount:           amount,
		Currency:         currency,
		Reason:           reason,
		IPAddress:        ipAddress,
		UserAgent:        userAgent,
		CreatedAt:        time.Now().UTC(),
	}
}
