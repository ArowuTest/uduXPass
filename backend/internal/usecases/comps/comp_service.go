// Package comps implements complimentary (free) ticket allocation to a list of
// mobile numbers (MSISDNs). The driving use case: a partner such as MTN sponsors
// an event and wants tickets issued free to a set of their subscribers.
//
// For each MSISDN the service: finds-or-creates a phone-identity user, reserves
// tier inventory, creates a zero-value comp order + order line, signs a ticket
// (same RS256 QR as paid tickets so it scans identically), and optionally SMS-
// notifies the recipient. The recipient logs in with their number + OTP and sees
// the ticket on their dashboard.
package comps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/pkg/qrcode"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

// SMSNotifier sends a short notification to a recipient. The concrete provider
// is selected during composition; this service remains vendor-neutral.
type SMSNotifier interface {
	Send(ctx context.Context, phone, message string) error
}

// PhoneNormalizer canonicalises a raw MSISDN. Injected to share the exact same
// normalisation the auth flow uses, so login matches the allocated number.
type PhoneNormalizer func(string) string

// CompService issues complimentary tickets.
type CompService struct {
	eventRepo  repositories.EventRepository
	tierRepo   repositories.TicketTierRepository
	unitOfWork repositories.UnitOfWork
	signer     *ticketjwt.Signer
	qr         *qrcode.Generator
	sms        SMSNotifier
	normalize  PhoneNormalizer
}

// NewCompService creates a complimentary-ticket service.
func NewCompService(
	eventRepo repositories.EventRepository,
	tierRepo repositories.TicketTierRepository,
	unitOfWork repositories.UnitOfWork,
	signer *ticketjwt.Signer,
	sms SMSNotifier,
	normalize PhoneNormalizer,
) *CompService {
	return &CompService{
		eventRepo:  eventRepo,
		tierRepo:   tierRepo,
		unitOfWork: unitOfWork,
		signer:     signer,
		qr:         qrcode.NewGenerator(),
		sms:        sms,
		normalize:  normalize,
	}
}

// AllocateRequest describes a bulk comp allocation.
type AllocateRequest struct {
	EventID      uuid.UUID
	TicketTierID uuid.UUID
	PhoneNumbers []string
	Note         string
	AdminID      uuid.UUID // issuing admin — recorded on each comp order for audit
}

// PhoneResult is the per-MSISDN outcome.
type PhoneResult struct {
	Phone   string `json:"phone"`
	Status  string `json:"status"` // issued | skipped_duplicate | failed
	Message string `json:"message,omitempty"`
}

// AllocateResponse aggregates the outcome of a bulk allocation.
type AllocateResponse struct {
	Total   int           `json:"total"`
	Issued  int           `json:"issued"`
	Skipped int           `json:"skipped"`
	Failed  int           `json:"failed"`
	Results []PhoneResult `json:"results"`
}

// AllocateFreeTickets issues one comp ticket per unique MSISDN for the given
// event + tier. Each phone is processed in its own transaction so one failure
// does not roll back the whole batch. Duplicate allocations (same phone already
// holding a ticket for this event) are skipped, and re-uploading is safe.
func (s *CompService) AllocateFreeTickets(ctx context.Context, req *AllocateRequest) (*AllocateResponse, error) {
	if req == nil || req.EventID == uuid.Nil || req.TicketTierID == uuid.Nil || req.AdminID == uuid.Nil {
		return nil, entities.NewValidationError("allocation", "event, tier and issuing admin are required")
	}
	if len(req.PhoneNumbers) == 0 || len(req.PhoneNumbers) > 5000 {
		return nil, entities.NewValidationError("phone_numbers", "provide between 1 and 5000 recipients")
	}
	if len(req.Note) > 500 {
		return nil, entities.NewValidationError("note", "note exceeds 500 characters")
	}
	for _, raw := range req.PhoneNumbers {
		if len(strings.TrimSpace(raw)) > 64 {
			return nil, entities.NewValidationError("phone_numbers", "recipient number exceeds 64 characters")
		}
	}
	if s.signer == nil {
		return nil, fmt.Errorf("ticket signer not configured")
	}

	event, err := s.eventRepo.GetByID(ctx, req.EventID)
	if err != nil {
		return nil, entities.NewNotFoundError("event", "event not found")
	}
	tier, err := s.tierRepo.GetByID(ctx, req.TicketTierID)
	if err != nil {
		return nil, entities.NewNotFoundError("ticket_tier", "ticket tier not found")
	}
	if tier.EventID != req.EventID {
		return nil, entities.NewValidationError("ticket_tier_id", "ticket tier does not belong to this event")
	}

	// De-duplicate the input list while preserving order.
	seen := map[string]bool{}
	var phones []string
	for _, raw := range req.PhoneNumbers {
		p := s.normalize(raw)
		if len(p) < 10 || seen[p] {
			continue
		}
		seen[p] = true
		phones = append(phones, p)
	}

	resp := &AllocateResponse{Total: len(phones), Results: make([]PhoneResult, 0, len(phones))}
	eventCode := deriveEventCode(req.EventID)

	for _, phone := range phones {
		status, msg := s.allocateOne(ctx, event, req.TicketTierID, eventCode, phone, req.Note, req.AdminID)
		resp.Results = append(resp.Results, PhoneResult{Phone: phone, Status: status, Message: msg})
		switch status {
		case "issued":
			resp.Issued++
			s.notify(ctx, phone, event.Name)
		case "skipped_duplicate":
			resp.Skipped++
		default:
			resp.Failed++
		}
	}
	return resp, nil
}

// allocateOne issues a single comp ticket inside its own transaction.
func (s *CompService) allocateOne(ctx context.Context, event *entities.Event, tierID uuid.UUID, eventCode, phone, note string, adminID uuid.UUID) (string, string) {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return "failed", "could not start transaction"
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	txc := tx.Context()

	// Find-or-create the recipient by MSISDN.
	user, err := tx.Users().GetByPhone(txc, phone)
	if err != nil || user == nil {
		user = entities.NewPhoneUser(phone)
		if createErr := tx.Users().Create(txc, user); createErr != nil {
			return "failed", "could not create user"
		}
	}

	// Dedupe: skip if this user already has an order for this event.
	if existing, _ := tx.Orders().GetByUserID(txc, user.ID, 200, 0); existing != nil {
		for _, o := range existing {
			if o.EventID == event.ID.String() && o.Status != entities.OrderStatusCancelled && o.Status != entities.OrderStatusExpired {
				return "skipped_duplicate", "recipient already has a ticket for this event"
			}
		}
	}

	// Reserve inventory atomically, then move the held unit to sold.
	if err := tx.TicketTiers().AtomicClaimCapacity(txc, tierID, 1); err != nil {
		return "failed", "tier sold out / insufficient capacity"
	}
	if err := tx.TicketTiers().IncrementSold(txc, tierID, 1); err != nil {
		return "failed", "could not update sold count"
	}
	if err := tx.TicketTiers().ReleaseCapacity(txc, tierID, 1); err != nil {
		return "failed", "could not finalise reservation"
	}

	// Zero-value comp order.
	order := entities.NewOrder(event.ID.String(), "")
	order.UserID = &user.ID
	order.CustomerPhone = &phone
	order.TotalAmount = 0
	order.BookingFee = 0
	order.MarkPaid()
	if order.MetaInfo == nil {
		order.MetaInfo = entities.JSONB{}
	}
	order.MetaInfo["comp"] = true
	order.MetaInfo["comp_source"] = "admin_allocation"
	if note != "" {
		order.MetaInfo["comp_note"] = note
	}
	// Record the issuing admin for audit — surfaced in the admin order detail view.
	if adminID != uuid.Nil {
		order.MetaInfo["comp_issued_by"] = adminID.String()
	}
	if err := tx.Orders().Create(txc, order); err != nil {
		return "failed", "could not create order"
	}

	orderLine := entities.NewOrderLine(order.ID, tierID, 1, 0)
	if err := tx.OrderLines().Create(txc, orderLine); err != nil {
		return "failed", "could not create order line"
	}

	// Sign and persist the ticket (same RS256 QR as paid tickets).
	ticketID := uuid.New()
	serial := fmt.Sprintf("TIX-%s-%s", eventCode, strings.ToUpper(ticketID.String()[:6]))
	qrData, err := s.signer.Sign(ticketID, event.ID, serial, orderLine.ID)
	if err != nil {
		return "failed", "could not sign ticket"
	}
	ticket := entities.NewTicket(orderLine.ID, serial, qrData)
	ticket.ID = ticketID
	ticket.OrderID = order.ID
	if img, qrErr := s.qr.GenerateQRCodeBase64(qrData); qrErr == nil {
		ticket.QRCodeImageURL = &img
	}
	// Assigned seating: give the comp a real seat too (owner-approved). GA comps skip this.
	if compTier, terr := tx.TicketTiers().GetByID(txc, tierID); terr == nil && compTier != nil && compTier.SeatingType == entities.SeatingTypeAssigned {
		seats, serr := tx.Seats().AllocateSeats(txc, tierID, order.ID, 1)
		if serr != nil || len(seats) == 0 {
			return "failed", "no seat available for assigned tier"
		}
		seatID := seats[0].ID
		seatLabel := seats[0].Label
		ticket.SeatID = &seatID
		ticket.SeatLabel = &seatLabel
	}
	if err := tx.Tickets().Create(txc, ticket); err != nil {
		return "failed", "could not create ticket"
	}

	if err := tx.Commit(); err != nil {
		return "failed", "could not commit"
	}
	committed = true
	return "issued", ""
}

func (s *CompService) notify(ctx context.Context, phone, eventName string) {
	if s.sms == nil {
		return
	}
	msg := fmt.Sprintf("You've been given a FREE ticket to %s on uduXPass. Log in with this mobile number to view your ticket.", eventName)
	// The ticket has already committed. Notification is intentionally best-effort,
	// and failures do not log the recipient MSISDN or message content.
	_ = s.sms.Send(ctx, phone, msg)
}

// deriveEventCode mirrors the paid-ticket serial scheme (6 hex chars of SHA-256).
func deriveEventCode(eventID uuid.UUID) string {
	h := sha256.Sum256([]byte(eventID.String()))
	return strings.ToUpper(hex.EncodeToString(h[:])[:6])
}

var _ = time.Now // reserved for future expiry-aware allocations
