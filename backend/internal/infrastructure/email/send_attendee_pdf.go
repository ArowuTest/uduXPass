package email

import (
	"context"
	"fmt"
	"html"
	"strings"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/eventtime"
	"github.com/uduxpass/backend/internal/infrastructure/pdf"
)

// SendAttendeeTicketPDFEmail sends only the verified attendee's own signed
// admission credentials. It intentionally does not accept a purchaser Order,
// financial amount, payment reference or billing address.
func (s *SMTPEmailService) SendAttendeeTicketPDFEmail(
	ctx context.Context, recipient *entities.User, tickets []*entities.Ticket,
	orderLines []*entities.OrderLine, event *entities.Event,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if recipient == nil || !recipient.IsActive || !recipient.EmailVerified ||
		recipient.Email == nil || strings.TrimSpace(*recipient.Email) == "" ||
		event == nil || len(tickets) == 0 {
		return fmt.Errorf("attendee ticket email requires an active verified account and issued tickets")
	}
	to := strings.TrimSpace(*recipient.Email)
	if strings.ContainsAny(to, "\r\n") {
		return fmt.Errorf("invalid verified attendee email")
	}

	tiers := make(map[string]*entities.OrderLine, len(orderLines))
	for _, line := range orderLines {
		if line != nil {
			tiers[line.ID.String()] = line
		}
	}
	nameParts := make([]string, 0, 2)
	if recipient.FirstName != nil && strings.TrimSpace(*recipient.FirstName) != "" {
		nameParts = append(nameParts, strings.TrimSpace(*recipient.FirstName))
	}
	if recipient.LastName != nil && strings.TrimSpace(*recipient.LastName) != "" {
		nameParts = append(nameParts, strings.TrimSpace(*recipient.LastName))
	}
	name := strings.Join(nameParts, " ")
	if name == "" {
		name = to
	}

	generator := pdf.NewTicketPDFGenerator()
	attachments := make([]EmailAttachment, 0, len(tickets))
	for i, ticket := range tickets {
		if ticket == nil || ticket.BeneficiaryUserID == nil ||
			*ticket.BeneficiaryUserID != recipient.ID ||
			ticket.Status != entities.TicketStatusActive ||
			!entities.IsSupportedTicketSerial(ticket.SerialNumber) ||
			strings.TrimSpace(ticket.QRCodeData) == "" {
			return fmt.Errorf("ticket does not belong to verified attendee or has invalid signed admission authority")
		}
		line, ok := tiers[ticket.OrderLineID.String()]
		if !ok {
			return fmt.Errorf("ticket has no matching canonical OrderLine")
		}
		tierName := line.TicketTierName
		if tierName == "" && ticket.TierName != nil {
			tierName = *ticket.TierName
		}
		if strings.TrimSpace(tierName) == "" {
			return fmt.Errorf("ticket tier identity unavailable")
		}
		document, err := generator.GenerateTicketPDF(pdf.TicketData{
			TicketID:     ticket.ID.String(),
			QRCode:       ticket.QRCodeData,
			SerialNumber: ticket.SerialNumber,
			EventName:    event.Name,
			EventDate:    event.EventDate,
			DoorsOpen:    event.DoorsOpen, VenueCountry: event.VenueCountry,
			VenueName:     event.VenueName,
			VenueAddress:  event.VenueAddress,
			TierName:      tierName,
			Price:         line.UnitPrice,
			CustomerName:  name,
			CustomerEmail: to,
			// No purchaser financial Order ID or total is given to invitees.
			TicketNumber: i + 1,
			TotalTickets: len(tickets),
		})
		if err != nil {
			return fmt.Errorf("render attendee ticket PDF: %w", err)
		}
		attachments = append(attachments, EmailAttachment{
			Filename:    "ticket_" + ticket.SerialNumber + ".pdf",
			ContentType: "application/pdf", Data: document,
		})
	}
	subject := "Your uduXPass admission tickets for " + event.Name
	body := fmt.Sprintf(
		"<div style=\"font-family:Arial,sans-serif;max-width:600px;padding:24px\">"+
			"<h2>Your event tickets are ready</h2>"+
			"<p>Hello %s,</p><p>You have %d admission ticket(s) for <strong>%s</strong>.</p>"+
			"<p>Event starts %s%s</p><p>%s</p>"+
			"<p>Only your tickets are attached. You can also access them in your verified uduXPass account.</p>"+
			"<p>Present the signed QR at the event entrance. Do not share it.</p>"+
			"<p style=\"font-size:12px;color:#666\">uduXPass</p></div>",
		html.EscapeString(name), len(tickets), html.EscapeString(event.Name),
		eventtime.Format(event.EventDate, event.VenueCountry), doorsLine(event),
		html.EscapeString(event.VenueName),
	)
	return s.sendEmailWithAttachments(to, subject, body, attachments)
}

func doorsLine(event *entities.Event) string {
	if event.DoorsOpen == nil || event.DoorsOpen.IsZero() {
		return ""
	}
	return "<br>Doors open " + eventtime.Format(*event.DoorsOpen, event.VenueCountry)
}
