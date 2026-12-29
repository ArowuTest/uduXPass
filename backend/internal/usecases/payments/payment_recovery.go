package payments

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// PaymentRecovery is deliberately a narrow buyer-facing projection. Provider
// responses, access codes, internal notes and payer data never leave this API.
type PaymentRecovery struct {
	PaymentID          uuid.UUID              `json:"payment_id"`
	Provider           entities.PaymentMethod `json:"provider"`
	Status             entities.PaymentStatus `json:"status"`
	ResolutionRequired bool                   `json:"resolution_required"`
	Overdue            bool                   `json:"overdue"`
}

// UnresolvedPaymentsForBuyer returns every unresolved financial obligation for
// the owned order, including previously negative payments with captured funds.
func (s *PaymentService) UnresolvedPaymentsForBuyer(ctx context.Context, orderID, buyerID uuid.UUID) ([]PaymentRecovery, error) {
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if order == nil || order.UserID == nil || *order.UserID != buyerID {
		return nil, entities.NewNotFoundError("order", "order not found")
	}
	rows, err := s.paymentRepo.GetByOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	result := make([]PaymentRecovery, 0)
	for _, p := range rows {
		if p.Status != entities.PaymentStatusPending && !p.ResolutionRequired {
			continue
		}
		overdue, _ := p.ProviderResponse["reconciliation_overdue"].(bool)
		result = append(result, PaymentRecovery{PaymentID: p.ID, Provider: p.Provider, Status: p.Status, ResolutionRequired: p.ResolutionRequired, Overdue: overdue})
	}
	return result, nil
}

// OverduePayment is the finance investigation projection. It deliberately
// excludes provider response bodies, checkout URLs and payer information.
type OverduePayment struct {
	ID                uuid.UUID              `json:"id"`
	OrderID           uuid.UUID              `json:"order_id"`
	Provider          entities.PaymentMethod `json:"provider"`
	ProviderReference *string                `json:"provider_reference,omitempty"`
	Amount            float64                `json:"amount"`
	Currency          string                 `json:"currency"`
	CreatedAt         time.Time              `json:"created_at"`
	ReconciledAt      *time.Time             `json:"reconciled_at,omitempty"`
	ReconcileAttempts int                    `json:"reconcile_attempts"`
}

func (s *PaymentService) ListOverduePending(ctx context.Context, cutoff time.Time, limit, offset int) ([]OverduePayment, error) {
	rows, err := s.paymentRepo.ListOverduePending(ctx, cutoff, limit, offset)
	if err != nil {
		return nil, err
	}
	result := make([]OverduePayment, 0, len(rows))
	for _, p := range rows {
		result = append(result, OverduePayment{ID: p.ID, OrderID: p.OrderID, Provider: p.Provider, ProviderReference: p.ProviderTransactionID, Amount: p.Amount, Currency: p.Currency, CreatedAt: p.CreatedAt, ReconciledAt: p.ReconciledAt, ReconcileAttempts: p.ReconcileAttempts})
	}
	return result, nil
}
