package entities

import (
	"github.com/google/uuid"
	"testing"
)

func TestTicketAttendeeOwnsQRAndLegacyPayerFallback(t *testing.T) {
	purchaser := uuid.New()
	attendee := uuid.New()
	other := uuid.New()
	line := uuid.New()
	ticket := NewTicket(line, "TIX-TEST-000001", "signed-qr")
	ticket.BeneficiaryUserID = &attendee
	ordinal := 1
	ticket.BeneficiaryOrdinal = &ordinal

	if !ticket.CanBeViewedBy(attendee, &purchaser) {
		t.Fatal("verified attendee denied their own signed ticket")
	}
	if ticket.CanBeViewedBy(purchaser, &purchaser) {
		t.Fatal("purchaser can retrieve another attendee's admission token")
	}
	if ticket.CanBeViewedBy(other, &purchaser) || ticket.CanBeViewedBy(uuid.Nil, &purchaser) {
		t.Fatal("unrelated/unauthenticated principal granted admission token")
	}

	// Pre-beneficiary historical tickets retain the actual purchaser's access.
	ticket.BeneficiaryUserID = nil
	ticket.BeneficiaryOrdinal = nil
	if !ticket.CanBeViewedBy(purchaser, &purchaser) ||
		ticket.CanBeViewedBy(attendee, &purchaser) ||
		ticket.CanBeViewedBy(purchaser, nil) {
		t.Fatal("legacy purchaser fallback crossed the historical ticket boundary")
	}
	var missing *Ticket
	if missing.CanBeViewedBy(purchaser, &purchaser) {
		t.Fatal("nil ticket granted admission rights")
	}
}
