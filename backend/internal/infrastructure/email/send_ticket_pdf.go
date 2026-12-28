package email

import (
	"context"
	"fmt"
	"html"
	"time"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/eventtime"
	"github.com/uduxpass/backend/internal/infrastructure/pdf"
)

// SendTicketPDFEmail sends ticket PDFs to the customer.
//
// TG-02 fix: orderLines from GetByOrderID only populate flat string fields
// (TicketTierName etc.) — the TicketTier struct pointer is always nil.
// We now build the TicketTier inline from those flat columns instead of
// requiring a pre-loaded struct relation, so the nil-pointer guard never
// fires spuriously.
//
// TG-03 fix: the PDF QR code now encodes ticket.QRCodeData (the signed
// RS256 JWT) not ticket.SerialNumber. A scanner scanning the PDF QR runs
// the same JWT-verification path as a live scan — no fallback needed.
func (s *SMTPEmailService) SendTicketPDFEmail(
	ctx context.Context,
	order *entities.Order,
	tickets []*entities.Ticket,
	orderLines []*entities.OrderLine,
	event *entities.Event,
) error {
	subject := fmt.Sprintf("Your Tickets for %s - Order %s", event.Name, order.Code)

	pdfGenerator := pdf.NewTicketPDFGenerator()
	attachments := make([]EmailAttachment, 0, len(tickets))

	for i, ticket := range tickets {
		// Find matching order line by OrderLineID
		var tierName string
		var tierPrice float64
		for _, ol := range orderLines {
			if ol.ID == ticket.OrderLineID {
				// TG-02 fix: use flat denormalised columns — TicketTierName and
				// TicketTierPrice — populated by the JOIN query in GetByOrderID.
				tierName = ol.TicketTierName
				tierPrice = ol.TicketTierPrice
				break
			}
		}
		if tierName == "" {
			tierName = "General Admission" // safe fallback
		}

		cFN := ""
		if order.CustomerFirstName != nil {
			cFN = *order.CustomerFirstName
		}
		cLN := ""
		if order.CustomerLastName != nil {
			cLN = *order.CustomerLastName
		}
		cEM := ""
		if order.CustomerEmail != nil {
			cEM = *order.CustomerEmail
		}

		// TG-03 fix: encode the signed JWT (QRCodeData) in the PDF QR image,
		// not the plain serial number. Scanners verify the JWT signature on scan.
		qrContent := ticket.QRCodeData
		if qrContent == "" {
			// Fallback to serial number if JWT somehow missing (should not happen)
			qrContent = ticket.SerialNumber
		}

		ticketData := pdf.TicketData{
			TicketID:     ticket.ID.String(),
			QRCode:       qrContent,
			SerialNumber: ticket.SerialNumber,
			EventName:    event.Name,
			EventDate:    event.EventDate,
			DoorsOpen:    event.DoorsOpen, VenueCountry: event.VenueCountry,
			VenueName:     event.VenueName,
			VenueAddress:  event.VenueAddress,
			TierName:      tierName,
			Price:         tierPrice,
			CustomerName:  cFN + " " + cLN,
			CustomerEmail: cEM,
			OrderID:       order.Code,
			TicketNumber:  i + 1,
			TotalTickets:  len(tickets),
		}

		pdfBytes, err := pdfGenerator.GenerateTicketPDF(ticketData)
		if err != nil {
			return fmt.Errorf("failed to generate PDF for ticket %s: %w", ticket.SerialNumber, err)
		}

		filename := fmt.Sprintf("ticket_%d_%s.pdf", i+1, ticket.SerialNumber)
		attachments = append(attachments, EmailAttachment{
			Filename:    filename,
			ContentType: "application/pdf",
			Data:        pdfBytes,
		})
	}

	customerFN := ""
	if order.CustomerFirstName != nil {
		customerFN = *order.CustomerFirstName
	}
	customerLN := ""
	if order.CustomerLastName != nil {
		customerLN = *order.CustomerLastName
	}
	customerEM := ""
	if order.CustomerEmail != nil {
		customerEM = *order.CustomerEmail
	}
	customerName := customerFN + " " + customerLN
	if customerName == " " {
		customerName = customerEM // EML-04 fix: avoid "Hi  ,"
	}

	data := map[string]interface{}{
		"OrderCode":    order.Code,
		"CustomerName": customerName,
		"EventName":    event.Name,
		"EventDate":    eventtime.Format(event.EventDate, event.VenueCountry),
		"VenueName":    event.VenueName,
		"VenueAddress": event.VenueAddress,
		"TicketCount":  len(tickets),
		"Total":        order.TotalAmount,
		"Year":         time.Now().Year(),
	}

	if event.DoorsOpen != nil && !event.DoorsOpen.IsZero() {
		data["DoorsOpen"] = eventtime.Format(*event.DoorsOpen, event.VenueCountry)
	}
	body, err := s.renderTemplate("ticket_pdf_email.html", data)
	if err != nil {
		body = s.getTicketPDFEmailTemplate(data)
	}

	return s.sendEmailWithAttachments(customerEM, subject, body, attachments)
}

// getTicketPDFEmailTemplate returns a default HTML template for ticket PDF emails
func (s *SMTPEmailService) getTicketPDFEmailTemplate(data map[string]interface{}) string {
	doors := ""
	if value, ok := data["DoorsOpen"].(string); ok && value != "" {
		doors = "<br>Doors open " + html.EscapeString(value)
	}
	return fmt.Sprintf(`
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: Arial, sans-serif; line-height: 1.6; color: #333; max-width: 600px; margin: 0 auto; padding: 20px; }
        .header { background: linear-gradient(135deg, #0066cc 0%%, #0052a3 100%%); color: white; padding: 30px; text-align: center; border-radius: 10px 10px 0 0; }
        .content { background: #f9f9f9; padding: 30px; border-radius: 0 0 10px 10px; }
        .ticket-info { background: white; padding: 20px; margin: 20px 0; border-radius: 8px; border-left: 4px solid #0066cc; }
        .info-row { margin: 10px 0; }
        .label { font-weight: bold; color: #666; }
        .footer { text-align: center; margin-top: 30px; padding: 20px; color: #999; font-size: 12px; }
    </style>
</head>
<body>
    <div class="header">
        <h1>🎫 Your Tickets Are Ready!</h1>
        <p>Order Confirmation: %s</p>
    </div>
    <div class="content">
        <p>Hi %s,</p>
        <p>Thank you for your purchase! Your tickets for <strong>%s</strong> are attached to this email as PDF files.</p>
        <div class="ticket-info">
            <h3>Event Details</h3>
            <div class="info-row"><span class="label">Event:</span> %s</div>
            <div class="info-row"><span class="label">Event starts</span> %s%s</div>
            <div class="info-row"><span class="label">Venue:</span> %s, %s</div>
            <div class="info-row"><span class="label">Tickets:</span> %d</div>
            <div class="info-row"><span class="label">Total:</span> ₦%.2f</div>
        </div>
        <p>Each PDF ticket contains a QR code for venue entry. Present it printed or on your mobile device.</p>
        <p>Enjoy the event! 🎉</p>
    </div>
    <div class="footer">
        <p>Powered by uduXPass &copy; %d</p>
    </div>
</body>
</html>`,
		html.EscapeString(fmt.Sprint(data["OrderCode"])),
		html.EscapeString(fmt.Sprint(data["CustomerName"])),
		html.EscapeString(fmt.Sprint(data["EventName"])),
		html.EscapeString(fmt.Sprint(data["EventName"])),
		data["EventDate"], doors,
		html.EscapeString(fmt.Sprint(data["VenueName"])),
		html.EscapeString(fmt.Sprint(data["VenueAddress"])),
		data["TicketCount"],
		data["Total"],
		data["Year"],
	)
}
