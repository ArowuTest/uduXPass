package delivery

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// sendBeneficiaryTicketEmails performs durable recipient-scoped delivery for
// the existing leased order-level outbox job. One recipient's accepted SMTP
// handoff is recorded separately and skipped after later recipient failures.
// No new job kind, payment enum, or second queue is introduced.
func (w *Worker) sendBeneficiaryTicketEmails(
	ctx context.Context, job *entities.DeliveryJob, order *entities.Order,
	groups map[uuid.UUID][]*entities.Ticket,
) error {
	if w.jobs == nil || w.users == nil || w.email == nil || job == nil ||
		order == nil || job.AggregateID != order.ID || len(groups) == 0 {
		return fmt.Errorf("recipient delivery authority unavailable")
	}
	accepted, err := w.jobs.ListRecipientReceipts(ctx, job.ID)
	if err != nil {
		return fmt.Errorf("load durable recipient delivery evidence: %w", err)
	}

	eventID, err := uuid.Parse(order.EventID)
	if err != nil {
		return fmt.Errorf("invalid ticket Event source: %w", err)
	}
	event, err := w.events.GetByID(ctx, eventID)
	if err != nil {
		return fmt.Errorf("load ticket Event: %w", err)
	}
	lines, err := w.orderLines.GetByOrder(ctx, order.ID)
	if err != nil {
		return fmt.Errorf("load ticket OrderLines: %w", err)
	}
	// An order-level outbox cannot declare completion if a repository query
	// silently omitted a Tier or only part of the committed ticket set.
	expected, actual := 0, 0
	for _, line := range lines {
		if line == nil || line.Quantity < 1 {
			return fmt.Errorf("incomplete commercial OrderLine quantity")
		}
		expected += line.Quantity
	}
	for _, tickets := range groups {
		actual += len(tickets)
	}
	if expected == 0 || expected != actual {
		return fmt.Errorf("refusing partial beneficiary delivery: %d tickets for %d purchased places", actual, expected)
	}

	ids := make([]uuid.UUID, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })

	// Preflight every unsent account first, so a known revoked/unverified
	// recipient cannot cause successful mail for some and immediate failure
	// for later members of the same group.
	recipients := make(map[uuid.UUID]*entities.User, len(ids))
	for _, id := range ids {
		if accepted[id] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		recipient, lookupErr := w.users.GetByID(ctx, id)
		if lookupErr != nil || recipient == nil || recipient.ID != id ||
			!recipient.IsActive || !recipient.EmailVerified ||
			recipient.Email == nil || strings.TrimSpace(*recipient.Email) == "" {
			return fmt.Errorf("verified recipient email delivery identity is not available")
		}
		for _, ticket := range groups[id] {
			if ticket == nil || !ticket.CanBeViewedBy(id, order.UserID) {
				return fmt.Errorf("ticket beneficiary no longer matches signed delivery scope")
			}
		}
		recipients[id] = recipient
	}
	for _, id := range ids {
		if accepted[id] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		recipient := recipients[id]
		// Adapter accepts only this attendee and their own signed tickets;
		// no payer order data or billing total is supplied to the mailer.
		if err := w.email.SendAttendeeTicketPDFEmail(ctx, recipient, groups[id], lines, event); err != nil {
			return fmt.Errorf("deliver signed recipient ticket attachments: %w", err)
		}
		// An SMTP handoff and PostgreSQL acknowledgement are separate
		// systems. A crash between them can duplicate an email, never mint
		// another ticket or leak a different attendee's QR.
		if err := w.jobs.RecordRecipientSent(ctx, job.ID, id, w.workerID, job.Attempts, *recipient.Email); err != nil {
			return fmt.Errorf("record recipient SMTP acceptance: %w", err)
		}
	}
	return nil
}
