package orders

import (
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"testing"
)

func TestIssuanceIsIndependentOfWallet(t *testing.T) {
	id, buyer, guest := uuid.New(), uuid.New(), uuid.New()
	first := entities.NewOrderLine(id, uuid.New(), 1, 1000)
	second := entities.NewOrderLine(id, uuid.New(), 1, 2000)
	lines := []*entities.OrderLine{first, second}
	ticket := func(line *entities.OrderLine, owner *uuid.UUID, status entities.TicketStatus) *entities.Ticket {
		return &entities.Ticket{ID: uuid.New(), OrderID: id, OrderLineID: line.ID, BeneficiaryUserID: owner, Status: status}
	}
	a := ticket(first, &guest, entities.TicketStatusActive)
	b := ticket(second, &guest, entities.TicketStatusRedeemed)
	own := ticket(second, &buyer, entities.TicketStatusActive)
	if a.CanBeViewedBy(buyer, &buyer) || b.CanBeViewedBy(buyer, &buyer) {
		t.Fatal("guest credential visible to buyer")
	}
	for _, tc := range []struct {
		name     string
		tickets  []*entities.Ticket
		complete bool
	}{
		{"guest only", []*entities.Ticket{a, b}, true},
		{"mixed", []*entities.Ticket{a, own}, true},
		{"empty", nil, false},
		{"partial", []*entities.Ticket{own}, false},
		{"duplicate", []*entities.Ticket{a, a}, false},
		{"wrong distribution", []*entities.Ticket{b, own}, false},
		{"voided", []*entities.Ticket{a, ticket(second, &guest, entities.TicketStatusVoided)}, false},
		{"unknown", []*entities.Ticket{a, ticket(second, &guest, "unknown")}, false},
		{"unreadable", []*entities.Ticket{a, nil}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := SummarizeIssuance(id, lines, tc.tickets)
			if got.Quantity != 2 || got.Complete != tc.complete {
				t.Fatalf("unexpected summary %+v", got)
			}
		})
	}
	if SummarizeIssuance(uuid.New(), lines, []*entities.Ticket{a, b}).Complete || SummarizeIssuance(id, nil, nil).Complete {
		t.Fatal("invalid order confirmed")
	}
}
