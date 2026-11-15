package payments

import (
	"context"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// RefundOrder refunds a paid order end-to-end. A Paystack provider refund
// precedes the local refund-finality transaction, which voids Tickets and
// returns only never-redeemed physical inventory. MoMo has no integrated
// refund transfer: it instead records an immutable manual payout *request*
// while retaining paid Order/Payment and valid Ticket status; no money return
// is claimed until independently evidenced payout finality exists.
//
// Ordering matters for money safety (see the pre-launch review): the provider
// refund is a NETWORK call and is issued BEFORE opening the DB transaction, so
// we never hold row locks or a pooled connection across provider I/O, and a DB
// failure while finalizing can never roll back a refund that already moved money.
// It is idempotent at two levels: (1) a fast pre-check skips an already-refunded
// order/payment before calling the provider, and (2) issueProviderRefund treats a
// provider "already refunded / reversed" response as success, so a retry after a
// crash between the provider call and the commit does not double-refund.
//
// actorAdminID is the admin performing the refund (nil for an automated refund).
func (s *PaymentService) RefundOrder(ctx context.Context, orderID uuid.UUID, reason string, actorAdminID *uuid.UUID) error {
	// ── Phase 1: validate (no locks, no network) ────────────────────────────
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}
	if order.Status == entities.OrderStatusRefunded {
		return nil // idempotent no-op
	}
	if order.Status != entities.OrderStatusPaid {
		return entities.NewBusinessRuleError("refund_not_allowed", "only paid orders can be refunded", nil)
	}
	orderPayments, err := s.paymentRepo.GetByOrder(ctx, orderID)
	if err != nil {
		return fmt.Errorf("failed to load payments for order: %w", err)
	}
	var completed *entities.Payment
	for _, p := range orderPayments {
		if p.Status == entities.PaymentStatusCompleted {
			completed = p
			break
		}
		if p.Status == entities.PaymentStatusRefunded {
			return nil // already refunded — idempotent no-op
		}
	}
	if completed == nil {
		return entities.NewBusinessRuleError("refund_not_allowed", "no completed payment exists for this order", nil)
	}
	if completed.Provider == entities.PaymentMethodMoMo {
		return s.requestManualMoMoRefund(ctx, orderID, completed.ID, reason, actorAdminID)
	}
	if completed.Provider == entities.PaymentMethodPaystack {
		// Paystack's refund-creation API returns pending/processing status.
		// The legacy RefundOrder method falsely treats an accepted request
		// as money returned and immediately voids Tickets. Fail closed until
		// the durable refund-operation saga verifies provider status=processed.
		return entities.NewBusinessRuleError("refund_finality_unavailable",
			"Paystack refunds are temporarily unavailable: the provider-verified asynchronous refund lifecycle has not passed release acceptance", nil)
	}

	// ── Phase 2: provider refund OUTSIDE any transaction (network I/O) ───────
	refundRef, manual, err := s.issueProviderRefund(ctx, completed, reason)
	if err != nil {
		return err
	}
	if manual {
		return entities.NewBusinessRuleError("refund_not_settled",
			"provider cannot return funds automatically; no refund status transition is permitted", nil)
	}

	// ── Phase 3: finalize local state atomically (locks, no network) ─────────
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("failed to begin refund transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err = tx.Orders().GetByIDForUpdate(tx.Context(), orderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}
	if order.Status == entities.OrderStatusRefunded {
		return tx.Commit() // a concurrent refund already finalized
	}

	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), completed.ID)
	if err != nil {
		return entities.NewNotFoundError("payment", "payment not found")
	}
	if payment.Status != entities.PaymentStatusRefunded {
		if err := payment.Refund(); err != nil {
			return err
		}
		payment.SetRefundDetails(refundRef, payment.Amount, reason, actorAdminID)
		payment.ClearResolution()
		if err := tx.Payments().Update(tx.Context(), payment); err != nil {
			return fmt.Errorf("failed to persist refunded payment: %w", err)
		}
	}

	if err := order.Refund(); err != nil {
		return err
	}
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return fmt.Errorf("failed to persist refunded order: %w", err)
	}

	// Void every ticket so it can never be scanned (scanner rejects 'voided'),
	// and tally how many were still ACTIVE per order line — only those return
	// capacity. A redeemed (already-scanned) seat was physically consumed, so
	// returning it would let the seat be resold for an event the holder attended.
	tickets, err := tx.Tickets().GetByOrderForUpdate(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("failed to load tickets for void: %w", err)
	}
	activeByLine := make(map[uuid.UUID]int)
	activeSeatIDs := make([]uuid.UUID, 0)
	for _, t := range tickets {
		if t.Status == entities.TicketStatusActive {
			activeByLine[t.OrderLineID]++
			if t.SeatID != nil {
				activeSeatIDs = append(activeSeatIDs, *t.SeatID)
			}
		}
		if t.Status == entities.TicketStatusVoided {
			continue
		}
		if err := tx.Tickets().MarkVoided(tx.Context(), t.ID); err != nil {
			return fmt.Errorf("failed to void ticket %s: %w", t.ID, err)
		}
	}

	lines, err := tx.OrderLines().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("failed to load order lines for capacity return: %w", err)
	}
	for _, line := range lines {
		qty := activeByLine[line.ID]
		if qty <= 0 {
			continue
		}
		if err := tx.TicketTiers().DecrementSold(tx.Context(), line.TicketTierID, qty); err != nil {
			return fmt.Errorf("failed to return capacity for tier %s: %w", line.TicketTierID, err)
		}
	}

	// Inventory counters and concrete assigned seats must agree. Only seats
	// attached to previously ACTIVE (unredeemed) Tickets may be returned.
	// Redeemed physical seats are never reopened for sale.
	if err := tx.Seats().ReleaseByIDsForOrder(tx.Context(), order.ID, activeSeatIDs); err != nil {
		return fmt.Errorf("failed to release refundable assigned seats: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit refund: %w", err)
	}

	log.Printf("[refund] provider-confirmed refund order=%s provider=%s ref=%s admin=%v",
		order.ID, completed.Provider, refundRef, actorAdminID)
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
			// Paystack rejects a second full refund of the same transaction. If a
			// prior attempt already refunded (e.g. a crash between the provider call
			// and our commit), treat that rejection as an idempotent success so the
			// retry finalizes local state instead of erroring — and never
			// double-refunds. Any other error is a genuine failure.
			if isAlreadyRefundedErr(refErr) {
				log.Printf("[refund] paystack reports transaction %s already refunded — treating as idempotent success", providerRef)
				return "ALREADY_REFUNDED", false, nil
			}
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

// isAlreadyRefundedErr reports whether a provider refund error indicates the
// transaction was already (fully) refunded/reversed, which we treat as an
// idempotent success rather than a failure. Paystack surfaces these as a
// rejected refund with a message like "Transaction has been fully reversed" or
// "Duplicate refund".
func isAlreadyRefundedErr(err error) bool {
	if err == nil {
		return false
	}
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "reversed") ||
		strings.Contains(m, "already refunded") ||
		strings.Contains(m, "already been refunded") ||
		strings.Contains(m, "duplicate refund") ||
		strings.Contains(m, "fully refunded")
}

// requestManualMoMoRefund durably records a request for external payout. No
// funds have moved; neither the Order/Payment status nor any Ticket/seat
// authority changes here. A later verified payout integration and independent
// financial acceptance must complete this process.
func (s *PaymentService) requestManualMoMoRefund(
	ctx context.Context, orderID, paymentID uuid.UUID,
	reason string, actorAdminID *uuid.UUID,
) error {
	if actorAdminID == nil || *actorAdminID == uuid.Nil {
		return entities.NewValidationError("admin_id", "authorised Admin is required for manual refund request")
	}
	if len(strings.TrimSpace(reason)) < 5 || len(reason) > 500 {
		return entities.NewValidationError("reason", "provide a meaningful refund reason")
	}

	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin MoMo manual refund custody transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), orderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}
	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return entities.NewNotFoundError("payment", "payment not found")
	}
	if payment.Provider != entities.PaymentMethodMoMo ||
		payment.OrderID != orderID ||
		order.Status != entities.OrderStatusPaid ||
		payment.Status != entities.PaymentStatusCompleted {
		return entities.NewBusinessRuleError("refund_not_allowed",
			"payment or order no longer eligible for a manual refund request", nil)
	}
	if payment.ResolutionRequired {
		return entities.NewBusinessRuleError("manual_payout_pending",
			"MoMo payout or another financial resolution is already awaiting review; no refund has been confirmed", nil)
	}

	request, err := entities.NewManualPayoutRequest(payment, *actorAdminID, reason)
	if err != nil {
		return err
	}
	claimed, err := tx.Payments().ClaimManualPayoutRequest(tx.Context(), request)
	if err != nil {
		return fmt.Errorf("persist manual MoMo payout request: %w", err)
	}
	if !claimed {
		return entities.NewBusinessRuleError("manual_payout_pending",
			"an earlier manual MoMo payout request already exists; no refund has been confirmed", nil)
	}
	payment.MarkResolutionRequired("MANUAL_MOMO_PAYOUT_REQUIRED: external payout has not been verified; request " + request.ID.String())
	payment.UpdateProviderResponse(map[string]interface{}{
		"manual_payout_request_id":   request.ID.String(),
		"manual_payout_requested_by": actorAdminID.String(),
		"manual_payout_requested_at": request.RequestedAt.Format(time.RFC3339Nano),
	})
	if err := tx.Payments().Update(tx.Context(), payment); err != nil {
		return fmt.Errorf("persist manual MoMo payout financial custody: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit manual MoMo payout request: %w", err)
	}
	log.Printf("[refund] manual MoMo payout requested payment=%s order=%s request=%s; payout NOT confirmed",
		payment.ID, order.ID, request.ID)
	return entities.NewBusinessRuleError("manual_payout_pending",
		"Manual MoMo refund request recorded. Funds have not been returned; the Order and Tickets remain valid pending verified payout.", nil)
}
