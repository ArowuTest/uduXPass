package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// GetByOrderForDelivery reads the complete committed Ticket set, regardless
// of later public-discovery soft flags. It is private outbox custody only;
// caller must verify each attendee and active signed Ticket before SMTP.
func (r *ticketRepository) GetByOrderForDelivery(ctx context.Context, orderID uuid.UUID) ([]*entities.Ticket, error) {
	if orderID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	tickets := make([]*entities.Ticket, 0)
	query := fmt.Sprintf(`
       SELECT %s FROM tickets t %s
        WHERE ol.order_id=$1
        ORDER BY t.created_at,t.id
    `, ticketSelectColumns, ticketJoinClause)
	if err := r.db.SelectContext(ctx, &tickets, query, orderID); err != nil {
		return nil, fmt.Errorf("load committed Order ticket set for delivery: %w", err)
	}
	return tickets, nil
}
