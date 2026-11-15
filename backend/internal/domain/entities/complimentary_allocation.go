package entities

import (
	"time"

	"github.com/google/uuid"
)

// ComplimentaryAllocation is durable issuance authority for one recipient and
// Event. It is not a ticket: the paid-zero Order/OrderLine and signed Ticket
// remain the existing commercial/entry records.
type ComplimentaryAllocation struct {
	EventID      uuid.UUID  `json:"event_id" db:"event_id"`
	UserID       uuid.UUID  `json:"user_id" db:"user_id"`
	TicketTierID uuid.UUID  `json:"ticket_tier_id" db:"ticket_tier_id"`
	OrderID      uuid.UUID  `json:"order_id" db:"order_id"`
	IssuedBy     *uuid.UUID `json:"issued_by,omitempty" db:"issued_by"`
	AllocatedAt  time.Time  `json:"allocated_at" db:"allocated_at"`
}

func NewComplimentaryAllocation(eventID, userID, tierID, orderID, adminID uuid.UUID) *ComplimentaryAllocation {
	return &ComplimentaryAllocation{
		EventID: eventID, UserID: userID, TicketTierID: tierID,
		OrderID: orderID, IssuedBy: &adminID, AllocatedAt: time.Now().UTC(),
	}
}
