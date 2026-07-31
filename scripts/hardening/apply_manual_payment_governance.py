from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:180]!r}")
    file.write_text(text.replace(old, new, 1))


entity = r'''package entities

import (
	"time"

	"github.com/google/uuid"
)

// ManualPaymentConfirmation is immutable evidence that a privileged operator
// bypassed the external payment provider and confirmed an order manually.
// It is inserted in the same database transaction as the paid order and tickets.
type ManualPaymentConfirmation struct {
	ID               uuid.UUID `json:"id" db:"id"`
	OrderID          uuid.UUID `json:"order_id" db:"order_id"`
	AdminID          uuid.UUID `json:"admin_id" db:"admin_id"`
	PaymentReference string    `json:"payment_reference" db:"payment_reference"`
	Amount           float64   `json:"amount" db:"amount"`
	Currency         string    `json:"currency" db:"currency"`
	Reason           string    `json:"reason" db:"reason"`
	IPAddress        string    `json:"ip_address" db:"ip_address"`
	UserAgent        string    `json:"user_agent" db:"user_agent"`
	CreatedAt        time.Time `json:"created_at" db:"created_at"`
}

func NewManualPaymentConfirmation(
	orderID uuid.UUID,
	adminID uuid.UUID,
	paymentReference string,
	amount float64,
	currency string,
	reason string,
	ipAddress string,
	userAgent string,
) *ManualPaymentConfirmation {
	return &ManualPaymentConfirmation{
		ID:               uuid.New(),
		OrderID:          orderID,
		AdminID:          adminID,
		PaymentReference: paymentReference,
		Amount:           amount,
		Currency:         currency,
		Reason:           reason,
		IPAddress:        ipAddress,
		UserAgent:        userAgent,
		CreatedAt:        time.Now().UTC(),
	}
}
'''
Path("backend/internal/domain/entities/manual_payment_confirmation.go").write_text(entity)

repository = r'''package repositories

import (
	"context"

	"github.com/uduxpass/backend/internal/domain/entities"
)

// ManualPaymentConfirmationRepository writes immutable manual-payment audit
// evidence. Records are intentionally insert-only at the domain boundary.
type ManualPaymentConfirmationRepository interface {
	Create(ctx context.Context, confirmation *entities.ManualPaymentConfirmation) error
}
'''
Path("backend/internal/domain/repositories/manual_payment_confirmation_repository.go").write_text(repository)

postgres_repo = r'''package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type manualPaymentConfirmationDB interface {
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

type manualPaymentConfirmationRepository struct {
	db manualPaymentConfirmationDB
}

func NewManualPaymentConfirmationRepositoryWithTx(tx *sqlx.Tx) repositories.ManualPaymentConfirmationRepository {
	return &manualPaymentConfirmationRepository{db: tx}
}

func (r *manualPaymentConfirmationRepository) Create(ctx context.Context, confirmation *entities.ManualPaymentConfirmation) error {
	if confirmation == nil {
		return fmt.Errorf("manual payment confirmation is required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO manual_payment_confirmations (
			id, order_id, admin_id, payment_reference, amount, currency,
			reason, ip_address, user_agent, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		confirmation.ID,
		confirmation.OrderID,
		confirmation.AdminID,
		confirmation.PaymentReference,
		confirmation.Amount,
		confirmation.Currency,
		confirmation.Reason,
		confirmation.IPAddress,
		confirmation.UserAgent,
		confirmation.CreatedAt,
	)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23505" {
			return entities.ErrConflictError
		}
		return fmt.Errorf("create manual payment confirmation: %w", err)
	}
	return nil
}
'''
Path("backend/internal/infrastructure/database/postgres/manual_payment_confirmation_repository.go").write_text(postgres_repo)

migration = r'''-- 052_manual_payment_confirmations.sql
-- Immutable evidence for the privileged manual-payment bypass. The unique
-- order and reference constraints make retries safe and prevent one reference
-- from being used to mint tickets for multiple orders.
CREATE TABLE IF NOT EXISTS manual_payment_confirmations (
    id UUID PRIMARY KEY,
    order_id UUID NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    admin_id UUID NOT NULL REFERENCES admin_users(id) ON DELETE RESTRICT,
    payment_reference VARCHAR(128) NOT NULL,
    amount NUMERIC(18,2) NOT NULL CHECK (amount > 0),
    currency VARCHAR(3) NOT NULL,
    reason VARCHAR(500) NOT NULL,
    ip_address VARCHAR(64) NOT NULL DEFAULT '',
    user_agent VARCHAR(512) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_manual_payment_confirmations_order UNIQUE (order_id),
    CONSTRAINT uq_manual_payment_confirmations_reference UNIQUE (payment_reference),
    CONSTRAINT chk_manual_payment_reason_length CHECK (char_length(reason) BETWEEN 10 AND 500)
);

CREATE INDEX IF NOT EXISTS idx_manual_payment_confirmations_admin_created
    ON manual_payment_confirmations(admin_id, created_at DESC);
'''
Path("backend/migrations/052_manual_payment_confirmations.sql").write_text(migration)

# Transaction-bound repository wiring.
replace_once(
    "backend/internal/domain/repositories/common.go",
    '''\t// DeliveryJobs returns the durable delivery outbox bound to this transaction.
\t// Creating the job in the payment transaction guarantees a committed paid
\t// order cannot lose its ticket-email work during a process crash.
\tDeliveryJobs() DeliveryJobRepository
}''',
    '''\t// DeliveryJobs returns the durable delivery outbox bound to this transaction.
\t// Creating the job in the payment transaction guarantees a committed paid
\t// order cannot lose its ticket-email work during a process crash.
\tDeliveryJobs() DeliveryJobRepository

\t// ManualPaymentConfirmations writes immutable privileged-payment evidence
\t// in the same transaction as order and ticket state.
\tManualPaymentConfirmations() ManualPaymentConfirmationRepository
}''',
)
replace_once(
    "backend/internal/infrastructure/database/postgres/unit_of_work.go",
    '''\tdeliveryJobs   repositories.DeliveryJobRepository
}''',
    '''\tdeliveryJobs               repositories.DeliveryJobRepository
\tmanualPaymentConfirmations repositories.ManualPaymentConfirmationRepository
}''',
)
replace_once(
    "backend/internal/infrastructure/database/postgres/unit_of_work.go",
    '''// postgresUnitOfWork implements the UnitOfWork interface
type postgresUnitOfWork struct {''',
    '''// ManualPaymentConfirmations returns the insert-only audit repository
// within the current payment transaction.
func (t *postgresTransaction) ManualPaymentConfirmations() repositories.ManualPaymentConfirmationRepository {
\tif t.manualPaymentConfirmations == nil {
\t\tt.manualPaymentConfirmations = NewManualPaymentConfirmationRepositoryWithTx(t.tx)
\t}
\treturn t.manualPaymentConfirmations
}

// postgresUnitOfWork implements the UnitOfWork interface
type postgresUnitOfWork struct {''',
)

# Super-admin only route in addition to the existing exact action permission.
replace_once(
    "backend/internal/interfaces/http/server/server.go",
    '''\t\t\t\t\tordersGroup.POST("/orders/:id/confirm-payment", s.handleAdminConfirmPayment)''',
    '''\t\t\t\t\tordersGroup.POST(
\t\t\t\t\t\t"/orders/:id/confirm-payment",
\t\t\t\t\t\ts.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin),
\t\t\t\t\t\ts.handleAdminConfirmPayment,
\t\t\t\t\t)''',
)

old_handler = r'''func (s *Server) handleAdminConfirmPayment(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	var body struct {
		PaymentReference string  `json:"payment_reference"`
		Amount           float64 `json:"amount"`
	}
	_ = c.ShouldBindJSON(&body) // optional body fields
	resp, err := s.paymentService.ConfirmPaymentManually(c.Request.Context(), &paymentservice.ConfirmPaymentManuallyRequest{
		OrderID:          orderID,
		PaymentReference: body.PaymentReference,
		Amount:           body.Amount,
	})
	if err != nil {
		statusCode := http.StatusInternalServerError
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		}
		c.JSON(statusCode, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}'''
new_handler = r'''func (s *Server) handleAdminConfirmPayment(c *gin.Context) {
	orderID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	adminValue, exists := c.Get("admin_id")
	adminID, ok := adminValue.(uuid.UUID)
	if !exists || !ok || adminID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin authentication required"})
		return
	}
	var body struct {
		PaymentReference string  `json:"payment_reference" binding:"required"`
		Amount           float64 `json:"amount" binding:"required"`
		Reason           string  `json:"reason" binding:"required"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "payment_reference, amount and reason are required"})
		return
	}
	resp, err := s.paymentService.ConfirmPaymentManually(c.Request.Context(), &paymentservice.ConfirmPaymentManuallyRequest{
		OrderID:          orderID,
		AdminID:          adminID,
		PaymentReference: body.PaymentReference,
		Amount:           body.Amount,
		Reason:           body.Reason,
		IPAddress:        c.ClientIP(),
		UserAgent:        c.GetHeader("User-Agent"),
	})
	if err != nil {
		statusCode := http.StatusInternalServerError
		if isNotFoundError(err) {
			statusCode = http.StatusNotFound
		} else if isValidationError(err) {
			statusCode = http.StatusBadRequest
		} else if errors.Is(err, entities.ErrConflictError) {
			statusCode = http.StatusConflict
		}
		c.JSON(statusCode, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}'''
replace_once("backend/internal/interfaces/http/server/server.go", old_handler, new_handler)

# Service validation and same-transaction evidence.
payment = "backend/internal/usecases/payments/payment_service.go"
replace_once(
    payment,
    '''type ConfirmPaymentManuallyRequest struct {
\tOrderID          uuid.UUID `json:"order_id"`
\tPaymentReference string    `json:"payment_reference"`
\tAmount           float64   `json:"amount"`
}''',
    '''type ConfirmPaymentManuallyRequest struct {
\tOrderID          uuid.UUID `json:"order_id"`
\tAdminID          uuid.UUID `json:"admin_id"`
\tPaymentReference string    `json:"payment_reference"`
\tAmount           float64   `json:"amount"`
\tReason           string    `json:"reason"`
\tIPAddress        string    `json:"ip_address"`
\tUserAgent        string    `json:"user_agent"`
}''',
)
replace_once(
    payment,
    '''// ConfirmPaymentManually allows an admin to manually mark an order as paid and
// trigger ticket generation. This bypasses the payment provider and is intended
// for use in development/test environments or for cash/manual payment scenarios.
func (s *PaymentService) ConfirmPaymentManually(ctx context.Context, req *ConfirmPaymentManuallyRequest) (*ConfirmPaymentManuallyResponse, error) {
\t// Begin transaction''',
    '''// validateManualPaymentConfirmation enforces the financial and audit
// invariants before any privileged state transition is written.
func validateManualPaymentConfirmation(req *ConfirmPaymentManuallyRequest, order *entities.Order) error {
\tif req == nil {
\t\treturn entities.NewValidationError("request", "manual payment confirmation is required")
\t}
\tif order == nil {
\t\treturn entities.NewValidationError("order", "order is required")
\t}
\treq.PaymentReference = strings.TrimSpace(req.PaymentReference)
\treq.Reason = strings.TrimSpace(req.Reason)
\treq.IPAddress = strings.TrimSpace(req.IPAddress)
\treq.UserAgent = strings.TrimSpace(req.UserAgent)
\tif req.AdminID == uuid.Nil {
\t\treturn entities.NewValidationError("admin_id", "authenticated admin is required")
\t}
\tif req.PaymentReference == "" || len(req.PaymentReference) > 128 {
\t\treturn entities.NewValidationError("payment_reference", "payment reference is required and must not exceed 128 characters")
\t}
\tif len(req.Reason) < 10 || len(req.Reason) > 500 {
\t\treturn entities.NewValidationError("reason", "reason must be between 10 and 500 characters")
\t}
\tif len(req.IPAddress) > 64 || len(req.UserAgent) > 512 {
\t\treturn entities.NewValidationError("audit_context", "request audit context exceeds permitted length")
\t}
\tif req.Amount <= 0 || !amountMatches(order.TotalAmount, order.Currency, req.Amount, order.Currency) {
\t\treturn entities.NewValidationError("amount", fmt.Sprintf("amount must exactly match order total %.2f %s", order.TotalAmount, order.Currency))
\t}
\treturn nil
}

// ConfirmPaymentManually allows a super-admin to confirm a genuinely settled
// cash/bank-transfer payment. The immutable evidence row, paid order, tickets,
// inventory conversion and delivery job commit or roll back together.
func (s *PaymentService) ConfirmPaymentManually(ctx context.Context, req *ConfirmPaymentManuallyRequest) (*ConfirmPaymentManuallyResponse, error) {
\tif req == nil {
\t\treturn nil, entities.NewValidationError("request", "manual payment confirmation is required")
\t}
\t// Begin transaction''',
)
replace_once(
    payment,
    '''\tif !order.CanBePaid() {
\t\treturn nil, entities.NewValidationError("status", "order is expired and cannot be confirmed")
\t}

\t// Mark order as paid
\torder.MarkPaid()
\tif req.PaymentReference != "" {
\t\torder.PaymentReference = &req.PaymentReference
\t}''',
    '''\tif !order.CanBePaid() {
\t\treturn nil, entities.NewValidationError("status", "order is expired and cannot be confirmed")
\t}
\tif err := validateManualPaymentConfirmation(req, order); err != nil {
\t\treturn nil, err
\t}

\t// Mark order as paid only after the independently supplied amount has been
\t// matched to the authoritative order total.
\torder.MarkPaid()
\torder.PaymentReference = &req.PaymentReference''',
)
replace_once(
    payment,
    '''\tif ticketsGenerated {
\t\tjob := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
\t\tif err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
\t\t\treturn nil, fmt.Errorf("failed to enqueue ticket email: %w", err)
\t\t}
\t}

\t// Count generated tickets
\ttickets, _ = tx.Tickets().GetByOrder(tx.Context(), order.ID)
\tticketCount := len(tickets)''',
    '''\tif ticketsGenerated {
\t\tjob := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
\t\tif err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
\t\t\treturn nil, fmt.Errorf("failed to enqueue ticket email: %w", err)
\t\t}
\t}
\taudit := entities.NewManualPaymentConfirmation(
\t\torder.ID,
\t\treq.AdminID,
\t\treq.PaymentReference,
\t\treq.Amount,
\t\torder.Currency,
\t\treq.Reason,
\t\treq.IPAddress,
\t\treq.UserAgent,
\t)
\tif err := tx.ManualPaymentConfirmations().Create(tx.Context(), audit); err != nil {
\t\treturn nil, fmt.Errorf("failed to record manual payment evidence: %w", err)
\t}

\t// Count generated tickets without discarding a database error.
\ttickets, err = tx.Tickets().GetByOrder(tx.Context(), order.ID)
\tif err != nil {
\t\treturn nil, fmt.Errorf("failed to count generated tickets: %w", err)
\t}
\tticketCount := len(tickets)''',
)

service_test = r'''package payments

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func validManualConfirmation() (*ConfirmPaymentManuallyRequest, *entities.Order) {
	return &ConfirmPaymentManuallyRequest{
		OrderID:          uuid.New(),
		AdminID:          uuid.New(),
		PaymentReference: "BANK-TRANSFER-123",
		Amount:           10500.25,
		Reason:           "Bank transfer independently verified by finance operations.",
		IPAddress:        "127.0.0.1",
		UserAgent:        "unit-test",
	}, &entities.Order{
		ID:          uuid.New(),
		Status:      entities.OrderStatusPending,
		TotalAmount: 10500.25,
		Currency:    "NGN",
		ExpiresAt:   time.Now().Add(time.Hour),
	}
}

func TestValidateManualPaymentConfirmation(t *testing.T) {
	t.Parallel()
	req, order := validManualConfirmation()
	if err := validateManualPaymentConfirmation(req, order); err != nil {
		t.Fatalf("valid confirmation rejected: %v", err)
	}
}

func TestValidateManualPaymentConfirmationRejectsAmountMismatch(t *testing.T) {
	t.Parallel()
	req, order := validManualConfirmation()
	req.Amount--
	if err := validateManualPaymentConfirmation(req, order); err == nil || !strings.Contains(err.Error(), "exactly match") {
		t.Fatalf("expected amount mismatch error, got %v", err)
	}
}

func TestValidateManualPaymentConfirmationRequiresEvidence(t *testing.T) {
	t.Parallel()
	req, order := validManualConfirmation()
	req.PaymentReference = " "
	if err := validateManualPaymentConfirmation(req, order); err == nil {
		t.Fatal("expected blank reference to be rejected")
	}
	req, order = validManualConfirmation()
	req.Reason = "too short"
	if err := validateManualPaymentConfirmation(req, order); err == nil {
		t.Fatal("expected short reason to be rejected")
	}
	req, order = validManualConfirmation()
	req.AdminID = uuid.Nil
	if err := validateManualPaymentConfirmation(req, order); err == nil {
		t.Fatal("expected missing admin to be rejected")
	}
}
'''
Path("backend/internal/usecases/payments/manual_confirmation_test.go").write_text(service_test)
