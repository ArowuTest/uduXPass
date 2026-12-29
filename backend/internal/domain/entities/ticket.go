package entities

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TicketStatus represents the status of a ticket
type TicketStatus string

const (
	TicketStatusActive   TicketStatus = "active"
	TicketStatusRedeemed TicketStatus = "redeemed"
	TicketStatusVoided   TicketStatus = "voided"
)

const currentTicketSerialPrefix = "TIX"

var supportedTicketSerialPattern = regexp.MustCompile(`(?i)^(?:TIX-[A-Z0-9]{6}-(?:[A-Z0-9]{6}|[A-F0-9]{32})|UDUX-[A-Z0-9]{6}-[A-Z0-9]{6})$`)

// GenerateTicketSerial returns the canonical serial for newly issued tickets.
//
// The legacy format used only six hexadecimal characters from the ticket UUID,
// which provides only 24 bits of suffix entropy and becomes collision-prone at
// large event volumes. New serials retain the compact full UUID (128 bits)
// while staying within the existing VARCHAR(50) schema:
//
//	TIX-{EVENT6}-{TICKET_UUID_HEX32}
//
// Scanner recognition remains backwards-compatible with historical six-character
// TIX/UDUX serials; only newly issued tickets use this stronger format.
func GenerateTicketSerial(eventID, ticketID uuid.UUID) string {
	h := sha256.Sum256([]byte(eventID.String()))
	eventCode := strings.ToUpper(hex.EncodeToString(h[:])[:6])
	ticketCode := strings.ToUpper(strings.ReplaceAll(ticketID.String(), "-", ""))
	return currentTicketSerialPrefix + "-" + eventCode + "-" + ticketCode
}

// IsSupportedTicketSerial reports whether code is a recognized human-entered
// uduXPass serial. It accepts the current high-entropy TIX format plus the
// historical six-character TIX/UDUX forms so existing tickets remain usable.
func IsSupportedTicketSerial(code string) bool {
	return supportedTicketSerialPattern.MatchString(strings.TrimSpace(code))
}

// Ticket represents individual tickets generated from paid orders
type Ticket struct {
	ID                 uuid.UUID    `json:"id" db:"id"`
	OrderLineID        uuid.UUID    `json:"order_line_id" db:"order_line_id"`
	OrderID            uuid.UUID    `json:"order_id,omitempty" db:"order_id"` // payer's Order, NOT necessarily the attendee
	BeneficiaryUserID  *uuid.UUID   `json:"beneficiary_user_id,omitempty" db:"beneficiary_user_id"`
	BeneficiaryOrdinal *int         `json:"beneficiary_ordinal,omitempty" db:"beneficiary_ordinal"`
	EventID            uuid.UUID    `json:"event_id,omitempty" db:"event_id"` // populated via JOIN in GetBySerialNumber
	SerialNumber       string       `json:"serial_number" db:"serial_number"`
	QRCodeData         string       `json:"qr_code_data" db:"qr_code_data"`
	QRCodeImageURL     *string      `json:"qr_code_image_url,omitempty" db:"qr_code_image_url"`
	Status             TicketStatus `json:"status" db:"status"`
	RedeemedAt         *time.Time   `json:"redeemed_at,omitempty" db:"redeemed_at"`
	RedeemedBy         *string      `json:"redeemed_by,omitempty" db:"redeemed_by"`
	// Assigned seating — null for general-admission tickets (GA flow unaffected).
	SeatID    *uuid.UUID `json:"seat_id,omitempty" db:"seat_id"`
	SeatLabel *string    `json:"seat_label,omitempty" db:"seat_label"`
	CreatedAt time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt time.Time  `json:"updated_at" db:"updated_at"`
	// Enrichment fields — populated via JOIN in List/GetByUser queries
	EventName         *string    `json:"event_name,omitempty" db:"event_name"`
	EventDate         *time.Time `json:"event_date,omitempty" db:"event_date"`
	DoorsOpen         *time.Time `json:"doors_open,omitempty" db:"doors_open"`
	VenueCountry      *string    `json:"venue_country,omitempty" db:"venue_country"`
	VenueCity         *string    `json:"venue_city,omitempty" db:"venue_city"`
	VenueName         *string    `json:"venue_name,omitempty" db:"venue_name"`
	TierName          *string    `json:"tier_name,omitempty" db:"tier_name"`
	TierPrice         *float64   `json:"tier_price,omitempty" db:"tier_price"`
	CustomerFirstName *string    `json:"customer_first_name,omitempty" db:"customer_first_name"`
	CustomerLastName  *string    `json:"customer_last_name,omitempty" db:"customer_last_name"`
	CustomerEmail     *string    `json:"customer_email,omitempty" db:"customer_email"`
}

// NewTicket creates a new ticket with default values
func NewTicket(orderLineID uuid.UUID, serialNumber, qrCodeData string) *Ticket {
	now := time.Now()
	return &Ticket{
		ID:           uuid.New(),
		OrderLineID:  orderLineID,
		SerialNumber: serialNumber,
		QRCodeData:   qrCodeData,
		Status:       TicketStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
}

// CanBeViewedBy is the canonical admission-token ownership rule. For new
// beneficiary-aware purchases the verified attendee owns the Ticket/QR,
// irrespective of who paid for the Order. Only historical tickets with no
// beneficiary mapping preserve purchaser access. This is separate from
// privileged, audited Admin/Scanner access to ticket records.
func (t *Ticket) CanBeViewedBy(principalID uuid.UUID, purchaserID *uuid.UUID) bool {
	if t == nil || principalID == uuid.Nil {
		return false
	}
	if t.BeneficiaryUserID != nil {
		return *t.BeneficiaryUserID != uuid.Nil && *t.BeneficiaryUserID == principalID
	}
	return purchaserID != nil && *purchaserID != uuid.Nil && *purchaserID == principalID
}

// Validate performs business rule validation for the ticket
func (t *Ticket) Validate() error {
	if (t.BeneficiaryUserID == nil) != (t.BeneficiaryOrdinal == nil) {
		return NewValidationError("beneficiary", "beneficiary identity and ordinal must be supplied together")
	}
	if t.BeneficiaryUserID != nil &&
		(*t.BeneficiaryUserID == uuid.Nil || *t.BeneficiaryOrdinal < 1) {
		return NewValidationError("beneficiary", "ticket recipient and position must be valid")
	}
	if t.SerialNumber == "" {
		return NewValidationError("serial_number", "serial number is required")
	}
	if t.QRCodeData == "" {
		return NewValidationError("qr_code_data", "QR code data is required")
	}
	if len(t.SerialNumber) > 50 {
		return NewValidationError("serial_number", "serial number must be 50 characters or less")
	}

	// Validate redemption data consistency
	if t.Status == TicketStatusRedeemed {
		if t.RedeemedAt == nil {
			return NewValidationError("redeemed_at", "redeemed tickets must have redemption timestamp")
		}
		if t.RedeemedBy == nil || *t.RedeemedBy == "" {
			return NewValidationError("redeemed_by", "redeemed tickets must have redeemer information")
		}
	} else {
		if t.RedeemedAt != nil {
			return NewValidationError("redeemed_at", "non-redeemed tickets cannot have redemption timestamp")
		}
		if t.RedeemedBy != nil {
			return NewValidationError("redeemed_by", "non-redeemed tickets cannot have redeemer information")
		}
	}

	return nil
}

// Redeem marks the ticket as redeemed
func (t *Ticket) Redeem(redeemedBy string) error {
	if t.Status != TicketStatusActive {
		return NewBusinessRuleError("business_rule", "only active tickets can be redeemed", nil)
	}

	now := time.Now()
	t.Status = TicketStatusRedeemed
	t.RedeemedAt = &now
	t.RedeemedBy = &redeemedBy
	t.UpdatedAt = now
	return nil
}

// Void marks the ticket as voided
func (t *Ticket) Void() error {
	if t.Status == TicketStatusRedeemed {
		return NewBusinessRuleError("business_rule", "redeemed tickets cannot be voided", nil)
	}

	t.Status = TicketStatusVoided
	t.UpdatedAt = time.Now()
	return nil
}

// Reactivate marks a voided ticket as active again
func (t *Ticket) Reactivate() error {
	if t.Status != TicketStatusVoided {
		return NewBusinessRuleError("business_rule", "only voided tickets can be reactivated", nil)
	}

	t.Status = TicketStatusActive
	t.UpdatedAt = time.Now()
	return nil
}

// IsActive checks if the ticket is active
func (t *Ticket) IsActive() bool {
	return t.Status == TicketStatusActive
}

// IsRedeemed checks if the ticket has been redeemed
func (t *Ticket) IsRedeemed() bool {
	return t.Status == TicketStatusRedeemed
}

// IsVoided checks if the ticket is voided
func (t *Ticket) IsVoided() bool {
	return t.Status == TicketStatusVoided
}

// CanBeRedeemed checks if the ticket can be redeemed
func (t *Ticket) CanBeRedeemed() bool {
	return t.Status == TicketStatusActive
}

// CanBeVoided checks if the ticket can be voided
func (t *Ticket) CanBeVoided() bool {
	return t.Status == TicketStatusActive
}

// GetRedeemedDuration returns how long ago the ticket was redeemed
func (t *Ticket) GetRedeemedDuration() *time.Duration {
	if t.RedeemedAt == nil {
		return nil
	}
	duration := time.Since(*t.RedeemedAt)
	return &duration
}

// Payment represents payment transaction tracking
type Payment struct {
	ID                    uuid.UUID     `json:"id" db:"id"`
	OrderID               uuid.UUID     `json:"order_id" db:"order_id"`
	Provider              PaymentMethod `json:"provider" db:"provider"`
	ProviderTransactionID *string       `json:"provider_transaction_id,omitempty" db:"provider_transaction_id"`
	Amount                float64       `json:"amount" db:"amount"`
	Currency              string        `json:"currency" db:"currency"`
	Status                PaymentStatus `json:"status" db:"status"`
	ProviderResponse      JSONB         `json:"provider_response" db:"provider_response"`
	WebhookReceivedAt     *time.Time    `json:"webhook_received_at,omitempty" db:"webhook_received_at"`
	CreatedAt             time.Time     `json:"created_at" db:"created_at"`
	UpdatedAt             time.Time     `json:"updated_at" db:"updated_at"`

	// Reconciliation + refund bookkeeping (migration 065). ReconciledAt/
	// ReconcileAttempts track the background stale-pending re-verify job.
	// ResolutionRequired flags a payment the provider confirmed AFTER the order
	// expired — funds captured but no ticket yet — awaiting an admin decision to
	// re-grant or refund. Refund* columns record a completed refund for audit.
	ReconciledAt       *time.Time `json:"reconciled_at,omitempty" db:"reconciled_at"`
	ReconcileAttempts  int        `json:"reconcile_attempts" db:"reconcile_attempts"`
	ResolutionRequired bool       `json:"resolution_required" db:"resolution_required"`
	ResolutionNote     *string    `json:"resolution_note,omitempty" db:"resolution_note"`
	RefundReference    *string    `json:"refund_reference,omitempty" db:"refund_reference"`
	RefundAmount       *float64   `json:"refund_amount,omitempty" db:"refund_amount"`
	RefundedAt         *time.Time `json:"refunded_at,omitempty" db:"refunded_at"`
	RefundReason       *string    `json:"refund_reason,omitempty" db:"refund_reason"`
	RefundedBy         *uuid.UUID `json:"refunded_by,omitempty" db:"refunded_by"`
}

// PaymentStatus represents the status of a payment
type PaymentStatus string

const (
	PaymentStatusPending   PaymentStatus = "pending"
	PaymentStatusCompleted PaymentStatus = "completed"
	PaymentStatusFailed    PaymentStatus = "failed"
	PaymentStatusCancelled PaymentStatus = "cancelled"
	PaymentStatusRefunded  PaymentStatus = "refunded"
)

// NewPayment creates a new payment with default values
func NewPayment(orderID uuid.UUID, provider PaymentMethod, amount float64, currency string) *Payment {
	now := time.Now().UTC()
	return &Payment{
		ID:               uuid.New(),
		OrderID:          orderID,
		Provider:         provider,
		Amount:           amount,
		Currency:         currency,
		Status:           PaymentStatusPending,
		ProviderResponse: nil, // Will be set when provider responds
		CreatedAt:        now,
		UpdatedAt:        now,
	}
}

// Validate performs business rule validation for the payment
func (p *Payment) Validate() error {
	if p.Amount < 0 {
		return NewValidationError("amount", "amount must be non-negative")
	}
	if p.Currency == "" {
		return NewValidationError("currency", "currency is required")
	}
	if p.Provider != PaymentMethodMoMo && p.Provider != PaymentMethodPaystack {
		return NewValidationError("provider", "invalid payment provider")
	}
	return nil
}

// SetProviderTransactionID sets the provider transaction ID
func (p *Payment) SetProviderTransactionID(transactionID string) {
	p.ProviderTransactionID = &transactionID
	p.UpdatedAt = time.Now()
}

// MarkCompleted marks the payment as completed
func (p *Payment) MarkCompleted() error {
	if p.Status != PaymentStatusPending {
		return NewBusinessRuleError("business_rule", "only pending payments can be marked as completed", nil)
	}
	p.Status = PaymentStatusCompleted
	p.UpdatedAt = time.Now()
	return nil
}

// MarkFailed marks the payment as failed
func (p *Payment) MarkFailed() error {
	if p.Status != PaymentStatusPending {
		return NewBusinessRuleError("business_rule", "only pending payments can be marked as failed", nil)
	}
	p.Status = PaymentStatusFailed
	p.UpdatedAt = time.Now()
	return nil
}

// Cancel cancels the payment
func (p *Payment) Cancel() error {
	if p.Status == PaymentStatusCompleted {
		return NewBusinessRuleError("business_rule", "completed payments cannot be cancelled", nil)
	}
	if p.Status == PaymentStatusRefunded {
		return NewBusinessRuleError("business_rule", "refunded payments cannot be cancelled", nil)
	}
	p.Status = PaymentStatusCancelled
	p.UpdatedAt = time.Now()
	return nil
}

// Refund marks the payment as refunded
func (p *Payment) Refund() error {
	if p.Status != PaymentStatusCompleted {
		return NewBusinessRuleError("business_rule", "only completed payments can be refunded", nil)
	}
	p.Status = PaymentStatusRefunded
	p.UpdatedAt = time.Now()
	return nil
}

// RefundResolvedPending refunds a payment that is parked for admin resolution
// (provider confirmed the charge but the order had expired, so it was never
// completed into tickets). Such a payment is still `pending` in our ledger even
// though funds were captured, so the normal Refund() (which requires completed)
// does not apply. Guarded to the parked state to prevent misuse.
func (p *Payment) RefundResolvedPending() error {
	if !p.CanResolveVerifiedCapture() {
		return NewBusinessRuleError("business_rule", "only a verified payment awaiting resolution can be refunded this way", nil)
	}
	p.Status = PaymentStatusRefunded
	p.UpdatedAt = time.Now()
	return nil
}

// SetRefundDetails records refund audit metadata. Call after Refund().
func (p *Payment) SetRefundDetails(reference string, amount float64, reason string, by *uuid.UUID) {
	now := time.Now().UTC()
	p.RefundReference = &reference
	p.RefundAmount = &amount
	p.RefundReason = &reason
	p.RefundedBy = by
	p.RefundedAt = &now
	p.UpdatedAt = now
}

// ParkVerifiedCapture protects externally verified money when a previous
// negative webhook marked this payment failed/cancelled, or its Order is no
// longer automatically payable. Only an authorized resolution workflow can
// turn verified custody into a Ticket or refunded money.
func (p *Payment) ParkVerifiedCapture(note string) error {
	switch p.Status {
	case PaymentStatusPending, PaymentStatusFailed, PaymentStatusCancelled:
		p.MarkResolutionRequired(note)
		return nil
	default:
		return NewBusinessRuleError("resolution_not_allowed", "settled payment cannot enter the financial resolution queue from its current status", nil)
	}
}

// CanResolveVerifiedCapture requires durable custody and a non-final provider
// status. A refunded or completed payment can never be re-granted this way.
func (p *Payment) CanResolveVerifiedCapture() bool {
	if p == nil || !p.ResolutionRequired {
		return false
	}
	switch p.Status {
	case PaymentStatusPending, PaymentStatusFailed, PaymentStatusCancelled:
		return true
	default:
		return false
	}
}

// CompleteVerifiedResolution is intentionally separate from MarkCompleted:
// an earlier negative provider status may have been revised after real
// settlement. It is permitted only after durable settlement custody was
// established and Admin explicitly re-claimed physical ticket inventory.
func (p *Payment) CompleteVerifiedResolution() error {
	if !p.CanResolveVerifiedCapture() {
		return NewBusinessRuleError("resolution_not_allowed", "payment does not have verified settlement eligible for resolution", nil)
	}
	p.Status = PaymentStatusCompleted
	p.UpdatedAt = time.Now().UTC()
	return nil
}

// MarkResolutionRequired records verified settlement custody. It does not
// change the underlying provider payment status; this is intentional so the
// original failure/reversal evidence remains visible until manual resolution.
func (p *Payment) MarkResolutionRequired(note string) {
	now := time.Now().UTC()
	p.ResolutionRequired = true
	p.ResolutionNote = &note
	p.ReconciledAt = &now
	p.UpdatedAt = now
}

// ClearResolution clears the admin-resolution flag once a decision is applied.
func (p *Payment) ClearResolution() {
	p.ResolutionRequired = false
	p.UpdatedAt = time.Now().UTC()
}

// RecordReconcileAttempt stamps a reconciliation pass that left the payment
// pending (provider still processing), so the worker can back off on age.
func (p *Payment) RecordReconcileAttempt() {
	now := time.Now().UTC()
	p.ReconcileAttempts++
	p.ReconciledAt = &now
	p.UpdatedAt = now
}

// UpdateProviderResponse updates the provider response data
func (p *Payment) UpdateProviderResponse(response map[string]interface{}) {
	if p.ProviderResponse == nil {
		p.ProviderResponse = make(map[string]interface{})
	}
	for key, value := range response {
		p.ProviderResponse[key] = value
	}
	p.UpdatedAt = time.Now()
}

// MarkWebhookReceived marks when the webhook was received
func (p *Payment) MarkWebhookReceived() {
	now := time.Now()
	p.WebhookReceivedAt = &now
	p.UpdatedAt = now
}

// IsCompleted checks if the payment is completed
func (p *Payment) IsCompleted() bool {
	return p.Status == PaymentStatusCompleted
}

// IsPending checks if the payment is pending
func (p *Payment) IsPending() bool {
	return p.Status == PaymentStatusPending
}

// IsFailed checks if the payment failed
func (p *Payment) IsFailed() bool {
	return p.Status == PaymentStatusFailed
}

// CanBeRefunded checks if the payment can be refunded
func (p *Payment) CanBeRefunded() bool {
	return p.Status == PaymentStatusCompleted
}
