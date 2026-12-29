package payments

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/domain/services"
	"github.com/uduxpass/backend/internal/infrastructure/payments"
	"github.com/uduxpass/backend/pkg/qrcode"
	"github.com/uduxpass/backend/pkg/redisclient"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

// errProviderAcceptedStateNotPersisted means the external provider accepted
// the deterministic reference but the enriched response could not be written
// locally. The pending row must remain pending and must never be marked failed:
// verification/webhooks can recover it by the already-persisted payment UUID.
var errProviderAcceptedStateNotPersisted = errors.New("provider accepted payment initiation but local response persistence failed")

// PaymentService handles payment processing use cases.
type PaymentService struct {
	paymentRepo       repositories.PaymentRepository
	orderRepo         repositories.OrderRepository
	orderLineRepo     repositories.OrderLineRepository
	ticketRepo        repositories.TicketRepository
	inventoryHoldRepo repositories.InventoryHoldRepository
	eventRepo         repositories.EventRepository
	userRepo          repositories.UserRepository // needed for email verification gate
	momoProvider      *payments.MoMoProvider
	paystackProvider  payments.PaystackProvider
	unitOfWork        repositories.UnitOfWork
	qrGenerator       *qrcode.Generator
	emailService      services.EmailService
	ticketSigner      *ticketjwt.Signer
}

// NewPaymentService creates a new payment service
func NewPaymentService(
	paymentRepo repositories.PaymentRepository,
	orderRepo repositories.OrderRepository,
	orderLineRepo repositories.OrderLineRepository,
	ticketRepo repositories.TicketRepository,
	inventoryHoldRepo repositories.InventoryHoldRepository,
	eventRepo repositories.EventRepository,
	userRepo repositories.UserRepository,
	momoProvider *payments.MoMoProvider,
	paystackProvider payments.PaystackProvider,
	unitOfWork repositories.UnitOfWork,
	emailService services.EmailService,
	ticketSigner *ticketjwt.Signer,
	_ *redisclient.Client,
) *PaymentService {
	return &PaymentService{
		paymentRepo:       paymentRepo,
		orderRepo:         orderRepo,
		orderLineRepo:     orderLineRepo,
		ticketRepo:        ticketRepo,
		inventoryHoldRepo: inventoryHoldRepo,
		eventRepo:         eventRepo,
		userRepo:          userRepo,
		momoProvider:      momoProvider,
		paystackProvider:  paystackProvider,
		unitOfWork:        unitOfWork,
		qrGenerator:       qrcode.NewGenerator(),
		emailService:      emailService,
		ticketSigner:      ticketSigner,
	}
}

// PaymentExpectation is a buyer precondition, never a source of charge amounts.
type PaymentExpectation struct {
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amount_minor"`
}

// InitiatePaymentRequest represents the request to initiate payment
type InitiatePaymentRequest struct {
	ExpectedPayment *PaymentExpectation    `json:"expected_payment,omitempty"`
	OrderID         uuid.UUID              `json:"order_id" validate:"required"`
	UserID          uuid.UUID              `json:"-"` // set from authenticated context
	PaymentMethod   entities.PaymentMethod `json:"payment_method" validate:"required,oneof=paystack momo"`
	CustomerInfo    PaymentCustomerInfo    `json:"customer_info" validate:"required"`
	CallbackURL     string                 `json:"callback_url,omitempty" validate:"omitempty,max=2048"`
}

// InitiatePaymentResponse represents the response from payment initiation
type InitiatePaymentResponse struct {
	PaymentID        uuid.UUID              `json:"payment_id"`
	PaymentMethod    entities.PaymentMethod `json:"payment_method"`
	Amount           float64                `json:"amount"`
	Currency         string                 `json:"currency"`
	Status           entities.PaymentStatus `json:"status"`
	AuthorizationURL *string                `json:"authorization_url,omitempty"`
	PaymentReference string                 `json:"payment_reference"`
	ExpiresAt        *time.Time             `json:"expires_at,omitempty"`
	Instructions     *string                `json:"instructions,omitempty"`
}

// InitiatePayment initiates payment for an order
func (s *PaymentService) InitiatePayment(ctx context.Context, req *InitiatePaymentRequest) (*InitiatePaymentResponse, error) {
	// The order row lock and database pending-payment uniqueness are the
	// authoritative initiation guard. No expiring Redis lock can strand a
	// corrected validation request or delete another worker's lock.
	// Get order
	order, err := s.orderRepo.GetByID(ctx, req.OrderID)
	if err != nil || order == nil {
		return nil, entities.NewNotFoundError("order", "order not found")
	}

	// Verify order can be paid
	if !order.CanBePaid() {
		return nil, entities.NewBusinessRuleError("payment_not_allowed", "order cannot be paid (expired or already paid)", nil)
	}

	// Only the authenticated buyer may pay this order.
	if req.UserID == uuid.Nil || order.UserID == nil || *order.UserID != req.UserID {
		return nil, entities.NewNotFoundError("order", "order not found")
	}
	eventID, err := uuid.Parse(order.EventID)
	if err != nil {
		return nil, entities.NewValidationError("event_id", "order has invalid event id")
	}
	event, err := s.eventRepo.GetByID(ctx, eventID)
	if err != nil {
		return nil, entities.NewNotFoundError("event", "event not found")
	}
	if req.PaymentMethod == entities.PaymentMethodPaystack && !event.EnablePaystack {
		return nil, entities.NewBusinessRuleError("payment_method_disabled", "card payments are not enabled for this event", nil)
	}
	if req.PaymentMethod == entities.PaymentMethodMoMo && !event.EnableMomo {
		return nil, entities.NewBusinessRuleError("payment_method_disabled", "mobile money payments are not enabled for this event", nil)
	}

	// Reject unavailable payment rails before persisting a pending payment.
	switch req.PaymentMethod {
	case entities.PaymentMethodPaystack:
		if !s.paystackProvider.RefundAuthorityConfigured() {
			return nil, entities.NewBusinessRuleError("payment_provider_unavailable", "Card payments are temporarily unavailable. Please try again later.", nil)
		}
	case entities.PaymentMethodMoMo:
		if !s.momoProvider.Configured() {
			return nil, entities.NewBusinessRuleError("payment_provider_unavailable", "Mobile money payments are temporarily unavailable. Please try again later.", nil)
		}
	default:
		return nil, entities.NewValidationError("payment_method", "unsupported payment method")
	}
	// Eligibility is advisory until the exact amount is persisted. Do not
	// hold database locks across provider I/O, and never silently charge the
	// undiscounted amount when the eligibility service is unavailable.
	momoEligible := false
	if req.PaymentMethod == entities.PaymentMethodMoMo && event.MoMoDiscountEnabled && event.MoMoDiscountPercent > 0 {
		if strings.TrimSpace(req.CustomerInfo.Phone) == "" {
			return nil, entities.NewValidationError("phone", "Enter a valid MoMo phone number.")
		}
		momoEligible, err = s.momoProvider.CheckAccountHolderActive(ctx, strings.TrimSpace(req.CustomerInfo.Phone))
		if err != nil {
			return nil, entities.NewBusinessRuleError("momo_eligibility_unavailable", "Unable to confirm your MoMo discount. Please retry.", nil)
		}
	}
	// Start transaction
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Re-read under the order lock so a concurrent cancellation cannot be overwritten.
	order, err = tx.Orders().GetByIDForUpdate(tx.Context(), req.OrderID)
	if err != nil {
		return nil, err
	}
	if order == nil || order.UserID == nil || *order.UserID != req.UserID {
		return nil, entities.NewNotFoundError("order", "order not found")
	}
	if !order.CanBePaid() {
		return nil, entities.NewBusinessRuleError("payment_not_allowed", "order cannot be paid (expired or already paid)", nil)
	}
	buyer, err := tx.Users().GetByIDForShare(tx.Context(), req.UserID)
	if err != nil {
		return nil, err
	}
	customer, err := authoritativePaymentCustomer(buyer, req.PaymentMethod, req.CustomerInfo.Phone)
	if err != nil {
		return nil, err
	}

	// Check under the order lock as defense in depth, even on a legacy schema.
	if err := requireNoUnresolvedPayment(tx.Context(), tx.Payments(), order.ID); err != nil {
		return nil, err
	}

	// Re-read event configuration after eligibility I/O. If the offer changed,
	// require a fresh quote instead of applying an obsolete discount.
	currentEvent, err := tx.Events().GetByID(tx.Context(), eventID)
	if err != nil {
		return nil, err
	}
	if currentEvent == nil || (req.PaymentMethod == entities.PaymentMethodMoMo && (!currentEvent.EnableMomo || currentEvent.MoMoDiscountEnabled != event.MoMoDiscountEnabled || currentEvent.MoMoDiscountPercent != event.MoMoDiscountPercent)) || (req.PaymentMethod == entities.PaymentMethodPaystack && !currentEvent.EnablePaystack) {
		return nil, entities.NewBusinessRuleError("payment_offer_changed", "Payment options changed. Refresh checkout and try again.", nil)
	}
	amount := order.TotalAmount
	if req.PaymentMethod == entities.PaymentMethodMoMo && momoEligible {
		if event.MoMoDiscountPercent < 0 || event.MoMoDiscountPercent >= 100 {
			return nil, entities.NewBusinessRuleError("payment_offer_invalid", "Payment discount is invalid. Please contact support.", nil)
		}
		amount = math.Round(amount*(100-event.MoMoDiscountPercent)) / 100
	}
	if expected := req.ExpectedPayment; expected != nil &&
		(expected.Currency != order.Currency || expected.AmountMinor <= 0 || expected.AmountMinor != int64(math.Round(amount*100))) {
		return nil, entities.NewBusinessRuleError("payment_offer_changed", "Payment total changed. Review the latest total before paying.", nil)
	}
	// Create payment entity and persist a deterministic provider reference
	// before making any external call. Both Paystack's reference and MTN MoMo's
	// X-Reference-Id use this UUID, allowing webhooks and verification to recover
	// a provider-accepted request even if the later response update fails.
	payment := entities.NewPayment(order.ID, req.PaymentMethod, amount, order.Currency)
	payment.SetProviderTransactionID(payment.ID.String())

	// Validate payment
	if err := payment.Validate(); err != nil {
		return nil, err
	}

	// Create payment record
	if err := tx.Payments().Create(tx.Context(), payment); err != nil {
		if translated := translatePaymentCreateError(err); translated != nil {
			return nil, translated
		}
		return nil, fmt.Errorf("failed to create payment: %w", err)
	}

	// Update order payment method
	order.SetPaymentMethod(req.PaymentMethod)
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return nil, fmt.Errorf("failed to update order: %w", err)
	}

	// Commit transaction
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	// Initiate payment with provider
	var response *InitiatePaymentResponse
	switch req.PaymentMethod {
	case entities.PaymentMethodMoMo:
		response, err = s.initiateMoMoPayment(ctx, payment, order, customer)
	case entities.PaymentMethodPaystack:
		response, err = s.initiatePaystackPayment(ctx, payment, order, customer, req.CallbackURL)
	default:
		return nil, entities.NewValidationError("payment_method", "unsupported payment method")
	}

	if err != nil {
		if errors.Is(err, errProviderAcceptedStateNotPersisted) || errors.Is(err, payments.ErrPaystackInitiationUncertain) || errors.Is(err, payments.ErrMoMoInitiationUncertain) {
			// The provider may already be presenting a charge/request to the buyer.
			// Keep the deterministic pending row intact; marking it failed would let
			// a retry create another payment and risk a duplicate charge.
			log.Printf("CRITICAL: provider accepted initiation but response persistence failed payment=%s reference=%s err=%v",
				payment.ID, payment.ID, err)
		} else if _, updateErr := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, entities.PaymentStatusFailed, map[string]interface{}{"initiation_rejected": true}); updateErr != nil {
			log.Printf("warn: persist failed payment id=%s err=%v", payment.ID, updateErr)
		}
		return nil, fmt.Errorf("failed to initiate payment: %w", err)
	}

	return response, nil
}

// CheckMomoEligibility reports whether an MSISDN has an active MTN MoMo
// wallet and, if the event has a MoMo discount configured, what percentage
// discount the buyer would receive. This is advisory only, called live as the
// buyer types their MoMo number at checkout — the discount is re-verified and
// applied authoritatively at payment-initiate time regardless of what this
// call reports.
func (s *PaymentService) CheckMomoEligibility(ctx context.Context, eventID uuid.UUID, phone string) (bool, float64, error) {
	event, err := s.eventRepo.GetByID(ctx, eventID)
	if err != nil {
		return false, 0, entities.NewNotFoundError("event", "event not found")
	}
	if !event.MoMoDiscountEnabled || event.MoMoDiscountPercent <= 0 {
		return false, 0, nil
	}

	eligible, err := s.momoProvider.CheckAccountHolderActive(ctx, phone)
	if err != nil {
		if errors.Is(err, payments.ErrMoMoNotConfigured) {
			return false, 0, nil
		}
		return false, 0, fmt.Errorf("momo eligibility check failed: %w", err)
	}
	if !eligible {
		return false, 0, nil
	}
	return true, event.MoMoDiscountPercent, nil
}

// initiateMoMoPayment sends the exact amount and reference already committed.
func (s *PaymentService) initiateMoMoPayment(ctx context.Context, payment *entities.Payment, order *entities.Order, customerInfo PaymentCustomerInfo) (*InitiatePaymentResponse, error) {
	// Convert to infrastructure type
	momoReq := payments.MoMoPaymentRequest{
		Amount:       payment.Amount,
		Currency:     payment.Currency,
		ExternalID:   payment.ID.String(),
		Phone:        customerInfo.Phone,
		PayerMessage: fmt.Sprintf("Payment for order %s", order.Code),
		PayeeNote:    fmt.Sprintf("uduXPass ticket payment - Order %s", order.Code),
	}

	momoResp, err := s.momoProvider.RequestToPay(ctx, momoReq)
	if err != nil {
		return nil, fmt.Errorf("MoMo payment initiation failed: %w", err)
	}

	if momoResp.TransactionID != payment.ID.String() {
		return nil, fmt.Errorf("%w: MoMo returned unexpected reference %q for payment %s", errProviderAcceptedStateNotPersisted, momoResp.TransactionID, payment.ID)
	}
	// The deterministic reference was persisted before the network call; only
	// provider response details need enriching now.
	payment.UpdateProviderResponse(map[string]interface{}{
		"transaction_id": momoResp.TransactionID,
		"status":         momoResp.Status,
		"message":        momoResp.Message,
	})

	if _, err := s.paymentRepo.UpdateProviderEvidenceIfPending(ctx, payment.ID, payment.ProviderResponse); err != nil {
		return nil, fmt.Errorf("%w: momo payment %s: %v", errProviderAcceptedStateNotPersisted, payment.ID, err)
	}

	instructions := "Please approve the payment request on your mobile phone"
	expiresAt := time.Now().Add(5 * time.Minute) // MoMo payments expire in 5 minutes

	return &InitiatePaymentResponse{
		PaymentID:        payment.ID,
		PaymentMethod:    payment.Provider,
		Amount:           payment.Amount,
		Currency:         payment.Currency,
		Status:           payment.Status,
		PaymentReference: momoResp.TransactionID,
		ExpiresAt:        &expiresAt,
		Instructions:     &instructions,
	}, nil
}

// initiatePaystackPayment initiates Paystack payment
func (s *PaymentService) initiatePaystackPayment(ctx context.Context, payment *entities.Payment, order *entities.Order, customerInfo PaymentCustomerInfo, callbackURL string) (*InitiatePaymentResponse, error) {
	// Use only the current verified buyer email resolved before persistence.
	payerEmail := customerInfo.Email

	// Convert to infrastructure type
	paystackReq := payments.PaystackPaymentRequest{
		Amount:      payment.Amount,
		Currency:    payment.Currency,
		Email:       payerEmail,
		Reference:   payment.ID.String(),
		CallbackURL: callbackURL,
		Metadata: map[string]string{
			"order_id":      order.ID.String(),
			"order_code":    order.Code,
			"customer_name": fmt.Sprintf("%s %s", customerInfo.FirstName, customerInfo.LastName),
		},
	}

	paystackResp, err := s.paystackProvider.InitializeTransaction(ctx, paystackReq)
	if err != nil {
		return nil, fmt.Errorf("paystack payment initiation failed: %w", err)
	}

	if paystackResp.Reference != payment.ID.String() {
		return nil, fmt.Errorf("%w: paystack returned unexpected reference %q for payment %s", errProviderAcceptedStateNotPersisted, paystackResp.Reference, payment.ID)
	}
	// The deterministic reference was persisted before the network call; only
	// the authorization URL/access code need enriching now.
	payment.UpdateProviderResponse(map[string]interface{}{
		"reference":         paystackResp.Reference,
		"authorization_url": paystackResp.PaymentURL,
		"access_code":       paystackResp.TransactionID,
	})

	if _, err := s.paymentRepo.UpdateProviderEvidenceIfPending(ctx, payment.ID, payment.ProviderResponse); err != nil {
		return nil, fmt.Errorf("%w: paystack payment %s: %v", errProviderAcceptedStateNotPersisted, payment.ID, err)
	}

	return &InitiatePaymentResponse{
		PaymentID:        payment.ID,
		PaymentMethod:    payment.Provider,
		Amount:           payment.Amount,
		Currency:         payment.Currency,
		Status:           payment.Status,
		AuthorizationURL: &paystackResp.PaymentURL,
		PaymentReference: paystackResp.Reference,
	}, nil
}

// VerifyPaymentRequest represents the request to verify payment
type VerifyPaymentRequest struct {
	PaymentID uuid.UUID `json:"payment_id" validate:"required"`
}

// VerifyPaymentResponse represents the response from payment verification
type VerifyPaymentResponse struct {
	PaymentID          uuid.UUID              `json:"payment_id"`
	Status             entities.PaymentStatus `json:"status"`
	Amount             float64                `json:"amount"`
	Currency           string                 `json:"currency"`
	PaidAt             *time.Time             `json:"paid_at,omitempty"`
	OrderID            uuid.UUID              `json:"order_id"`
	OrderStatus        entities.OrderStatus   `json:"order_status"`
	TicketsGenerated   bool                   `json:"tickets_generated"`
	ResolutionRequired bool                   `json:"resolution_required"`
}

// VerifyPayment verifies payment status with the provider
func (s *PaymentService) VerifyPayment(ctx context.Context, req *VerifyPaymentRequest) (*VerifyPaymentResponse, error) {
	// Get payment
	payment, err := s.paymentRepo.GetByID(ctx, req.PaymentID)
	if err != nil {
		return nil, entities.NewNotFoundError("payment", "payment not found")
	}

	// Check order existence before provider I/O; reload authoritative state afterward.
	if _, err := s.orderRepo.GetByID(ctx, payment.OrderID); err != nil {
		return nil, entities.NewNotFoundError("order", "order not found")
	}
	var order *entities.Order

	// Verify with provider
	var verified bool
	var providerResponse map[string]interface{}

	switch payment.Provider {
	case entities.PaymentMethodMoMo:
		verified, providerResponse, err = s.verifyMoMoPayment(ctx, payment)
	case entities.PaymentMethodPaystack:
		verified, providerResponse, err = s.verifyPaystackPayment(ctx, payment)
	default:
		return nil, entities.NewValidationError("provider", "unsupported payment provider")
	}

	if err != nil {
		return nil, fmt.Errorf("payment verification failed: %w", err)
	}

	ticketsGenerated := false

	if verified {
		payment, order, ticketsGenerated, err = s.completeVerifiedPayment(ctx, payment.ID, providerResponse)
		if err != nil {
			return nil, err
		}
	} else {
		// Verification performed network I/O outside locks. A concurrent
		// verified-success request may already have committed paid Order +
		// Tickets while this request still holds an old pending snapshot.
		// Preserve audit facts with a status-guarded repository UPDATE only.
		switch providerReportedStatus(providerResponse) {
		case payments.PaymentStatusFailed, payments.PaymentStatusCancelled, payments.PaymentStatusExpired:
			if _, err := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, entities.PaymentStatusFailed, providerResponse); err != nil {
				return nil, fmt.Errorf("failed to persist verified terminal payment evidence: %w", err)
			}
		default:
			if _, err := s.paymentRepo.UpdateProviderEvidenceIfPending(ctx, payment.ID, providerResponse); err != nil {
				return nil, fmt.Errorf("failed to persist pending payment verification evidence: %w", err)
			}
		}
		payment, err = s.paymentRepo.GetByID(ctx, payment.ID)
		if err != nil {
			return nil, fmt.Errorf("reload payment after verification race: %w", err)
		}
		order, err = s.orderRepo.GetByID(ctx, payment.OrderID)
		if err != nil {
			return nil, fmt.Errorf("reload order after verification race: %w", err)
		}
	}

	var paidAt *time.Time
	if payment.Status == entities.PaymentStatusCompleted {
		paidAt = &payment.UpdatedAt
	}

	return &VerifyPaymentResponse{
		PaymentID:          payment.ID,
		Status:             payment.Status,
		Amount:             payment.Amount,
		Currency:           payment.Currency,
		PaidAt:             paidAt,
		OrderID:            order.ID,
		OrderStatus:        order.Status,
		TicketsGenerated:   ticketsGenerated,
		ResolutionRequired: payment.ResolutionRequired,
	}, nil
}

func (s *PaymentService) completeVerifiedPayment(ctx context.Context, paymentID uuid.UUID, providerResponse map[string]interface{}) (*entities.Payment, *entities.Order, bool, error) {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, nil, false, fmt.Errorf("failed to begin payment completion transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return nil, nil, false, entities.NewNotFoundError("payment", "payment not found")
	}
	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), payment.OrderID)
	if err != nil {
		return nil, nil, false, entities.NewNotFoundError("order", "order not found")
	}

	payment.UpdateProviderResponse(providerResponse)

	tickets, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return nil, nil, false, fmt.Errorf("failed to check existing tickets: %w", err)
	}
	if payment.Status == entities.PaymentStatusCompleted {
		if err := tx.Payments().Update(tx.Context(), payment); err != nil {
			return nil, nil, false, fmt.Errorf("failed to persist payment response: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, false, fmt.Errorf("failed to commit idempotent payment response: %w", err)
		}
		return payment, order, false, nil
	}
	if payment.Status == entities.PaymentStatusRefunded {
		// A provider's charge-success verification can legitimately describe a
		// historical charge that was subsequently refunded. Never mint again.
		if err := tx.Payments().Update(tx.Context(), payment); err != nil {
			return nil, nil, false, fmt.Errorf("persist refunded charge verification evidence: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, false, fmt.Errorf("commit refunded charge verification evidence: %w", err)
		}
		return payment, order, false, nil
	}
	// Provider truth can change after an earlier failed/cancelled webhook, or
	// an Order may expire while the verification request is in flight. These
	// cases represent captured money WITHOUT an assured inventory entitlement.
	// Keep original payment status, park verified custody and require a separate
	// authorized re-grant/refund, never blindly issue a Ticket.
	if payment.Status != entities.PaymentStatusPending || payment.ResolutionRequired || !order.CanBePaid() {
		note := "Provider verified captured funds but previous payment state or Order eligibility prevents automatic issuance; manual re-grant or refund required."
		if err := payment.ParkVerifiedCapture(note); err != nil {
			return nil, nil, false, err
		}
		if err := tx.Payments().Update(tx.Context(), payment); err != nil {
			return nil, nil, false, fmt.Errorf("persist verified financial resolution custody: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return nil, nil, false, fmt.Errorf("commit verified financial resolution custody: %w", err)
		}
		log.Printf("CRITICAL: verified provider capture parked payment=%s order=%s status=%s", payment.ID, order.ID, payment.Status)
		return payment, order, false, nil
	}

	// Provider-confirmed money is NOT authority to mint the wrong person's
	// ticket. Re-read the immutable attendee source and lock currently
	// verified user identities before changing any payment, Order or seat
	// status. If an attendee was deactivated/revoked after checkout, keep
	// captured funds under resolution custody with ZERO issued tickets.
	if _, beneficiaryErr := beneficiaryTicketPlan(tx.Context(), tx, order); beneficiaryErr != nil {
		var invalid *entities.BusinessRuleError
		if errors.As(beneficiaryErr, &invalid) {
			if err := payment.ParkVerifiedCapture("Verified captured funds require attendee identity resolution: " + invalid.Rule); err != nil {
				return nil, nil, false, err
			}
			if err := tx.Payments().Update(tx.Context(), payment); err != nil {
				return nil, nil, false, err
			}
			if err := tx.Commit(); err != nil {
				return nil, nil, false, err
			}
			log.Printf("CRITICAL: captured funds held, recipient verification changed payment=%s order=%s",
				payment.ID, order.ID)
			return payment, order, false, nil
		}
		return nil, nil, false, fmt.Errorf("verify beneficiary allocation before settlement: %w", beneficiaryErr)
	}

	if err := payment.MarkCompleted(); err != nil {
		return nil, nil, false, err
	}
	order.MarkPaid()

	if err := tx.Payments().Update(tx.Context(), payment); err != nil {
		return nil, nil, false, fmt.Errorf("failed to update payment: %w", err)
	}
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return nil, nil, false, fmt.Errorf("failed to update order: %w", err)
	}

	ticketsGenerated := false
	if len(tickets) == 0 {
		if err := s.generateTickets(tx.Context(), tx, order); err != nil {
			return nil, nil, false, fmt.Errorf("failed to generate tickets: %w", err)
		}
		ticketsGenerated = true
	}
	if err := s.confirmInventoryHolds(tx.Context(), tx, order.ID); err != nil {
		return nil, nil, false, err
	}
	if ticketsGenerated {
		job := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
		if err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
			return nil, nil, false, fmt.Errorf("failed to enqueue ticket email: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, false, fmt.Errorf("failed to commit payment completion transaction: %w", err)
	}

	return payment, order, ticketsGenerated, nil
}

func (s *PaymentService) confirmInventoryHolds(ctx context.Context, tx repositories.Transaction, orderID uuid.UUID) error {
	holds, err := tx.InventoryHolds().GetByOrderID(ctx, orderID)
	if err != nil {
		return fmt.Errorf("failed to load inventory holds: %w", err)
	}
	for _, hold := range holds {
		if hold.Status != entities.InventoryHoldStatusActive {
			continue
		}
		if err := tx.TicketTiers().ConvertHeldToSold(ctx, hold.TicketTierID, hold.Quantity); err != nil {
			return fmt.Errorf("failed to convert held capacity to sold after payment: %w", err)
		}
		hold.Status = entities.InventoryHoldStatusConfirmed
		if err := tx.InventoryHolds().Update(ctx, hold); err != nil {
			return fmt.Errorf("failed to confirm inventory hold: %w", err)
		}
	}
	return nil
}

// verifyMoMoPayment verifies MoMo payment status. Unlike the previous
// sandbox-stub provider, the real MTN Collections status response includes an
// amount/currency, so — same as Paystack — a status of "successful" alone is
// not enough to mint tickets without also matching the amount this payment
// record expects (payment.Amount already reflects any MoMo discount applied
// at initiate time, so this compares against the correct, discounted figure).
func (s *PaymentService) verifyMoMoPayment(ctx context.Context, payment *entities.Payment) (bool, map[string]interface{}, error) {
	if payment.ProviderTransactionID == nil {
		return false, nil, fmt.Errorf("no provider transaction ID")
	}

	status, err := s.momoProvider.GetTransactionStatus(ctx, *payment.ProviderTransactionID)
	if err != nil {
		return false, nil, err
	}

	verified := isSuccessfulMoMoStatus(string(status.Status))
	response := map[string]interface{}{
		"status":         status.Status,
		"message":        status.Message,
		"transaction_id": status.TransactionID,
		"verified_at":    time.Now(),
	}

	// A zero amount means the status response didn't report one (e.g. still
	// pending) — nothing to validate against yet.
	if verified && !amountMatches(payment.Amount, payment.Currency, status.Amount, status.Currency) {
		verified = false
		response["amount_mismatch"] = true
		response["expected_amount"] = payment.Amount
		response["settled_amount"] = status.Amount
		response["settled_currency"] = status.Currency
		log.Printf("CRITICAL: momo amount/currency mismatch payment=%s order=%s expected=%.2f %s settled=%.2f %s — refusing to complete",
			payment.ID, payment.OrderID, payment.Amount, payment.Currency, status.Amount, status.Currency)
	}

	return verified, response, nil
}

// verifyPaystackPayment verifies Paystack payment status
func (s *PaymentService) verifyPaystackPayment(ctx context.Context, payment *entities.Payment) (bool, map[string]interface{}, error) {
	if payment.ProviderTransactionID == nil {
		return false, nil, fmt.Errorf("no provider transaction ID")
	}

	status, err := s.paystackProvider.VerifyPayment(*payment.ProviderTransactionID)
	if err != nil {
		return false, nil, err
	}
	// Provider success for a different reference is not proof that this
	// Order's own payment was settled. Exact reference lineage is mandatory.
	if status == nil || status.Reference != *payment.ProviderTransactionID {
		return false, nil, fmt.Errorf("paystack verification reference does not match local payment")
	}

	verified := status.Status == payments.PaymentStatusSuccess
	response := map[string]interface{}{
		"status":         status.Status,
		"message":        status.Message,
		"transaction_id": status.TransactionID,
		"verified_at":    time.Now(),
	}

	// A "success" status alone is not enough to mint tickets: the amount Paystack
	// actually settled must equal what this payment record says the order costs.
	// Without this, a partial capture (or any tampering with the initialize step)
	// would still complete the order in full. All providers must supply verified
	// amount and currency before payment completion.
	if verified && !amountMatches(payment.Amount, payment.Currency, status.Amount, status.Currency) {
		verified = false
		response["amount_mismatch"] = true
		response["expected_amount"] = payment.Amount
		response["settled_amount"] = status.Amount
		response["settled_currency"] = status.Currency
		log.Printf("CRITICAL: paystack amount/currency mismatch payment=%s order=%s expected=%.2f %s settled=%.2f %s — refusing to complete",
			payment.ID, payment.OrderID, payment.Amount, payment.Currency, status.Amount, status.Currency)
	}

	return verified, response, nil
}

// amountMatches reports whether a provider-settled amount/currency equals what
// the order expects. Amounts are compared in integer kobo (both sides are
// float64 naira; rounding to kobo makes the comparison exact and avoids float
// drift). Both currencies must be present and match, and neither value may
// be non-finite, non-positive, or outside the representable minor-unit range.
func amountMatches(expectedAmount float64, expectedCurrency string, settledAmount float64, settledCurrency string) bool {
	if math.IsNaN(expectedAmount) || math.IsNaN(settledAmount) ||
		math.IsInf(expectedAmount, 0) || math.IsInf(settledAmount, 0) ||
		expectedAmount <= 0 || settledAmount <= 0 ||
		expectedAmount > math.MaxInt64/100 || settledAmount > math.MaxInt64/100 ||
		strings.TrimSpace(expectedCurrency) == "" || strings.TrimSpace(settledCurrency) == "" ||
		!strings.EqualFold(strings.TrimSpace(settledCurrency), strings.TrimSpace(expectedCurrency)) {
		return false
	}
	return int64(math.Round(expectedAmount*100)) == int64(math.Round(settledAmount*100))
}

// ticketJWTClaims — kept for reference; actual signing now uses pkg/ticketjwt (RS256).

// generateTickets creates ticket rows and assigned seats inside the payment transaction.
// Inventory settlement is deliberately performed separately by confirmInventoryHolds,
// which atomically converts held capacity to sold after ticket creation. This keeps
// total committed inventory constant at every database statement boundary.
func (s *PaymentService) generateTickets(ctx context.Context, tx repositories.Transaction, order *entities.Order) error {
	// Verify again for other issuance entrypoints such as supervised
	// financial resolution. All Tickets retain their original recipient
	// identity at the moment signed QR issuance actually commits.
	plan, err := beneficiaryTicketPlan(ctx, tx, order)
	if err != nil {
		return fmt.Errorf("attendee verification blocked ticket issuance: %w", err)
	}
	// Get order lines
	orderLines, err := tx.OrderLines().GetByOrder(ctx, order.ID)
	if err != nil {
		return fmt.Errorf("failed to get order lines: %w", err)
	}

	var allTickets []*entities.Ticket

	for _, line := range orderLines {
		// Fetch the ticket tier to get the event ID (needed for JWT claims)
		tier, err := tx.TicketTiers().GetByID(ctx, line.TicketTierID)
		if err != nil {
			return fmt.Errorf("failed to get ticket tier %s: %w", line.TicketTierID, err)
		}

		var lineTickets []*entities.Ticket
		for i := 0; i < line.Quantity; i++ {
			ticketID := uuid.New()

			// Human-readable serial: TIX-{EVENTCODE}-{RANDOM6}
			serialNumber := entities.GenerateTicketSerial(tier.EventID, ticketID)

			// QR code data is a signed JWT — scanner verifies signature before any DB lookup
			qrCodeData, err := s.signTicketJWT(ticketID, tier.EventID, serialNumber, line.ID)
			if err != nil {
				return fmt.Errorf("failed to sign ticket JWT for line %s ticket %d: %w", line.ID, i+1, err)
			}

			ticket := entities.NewTicket(line.ID, serialNumber, qrCodeData)
			ticket.ID = ticketID      // Use the pre-generated ID so JWT matches
			ticket.OrderID = order.ID // Purchaser's Order, not the attendee
			if allocated := plan[line.ID]; allocated != nil {
				if i >= len(allocated) || allocated[i] == nil {
					return entities.NewBusinessRuleError("beneficiary_source_incomplete",
						"cannot issue Ticket without its designated attendee", nil)
				}
				recipient := allocated[i].BeneficiaryUserID
				ordinal := allocated[i].BeneficiaryOrdinal
				ticket.BeneficiaryUserID = &recipient
				ticket.BeneficiaryOrdinal = &ordinal
			}

			// Generate QR code image as base64 (stored for PDF/email delivery)
			qrImageBase64, err := s.qrGenerator.GenerateQRCodeBase64(qrCodeData)
			if err != nil {
				// Log but don't fail — frontend can regenerate client-side if needed
				log.Printf("warn: generate QR image ticket=%s err=%v", serialNumber, err)
			} else {
				ticket.QRCodeImageURL = &qrImageBase64
			}

			if err := ticket.Validate(); err != nil {
				return fmt.Errorf("invalid ticket %s: %w", serialNumber, err)
			}

			lineTickets = append(lineTickets, ticket)
		}

		// Assigned seating: atomically claim specific seats for this line and stamp them
		// onto the tickets. GA tiers skip this entirely (seat_id/seat_label stay null), so
		// the general-admission path is unchanged.
		if tier.SeatingType == entities.SeatingTypeAssigned {
			seats, serr := tx.Seats().AllocateSeats(ctx, line.TicketTierID, order.ID, line.Quantity)
			if serr != nil {
				return fmt.Errorf("failed to allocate seats for tier %s: %w", line.TicketTierID, serr)
			}
			for i := range lineTickets {
				seatID := seats[i].ID
				seatLabel := seats[i].Label
				lineTickets[i].SeatID = &seatID
				lineTickets[i].SeatLabel = &seatLabel
			}
		}

		allTickets = append(allTickets, lineTickets...)
	}

	// Batch insert all tickets in a single query
	if len(allTickets) > 0 {
		if err := tx.Tickets().CreateBatch(ctx, allTickets); err != nil {
			return fmt.Errorf("failed to create tickets: %w", err)
		}
	}

	// NOTE: the ticket-PDF email is intentionally NOT dispatched here. This runs
	// inside the payment-completion transaction; if a later step (e.g. confirming
	// inventory holds) fails, the tx rolls back and these ticket rows never exist —
	// but an email fired here would already have delivered PDFs for tickets the
	// buyer can't see in their dashboard. dispatchTicketEmail is called by
	// completeVerifiedPayment only after tx.Commit() succeeds.
	return nil
}

// signTicketJWT creates a signed RS256 JWT for embedding in the ticket QR code.
// Uses RSA-2048 asymmetric signing: private key (backend only) signs;
// scanner verifies with public key only — cannot forge tickets.
func (s *PaymentService) signTicketJWT(ticketID, eventID uuid.UUID, serialNumber string, orderLineID uuid.UUID) (string, error) {
	if s.ticketSigner == nil {
		return "", fmt.Errorf("ticket JWT signer not configured — set TICKET_JWT_PRIVATE_KEY_PEM or TICKET_JWT_PRIVATE_KEY_FILE")
	}
	return s.ticketSigner.Sign(ticketID, eventID, serialNumber, orderLineID)
}

// WebhookRequest represents a payment webhook request
type WebhookRequest struct {
	Provider entities.PaymentMethod `json:"provider"`
	Event    string                 `json:"event"`
	Data     map[string]interface{} `json:"data"`
}

// WebhookResponse represents a payment webhook response
type WebhookResponse struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// HandleWebhook handles payment provider webhooks
func (s *PaymentService) HandleWebhook(ctx context.Context, req *WebhookRequest) (*WebhookResponse, error) {
	switch req.Provider {
	case entities.PaymentMethodMoMo:
		return s.handleMoMoWebhook(ctx, req)
	case entities.PaymentMethodPaystack:
		return s.handlePaystackWebhook(ctx, req)
	default:
		return nil, entities.NewValidationError("provider", "unsupported payment provider")
	}
}

// handleMoMoWebhook handles MoMo payment webhooks
func (s *PaymentService) handleMoMoWebhook(ctx context.Context, req *WebhookRequest) (*WebhookResponse, error) {
	transactionID := firstString(req.Data, "transaction_id", "financialTransactionId", "reference")
	if transactionID == "" {
		return nil, fmt.Errorf("missing transaction_id in webhook data")
	}

	payment, err := s.paymentRepo.GetByProviderTransactionID(ctx, entities.PaymentMethodMoMo, transactionID)
	if err != nil {
		return nil, fmt.Errorf("payment not found for transaction ID: %s", transactionID)
	}

	// Success: authoritative, row-locked, idempotent completion via VerifyPayment.
	// No blind status write here (see the Paystack handler for why).
	if req.Event == "payment.success" || isSuccessfulMoMoStatus(req.Event) {
		_ = s.paymentRepo.MarkWebhookReceived(ctx, payment.ID)
		if _, err := s.VerifyPayment(ctx, &VerifyPaymentRequest{PaymentID: payment.ID}); err != nil {
			return nil, fmt.Errorf("failed to verify payment: %w", err)
		}
		return &WebhookResponse{Status: "success", Message: "Webhook processed successfully"}, nil
	}

	// Negative/terminal event: status-guarded update, cannot clobber a completed payment.
	payment.UpdateProviderResponse(req.Data)
	if err := applyProviderTerminalStatus(payment, req.Event, firstString(req.Data, "status")); err != nil {
		return nil, err
	}
	if payment.Status != entities.PaymentStatusPending {
		if _, err := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, payment.Status, req.Data); err != nil {
			return nil, fmt.Errorf("failed to update payment: %w", err)
		}
	}

	return &WebhookResponse{
		Status:  "success",
		Message: "Webhook processed successfully",
	}, nil
}

func isSuccessfulMoMoStatus(status string) bool {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "SUCCESSFUL", "SUCCESS", "COMPLETED", "COMPLETE", "PAID":
		return true
	default:
		return false
	}
}

func firstString(data map[string]interface{}, keys ...string) string {
	for _, key := range keys {
		if value, ok := data[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// handlePaystackWebhook treats signed refund lifecycle notifications as
// signals only. Financial finality requires the independently fetched refund
// status matching the durable source Payment and original refund reference.
func (s *PaymentService) handlePaystackWebhook(ctx context.Context, req *WebhookRequest) (*WebhookResponse, error) {
	if strings.HasPrefix(req.Event, "refund.") {
		data, ok := req.Data["data"].(map[string]interface{})
		if !ok || s.paymentRepo == nil {
			return nil, entities.NewBusinessRuleError("refund_finality_unavailable",
				"refund webhook cannot be tied to a durable refund operation", nil)
		}
		transactionReference := firstString(data, "transaction_reference")
		if transactionReference == "" {
			return nil, entities.NewValidationError("transaction_reference", "refund webhook lacks source transaction reference")
		}
		payment, err := s.paymentRepo.GetByProviderTransactionID(ctx,
			entities.PaymentMethodPaystack, transactionReference)
		if err != nil {
			return nil, fmt.Errorf("refund webhook source payment not found: %w", err)
		}
		op, err := s.paymentRepo.GetRefundOperationByPayment(ctx, payment.ID, false)
		if err != nil {
			return nil, fmt.Errorf("refund event lacks approved durable operation: %w", err)
		}
		if eventReference := firstString(data, "refund_reference"); eventReference != "" &&
			eventReference != op.ProviderReference {
			return nil, entities.NewBusinessRuleError("refund_reference_mismatch",
				"refund webhook reference does not match this Payment's initiated refund", nil)
		}
		if err := s.DrivePaystackRefund(ctx, payment.ID); err != nil {
			return nil, fmt.Errorf("reconcile signed refund webhook via Paystack provider: %w", err)
		}
		return &WebhookResponse{Status: "success",
			Message: "refund observation reverified against provider authority"}, nil
	}
	data, ok := req.Data["data"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("missing data in webhook")
	}

	reference, ok := data["reference"].(string)
	if !ok {
		return nil, fmt.Errorf("missing reference in webhook data")
	}

	payment, err := s.paymentRepo.GetByProviderTransactionID(ctx, entities.PaymentMethodPaystack, reference)
	if err != nil {
		return nil, fmt.Errorf("payment not found for reference: %s", reference)
	}

	// Success: VerifyPayment performs the authoritative, row-locked, idempotent
	// completion (tickets + order-paid + inventory in one transaction). Do NOT
	// blind-write status here — a full-row Update on an unlocked snapshot is
	// exactly what let a late negative webhook clobber a completed payment.
	if req.Event == "charge.success" {
		_ = s.paymentRepo.MarkWebhookReceived(ctx, payment.ID)
		if _, err := s.VerifyPayment(ctx, &VerifyPaymentRequest{PaymentID: payment.ID}); err != nil {
			return nil, fmt.Errorf("failed to verify payment: %w", err)
		}
		return &WebhookResponse{Status: "success", Message: "Webhook processed successfully"}, nil
	}

	// Negative/terminal event: apply only while still pending, via an atomic
	// status-guarded update that can never overwrite an already-completed payment.
	payment.UpdateProviderResponse(req.Data)
	if err := applyProviderTerminalStatus(payment, req.Event, firstString(data, "status")); err != nil {
		return nil, err
	}
	if payment.Status != entities.PaymentStatusPending {
		if _, err := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, payment.Status, req.Data); err != nil {
			return nil, fmt.Errorf("failed to update payment: %w", err)
		}
	}

	return &WebhookResponse{
		Status:  "success",
		Message: "Webhook processed successfully",
	}, nil
}

// requireNoUnresolvedPayment is shared by online initiation and manual
// settlement. Call only while holding the authoritative order row lock.
func requireNoUnresolvedPayment(ctx context.Context, repo repositories.PaymentRepository, orderID uuid.UUID) error {
	prior, err := repo.GetByOrder(ctx, orderID)
	if err != nil {
		return err
	}
	for _, existing := range prior {
		if existing.Status == entities.PaymentStatusPending || existing.ResolutionRequired {
			return translatePaymentCreateError(entities.ErrPaymentAlreadyInProgress)
		}
	}
	return nil
}

// translatePaymentCreateError maps the DB unique-constraint idempotency guard
// (entities.ErrPaymentAlreadyInProgress) to a clean, user-facing business error.
// Returns nil for any other error, signaling the caller should treat it as
// unclassified (wrap in fmt.Errorf and surface as an internal failure).
func translatePaymentCreateError(err error) error {
	if !errors.Is(err, entities.ErrPaymentAlreadyInProgress) {
		return nil
	}
	return entities.NewBusinessRuleError(
		"payment_in_progress",
		"an earlier payment for this order is unresolved; check its status before attempting another payment",
		nil,
	)
}

func applyProviderTerminalStatus(payment *entities.Payment, event string, status string) error {
	if payment.Status != entities.PaymentStatusPending {
		return nil
	}

	normalized := strings.ToLower(strings.TrimSpace(event + " " + status))
	switch {
	case strings.Contains(normalized, "fail"),
		strings.Contains(normalized, "declin"),
		strings.Contains(normalized, "reject"),
		strings.Contains(normalized, "timeout"):
		if err := payment.MarkFailed(); err != nil {
			return fmt.Errorf("failed to mark payment failed from provider webhook: %w", err)
		}
	case strings.Contains(normalized, "abandon"),
		strings.Contains(normalized, "cancel"):
		if err := payment.Cancel(); err != nil {
			return fmt.Errorf("failed to mark payment cancelled from provider webhook: %w", err)
		}
	}
	return nil
}

// ConfirmPaymentManuallyRequest is used by admins to manually confirm a payment
// (e.g., in dev/test environments without a live payment gateway, or for cash payments).
type ConfirmPaymentManuallyRequest struct {
	OrderID          uuid.UUID `json:"order_id"`
	AdminID          uuid.UUID `json:"admin_id"`
	PaymentReference string    `json:"payment_reference"`
	Amount           float64   `json:"amount"`
	Reason           string    `json:"reason"`
	IPAddress        string    `json:"ip_address"`
	UserAgent        string    `json:"user_agent"`
}

// ConfirmPaymentManuallyResponse is the response after manual payment confirmation.
type ConfirmPaymentManuallyResponse struct {
	OrderID          uuid.UUID `json:"order_id"`
	OrderStatus      string    `json:"order_status"`
	TicketsGenerated int       `json:"tickets_generated"`
	Message          string    `json:"message"`
}

// validateManualPaymentConfirmation enforces the financial and audit
// invariants before any privileged state transition is written.
func validateManualPaymentConfirmation(req *ConfirmPaymentManuallyRequest, order *entities.Order) error {
	if req == nil {
		return entities.NewValidationError("request", "manual payment confirmation is required")
	}
	if order == nil {
		return entities.NewValidationError("order", "order is required")
	}
	req.PaymentReference = strings.TrimSpace(req.PaymentReference)
	req.Reason = strings.TrimSpace(req.Reason)
	req.IPAddress = strings.TrimSpace(req.IPAddress)
	req.UserAgent = strings.TrimSpace(req.UserAgent)
	if req.AdminID == uuid.Nil {
		return entities.NewValidationError("admin_id", "authenticated admin is required")
	}
	if req.PaymentReference == "" || len(req.PaymentReference) > 128 {
		return entities.NewValidationError("payment_reference", "payment reference is required and must not exceed 128 characters")
	}
	if len(req.Reason) < 10 || len(req.Reason) > 500 {
		return entities.NewValidationError("reason", "reason must be between 10 and 500 characters")
	}
	if len(req.IPAddress) > 64 || len(req.UserAgent) > 512 {
		return entities.NewValidationError("audit_context", "request audit context exceeds permitted length")
	}
	if req.Amount <= 0 || !amountMatches(order.TotalAmount, order.Currency, req.Amount, order.Currency) {
		return entities.NewValidationError("amount", fmt.Sprintf("amount must exactly match order total %.2f %s", order.TotalAmount, order.Currency))
	}
	return nil
}

// ConfirmPaymentManually allows a super-admin to confirm a genuinely settled
// cash/bank-transfer payment. The immutable evidence row, paid order, tickets,
// inventory conversion and delivery job commit or roll back together.
func (s *PaymentService) ConfirmPaymentManually(ctx context.Context, req *ConfirmPaymentManuallyRequest) (*ConfirmPaymentManuallyResponse, error) {
	if req == nil {
		return nil, entities.NewValidationError("request", "manual payment confirmation is required")
	}
	// Begin transaction
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), req.OrderID)
	if err != nil {
		return nil, entities.NewNotFoundError("order", "order not found")
	}
	if order.Status != entities.OrderStatusPending {
		return nil, entities.NewValidationError("status", fmt.Sprintf("order is already %s and cannot be confirmed", order.Status))
	}
	if !order.CanBePaid() {
		return nil, entities.NewValidationError("status", "order is expired and cannot be confirmed")
	}
	if err := validateManualPaymentConfirmation(req, order); err != nil {
		return nil, err
	}
	// A manual transfer confirmation cannot bypass unresolved provider custody.
	if err := requireNoUnresolvedPayment(tx.Context(), tx.Payments(), order.ID); err != nil {
		return nil, err
	}

	// Mark order as paid only after the independently supplied amount has been
	// matched to the authoritative order total.
	order.MarkPaid()
	order.PaymentReference = &req.PaymentReference
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return nil, fmt.Errorf("failed to update order: %w", err)
	}

	tickets, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to check existing tickets: %w", err)
	}
	ticketsGenerated := false
	if len(tickets) == 0 {
		if err := s.generateTickets(tx.Context(), tx, order); err != nil {
			return nil, fmt.Errorf("failed to generate tickets: %w", err)
		}
		ticketsGenerated = true
	}
	if err := s.confirmInventoryHolds(tx.Context(), tx, order.ID); err != nil {
		return nil, err
	}
	if ticketsGenerated {
		job := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
		if err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
			return nil, fmt.Errorf("failed to enqueue ticket email: %w", err)
		}
	}
	audit := entities.NewManualPaymentConfirmation(
		order.ID,
		req.AdminID,
		req.PaymentReference,
		req.Amount,
		order.Currency,
		req.Reason,
		req.IPAddress,
		req.UserAgent,
	)
	if err := tx.ManualPaymentConfirmations().Create(tx.Context(), audit); err != nil {
		return nil, fmt.Errorf("failed to record manual payment evidence: %w", err)
	}

	// Count generated tickets without discarding a database error.
	tickets, err = tx.Tickets().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to count generated tickets: %w", err)
	}
	ticketCount := len(tickets)

	// Commit
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return &ConfirmPaymentManuallyResponse{
		OrderID:          order.ID,
		OrderStatus:      string(order.Status),
		TicketsGenerated: ticketCount,
		Message:          fmt.Sprintf("Payment confirmed manually. %d ticket(s) generated.", ticketCount),
	}, nil
}
