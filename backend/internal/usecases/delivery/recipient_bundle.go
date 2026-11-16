package delivery

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// groupTicketsByRecipient preserves the immutable signed-ticket authority.
// It never conflates a purchaser's financial Order with a verified attendee's
// admission token. Historical Orders with only NULL beneficiaries retain the
// original one-recipient delivery path.
func groupTicketsByRecipient(order *entities.Order, tickets []*entities.Ticket) (map[uuid.UUID][]*entities.Ticket, bool, error) {
	if order == nil || order.ID == uuid.Nil || len(tickets) == 0 {
		return nil, false, fmt.Errorf("cannot deliver a missing Order or empty ticket set")
	}
	groups := make(map[uuid.UUID][]*entities.Ticket)
	legacyCount := 0
	for _, ticket := range tickets {
		if ticket == nil || ticket.ID == uuid.Nil || ticket.OrderID != order.ID ||
			ticket.QRCodeData == "" || ticket.Status != entities.TicketStatusActive {
			return nil, false, fmt.Errorf("ticket delivery source is missing, voided or outside the Order")
		}
		if ticket.BeneficiaryUserID == nil && ticket.BeneficiaryOrdinal == nil {
			legacyCount++
			continue
		}
		if ticket.BeneficiaryUserID == nil || ticket.BeneficiaryOrdinal == nil ||
			*ticket.BeneficiaryUserID == uuid.Nil || *ticket.BeneficiaryOrdinal < 1 {
			return nil, false, fmt.Errorf("ticket recipient authority is incomplete")
		}
		groups[*ticket.BeneficiaryUserID] = append(groups[*ticket.BeneficiaryUserID], ticket)
	}
	if legacyCount != 0 && len(groups) != 0 {
		return nil, false, fmt.Errorf("mixed historical and beneficiary ticket delivery is unsafe")
	}
	if legacyCount != 0 {
		return nil, true, nil
	}
	return groups, false, nil
}
