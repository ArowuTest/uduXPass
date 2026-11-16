package email

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/smtp"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/services"
)

type SMTPEmailService struct {
	host     string
	port     string
	username string
	password string
	fromName string
	from     string
}

// NewSMTPEmailService creates a new SMTP email service
func NewSMTPEmailService() services.EmailService {
	return &SMTPEmailService{
		host:     os.Getenv("SMTP_HOST"),
		port:     os.Getenv("SMTP_PORT"),
		username: envFirst("SMTP_USERNAME", "SMTP_USER"),
		password: os.Getenv("SMTP_PASSWORD"),
		fromName: os.Getenv("SMTP_FROM_NAME"),
		from:     envFirst("SMTP_FROM", "SMTP_FROM_EMAIL"),
	}
}

// SendTicketEmail sends ticket information to the customer
func (s *SMTPEmailService) SendTicketEmail(ctx context.Context, order *entities.Order, tickets []*entities.Ticket) error {
	subject := fmt.Sprintf("Your Tickets for Order %s", order.Code)

	// Prepare ticket data for template
	type TicketData struct {
		Code      string
		TierName  string
		SeatLabel string // assigned-seating only; empty for general admission
		QRCodeURL string
		EventName string
		EventDate time.Time
		VenueName string
		VenueCity string
	}

	ticketDataList := make([]TicketData, len(tickets))
	for i, ticket := range tickets {
		qrURL := ""
		if ticket.QRCodeImageURL != nil {
			qrURL = *ticket.QRCodeImageURL
		}
		tierName := "Ticket"
		if ticket.TierName != nil && *ticket.TierName != "" {
			tierName = *ticket.TierName
		}
		seatLabel := ""
		if ticket.SeatLabel != nil {
			seatLabel = *ticket.SeatLabel
		}
		ticketDataList[i] = TicketData{
			Code:      ticket.SerialNumber,
			TierName:  tierName,
			SeatLabel: seatLabel,
			QRCodeURL: qrURL,
		}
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
	customerName := cFN + " " + cLN
	data := map[string]interface{}{
		"OrderCode":    order.Code,
		"CustomerName": customerName,
		"Tickets":      ticketDataList,
		"Total":        order.TotalAmount,
		"Year":         time.Now().Year(),
	}

	body, err := s.renderTemplate("ticket_email.html", data)
	if err != nil {
		return fmt.Errorf("failed to render email template: %w", err)
	}

	return s.sendEmail(cEM, subject, body)
}

// SendOrderConfirmation sends order confirmation email
func (s *SMTPEmailService) SendOrderConfirmation(ctx context.Context, order *entities.Order) error {
	subject := fmt.Sprintf("Order Confirmation - %s", order.Code)

	cFN2 := ""
	if order.CustomerFirstName != nil {
		cFN2 = *order.CustomerFirstName
	}
	cLN2 := ""
	if order.CustomerLastName != nil {
		cLN2 = *order.CustomerLastName
	}
	cEM2 := ""
	if order.CustomerEmail != nil {
		cEM2 = *order.CustomerEmail
	}
	customerName2 := cFN2 + " " + cLN2
	data := map[string]interface{}{
		"OrderCode":    order.Code,
		"CustomerName": customerName2,
		"Total":        order.TotalAmount,
		"Status":       order.Status,
		"CreatedAt":    order.CreatedAt,
		"Year":         time.Now().Year(),
	}

	body, err := s.renderTemplate("order_confirmation.html", data)
	if err != nil {
		return fmt.Errorf("failed to render email template: %w", err)
	}

	return s.sendEmail(cEM2, subject, body)
}

// SendWelcomeEmail sends welcome email to new users
func (s *SMTPEmailService) SendWelcomeEmail(ctx context.Context, user *entities.User) error {
	subject := "Welcome to uduXPass!"

	data := map[string]interface{}{
		"FirstName": user.FirstName,
		"Email":     user.Email,
		"Year":      time.Now().Year(),
	}

	body, err := s.renderTemplate("welcome_email.html", data)
	if err != nil {
		return fmt.Errorf("failed to render email template: %w", err)
	}

	email := ""
	if user.Email != nil {
		email = *user.Email
	}
	return s.sendEmail(email, subject, body)
}

// SendPasswordResetEmail sends password reset link
func (s *SMTPEmailService) SendPasswordResetEmail(ctx context.Context, email, resetToken string) error {
	subject := "Password Reset Request"

	resetURL := fmt.Sprintf("%s/reset-password?token=%s", os.Getenv("FRONTEND_URL"), resetToken)

	data := map[string]interface{}{
		"ResetURL": resetURL,
		"Year":     time.Now().Year(),
	}

	body, err := s.renderTemplate("password_reset.html", data)
	if err != nil {
		return fmt.Errorf("failed to render email template: %w", err)
	}

	return s.sendEmail(email, subject, body)
}

// SendVerificationCode emails a one-time code used to verify ownership of an email
// address (profile email add/change). When SMTP is not configured it falls back to
// logging the code — same interim behaviour as phone OTPs — so the flow still works
// in environments without a mail provider. Remove the fallback once SMTP is live.
func (s *SMTPEmailService) SendVerificationCode(ctx context.Context, to, code, purposeLabel string) error {
	label := purposeLabel
	if label == "" {
		label = "verification"
	}
	subject := "Your uduXPass verification code"
	body := fmt.Sprintf(`<div style="font-family:Arial,Helvetica,sans-serif;max-width:480px;margin:0 auto;padding:24px;color:#111827">`+
		`<h2 style="margin:0 0 12px">Confirm your %s</h2>`+
		`<p style="margin:0 0 16px;color:#4b5563">Enter this code to confirm the change on your uduXPass account:</p>`+
		`<div style="font-size:32px;font-weight:800;letter-spacing:8px;color:#DB2777;background:#FFF7ED;border:1px solid #FCD9B6;border-radius:12px;padding:16px;text-align:center">%s</div>`+
		`<p style="margin:16px 0 0;color:#6b7280;font-size:13px">This code expires in a few minutes. If you didn't request this, you can safely ignore this email — your account is unchanged.</p>`+
		`</div>`, html.EscapeString(label), html.EscapeString(code))

	configured, err := s.validateSendConfig(to)
	if err != nil {
		return err
	}
	if !configured {
		// Never print a live one-time code to logs in a production-like environment
		// — logs are persisted and often broadly readable, so a logged OTP is an
		// account-takeover primitive. Fail closed instead: the caller surfaces a
		// generic "couldn't send code" and no secret leaks. The plaintext fallback
		// remains only for local development without a mail provider.
		if isProductionLikeEnv() {
			log.Printf("[EMAIL-OTP] delivery unavailable to=%s purpose=%s (SMTP not configured)", to, label)
			return fmt.Errorf("email delivery is not configured")
		}
		log.Printf("[EMAIL-OTP-FALLBACK] to=%s code=%s purpose=%s (SMTP not configured)", to, code, label)
		return nil
	}
	return s.sendEmail(to, subject, body)
}

// SendSecurityAlert notifies a (former) contact about a sensitive account change.
// Best-effort: never blocks the change. Falls back to a log line when SMTP is off.
func (s *SMTPEmailService) SendSecurityAlert(ctx context.Context, to, subject, message string) error {
	if strings.TrimSpace(to) == "" {
		return nil
	}
	body := fmt.Sprintf(`<div style="font-family:Arial,Helvetica,sans-serif;max-width:480px;margin:0 auto;padding:24px;color:#111827">`+
		`<h2 style="margin:0 0 12px">Security notice</h2>`+
		`<p style="margin:0 0 16px;color:#4b5563">%s</p>`+
		`<p style="margin:0;color:#6b7280;font-size:13px">If this was you, no action is needed. If not, contact support@uduxpass.com immediately.</p>`+
		`</div>`, html.EscapeString(message))

	configured, err := s.validateSendConfig(to)
	if err != nil {
		return err
	}
	if !configured {
		log.Printf("[EMAIL-ALERT-FALLBACK] to=%s msg=%s (SMTP not configured)", to, message)
		return nil
	}
	return s.sendEmail(to, subject, body)
}

// SendOrganizerWelcomeEmail notifies a newly created organizer-portal login. Best-effort,
// same fallback pattern as SendVerificationCode/SendSecurityAlert: never blocks the
// calling flow, just logs when SMTP isn't configured.
func (s *SMTPEmailService) SendOrganizerWelcomeEmail(ctx context.Context, to, contactName, organizerName, loginURL string) error {
	subject := "Your uduXPass Organizer account is ready"
	body := fmt.Sprintf(`<div style="font-family:Arial,Helvetica,sans-serif;max-width:480px;margin:0 auto;padding:24px;color:#111827">`+
		`<h2 style="margin:0 0 12px">Welcome to uduXPass, %s</h2>`+
		`<p style="margin:0 0 16px;color:#4b5563">An organizer portal account has been created for <strong>%s</strong> with the login email <strong>%s</strong>.</p>`+
		`<p style="margin:0 0 16px;color:#4b5563">Your uduXPass contact will share your initial password separately. You'll be asked to choose a new one the first time you sign in.</p>`+
		`<a href="%s" style="display:inline-block;background:#F59E0B;color:#0f1729;font-weight:700;text-decoration:none;padding:12px 20px;border-radius:10px">Sign in to the Organizer Portal</a>`+
		`<p style="margin:16px 0 0;color:#6b7280;font-size:13px">If you weren't expecting this, contact support@uduxpass.com.</p>`+
		`</div>`, html.EscapeString(contactName), html.EscapeString(organizerName), html.EscapeString(to), loginURL)

	configured, err := s.validateSendConfig(to)
	if err != nil {
		return err
	}
	if !configured {
		log.Printf("[EMAIL-ORGANIZER-WELCOME-FALLBACK] to=%s organizer=%s (SMTP not configured)", to, organizerName)
		return nil
	}
	return s.sendEmail(to, subject, body)
}

// SendEventPublishedEmail notifies an organizer that their submitted event is now live.
func (s *SMTPEmailService) SendEventPublishedEmail(ctx context.Context, to, contactName, eventName, eventURL string) error {
	subject := fmt.Sprintf("Your event \"%s\" is now live", eventName)
	body := fmt.Sprintf(`<div style="font-family:Arial,Helvetica,sans-serif;max-width:480px;margin:0 auto;padding:24px;color:#111827">`+
		`<h2 style="margin:0 0 12px">Good news, %s!</h2>`+
		`<p style="margin:0 0 16px;color:#4b5563">A uduXPass admin has reviewed and published <strong>%s</strong> — it's now visible to buyers.</p>`+
		`<a href="%s" style="display:inline-block;background:#F59E0B;color:#0f1729;font-weight:700;text-decoration:none;padding:12px 20px;border-radius:10px">View your event</a>`+
		`</div>`, html.EscapeString(contactName), html.EscapeString(eventName), eventURL)

	configured, err := s.validateSendConfig(to)
	if err != nil {
		return err
	}
	if !configured {
		log.Printf("[EMAIL-EVENT-PUBLISHED-FALLBACK] to=%s event=%s (SMTP not configured)", to, eventName)
		return nil
	}
	return s.sendEmail(to, subject, body)
}

// sendEmail sends an email using SMTP
func (s *SMTPEmailService) sendEmail(to, subject, body string) error {
	if err := rejectUnsafeMailHeaders(to, subject, s.fromHeader()); err != nil {
		return err
	}
	configured, err := s.validateSendConfig(to)
	if err != nil {
		return err
	}
	if !configured {
		return nil
	}

	fromHeader := s.fromHeader()

	// Build email message
	msg := []byte(fmt.Sprintf("From: %s\r\n"+
		"To: %s\r\n"+
		"Subject: %s\r\n"+
		"MIME-Version: 1.0\r\n"+
		"Content-Type: text/html; charset=UTF-8\r\n"+
		"\r\n"+
		"%s\r\n", fromHeader, to, subject, body))

	// Connect to SMTP server
	auth := smtp.PlainAuth("", s.username, s.password, s.host)
	addr := fmt.Sprintf("%s:%s", s.host, s.port)

	err = smtp.SendMail(addr, auth, s.from, []string{to}, msg)
	if err != nil {
		return fmt.Errorf("failed to send email: %w", err)
	}
	return nil
}

func (s *SMTPEmailService) validateSendConfig(to string) (bool, error) {
	if to == "" {
		return false, fmt.Errorf("recipient email is required")
	}
	// If SMTP is not configured, allow local/dev mode but fail loudly in
	// production-like environments so ticket delivery cannot look successful.
	if s.host == "" || s.port == "" {
		if isProductionLikeEnv() && !emailDeliveryDisabled() {
			return false, fmt.Errorf("SMTP is not configured; set SMTP_HOST and SMTP_PORT or EMAIL_DELIVERY_DISABLED=true")
		}
		return false, nil
	}
	if s.username == "" || s.password == "" || s.from == "" {
		return false, fmt.Errorf("SMTP is partially configured; username, password, and from address are required")
	}
	return true, nil
}

func (s *SMTPEmailService) fromHeader() string {
	fromHeader := s.from
	if s.fromName != "" {
		fromHeader = fmt.Sprintf("%s <%s>", s.fromName, s.from)
	}
	return fromHeader
}

func isProductionLikeEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ENV"))) {
	case "production", "staging":
		return true
	default:
		return false
	}
}

func emailDeliveryDisabled() bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv("EMAIL_DELIVERY_DISABLED")))
	return value == "true" || value == "1" || value == "yes"
}

func envFirst(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}

// renderTemplate renders an HTML email template
func (s *SMTPEmailService) renderTemplate(templateName string, data interface{}) (string, error) {
	templatePath := filepath.Join("templates", "emails", templateName)

	// Check if template file exists
	if _, err := os.Stat(templatePath); os.IsNotExist(err) {
		// Use default template if file doesn't exist
		return s.getDefaultTemplate(templateName, data)
	}

	tmpl, err := template.ParseFiles(templatePath)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

// getDefaultTemplate returns a simple default template
func (s *SMTPEmailService) getDefaultTemplate(templateName string, data interface{}) (string, error) {
	switch templateName {
	case "ticket_email.html":
		return s.renderTicketTemplate(data)
	case "order_confirmation.html":
		return s.renderOrderConfirmationTemplate(data)
	case "welcome_email.html":
		return s.renderWelcomeTemplate(data)
	case "password_reset.html":
		return s.renderPasswordResetTemplate(data)
	default:
		return "<html><body><p>Email content</p></body></html>", nil
	}
}

func (s *SMTPEmailService) renderTicketTemplate(data interface{}) (string, error) {
	// Email-safe, on-brand template (inline styles + table layout — many clients strip
	// <style> and flex/grid). uduXPass amber brand; the ticket serial is shown large as a
	// fallback when the client blocks the QR image.
	tmpl := `
<!DOCTYPE html>
<html>
<head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"></head>
<body style="margin:0; padding:0; background-color:#f4f4f7; font-family:Helvetica,Arial,sans-serif; color:#1c1c28;">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background-color:#f4f4f7; padding:24px 12px;">
    <tr><td align="center">
      <table role="presentation" width="600" cellpadding="0" cellspacing="0" style="max-width:600px; width:100%; background:#ffffff; border-radius:16px; overflow:hidden; box-shadow:0 2px 8px rgba(0,0,0,0.06);">
        <!-- Header -->
        <tr><td style="background:linear-gradient(135deg,#F59E0B 0%,#DB2777 100%); padding:32px 28px; text-align:center;">
          <div style="font-size:24px; font-weight:800; color:#1c1c28; letter-spacing:-0.5px;">udu<span style="color:#ffffff;">X</span>Pass</div>
          <div style="font-size:15px; color:#1c1c28; margin-top:6px; font-weight:600;">🎟️ Your tickets are confirmed</div>
        </td></tr>
        <!-- Body -->
        <tr><td style="padding:28px;">
          <p style="margin:0 0 4px; font-size:15px;">Hi {{.CustomerName}},</p>
          <p style="margin:0 0 20px; font-size:15px; color:#54546b;">Your order <strong style="color:#1c1c28;">{{.OrderCode}}</strong> is confirmed. Your ticket{{if gt (len .Tickets) 1}}s are{{else}} is{{end}} below — present the QR (or the code) at the gate.</p>

          {{range .Tickets}}
          <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="border:1px solid #ececf1; border-radius:12px; margin:0 0 16px;">
            <tr><td style="padding:18px 18px 8px;">
              <div style="font-size:11px; font-weight:700; text-transform:uppercase; letter-spacing:1px; color:#B45309;">{{.TierName}}</div>
              <div style="font-family:'Courier New',monospace; font-size:20px; font-weight:700; color:#1c1c28; margin-top:4px;">{{.Code}}</div>
              {{if .SeatLabel}}<div style="font-size:13px; font-weight:700; color:#1c1c28; margin-top:4px;">Seat {{.SeatLabel}}</div>{{end}}
            </td></tr>
            {{if .QRCodeURL}}
            <tr><td align="center" style="padding:8px 18px 18px;">
              <img src="{{.QRCodeURL}}" alt="Ticket QR code" width="180" style="display:block; width:180px; max-width:180px; border-radius:8px;">
            </td></tr>
            {{end}}
          </table>
          {{end}}

          <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="margin:8px 0 0;">
            <tr><td style="font-size:15px; color:#54546b;">Total paid</td>
                <td align="right" style="font-size:18px; font-weight:800; color:#B45309;">&#8358;{{.Total}}</td></tr>
          </table>

          <p style="margin:24px 0 0; font-size:14px; color:#54546b;">Keep this email safe — each QR admits one entry and scans once. See you there! 🎉</p>
        </td></tr>
        <!-- Footer -->
        <tr><td style="padding:20px 28px; background:#fafafb; border-top:1px solid #ececf1; text-align:center;">
          <p style="margin:0 0 4px; font-size:12px; color:#8a8a9e;">Need help? <a href="mailto:support@uduxpass.com" style="color:#B45309; text-decoration:none;">support@uduxpass.com</a></p>
          <p style="margin:0; font-size:12px; color:#a8a8b8;">&copy; {{.Year}} uduXPass · Africa&apos;s premier event ticketing</p>
        </td></tr>
      </table>
    </td></tr>
  </table>
</body>
</html>
`
	t, err := template.New("ticket").Parse(tmpl)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func (s *SMTPEmailService) renderOrderConfirmationTemplate(data interface{}) (string, error) {
	tmpl := `
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: Arial, sans-serif; line-height: 1.6; color: #333; }
        .container { max-width: 600px; margin: 0 auto; padding: 20px; }
        .header { background: linear-gradient(135deg, #667eea 0%, #764ba2 100%); color: white; padding: 30px; text-align: center; }
        .content { padding: 20px; }
        .footer { text-align: center; color: #666; font-size: 12px; margin-top: 30px; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>✅ Order Confirmed!</h1>
        </div>
        <div class="content">
            <p>Hi {{.CustomerName}},</p>
            <p>Your order <strong>{{.OrderCode}}</strong> has been confirmed!</p>
            <p><strong>Total:</strong> ₦{{.Total}}</p>
            <p><strong>Status:</strong> {{.Status}}</p>
            <p>You will receive your tickets shortly after payment is processed.</p>
        </div>
        <div class="footer">
            <p>&copy; {{.Year}} uduXPass. All rights reserved.</p>
        </div>
    </div>
</body>
</html>
`
	t, err := template.New("order").Parse(tmpl)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func (s *SMTPEmailService) renderWelcomeTemplate(data interface{}) (string, error) {
	tmpl := `
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: Arial, sans-serif; line-height: 1.6; color: #333; }
        .container { max-width: 600px; margin: 0 auto; padding: 20px; }
        .header { background: linear-gradient(135deg, #667eea 0%, #764ba2 100%); color: white; padding: 30px; text-align: center; }
        .content { padding: 20px; }
        .footer { text-align: center; color: #666; font-size: 12px; margin-top: 30px; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>🎉 Welcome to uduXPass!</h1>
        </div>
        <div class="content">
            <p>Hi {{.FirstName}},</p>
            <p>Welcome to uduXPass - your premium event ticketing platform!</p>
            <p>We're excited to have you join our community. Start exploring amazing events and book your tickets today!</p>
            <p><strong>Your registered email:</strong> {{.Email}}</p>
        </div>
        <div class="footer">
            <p>&copy; {{.Year}} uduXPass. All rights reserved.</p>
        </div>
    </div>
</body>
</html>
`
	t, err := template.New("welcome").Parse(tmpl)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}

func (s *SMTPEmailService) renderPasswordResetTemplate(data interface{}) (string, error) {
	tmpl := `
<!DOCTYPE html>
<html>
<head>
    <meta charset="UTF-8">
    <style>
        body { font-family: Arial, sans-serif; line-height: 1.6; color: #333; }
        .container { max-width: 600px; margin: 0 auto; padding: 20px; }
        .header { background: linear-gradient(135deg, #667eea 0%, #764ba2 100%); color: white; padding: 30px; text-align: center; }
        .content { padding: 20px; }
        .button { background-color: #667eea; color: white; padding: 12px 30px; text-decoration: none; border-radius: 5px; display: inline-block; margin: 20px 0; }
        .footer { text-align: center; color: #666; font-size: 12px; margin-top: 30px; }
    </style>
</head>
<body>
    <div class="container">
        <div class="header">
            <h1>🔐 Password Reset Request</h1>
        </div>
        <div class="content">
            <p>You requested to reset your password.</p>
            <p>Click the button below to reset your password:</p>
            <a href="{{.ResetURL}}" class="button">Reset Password</a>
            <p style="font-size: 12px; color: #666;">If you didn't request this, please ignore this email.</p>
        </div>
        <div class="footer">
            <p>&copy; {{.Year}} uduXPass. All rights reserved.</p>
        </div>
    </div>
</body>
</html>
`
	t, err := template.New("reset").Parse(tmpl)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return "", err
	}

	return buf.String(), nil
}
