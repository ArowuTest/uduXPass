package orders

import (
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// IssuanceSummary is purchase evidence, never an admission credential.
// It contains no attendee identifiers, seat numbers or delivery claims.
type IssuanceSummary struct {
	Quantity int  `json:"quantity"`
	Complete bool `json:"complete"`
}

// SummarizeIssuance checks each line before the HTTP presenter filters tickets
// by viewer. A surplus in one tier cannot make up for a missing ticket in another.
func SummarizeIssuance(orderID uuid.UUID, lines []*entities.OrderLine, tickets []*entities.Ticket) IssuanceSummary {
	var result IssuanceSummary
	if orderID == uuid.Nil || len(lines) == 0 {
		return result
	}
	remaining := make(map[uuid.UUID]int, len(lines))
	for _, line := range lines {
		if line == nil || line.ID == uuid.Nil || line.OrderID != orderID || line.Quantity < 1 || remaining[line.ID] != 0 {
			return IssuanceSummary{}
		}
		remaining[line.ID] = line.Quantity
		result.Quantity += line.Quantity
	}
	seen := make(map[uuid.UUID]bool, len(tickets))
	for _, ticket := range tickets {
		if ticket == nil || ticket.ID == uuid.Nil || ticket.OrderID != orderID || seen[ticket.ID] ||
			remaining[ticket.OrderLineID] <= 0 || (!ticket.IsActive() && !ticket.IsRedeemed()) {
			return result
		}
		seen[ticket.ID] = true
		remaining[ticket.OrderLineID]--
	}
	result.Complete = len(seen) == result.Quantity
	return result
}
