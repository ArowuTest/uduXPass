package delivery

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/domain/services"
)

type recipientReceiptsFake struct {
	repositories.DeliveryJobRepository
	delivered   map[uuid.UUID]bool
	newReceipts []uuid.UUID
}

func (f *recipientReceiptsFake) ListRecipientReceipts(_ context.Context, _ uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	for id, yes := range f.delivered {
		out[id] = yes
	}
	return out, nil
}
func (f *recipientReceiptsFake) RecordRecipientSent(_ context.Context, _, id uuid.UUID, _ string, _ int, _ string) error {
	f.delivered[id] = true
	f.newReceipts = append(f.newReceipts, id)
	return nil
}

type recipientUsersFake struct {
	repositories.UserRepository
	people map[uuid.UUID]*entities.User
}

func (f *recipientUsersFake) GetByID(_ context.Context, id uuid.UUID) (*entities.User, error) {
	person := f.people[id]
	if person == nil {
		return nil, errors.New("recipient not found")
	}
	return person, nil
}

type recipientEventFake struct {
	repositories.EventRepository
	value *entities.Event
}

func (f *recipientEventFake) GetByID(_ context.Context, _ uuid.UUID) (*entities.Event, error) {
	return f.value, nil
}

type recipientLinesFake struct {
	repositories.OrderLineRepository
	value []*entities.OrderLine
}

func (f *recipientLinesFake) GetByOrder(_ context.Context, _ uuid.UUID) ([]*entities.OrderLine, error) {
	return f.value, nil
}

type recipientMailSpy struct {
	services.EmailService
	failedUser uuid.UUID
	calls      []uuid.UUID
}

func (f *recipientMailSpy) SendAttendeeTicketPDFEmail(_ context.Context, user *entities.User, tickets []*entities.Ticket, _ []*entities.OrderLine, _ *entities.Event) error {
	f.calls = append(f.calls, user.ID)
	for _, ticket := range tickets {
		if ticket == nil || ticket.BeneficiaryUserID == nil ||
			*ticket.BeneficiaryUserID != user.ID {
			return errors.New("attendee data leaked across email")
		}
	}
	if user.ID == f.failedUser {
		return errors.New("simulated SMTP outage")
	}
	return nil
}
func TestPartialAttendeeDeliveryRetrySkipsAlreadyAcceptedRecipients(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	buyer := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	guest := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	eventID, orderID, lineID := uuid.New(), uuid.New(), uuid.New()
	emailBuyer, emailGuest := "buyer@example.test", "guest@example.test"
	buyerUser := &entities.User{ID: buyer, Email: &emailBuyer, EmailVerified: true, IsActive: true}
	guestUser := &entities.User{ID: guest, Email: &emailGuest, EmailVerified: true, IsActive: true}
	order := &entities.Order{ID: orderID, EventID: eventID.String(), UserID: &buyer, Status: entities.OrderStatusPaid}
	a, b := 1, 2
	first := &entities.Ticket{ID: uuid.New(), OrderID: orderID, OrderLineID: lineID,
		BeneficiaryUserID: &buyer, BeneficiaryOrdinal: &a, Status: entities.TicketStatusActive, QRCodeData: "signed-a"}
	second := &entities.Ticket{ID: uuid.New(), OrderID: orderID, OrderLineID: lineID,
		BeneficiaryUserID: &guest, BeneficiaryOrdinal: &b, Status: entities.TicketStatusActive, QRCodeData: "signed-b"}
	groups, legacy, err := groupTicketsByRecipient(order, []*entities.Ticket{first, second})
	if err != nil || legacy {
		t.Fatalf("cannot group two verified recipients: %v", err)
	}
	receipts := &recipientReceiptsFake{delivered: map[uuid.UUID]bool{}}
	sender := &recipientMailSpy{failedUser: guest}
	worker := &Worker{
		jobs:       receipts,
		users:      &recipientUsersFake{people: map[uuid.UUID]*entities.User{buyer: buyerUser, guest: guestUser}},
		events:     &recipientEventFake{value: &entities.Event{ID: eventID, Name: "Test Event"}},
		orderLines: &recipientLinesFake{value: []*entities.OrderLine{{ID: lineID, OrderID: orderID, Quantity: 2}}},
		email:      sender, workerID: "test-claim",
	}
	job := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, orderID)
	job.Attempts = 1
	if err := worker.sendBeneficiaryTicketEmails(ctx, job, order, groups); err == nil {
		t.Fatal("second-recipient SMTP failure was silently treated as success")
	}
	if !receipts.delivered[buyer] || receipts.delivered[guest] || len(sender.calls) != 2 {
		t.Fatalf("partial recipient delivery lost custody: receipts=%v attempts=%v", receipts.delivered, sender.calls)
	}
	job.Attempts = 2
	sender.failedUser = uuid.Nil
	if err := worker.sendBeneficiaryTicketEmails(ctx, job, order, groups); err != nil {
		t.Fatal(err)
	}
	if len(sender.calls) != 3 || sender.calls[2] != guest || len(receipts.newReceipts) != 2 ||
		!receipts.delivered[guest] {
		t.Fatalf("retry resent an already accepted recipient: calls=%v receipts=%v", sender.calls, receipts.newReceipts)
	}
}
