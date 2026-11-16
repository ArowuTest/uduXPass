package delivery

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/domain/services"
)

const (
	defaultPollInterval = 5 * time.Second
	defaultLeaseTimeout = 10 * time.Minute
	defaultBatchSize    = 10
)

// Worker processes durable outbox jobs with an expiring database lease. It is
// safe to run on multiple API instances; PostgreSQL SKIP LOCKED gives each job
// to one worker at a time. Delivery is at least once.
type Worker struct {
	jobs       repositories.DeliveryJobRepository
	orders     repositories.OrderRepository
	users      repositories.UserRepository
	tickets    repositories.TicketRepository
	orderLines repositories.OrderLineRepository
	events     repositories.EventRepository
	email      services.EmailService
	workerID   string
	poll       time.Duration
	lease      time.Duration
	batchSize  int
}

func NewWorker(
	jobs repositories.DeliveryJobRepository,
	orders repositories.OrderRepository,
	users repositories.UserRepository,
	tickets repositories.TicketRepository,
	orderLines repositories.OrderLineRepository,
	events repositories.EventRepository,
	email services.EmailService,
) *Worker {
	host, _ := os.Hostname()
	if strings.TrimSpace(host) == "" {
		host = "uduxpass"
	}
	return &Worker{
		jobs:       jobs,
		orders:     orders,
		users:      users,
		tickets:    tickets,
		orderLines: orderLines,
		events:     events,
		email:      email,
		workerID:   host + ":" + uuid.NewString(),
		poll:       defaultPollInterval,
		lease:      defaultLeaseTimeout,
		batchSize:  defaultBatchSize,
	}
}

// Run blocks until ctx is cancelled. A first batch is attempted immediately so
// jobs left by a previous process do not wait for the first ticker interval.
func (w *Worker) Run(ctx context.Context) {
	if w == nil || w.jobs == nil {
		return
	}
	w.processBatch(ctx)
	ticker := time.NewTicker(w.poll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			w.processBatch(ctx)
		}
	}
}

func (w *Worker) processBatch(ctx context.Context) {
	jobs, err := w.jobs.ClaimAvailable(ctx, w.workerID, w.batchSize, w.lease)
	if err != nil {
		if ctx.Err() == nil {
			// The delivery outbox participates in the same transaction that marks
			// an order paid and creates tickets. Continuing to advertise a healthy
			// API while this relation is absent can leave externally paid orders
			// pending. Crash the process so the platform reports the deployment as
			// unhealthy instead of hiding a transaction-critical schema failure.
			if isUndefinedRelation(err) {
				panic(fmt.Sprintf("delivery outbox schema is unavailable: %v", err))
			}
			log.Printf("[delivery] claim failed: %v", err)
		}
		return
	}
	for _, job := range jobs {
		if ctx.Err() != nil {
			return
		}
		if err := w.process(ctx, job); err != nil {
			dead := job.Attempts >= job.MaxAttempts
			next := time.Now().UTC().Add(retryDelay(job.Attempts))
			if markErr := w.jobs.MarkRetry(ctx, job.ID, w.workerID, next, safeError(err), dead); markErr != nil {
				log.Printf("[delivery] failed to record retry job=%s: %v", job.ID, markErr)
			}
			continue
		}
		if err := w.jobs.MarkCompleted(ctx, job.ID, w.workerID); err != nil {
			// The email may already have been sent. Leaving the lease to expire gives
			// at-least-once semantics rather than silently losing the completion.
			log.Printf("[delivery] failed to mark complete job=%s: %v", job.ID, err)
		}
	}
}

func isUndefinedRelation(err error) bool {
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && pqErr.Code == "42P01"
}

func (w *Worker) process(ctx context.Context, job *entities.DeliveryJob) error {
	if job == nil {
		return fmt.Errorf("nil delivery job")
	}
	switch job.Kind {
	case entities.DeliveryJobKindTicketEmail:
		return w.sendTicketEmail(ctx, job)
	default:
		return fmt.Errorf("unsupported delivery job kind %q", job.Kind)
	}
}

func (w *Worker) sendTicketEmail(ctx context.Context, job *entities.DeliveryJob) error {
	if job == nil || job.ID == uuid.Nil || job.AggregateID == uuid.Nil {
		return fmt.Errorf("invalid durable ticket delivery job")
	}
	orderID := job.AggregateID
	if w.email == nil {
		return fmt.Errorf("email delivery service is not configured")
	}
	order, err := w.orders.GetByID(ctx, orderID)
	if err != nil {
		return fmt.Errorf("load order: %w", err)
	}
	// A queued email must not advertise refunded, expired or cancelled
	// purchases as valid admission merely because tickets were once issued.
	if order.Status != entities.OrderStatusPaid && order.Status != entities.OrderStatusConfirmed {
		return fmt.Errorf("ticket delivery blocked: financial Order is not paid or confirmed")
	}
	tickets, err := w.tickets.GetByOrderForDelivery(ctx, orderID)
	if err != nil {
		return fmt.Errorf("load tickets: %w", err)
	}
	if len(tickets) == 0 {
		return fmt.Errorf("order has no committed tickets")
	}
	groups, historical, err := groupTicketsByRecipient(order, tickets)
	if err != nil {
		return fmt.Errorf("validate ticket recipient delivery boundaries: %w", err)
	}
	if !historical {
		return w.sendBeneficiaryTicketEmails(ctx, job, order, groups)
	}
	// The historical single-recipient email template sends EVERY attachment
	// to the purchaser. Never distribute a different verified attendee's
	// signed admission QR by that path. Such orders require per-beneficiary
	// delivery; the attendee's authenticated ticket feed remains authoritative.
	if !ticketPDFBundleSafeForPurchaser(order, tickets) {
		return fmt.Errorf("ticket PDF bundle contains admission tokens owned by another verified attendee; purchaser delivery is prohibited")
	}
	// New beneficiary-aware Orders can only send signed PDF credentials to
	// the purchaser's CURRENT verified account email. An unchecked billing or
	// checkout contact address must never become an admission-token destination.
	deliveryOrder := order
	for _, ticket := range tickets {
		if ticket.BeneficiaryUserID == nil {
			continue // historical Orders retain their original delivery handling
		}
		if w.users == nil || order.UserID == nil {
			return fmt.Errorf("verified purchaser identity repository unavailable for ticket email")
		}
		purchaser, lookupErr := w.users.GetByID(ctx, *order.UserID)
		if lookupErr != nil {
			return fmt.Errorf("verify purchaser email delivery identity: %w", lookupErr)
		}
		deliveryOrder, lookupErr = verifiedPurchaserTicketEmailOrder(order, purchaser)
		if lookupErr != nil {
			return lookupErr
		}
		break
	}
	eventID, err := uuid.Parse(order.EventID)
	if err != nil {
		return fmt.Errorf("invalid order event id: %w", err)
	}
	event, err := w.events.GetByID(ctx, eventID)
	if err != nil {
		return fmt.Errorf("load event: %w", err)
	}
	lines, err := w.orderLines.GetByOrder(ctx, orderID)
	if err != nil {
		return fmt.Errorf("load order lines: %w", err)
	}
	if err := w.email.SendTicketPDFEmail(ctx, deliveryOrder, tickets, lines, event); err != nil {
		return fmt.Errorf("send ticket email: %w", err)
	}
	return nil
}

// verifiedPurchaserTicketEmailOrder rebinds the delivery destination to a
// currently active, email-verified purchaser without changing the persisted
// financial receipt. A phone-only/OTP-verified account cannot invent an
// unverified email destination merely to receive a signed admission PDF.
func verifiedPurchaserTicketEmailOrder(order *entities.Order, user *entities.User) (*entities.Order, error) {
	if order == nil || order.UserID == nil || user == nil ||
		*order.UserID != user.ID || !user.IsActive || !user.EmailVerified ||
		user.Email == nil || strings.TrimSpace(*user.Email) == "" {
		return nil, fmt.Errorf("verified purchaser email destination is unavailable for signed ticket delivery")
	}
	copy := *order
	copy.CustomerEmail = user.Email
	copy.Email = strings.TrimSpace(*user.Email)
	copy.CustomerFirstName = user.FirstName
	copy.CustomerLastName = user.LastName
	return &copy, nil
}

// ticketPDFBundleSafeForPurchaser is a fail-closed compatibility gate for
// the historical one-recipient SMTP/PDF implementation. Payment ownership
// never transfers a new beneficiary's admission authority to the payer.
// Historical anonymous Tickets retain their former email behaviour.
func ticketPDFBundleSafeForPurchaser(order *entities.Order, tickets []*entities.Ticket) bool {
	if order == nil || len(tickets) == 0 {
		return false
	}
	for _, ticket := range tickets {
		if ticket == nil {
			return false
		}
		if ticket.BeneficiaryUserID != nil &&
			(order.UserID == nil || !ticket.CanBeViewedBy(*order.UserID, order.UserID)) {
			return false
		}
	}
	return true
}

func retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt - 1
	if shift > 6 {
		shift = 6
	}
	return time.Minute * time.Duration(1<<shift)
}

func safeError(err error) string {
	if err == nil {
		return "unknown delivery error"
	}
	message := strings.TrimSpace(err.Error())
	if len(message) > 1000 {
		return message[:1000]
	}
	return message
}
