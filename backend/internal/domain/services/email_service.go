package services

import (
	"context"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// EmailService defines the interface for sending emails
type EmailService interface {
	// SendTicketEmail sends ticket information to the customer
	SendTicketEmail(ctx context.Context, order *entities.Order, tickets []*entities.Ticket) error

	// SendTicketPDFEmail sends ticket PDFs to the customer
	SendTicketPDFEmail(ctx context.Context, order *entities.Order, tickets []*entities.Ticket, orderLines []*entities.OrderLine, event *entities.Event) error
	// SendAttendeeTicketPDFEmail sends only this verified user's own signed
	// admission tickets, without disclosing the purchaser's financial Order.
	SendAttendeeTicketPDFEmail(ctx context.Context, recipient *entities.User, tickets []*entities.Ticket, orderLines []*entities.OrderLine, event *entities.Event) error

	// SendOrderConfirmation sends order confirmation email
	SendOrderConfirmation(ctx context.Context, order *entities.Order) error

	// SendWelcomeEmail sends welcome email to new users
	SendWelcomeEmail(ctx context.Context, user *entities.User) error

	// SendPasswordResetEmail sends password reset link
	SendPasswordResetEmail(ctx context.Context, email, resetToken string) error

	// SendVerificationCode sends a one-time numeric code to verify ownership of an
	// email address (e.g. when a user adds/changes the email on their profile).
	// purposeLabel is a short human label like "email change" used in the copy.
	SendVerificationCode(ctx context.Context, to, code, purposeLabel string) error

	// SendSecurityAlert notifies a previously-trusted contact that a sensitive
	// account change occurred, so a legitimate owner can react to a takeover attempt.
	SendSecurityAlert(ctx context.Context, to, subject, message string) error

	// SendOrganizerWelcomeEmail notifies a newly created organizer-portal login of
	// their account. Deliberately does NOT include the password — the admin who set
	// it communicates that out-of-band, same as today's manual process.
	SendOrganizerWelcomeEmail(ctx context.Context, to, contactName, organizerName, loginURL string) error

	// SendEventPublishedEmail notifies an organizer that their submitted event has
	// been reviewed and published by an admin.
	SendEventPublishedEmail(ctx context.Context, to, contactName, eventName, eventURL string) error
}
