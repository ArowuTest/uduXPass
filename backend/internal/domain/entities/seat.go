package entities

import (
	"time"

	"github.com/google/uuid"
)

// Seat is one physical seat in an ASSIGNED-seating tier. A "section" maps to a tier
// (its own seat pool + price). Seats only exist for tiers whose seating_type =
// 'assigned'; general-admission tiers never create seat rows, so the entire GA flow
// is unaffected by this type.
type Seat struct {
	ID           uuid.UUID  `json:"id" db:"id"`
	EventID      uuid.UUID  `json:"event_id" db:"event_id"`
	TicketTierID uuid.UUID  `json:"ticket_tier_id" db:"ticket_tier_id"`
	SectionLabel string     `json:"section_label" db:"section_label"`
	RowLabel     string     `json:"row_label" db:"row_label"`
	SeatNumber   int        `json:"seat_number" db:"seat_number"`
	Label        string     `json:"label" db:"label"` // buyer-facing, e.g. "VIP-A-7"
	Status       string     `json:"status" db:"status"`
	OrderID      *uuid.UUID `json:"order_id,omitempty" db:"order_id"`
	TicketID     *uuid.UUID `json:"ticket_id,omitempty" db:"ticket_id"`
	CreatedAt    time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at" db:"updated_at"`
}

// Seat status values.
const (
	SeatStatusAvailable = "available"
	SeatStatusSold      = "sold"
	SeatStatusBlocked   = "blocked"
)
