package entities

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"github.com/google/uuid"
	"math"
	"strings"
	"time"
)

type RefundOperationStatus string

const (
	RefundOperationRequested      RefundOperationStatus = "requested"
	RefundOperationInitiating     RefundOperationStatus = "initiating"
	RefundOperationPending        RefundOperationStatus = "pending"
	RefundOperationProcessing     RefundOperationStatus = "processing"
	RefundOperationNeedsAttention RefundOperationStatus = "needs-attention"
	RefundOperationFailed         RefundOperationStatus = "failed"
	RefundOperationProcessed      RefundOperationStatus = "processed"
	RefundOperationReviewRequired RefundOperationStatus = "review_required"
)

// RefundOperation is one Payment's durable provider instruction. The Order and
// Ticket lifecycle remain authoritative in their existing entities/repositories.
type RefundOperation struct {
	ID                    uuid.UUID             `db:"id" json:"id"`
	PaymentID             uuid.UUID             `db:"payment_id" json:"payment_id"`
	OrderID               uuid.UUID             `db:"order_id" json:"order_id"`
	ActorAdminID          uuid.UUID             `db:"actor_admin_id" json:"actor_admin_id"`
	ProviderReference     string                `db:"provider_reference" json:"provider_reference"`
	PaymentReference      string                `db:"payment_reference" json:"payment_reference"`
	AmountMinor           int64                 `db:"amount_minor" json:"amount_minor"`
	Currency              string                `db:"currency" json:"currency"`
	Status                RefundOperationStatus `db:"status" json:"status"`
	ProviderRefundID      *int64                `db:"provider_refund_id" json:"provider_refund_id,omitempty"`
	ProviderTransactionID *int64                `db:"provider_transaction_id" json:"provider_transaction_id,omitempty"`
	Reason                string                `db:"reason" json:"reason"`
	Evidence              JSONB                 `db:"evidence" json:"evidence"`
	InitiationAttempts    int                   `db:"initiation_attempts" json:"initiation_attempts"`
	InitiatedAt           *time.Time            `db:"initiated_at" json:"initiated_at,omitempty"`
	CheckedAt             *time.Time            `db:"checked_at" json:"checked_at,omitempty"`
	CreatedAt             time.Time             `db:"created_at" json:"created_at"`
	UpdatedAt             time.Time             `db:"updated_at" json:"updated_at"`
}

func NewRefundOperation(payment *Payment, actorID uuid.UUID, reason string) (*RefundOperation, error) {
	if payment == nil || payment.ID == uuid.Nil || payment.OrderID == uuid.Nil ||
		payment.Provider != PaymentMethodPaystack || actorID == uuid.Nil ||
		payment.ProviderTransactionID == nil || strings.TrimSpace(*payment.ProviderTransactionID) == "" ||
		math.IsNaN(payment.Amount) || math.IsInf(payment.Amount, 0) ||
		payment.Amount <= 0 || payment.Amount > float64(math.MaxInt64)/100 ||
		len(strings.TrimSpace(reason)) < 5 || len(reason) > 500 ||
		len(strings.TrimSpace(payment.Currency)) != 3 {
		return nil, NewValidationError("refund", "valid completed Paystack payment, Admin, currency and reason required")
	}
	minor := int64(math.Round(payment.Amount * 100))
	if minor <= 0 || math.Abs(float64(minor)/100-payment.Amount) > 0.00001 {
		return nil, NewValidationError("amount", "payment amount must be representable in currency subunits")
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return nil, fmt.Errorf("secure refund reference generation: %w", err)
	}
	now := time.Now().UTC()
	return &RefundOperation{
		ID: uuid.New(), PaymentID: payment.ID, OrderID: payment.OrderID,
		ActorAdminID: actorID, ProviderReference: "UDXR-" + hex.EncodeToString(raw[:]),
		PaymentReference: *payment.ProviderTransactionID, AmountMinor: minor,
		Currency: strings.ToUpper(payment.Currency), Reason: strings.TrimSpace(reason),
		Status: RefundOperationRequested, Evidence: JSONB{}, CreatedAt: now, UpdatedAt: now,
	}, nil
}
