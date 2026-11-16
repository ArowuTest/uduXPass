package entities

import (
	"github.com/google/uuid"
	"time"
)

// OrderLineBeneficiary is the immutable intended attendee at the purchase
// point, independent of the payer represented by Order.UserID. Ordinal keeps
// a stable seat/ticket correspondence even when multiple tickets belong to
// the same verified person (subject to a future explicit Event policy).
type OrderLineBeneficiary struct {
	OrderLineID        uuid.UUID `json:"order_line_id" db:"order_line_id"`
	BeneficiaryOrdinal int       `json:"beneficiary_ordinal" db:"beneficiary_ordinal"`
	BeneficiaryUserID  uuid.UUID `json:"beneficiary_user_id" db:"beneficiary_user_id"`
	AssignedAt         time.Time `json:"assigned_at" db:"assigned_at"`
}

func NewOrderLineBeneficiary(orderLineID uuid.UUID, ordinal int, userID uuid.UUID) *OrderLineBeneficiary {
	return &OrderLineBeneficiary{
		OrderLineID: orderLineID, BeneficiaryOrdinal: ordinal,
		BeneficiaryUserID: userID, AssignedAt: time.Now().UTC(),
	}
}
