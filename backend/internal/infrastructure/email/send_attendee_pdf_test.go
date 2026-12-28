package email

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestRecipientTicketPDFRejectsCrossAttendeeAndFinancialIdentifiers(t *testing.T) {
	t.Setenv("ENV", "production")
	t.Setenv("EMAIL_DELIVERY_DISABLED", "true")
	recipient := entities.NewGoogleUser("genuine@example.test", "Genuine", "Attendee")
	other := entities.NewGoogleUser("other@example.test", "Other", "Attendee")
	event := entities.NewEvent(uuid.New(), "Verified Recipient Concert", "verified-recipient-concert",
		time.Now().UTC().Add(24*time.Hour), "Venue", "City Road", "Lagos", "Nigeria")
	line := entities.NewOrderLine(uuid.New(), uuid.New(), 1, 2500)
	line.TicketTierName = "General Admission"
	ticket := entities.NewTicket(line.ID, entities.GenerateTicketSerial(event.ID, uuid.New()), "a.signed.rs256.test.jwt")
	ticket.OrderID = line.OrderID
	ordinal := 1
	ticket.BeneficiaryUserID = &recipient.ID
	ticket.BeneficiaryOrdinal = &ordinal
	mail := &SMTPEmailService{}
	if err := mail.SendAttendeeTicketPDFEmail(context.Background(), recipient, []*entities.Ticket{ticket}, []*entities.OrderLine{line}, event); err != nil {
		t.Fatalf("recipient signed PDF rendering failed: %v", err)
	}
	if err := mail.SendAttendeeTicketPDFEmail(context.Background(), other, []*entities.Ticket{ticket}, []*entities.OrderLine{line}, event); err == nil {
		t.Fatal("email attachment would expose a different verified attendee's signed QR")
	}
	ticket.Status = entities.TicketStatusVoided
	if err := mail.SendAttendeeTicketPDFEmail(context.Background(), recipient, []*entities.Ticket{ticket}, []*entities.OrderLine{line}, event); err == nil {
		t.Fatal("voided ticket was sent as valid admission")
	}
	ticket.Status = entities.TicketStatusActive
	recipient.EmailVerified = false
	if err := mail.SendAttendeeTicketPDFEmail(context.Background(), recipient, []*entities.Ticket{ticket}, []*entities.OrderLine{line}, event); err == nil {
		t.Fatal("no longer verified recipient obtained email admission token")
	}
}

func TestOmitUnavailableDoors(t *testing.T) {
	if doorsLine(&entities.Event{}) != "" {
		t.Error("missing doors must be omitted")
	}
}
