package payments

import (
	"context"
	"fmt"
	"log"
	"math"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// RefundOrder refunds a paid order end-to-end: it issues a provider refund
// (Paystack) or records a manual-payout intent (MoMo has no self-serve refund
// API), transitions the payment and order to refunded, voids every ticket so it
// can never be scanned, and returns the sold capacity to the sellable pool so the
// seats can be resold.
//
// The whole operation runs in one transaction with FOR UPDATE locks on the
// payment and order. It is idempotent: an already-refunded order is a no-op.
//
// actorAdminID is the admin performing the refund (nil for an automated refund).
func (s *PaymentService) RefundOrder(ctx context.Context, orderID uuid.UUID, reason string, actorAdminID *uuid.UUID) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin refund transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), orderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}

	// Idempotent: already refunded → nothing to do.
	if order.Status == entities.OrderStatusRefunded {
		return tx.Commit()
	}
	if order.Status != entities.OrderStatusPaid {
		return entities.NewBusinessRuleError("refund_not_allowed", "only paid orders can be refunded", nil)
	}

	// Find the completed payment backing this order.
	orderPayments, err := tx.Payments().GetByOrder(tx.Context(), orderID)
	if err != nil {
		return fmt.Errorf("failed to load payments for order: %w", err)
	}
	var completed *entities.Payment
	for _, p := range orderPayments {
		if p.Status == entities.PaymentStatusCompleted {
			completed = p
			break
		}
	}
	if completed == nil {
		return entities.NewBusinessRuleError("refund_not_allowed", "no completed payment exists for this order", nil)
	}

	// Re-lock the payment row for the update.
	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), completed.ID)
	if err != nil {
		return entities.NewNotFoundError("payment", "payment not found")
	}
	if payment.Status == entities.PaymentStatusRefunded {
		return tx.Commit()
	}

	// Issue the provider refund (or record a manual intent for MoMo). Do not
	// mutate local state if the provider refused — the caller sees the error.
	refundRef, manual, err := s.issueProviderRefund(ctx, payment, reason)
	if err != nil {
		return err
	}

	// Transition payment → refunded with audit details.
	if err := payment.Refund(); err != nil {
		return err
	}
	note := reason
	if manual {
		note = "MANUAL MoMo payout required. " + reason
	}
	payment.SetRefundDetails(refundRef, payment.Amount, note, actorAdminID)
	payment.ClearResolution()
	if err := tx.Payments().Update(tx.Context(), payment); err != nil {
		return fmt.Errorf("failed to persist refunded payment: %w", err)
	}

	// Transition order → refunded.
	if err := order.Refund(); err != nil {
		return err
	}
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return fmt.Errorf("failed to persist refunded order: %w", err)
	}

	// Void every ticket so it can never be scanned (scanner rejects 'voided').
	tickets, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("failed to load tickets for void: %w", err)
	}
	for _, t := range tickets {
		if t.Status == entities.TicketStatusVoided {
			continue
		}
		if err := tx.Tickets().MarkVoided(tx.Context(), t.ID); err != nil {
			return fmt.Errorf("failed to void ticket %s: %w", t.ID, err)
		}
	}

	// Return capacity to the sellable pool (exact inverse of the IncrementSold at
	// completion, per order line) so refunded seats can be resold.
	lines, err := tx.OrderLines().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("failed to load order lines for capacity return: %w", err)
	}
	for _, line := range lines {
		if line.Quantity <= 0 {
			continue
		}
		if err := tx.TicketTiers().DecrementSold(tx.Context(), line.TicketTierID, line.Quantity); err != nil {
			return fmt.Errorf("failed to return capacity for tier %s: %w", line.TicketTierID, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit refund: %w", err)
	}

	if manual {
		log.Printf("[refund] order %s refunded in-system (MoMo manual payout pending) by %v", order.ID, actorAdminID)
	} else {
		log.Printf("[refund] order %s refunded via %s ref=%s by %v", order.ID, payment.Provider, refundRef, actorAdminID)
	}
	return nil
}

// issueProviderRefund performs the provider-side refund for a payment. Returns
// the provider refund reference and whether the refund must be settled manually
// (MTN MoMo has no self-serve refund API). A non-nil error means the provider
// refused — callers must not mutate local state in that case.
func (s *PaymentService) issueProviderRefund(ctx context.Context, payment *entities.Payment, reason string) (refundRef string, manual bool, err error) {
	switch payment.Provider {
	case entities.PaymentMethodPaystack:
		providerRef := ""
		if payment.ProviderTransactionID != nil {
			providerRef = *payment.ProviderTransactionID
		}
		if providerRef == "" {
			return "", false, entities.NewBusinessRuleError("refund_failed", "payment has no provider reference to refund", nil)
		}
		amountKobo := int(math.Round(payment.Amount * 100))
		ref, refErr := s.paystackProvider.Refund(ctx, providerRef, amountKobo)
		if refErr != nil {
			return "", false, fmt.Errorf("paystack refund failed: %w", refErr)
		}
		return ref, false, nil
	case entities.PaymentMethodMoMo:
		log.Printf("CRITICAL: MoMo refund requires MANUAL payout — payment=%s amount=%.2f %s reason=%q",
			payment.ID, payment.Amount, payment.Currency, reason)
		return "MANUAL", true, nil
	default:
		return "", false, entities.NewValidationError("provider", "unsupported provider for refund")
	}
}
