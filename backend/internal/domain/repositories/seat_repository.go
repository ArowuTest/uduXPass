package repositories

import (
	"context"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// SeatRepository manages physical seats for assigned-seating tiers. Only assigned
// tiers ever have seat rows, so this repository is never touched by the GA flow.
type SeatRepository interface {
	// CreateBatch inserts the generated seat pool for an assigned tier.
	CreateBatch(ctx context.Context, seats []*entities.Seat) error

	// AllocateSeats atomically claims `quantity` available seats for a tier and marks
	// them sold against the given order, returning the allocated seats (ordered).
	// Uses FOR UPDATE SKIP LOCKED so concurrent allocations never collide or double-book.
	AllocateSeats(ctx context.Context, tierID, orderID uuid.UUID, quantity int) ([]*entities.Seat, error)

	// ReleaseByOrder frees seats held/sold for an order (cancel/refund/void), returning
	// them to the available pool.
	ReleaseByOrder(ctx context.Context, orderID uuid.UUID) error

	// ReleaseByIDsForOrder returns only the assigned seats belonging to the
	// supplied still-active Ticket IDs. Redeemed physical seats are never
	// returned for resale when a refund voids their Ticket records.
	ReleaseByIDsForOrder(ctx context.Context, orderID uuid.UUID, seatIDs []uuid.UUID) error

	// CountByTier returns total and available seat counts for a tier.
	CountByTier(ctx context.Context, tierID uuid.UUID) (total int, available int, err error)
}
