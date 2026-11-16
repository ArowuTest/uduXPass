package delivery

import (
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"testing"
)

func TestRecipientTicketGroupsKeepSignedQRPrivate(t *testing.T) {
	buyer, guest, other := uuid.New(), uuid.New(), uuid.New()
	order := &entities.Order{ID: uuid.New(), UserID: &buyer}
	ordinal1, ordinal2, ordinal3 := 1, 2, 3
	own := &entities.Ticket{ID: uuid.New(), OrderID: order.ID, BeneficiaryUserID: &buyer, BeneficiaryOrdinal: &ordinal1, Status: entities.TicketStatusActive, QRCodeData: "buyer-jwt"}
	guestA := &entities.Ticket{ID: uuid.New(), OrderID: order.ID, BeneficiaryUserID: &guest, BeneficiaryOrdinal: &ordinal2, Status: entities.TicketStatusActive, QRCodeData: "guest-a-jwt"}
	guestB := &entities.Ticket{ID: uuid.New(), OrderID: order.ID, BeneficiaryUserID: &guest, BeneficiaryOrdinal: &ordinal3, Status: entities.TicketStatusActive, QRCodeData: "guest-b-jwt"}
	groups, legacy, err := groupTicketsByRecipient(order, []*entities.Ticket{guestB, own, guestA})
	if err != nil || legacy || len(groups) != 2 || len(groups[buyer]) != 1 || len(groups[guest]) != 2 {
		t.Fatalf("wrong grouped recipient authority: groups=%+v legacy=%v err=%v", groups, legacy, err)
	}
	for _, tkt := range groups[guest] {
		if tkt.BeneficiaryUserID == nil || *tkt.BeneficiaryUserID != guest || tkt.CanBeViewedBy(buyer, &buyer) {
			t.Fatal("payer can see guest signed QR in recipient bundle")
		}
	}
	legacyTickets, old, err := groupTicketsByRecipient(order, []*entities.Ticket{{ID: uuid.New(), OrderID: order.ID, Status: entities.TicketStatusActive, QRCodeData: "legacy-jwt"}})
	if err != nil || !old || len(legacyTickets) != 0 {
		t.Fatalf("historical purchaser journey changed: %v %v", old, err)
	}
	bad := []*entities.Ticket{
		own, {ID: uuid.New(), OrderID: order.ID, Status: entities.TicketStatusActive, QRCodeData: "anonymous"},
	}
	if _, _, err := groupTicketsByRecipient(order, bad); err == nil {
		t.Fatal("mixed mapped/anonymous bundle accepted")
	}
	bad[1] = &entities.Ticket{ID: uuid.New(), OrderID: order.ID, BeneficiaryUserID: &other, Status: entities.TicketStatusVoided, QRCodeData: "voided"}
	if _, _, err := groupTicketsByRecipient(order, bad); err == nil {
		t.Fatal("voided ticket would be emailed")
	}
	bad[1] = &entities.Ticket{ID: uuid.New(), OrderID: uuid.New(), BeneficiaryUserID: &other, Status: entities.TicketStatusActive, QRCodeData: "other-order"}
	if _, _, err := groupTicketsByRecipient(order, bad); err == nil {
		t.Fatal("cross-order signed ticket bundled")
	}
}
