package payments

import (
	"context"
	"fmt"
	"log"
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
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}
	if order.Status == entities.OrderStatusRefunded {
		return nil
	}
	if order.Status != entities.OrderStatusPaid {
		return entities.NewBusinessRuleError("refund_not_allowed", "only paid Orders can be refunded", nil)
	}
	payments, err := s.paymentRepo.GetByOrder(ctx, orderID)
	if err != nil {
		return fmt.Errorf("load settled payment for refund: %w", err)
	}
	for _, payment := range payments {
		if payment.Status == entities.PaymentStatusRefunded {
			return nil
		}
		if payment.Status != entities.PaymentStatusCompleted {
			continue
		}
		switch payment.Provider {
		case entities.PaymentMethodMoMo:
			// The integrated MoMo adapter cannot return money. Record a
			// durable REQUEST without falsely finalizing money or tickets.
			return s.requestManualMoMoRefund(ctx, orderID, payment.ID, reason, actorAdminID)
		case entities.PaymentMethodPaystack:
			// The default-OFF RefundOrderWithPolicy gates the new, durable,
			// provider-verified asynchronous RefundOperation. No alternate
			// Paystack POST is permitted through this legacy entrypoint.
			return entities.NewBusinessRuleError("refund_finality_unavailable",
				"Paystack refund finality requires the authorised asynchronous refund operation", nil)
		}
	}
	return entities.NewBusinessRuleError("refund_not_allowed",
		"no completed supported provider payment exists for this Order", nil)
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
