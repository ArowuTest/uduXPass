package payments

import (
	"context"
	"fmt"
	"log"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// ResolveAction is the admin's decision for a paid-after-expiry payment.
type ResolveAction string

const (
	ResolveActionRegrant ResolveAction = "regrant"
	ResolveActionRefund  ResolveAction = "refund"
)

// ListResolutionRequired returns payments the provider confirmed after the order
// expired, awaiting an admin decision.
func (s *PaymentService) ListResolutionRequired(ctx context.Context, limit, offset int) ([]*entities.Payment, error) {
	return s.paymentRepo.ListResolutionRequired(ctx, limit, offset)
}

// ResolveExpiredPayment applies an admin's decision to a paid-after-expiry
// payment (one parked with resolution_required=true):
//
//   - regrant: re-claim capacity for the order's lines (atomic, respects the
//     tier quota so it can never oversell), then complete the order, mint tickets
//     and queue the ticket email. Fails if capacity is no longer available — the
//     admin should refund instead.
//   - refund:  issue a provider refund (or flag a manual MoMo payout) and mark
//     the parked payment refunded. No tickets exist to void; inventory was already
//     released at expiry, so nothing to return.
//
// The whole thing runs in one transaction with FOR UPDATE locks. Idempotent: a
// payment no longer awaiting resolution is rejected with a clear error.
func (s *PaymentService) ResolveExpiredPayment(ctx context.Context, paymentID uuid.UUID, action ResolveAction, reason string, adminID *uuid.UUID) error {
	if action != ResolveActionRegrant && action != ResolveActionRefund {
		return entities.NewValidationError("action", "action must be 'regrant' or 'refund'")
	}

	// The provider refund (regrant does not call the provider) is a network call —
	// do it before opening the DB transaction so we never hold locks across I/O.
	var refundRef string
	var manual bool
	if action == ResolveActionRefund {
		locked, err := s.paymentRepo.GetByID(ctx, paymentID)
		if err != nil {
			return entities.NewNotFoundError("payment", "payment not found")
		}
		if !locked.ResolutionRequired || locked.Status != entities.PaymentStatusPending {
			return entities.NewBusinessRuleError("not_resolvable", "payment is not awaiting resolution", nil)
		}
		refundRef, manual, err = s.issueProviderRefund(ctx, locked, reason)
		if err != nil {
			return err
		}
	}

	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin resolution transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return entities.NewNotFoundError("payment", "payment not found")
	}
	if !payment.ResolutionRequired || payment.Status != entities.PaymentStatusPending {
		return entities.NewBusinessRuleError("not_resolvable", "payment is not awaiting resolution", nil)
	}
	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), payment.OrderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}

	if action == ResolveActionRefund {
		if err := payment.RefundResolvedPending(); err != nil {
			return err
		}
		note := reason
		if manual {
			note = "MANUAL MoMo payout required. " + reason
		}
		payment.SetRefundDetails(refundRef, payment.Amount, note, adminID)
		payment.ClearResolution()
		if err := tx.Payments().Update(tx.Context(), payment); err != nil {
			return fmt.Errorf("failed to persist refunded parked payment: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("failed to commit resolution refund: %w", err)
		}
		log.Printf("[resolve] payment %s (order %s) refunded by admin %v manual=%v", payment.ID, order.ID, adminID, manual)
		return nil
	}

	// Regrant: re-claim capacity for every line before minting anything. The
	// atomic claim increments held_count only if (quota - sold - held) >= qty, so
	// it can never oversell. If any line lacks capacity the whole tx rolls back.
	lines, err := tx.OrderLines().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("failed to load order lines: %w", err)
	}
	if len(lines) == 0 {
		return entities.NewBusinessRuleError("regrant_failed", "order has no lines to re-grant", nil)
	}
	for _, line := range lines {
		if line.Quantity <= 0 {
			continue
		}
		if err := tx.TicketTiers().AtomicClaimCapacity(tx.Context(), line.TicketTierID, line.Quantity); err != nil {
			// ErrInsufficientTickets or DB error — abort; admin should refund.
			return entities.NewBusinessRuleError("insufficient_capacity",
				"not enough capacity remains to re-grant this order; refund instead", nil)
		}
	}
	// generateTickets increments sold per line, so release the held_count we just
	// claimed (it only served as the atomic capacity gate). Net effect: sold += qty.
	for _, line := range lines {
		if line.Quantity <= 0 {
			continue
		}
		if err := tx.TicketTiers().ReleaseCapacity(tx.Context(), line.TicketTierID, line.Quantity); err != nil {
			return fmt.Errorf("failed to settle claimed capacity for tier %s: %w", line.TicketTierID, err)
		}
	}

	if err := payment.MarkCompleted(); err != nil {
		return err
	}
	payment.ClearResolution()
	if err := tx.Payments().Update(tx.Context(), payment); err != nil {
		return fmt.Errorf("failed to persist completed payment: %w", err)
	}
	order.MarkPaid()
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return fmt.Errorf("failed to persist paid order: %w", err)
	}

	existing, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("failed to check existing tickets: %w", err)
	}
	if len(existing) == 0 {
		if err := s.generateTickets(tx.Context(), tx, order); err != nil {
			return fmt.Errorf("failed to generate tickets on re-grant: %w", err)
		}
		job := entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)
		if err := tx.DeliveryJobs().Create(tx.Context(), job); err != nil {
			return fmt.Errorf("failed to enqueue ticket email: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit re-grant: %w", err)
	}
	log.Printf("[resolve] payment %s (order %s) re-granted by admin %v", payment.ID, order.ID, adminID)
	return nil
}
