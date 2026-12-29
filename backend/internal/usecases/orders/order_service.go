package orders

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// OrderService handles order operations
type OrderService struct {
	orderRepo         repositories.OrderRepository
	orderLineRepo     repositories.OrderLineRepository
	inventoryHoldRepo repositories.InventoryHoldRepository
	eventRepo         repositories.EventRepository
	ticketTierRepo    repositories.TicketTierRepository
	userRepo          repositories.UserRepository
	unitOfWork        repositories.UnitOfWork
	cfg               *config.Service // admin-managed config: hold time, booking fee, max tickets/order
}

// NewOrderService creates a new order service
func NewOrderService(
	orderRepo repositories.OrderRepository,
	orderLineRepo repositories.OrderLineRepository,
	inventoryHoldRepo repositories.InventoryHoldRepository,
	eventRepo repositories.EventRepository,
	ticketTierRepo repositories.TicketTierRepository,
	userRepo repositories.UserRepository,
	unitOfWork repositories.UnitOfWork,
	cfg *config.Service,
) *OrderService {
	return &OrderService{
		orderRepo:         orderRepo,
		orderLineRepo:     orderLineRepo,
		inventoryHoldRepo: inventoryHoldRepo,
		eventRepo:         eventRepo,
		ticketTierRepo:    ticketTierRepo,
		userRepo:          userRepo,
		unitOfWork:        unitOfWork,
		cfg:               cfg,
	}
}

// holdDuration returns the admin-configured inventory hold window (fallback 10m).
func (s *OrderService) holdDuration(ctx context.Context) time.Duration {
	if s.cfg != nil {
		return s.cfg.GetDuration(ctx, "order_hold_minutes")
	}
	return 10 * time.Minute
}

// CreateOrderRequest represents a create order request
type CreateOrderRequest struct {
	ExpectedPrices *ExpectedPrices       `json:"expected_prices,omitempty"`
	UserID         uuid.UUID             `json:"-"`
	IdempotencyKey string                `json:"-"`
	EventID        uuid.UUID             `json:"event_id,omitempty"`                            // Optional: derived from first ticket tier if not provided
	OrderLines     []CreateOrderLineItem `json:"order_lines,omitempty" validate:"max=100,dive"` // Standard field name
	Items          []CreateOrderLineItem `json:"items,omitempty" validate:"max=100,dive"`       // Alias for order_lines (frontend compatibility)
	CustomerInfo   *CustomerInfo         `json:"customer_info,omitempty" validate:"omitempty"`
}

// ExpectedPrices is an optional precondition for new holds. It never sets
// prices and never changes the identity of a previously committed reservation.
type ExpectedPrices struct {
	Currency        string           `json:"currency"`
	UnitPricesMinor map[string]int64 `json:"unit_prices_minor"`
}

// GetOrderLines returns the effective order lines, preferring order_lines over items
func (r *CreateOrderRequest) GetOrderLines() []CreateOrderLineItem {
	if len(r.OrderLines) > 0 {
		return r.OrderLines
	}
	return r.Items
}

// Validate checks that the request has at least one order line
func (r *CreateOrderRequest) Validate() error {
	if len(r.OrderLines) > 0 && len(r.Items) > 0 {
		return fmt.Errorf("provide either order_lines or items, not both")
	}
	lines := r.GetOrderLines()
	if len(lines) == 0 {
		return fmt.Errorf("at least one order line item is required")
	}
	if len(lines) > 100 {
		return fmt.Errorf("no more than 100 order line items are allowed")
	}
	return nil
}

// CreateOrderLineItem represents an order line item
// BeneficiaryReference declares one intended attendee. Self refers only to
// the authenticated payer; email requires a separately verified account.
type BeneficiaryReference struct {
	Self  bool   `json:"self,omitempty"`
	Email string `json:"email,omitempty"`
}

type CreateOrderLineItem struct {
	TicketTierID  uuid.UUID              `json:"ticket_tier_id" validate:"required"`
	Quantity      int                    `json:"quantity" validate:"required,min=1,max=1000"`
	Beneficiaries []BeneficiaryReference `json:"beneficiaries,omitempty"`
}

type normalizedOrderLine struct {
	TicketTierID  uuid.UUID
	Quantity      int
	Beneficiaries []BeneficiaryReference
}

// CustomerInfo represents customer information
type CustomerInfo struct {
	FirstName string `json:"first_name" validate:"omitempty,max=100"`
	LastName  string `json:"last_name" validate:"omitempty,max=100"`
	Email     string `json:"email" validate:"omitempty,email,max=254"`
	Phone     string `json:"phone" validate:"omitempty,max=32"`
}

// CreateOrderResponse represents a create order response
type CreateOrderResponse struct {
	Order       *entities.Order       `json:"order"`
	OrderLines  []*entities.OrderLine `json:"order_lines"`
	TotalAmount float64               `json:"total_amount"`
	ExpiresAt   time.Time             `json:"expires_at"`
}

// UpdateOrderRequest represents an update order request
type UpdateOrderRequest struct {
	Status    *entities.OrderStatus `json:"status,omitempty" validate:"omitempty,oneof=pending payment_pending paid confirmed cancelled expired refunded partially_refunded"`
	PaymentID *uuid.UUID            `json:"payment_id,omitempty"`
	Notes     *string               `json:"notes,omitempty" validate:"omitempty,max=2000"`
}

// CreateOrder creates a new order with inventory holds
func (s *OrderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreateOrderResponse, error) {
	return s.CreateOrderWithAdmission(ctx, req, nil)
}

// AdmissionCheck is invoked only for new reservations, after the actual event
// has been resolved. Replays return an existing owned order without a new hold.
type AdmissionCheck func(context.Context, uuid.UUID, uuid.UUID) error

func (s *OrderService) CreateOrderWithAdmission(ctx context.Context, req *CreateOrderRequest, admit AdmissionCheck) (*CreateOrderResponse, error) {
	if req == nil || req.UserID == uuid.Nil {
		return nil, entities.NewValidationError("user_id", "authenticated user is required")
	}
	if err := req.Validate(); err != nil {
		return nil, entities.NewValidationError("order_lines", err.Error())
	}
	lines, err := normalizeOrderLines(req.GetOrderLines())
	if err != nil {
		return nil, err
	}

	// Authenticate the actor before reading any existing reservation.
	user, err := s.userRepo.GetByID(ctx, req.UserID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}
	if user == nil || !user.IsActive {
		return nil, entities.ErrAccountDeactivated
	}
	orderID, fingerprint, err := reservationIdentity(req, lines)
	if err != nil {
		return nil, err
	}
	if orderID != uuid.Nil {
		prior, err := s.recoverReservation(ctx, req.UserID, orderID, fingerprint)
		if err != nil || prior != nil {
			return prior, err
		}
	}

	// Enforce the admin-configured global cap on tickets per order.
	maxPerOrder := 10
	if s.cfg != nil {
		maxPerOrder = s.cfg.GetInt(ctx, "max_tickets_per_order")
	}
	totalQty := 0
	for _, l := range lines {
		totalQty += l.Quantity
	}
	if maxPerOrder > 0 && totalQty > maxPerOrder {
		return nil, entities.NewValidationError("quantity", fmt.Sprintf("a single order may contain at most %d ticket(s)", maxPerOrder))
	}

	// If EventID not provided, derive it from the first ticket tier
	eventID := req.EventID
	if eventID == uuid.Nil {
		firstTierID := lines[0].TicketTierID
		tier, err := s.ticketTierRepo.GetByID(ctx, firstTierID)
		if err != nil {
			return nil, fmt.Errorf("failed to get ticket tier: %w", err)
		}
		if tier == nil {
			return nil, entities.ErrTicketTierNotFound
		}
		eventID = tier.EventID
	}

	if admit != nil {
		if err := admit(ctx, eventID, req.UserID); err != nil {
			return nil, err
		}
	}
	// Create order
	customerEmail := ""
	if req.CustomerInfo != nil && req.CustomerInfo.Email != "" {
		customerEmail = req.CustomerInfo.Email
	} else if user.Email != nil {
		customerEmail = *user.Email
	}

	order := entities.NewOrder(eventID.String(), customerEmail)
	// New Orders declare exact attendee ownership in immutable OrderLine
	// allocations; historical Orders without this contract remain readable.
	order.MetaInfo = entities.JSONB{
		"beneficiary_contract_version":  1,
		"beneficiary_input_fingerprint": beneficiaryInputFingerprint(lines),
	}
	if orderID != uuid.Nil {
		order.ID = orderID
		order.MetaInfo["reservation_request_fingerprint"] = fingerprint
	}
	// Set the user ID on the order so ownership checks work
	order.UserID = &req.UserID

	// Set customer info if provided
	if req.CustomerInfo != nil {
		order.CustomerFirstName = &req.CustomerInfo.FirstName
		order.CustomerLastName = &req.CustomerInfo.LastName
		order.CustomerEmail = &req.CustomerInfo.Email
		order.CustomerPhone = &req.CustomerInfo.Phone
	} else {
		// Use user info as fallback
		if user.FirstName != nil {
			order.CustomerFirstName = user.FirstName
		}
		if user.LastName != nil {
			order.CustomerLastName = user.LastName
		}
		if user.Email != nil {
			order.CustomerEmail = user.Email
		}
		if user.Phone != nil {
			order.CustomerPhone = user.Phone
		}
	}

	// Set order expiry (in UTC to match database storage)
	holdDuration := s.holdDuration(ctx)
	expiresAt := time.Now().UTC().Add(holdDuration)
	order.ExpiresAt = expiresAt

	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin order transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Check the current event inside the same transaction as the reservation.
	// Replays returned earlier keep their original order and do not claim stock.
	event, err := tx.Events().GetByIDForShare(tx.Context(), eventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get event: %w", err)
	}
	if err := event.CheckReservationWindow(time.Now().UTC()); err != nil {
		return nil, err
	}

	// Resolve every recipient under the same PostgreSQL UnitOfWork as the
	// capacity hold, so an email verification or account deactivation cannot
	// race while the intended attendee identity is first recorded.
	beneficiaryIDs := make(map[uuid.UUID][]uuid.UUID, len(lines))
	for _, line := range lines {
		ids, resolveErr := resolveLineBeneficiaries(tx.Context(), tx, req.UserID, line.Beneficiaries)
		if resolveErr != nil {
			return nil, resolveErr
		}
		beneficiaryIDs[line.TicketTierID] = ids
	}

	// Save order
	if err := tx.Orders().Create(tx.Context(), order); err != nil {
		if orderID != uuid.Nil && errors.Is(err, entities.ErrOrderIDExists) {
			// PostgreSQL waited for the competing insert to commit. Roll back this
			// failed transaction before loading the winner on a separate connection.
			_ = tx.Rollback()
			prior, readErr := s.recoverReservation(ctx, req.UserID, orderID, fingerprint)
			if readErr != nil {
				return nil, readErr
			}
			if prior != nil {
				return prior, nil
			}
			return nil, entities.NewConflictError("reservation", "reservation key is no longer available", nil)
		}
		return nil, fmt.Errorf("failed to create order: %w", err)
	}

	var orderLines []*entities.OrderLine
	var totalAmount float64

	tierIDs := make([]uuid.UUID, len(lines))
	for i, line := range lines {
		tierIDs[i] = line.TicketTierID
	}
	eventTiers, err := tx.TicketTiers().LockSaleTiers(tx.Context(), eventID, tierIDs)
	if err != nil {
		return nil, fmt.Errorf("failed to get ticket tiers: %w", err)
	}
	tiersByID := make(map[uuid.UUID]*entities.TicketTier, len(eventTiers))
	for _, t := range eventTiers {
		tiersByID[t.ID] = t
	}

	// Compare all tiers under the sale locks before making any inventory claim.
	if quote := req.ExpectedPrices; quote != nil {
		if quote.Currency != order.Currency || len(quote.UnitPricesMinor) != len(lines) {
			return nil, entities.NewBusinessRuleError("PRICE_CHANGED", "Review current ticket prices before reserving.", nil)
		}
		for _, line := range lines {
			tier := tiersByID[line.TicketTierID]
			minor, ok := quote.UnitPricesMinor[line.TicketTierID.String()]
			if !ok || minor < 0 || tier == nil || tier.Currency != quote.Currency || int64(math.Round(tier.Price*100)) != minor {
				return nil, entities.NewBusinessRuleError("PRICE_CHANGED", "Review current ticket prices before reserving.", nil)
			}
		}
	}

	// Process each order line
	for _, lineItem := range lines {
		ticketTier, ok := tiersByID[lineItem.TicketTierID]
		if !ok {
			return nil, entities.NewValidationError("ticket_tier_id", "a selected ticket tier is unavailable for this event")
		}

		// Enforce the tier sale window and active flag at purchase time. Without
		// this, a tier that is inactive or outside its sale_start/sale_end window
		// could still be claimed by hitting the order endpoint directly (the UI
		// hides such tiers, but the API is the real gate). IsOnSale() covers
		// IsActive + SaleStart/SaleEnd in one check.
		if !ticketTier.IsOnSale() {
			return nil, entities.NewValidationError(
				"ticket_tier_id",
				fmt.Sprintf("tickets for '%s' are not currently on sale", ticketTier.Name),
			)
		}

		// ISSUE-016 fix: enforce per-transaction ticket limit (SRS FR-1.3, FR-4.3)
		// MaxPurchase == 0 means no limit set; any positive value is enforced.
		if ticketTier.MaxPurchase > 0 && lineItem.Quantity > ticketTier.MaxPurchase {
			return nil, entities.NewValidationError(
				"quantity",
				fmt.Sprintf("maximum %d ticket(s) per transaction for this tier", ticketTier.MaxPurchase),
			)
		}
		if lineItem.Quantity < ticketTier.MinPurchase {
			return nil, entities.NewValidationError(
				"quantity",
				fmt.Sprintf("minimum %d ticket(s) required for this tier", ticketTier.MinPurchase),
			)
		}

		// ISSUE-013 fix: Atomic check-and-claim replaces the two-step
		// GetAvailableQuantity + CreateInventoryHold pattern that was
		// susceptible to TOCTOU race conditions under concurrent load.
		// AtomicClaimCapacity executes a single UPDATE ... WHERE remaining >= qty
		// and returns ErrInsufficientTickets if the reservation fails.
		if err := tx.TicketTiers().AtomicClaimCapacity(tx.Context(), lineItem.TicketTierID, lineItem.Quantity); err != nil {
			return nil, err // ErrInsufficientTickets or DB error
		}

		// A competing claim may have held the tier lock until after sales closed.
		if err := event.CheckReservationWindow(time.Now().UTC()); err != nil {
			return nil, err
		}

		if !ticketTier.IsOnSale() {
			return nil, entities.NewValidationError("ticket_tier_id", "ticket sales closed during reservation")
		}

		// Create inventory hold record (audit trail — the atomic claim above is the gate)
		inventoryHold := entities.NewInventoryHold(
			order.ID,
			lineItem.TicketTierID,
			lineItem.Quantity,
			holdDuration,
		)
		inventoryHold.Status = entities.InventoryHoldStatusActive

		if err := tx.InventoryHolds().Create(tx.Context(), inventoryHold); err != nil {
			return nil, fmt.Errorf("failed to create inventory hold: %w", err)
		}

		// Create order line
		orderLine := entities.NewOrderLine(
			order.ID,
			lineItem.TicketTierID,
			lineItem.Quantity,
			ticketTier.Price,
		)

		if err := tx.OrderLines().Create(tx.Context(), orderLine); err != nil {
			return nil, fmt.Errorf("failed to create order line: %w", err)
		}
		entries := make([]*entities.OrderLineBeneficiary, 0, lineItem.Quantity)
		for i, userID := range beneficiaryIDs[lineItem.TicketTierID] {
			entries = append(entries, entities.NewOrderLineBeneficiary(orderLine.ID, i+1, userID))
		}
		if len(entries) != lineItem.Quantity {
			return nil, entities.NewBusinessRuleError("beneficiary_mapping_incomplete",
				"attendee identity count does not match reserved tickets", nil)
		}
		if err := tx.OrderLines().CreateBeneficiaries(tx.Context(), entries); err != nil {
			return nil, fmt.Errorf("create immutable attendee declarations: %w", err)
		}

		orderLines = append(orderLines, orderLine)
		totalAmount += float64(lineItem.Quantity) * ticketTier.Price
	}

	// Apply the admin-configured booking fee percentage (e.g. 2.5 = 2.5%).
	bookingFeePercent := 0.0
	if s.cfg != nil {
		bookingFeePercent = s.cfg.GetFloat(tx.Context(), "booking_fee_percentage")
	}
	if bookingFeePercent < 0 {
		bookingFeePercent = 0
	}
	bookingFee := totalAmount * (bookingFeePercent / 100.0)
	order.BookingFee = bookingFee
	order.TotalAmount = totalAmount + bookingFee

	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return nil, fmt.Errorf("failed to update order total: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit order transaction: %w", err)
	}

	return &CreateOrderResponse{
		Order:       order,
		OrderLines:  orderLines,
		TotalAmount: order.TotalAmount, // includes booking fee — the amount actually charged
		ExpiresAt:   expiresAt,
	}, nil
}

func normalizeOrderLines(items []CreateOrderLineItem) ([]normalizedOrderLine, error) {
	if len(items) == 0 {
		return nil, entities.NewValidationError("order_lines", "at least one order line is required")
	}
	byTier := make(map[uuid.UUID]*normalizedOrderLine, len(items))
	for _, item := range items {
		if item.TicketTierID == uuid.Nil || item.Quantity < 1 || item.Quantity > 1000 {
			return nil, entities.NewValidationError("order_lines", "valid tier and positive quantity required")
		}
		refs := item.Beneficiaries
		if len(refs) == 0 {
			if item.Quantity != 1 {
				return nil, entities.NewValidationError("beneficiaries",
					"declare one verified attendee per purchased ticket")
			}
			refs = []BeneficiaryReference{{Self: true}}
		}
		if len(refs) != item.Quantity {
			return nil, entities.NewValidationError("beneficiaries",
				"attendee declarations must equal purchased ticket quantity")
		}
		for _, ref := range refs {
			email := strings.TrimSpace(ref.Email)
			if ref.Self == (email != "") {
				return nil, entities.NewValidationError("beneficiaries",
					"choose self or a registered attendee email for each ticket")
			}
		}
		line, exists := byTier[item.TicketTierID]
		if !exists {
			line = &normalizedOrderLine{TicketTierID: item.TicketTierID}
			byTier[item.TicketTierID] = line
		}
		line.Quantity += item.Quantity
		line.Beneficiaries = append(line.Beneficiaries, refs...)
	}
	lines := make([]normalizedOrderLine, 0, len(byTier))
	for _, line := range byTier {
		lines = append(lines, *line)
	}
	sort.Slice(lines, func(i, j int) bool {
		return bytes.Compare(lines[i].TicketTierID[:], lines[j].TicketTierID[:]) < 0
	})
	return lines, nil
}

// GetOrder retrieves an order by ID
func (s *OrderService) GetOrder(ctx context.Context, orderID uuid.UUID) (*entities.Order, error) {
	return s.orderRepo.GetByID(ctx, orderID)
}

// GetOrderWithLines retrieves an order with its order lines
func (s *OrderService) GetOrderWithLines(ctx context.Context, orderID uuid.UUID) (*entities.Order, []*entities.OrderLine, error) {
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return nil, nil, err
	}

	orderLines, err := s.orderLineRepo.GetByOrderID(ctx, orderID)
	if err != nil {
		return nil, nil, err
	}

	return order, orderLines, nil
}

// GetUserOrders retrieves orders for a user
func (s *OrderService) GetUserOrders(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*entities.Order, error) {
	return s.orderRepo.GetByUserID(ctx, userID, limit, offset)
}

func (s *OrderService) GetUserOrdersPage(ctx context.Context, userID uuid.UUID, filter repositories.OrderFilter) ([]*entities.Order, *repositories.PaginationResult, error) {
	return s.orderRepo.GetByUser(ctx, userID, filter)
}

// GetEventOrders retrieves orders for an event
func (s *OrderService) GetEventOrders(ctx context.Context, eventID uuid.UUID, limit, offset int) ([]*entities.Order, error) {
	return s.orderRepo.GetByEventID(ctx, eventID, limit, offset)
}

// UpdateOrder updates an order
func (s *OrderService) UpdateOrder(ctx context.Context, orderID uuid.UUID, req *UpdateOrderRequest) (*entities.Order, error) {
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return nil, err
	}

	// Update fields if provided
	if req.Status != nil {
		order.Status = *req.Status
	}

	if req.PaymentID != nil {
		paymentIDStr := req.PaymentID.String()
		order.PaymentID = &paymentIDStr
	}

	if req.Notes != nil {
		order.Notes = req.Notes
	}

	order.UpdatedAt = time.Now()

	if err := s.orderRepo.Update(ctx, order); err != nil {
		return nil, err
	}

	return order, nil
}

// ConfirmOrder confirms an order and converts holds to actual allocations.
// Uses SELECT FOR UPDATE inside a transaction to prevent double-confirmation
// under concurrent webhook delivery or manual admin confirmation.
// Idempotent: calling on an already-paid order is a no-op (returns nil).
func (s *OrderService) ConfirmOrder(ctx context.Context, orderID uuid.UUID, paymentID uuid.UUID) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin confirm transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), orderID)
	if err != nil {
		return err
	}

	// Idempotency guard: already confirmed — return success without re-processing.
	if order.Status == entities.OrderStatusPaid {
		return nil
	}
	if order.Status != entities.OrderStatusPending {
		return fmt.Errorf("order cannot be confirmed: current status is %s", order.Status)
	}

	order.Status = entities.OrderStatusPaid
	paymentIDStr := paymentID.String()
	order.PaymentID = &paymentIDStr
	order.ConfirmedAt = &[]time.Time{time.Now()}[0]

	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return err
	}

	// Convert inventory holds to actual allocations
	holds, err := tx.InventoryHolds().GetByOrderID(tx.Context(), orderID)
	if err != nil {
		return err
	}
	for _, hold := range holds {
		hold.Status = entities.InventoryHoldStatusConfirmed
		if err := tx.InventoryHolds().Update(tx.Context(), hold); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CancelOrder cancels an order and releases inventory holds
func (s *OrderService) CancelOrder(ctx context.Context, orderID uuid.UUID, reason string) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin cancel transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), orderID)
	if err != nil {
		return err
	}
	if order.Status == entities.OrderStatusCancelled {
		return fmt.Errorf("order is already cancelled")
	}
	// A paid order must never be silently cancelled — that would strand the
	// buyer's captured funds and their issued tickets. Paid orders are unwound
	// via the refund flow (which refunds the provider, voids tickets, and returns
	// capacity), not cancellation.
	if order.Status == entities.OrderStatusPaid {
		return entities.NewBusinessRuleError("cancel_not_allowed", "a paid order cannot be cancelled; issue a refund instead", nil)
	}

	order.Status = entities.OrderStatusCancelled
	order.CancelledAt = &[]time.Time{time.Now()}[0]
	if reason != "" {
		order.Notes = &reason
	}
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return err
	}

	// PF-01 fix: release held inventory so capacity is available for other buyers
	holds, err := tx.InventoryHolds().GetByOrderID(tx.Context(), orderID)
	if err != nil {
		return err
	}
	for _, hold := range holds {
		if hold.Status == entities.InventoryHoldStatusActive {
			if err := tx.TicketTiers().ReleaseCapacity(tx.Context(), hold.TicketTierID, hold.Quantity); err != nil {
				return err
			}
			hold.Status = entities.InventoryHoldStatusReleased
			if err := tx.InventoryHolds().Update(tx.Context(), hold); err != nil {
				return err
			}
		}
	}

	// Assigned seating: return any seats sold to this order back to the available pool.
	// No-op for GA orders and for pending orders (seats are only allocated on payment).
	if err := tx.Seats().ReleaseByOrder(tx.Context(), orderID); err != nil {
		return err
	}
	return tx.Commit()
}

// ExpireOrder expires an order and releases inventory holds.
//
// Safe under concurrent callers (e.g. two Render instances both running the
// expiry sweep against the same batch of expired order IDs): GetByIDForUpdate
// takes a real `SELECT ... FOR UPDATE` row lock, so a second caller racing on
// the same order blocks until the first commits, then re-reads the row (now
// status=expired) and bails out on the status check below before it ever
// reaches ReleaseCapacity. No distributed lock needed on top of this — the
// row lock plus post-lock status recheck is the whole guarantee.
func (s *OrderService) ExpireOrder(ctx context.Context, orderID uuid.UUID) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin expiry transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), orderID)
	if err != nil {
		return err
	}
	if order.Status != entities.OrderStatusPending {
		return fmt.Errorf("order is not in pending status")
	}

	order.Status = entities.OrderStatusExpired
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return err
	}

	// PF-01 fix: release held inventory
	holds, err := tx.InventoryHolds().GetByOrderID(tx.Context(), orderID)
	if err != nil {
		return err
	}
	for _, hold := range holds {
		if hold.Status == entities.InventoryHoldStatusActive {
			if err := tx.TicketTiers().ReleaseCapacity(tx.Context(), hold.TicketTierID, hold.Quantity); err != nil {
				return err
			}
			hold.Status = entities.InventoryHoldStatusExpired
			if err := tx.InventoryHolds().Update(tx.Context(), hold); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// ProcessExpiredOrders processes expired orders (background job)
func (s *OrderService) ProcessExpiredOrders(ctx context.Context) error {
	expiredOrders, err := s.orderRepo.GetExpiredOrders(ctx)
	if err != nil {
		return err
	}

	for _, order := range expiredOrders {
		if err := s.ExpireOrder(ctx, order.ID); err != nil {
			// Log error but continue processing other orders
			log.Printf("warn: expire order id=%s err=%v", order.ID, err)
		}
	}

	return nil
}

// GetOrderStats retrieves order statistics
func (s *OrderService) GetOrderStats(ctx context.Context, eventID *uuid.UUID) (*OrderStats, error) {
	var eventUUID uuid.UUID
	if eventID != nil {
		eventUUID = *eventID
	}

	repoStats, err := s.orderRepo.GetOrderStats(ctx, eventUUID)
	if err != nil {
		return nil, err
	}

	// Convert from repositories.OrderStats to service OrderStats
	return &OrderStats{
		TotalOrders:     repoStats.TotalOrders,
		PendingOrders:   repoStats.PendingOrders,
		ConfirmedOrders: repoStats.PaidOrders, // Map PaidOrders to ConfirmedOrders
		CancelledOrders: repoStats.CancelledOrders,
		ExpiredOrders:   repoStats.ExpiredOrders,
		TotalRevenue:    repoStats.TotalRevenue,
	}, nil
}

// OrderStats represents order statistics
type OrderStats struct {
	TotalOrders     int     `json:"total_orders"`
	PendingOrders   int     `json:"pending_orders"`
	ConfirmedOrders int     `json:"confirmed_orders"`
	CancelledOrders int     `json:"cancelled_orders"`
	ExpiredOrders   int     `json:"expired_orders"`
	TotalRevenue    float64 `json:"total_revenue"`
}
