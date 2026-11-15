package payments

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// ResolveAction is the authorised Admin decision for verified captured funds
// that cannot be fulfilled automatically, including late provider success after
// a previously failed/cancelled payment or an expired Order.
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

// ResolveExpiredPayment retains its original entrypoint while handling all
// independently verified captured-funds exceptions. An authorised Admin may
// re-grant only when current Order and venue inventory permit it. The service
// converts existing holds or atomically claims new capacity, then commits
// Payment, Order, signed Tickets and delivery job in one existing UnitOfWork.
//
// Paystack refunds are requested outside DB locks and local custody is
// finalized transactionally. MoMo manual payout does NOT move money: the case
// remains pending in the Admin resolution queue until actual payout evidence
// can be verified separately. External provider/DB crash boundaries and
// human maker/checker governance remain release gates.
func (s *PaymentService) ResolveExpiredPayment(ctx context.Context, paymentID uuid.UUID, action ResolveAction, reason string, adminID *uuid.UUID) error {
	if action != ResolveActionRegrant && action != ResolveActionRefund {
		return entities.NewValidationError("action", "action must be regrant or refund")
	}
	if adminID == nil || *adminID == uuid.Nil {
		return entities.NewValidationError("admin_id", "authorised Admin identity is required for captured-funds resolution")
	}
	if len(reason) > 500 {
		return entities.NewValidationError("reason", "resolution reason is too long")
	}

	// Provider I/O must not hold a PostgreSQL transaction open. Only the
	// already-parked financial custody can enter this workflow.
	var refundRef string
	var manual bool
	if action == ResolveActionRefund {
		candidate, err := s.paymentRepo.GetByID(ctx, paymentID)
		if err != nil {
			return entities.NewNotFoundError("payment", "payment not found")
		}
		if !candidate.CanResolveVerifiedCapture() {
			return entities.NewBusinessRuleError("not_resolvable", "payment has no verified captured funds requiring resolution", nil)
		}
		if candidate.Provider == entities.PaymentMethodPaystack {
			// An accepted refund is NOT proof of returned funds. The legacy
			// synchronous path cannot establish Paystack processed finality.
			return entities.NewBusinessRuleError("refund_finality_unavailable",
				"Paystack refunds require provider-verified asynchronous finality; this legacy action is blocked", nil)
		}
		refundRef, manual, err = s.issueProviderRefund(ctx, candidate, reason)
		if err != nil {
			return err
		}
	}

	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin captured-funds resolution: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return entities.NewNotFoundError("payment", "payment not found")
	}
	if !payment.CanResolveVerifiedCapture() {
		return entities.NewBusinessRuleError("not_resolvable", "payment is not awaiting an authorised financial resolution", nil)
	}
	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), payment.OrderID)
	if err != nil {
		return entities.NewNotFoundError("order", "order not found")
	}

	if action == ResolveActionRefund {
		if manual {
			// The existing MoMo adapter cannot transfer refund funds.
			// Persist one append-only request, not a fictitious refunded
			// payment. Original Order and Ticket authority remains intact.
			request, err := entities.NewManualPayoutRequest(payment, *adminID, reason)
			if err != nil {
				return err
			}
			claimed, err := tx.Payments().ClaimManualPayoutRequest(tx.Context(), request)
			if err != nil {
				return fmt.Errorf("record immutable MoMo payout request: %w", err)
			}
			if !claimed {
				return entities.NewBusinessRuleError("manual_payout_pending",
					"Manual payout request already recorded; returned funds have not been verified", nil)
			}
			payment.MarkResolutionRequired("MANUAL_MOMO_PAYOUT_REQUIRED: payout not verified; request " + request.ID.String())
			payment.UpdateProviderResponse(map[string]interface{}{
				"manual_payout_request_id":   request.ID.String(),
				"manual_payout_requested_by": adminID.String(),
				"manual_payout_requested_at": request.RequestedAt.Format(time.RFC3339Nano),
			})
			if err := tx.Payments().Update(tx.Context(), payment); err != nil {
				return fmt.Errorf("persist manual payout financial custody: %w", err)
			}
			if err := tx.Commit(); err != nil {
				return fmt.Errorf("commit manual payout request: %w", err)
			}
			return entities.NewBusinessRuleError("manual_payout_pending",
				"Manual MoMo payout requested, not completed. Finance must verify external payout before final refund settlement.", nil)
		}
		if err := payment.RefundResolvedPending(); err != nil {
			return err
		}
		payment.SetRefundDetails(refundRef, payment.Amount, reason, adminID)
		payment.ClearResolution()
		if err := tx.Payments().Update(tx.Context(), payment); err != nil {
			return fmt.Errorf("persist provider refund custody: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit provider refund resolution: %w", err)
		}
		log.Printf("[resolve] refunded captured funds payment=%s order=%s admin=%s", payment.ID, order.ID, *adminID)
		return nil
	}

	// A cancelled Order represents customer withdrawal; a paid/refunded Order
	// may belong to a distinct successful settlement. Neither may be silently
	// re-granted. An Admin can only re-grant original PENDING/EXPIRED Orders.
	if order.Status != entities.OrderStatusPending && order.Status != entities.OrderStatusExpired {
		return entities.NewBusinessRuleError("regrant_not_allowed",
			"order is not eligible for re-grant; investigate captured funds and refund instead", nil)
	}
	existing, err := tx.Tickets().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("check existing tickets before re-grant: %w", err)
	}
	if len(existing) != 0 {
		return entities.NewBusinessRuleError("regrant_not_allowed",
			"existing ticket rows require manual investigation; duplicate issuance is prohibited", nil)
	}
	lines, err := tx.OrderLines().GetByOrder(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("load lines for re-grant: %w", err)
	}
	if len(lines) == 0 {
		return entities.NewBusinessRuleError("regrant_not_allowed", "order has no valid ticket lines", nil)
	}
	holds, err := tx.InventoryHolds().GetByOrderID(tx.Context(), order.ID)
	if err != nil {
		return fmt.Errorf("load existing inventory holds before re-grant: %w", err)
	}

	// All inventory mutations acquire tier rows in ascending UUID order,
	// identical to normal checkout. A multi-tier re-grant cannot deadlock
	// another checkout due to opposite lock acquisition.
	sort.Slice(lines, func(i, j int) bool {
		return bytes.Compare(lines[i].TicketTierID[:], lines[j].TicketTierID[:]) < 0
	})
	active := make(map[uuid.UUID][]*entities.InventoryHold)
	for _, hold := range holds {
		if hold.Status == entities.InventoryHoldStatusActive {
			active[hold.TicketTierID] = append(active[hold.TicketTierID], hold)
		}
	}
	for _, line := range lines {
		if line.Quantity <= 0 {
			return entities.NewBusinessRuleError("regrant_not_allowed", "order contains invalid ticket quantity", nil)
		}
		held := 0
		for _, hold := range active[line.TicketTierID] {
			held += hold.Quantity
		}
		if held != 0 && held != line.Quantity {
			return entities.NewBusinessRuleError("regrant_not_allowed",
				"partial original hold requires financial review before re-grant", nil)
		}
		if held == 0 {
			if err := tx.TicketTiers().AtomicClaimCapacity(tx.Context(), line.TicketTierID, line.Quantity); err != nil {
				return entities.NewBusinessRuleError("insufficient_capacity",
					"not enough event capacity remains to re-grant; refund instead", nil)
			}
		}
		// A single atomic held->sold operation keeps Event committed inventory
		// constant when an old hold exists; for a newly claimed hold it adds
		// exactly the newly granted quantity and never double counts a seat.
		if err := tx.TicketTiers().ConvertHeldToSold(tx.Context(), line.TicketTierID, line.Quantity); err != nil {
			return fmt.Errorf("settle capacity during verified re-grant: %w", err)
		}
		for _, hold := range active[line.TicketTierID] {
			hold.Status = entities.InventoryHoldStatusConfirmed
			if err := tx.InventoryHolds().Update(tx.Context(), hold); err != nil {
				return fmt.Errorf("confirm original hold after re-grant: %w", err)
			}
		}
		delete(active, line.TicketTierID)
	}
	if len(active) > 0 {
		return entities.NewBusinessRuleError("regrant_not_allowed",
			"unmatched inventory holds require manual investigation", nil)
	}

	if err := payment.CompleteVerifiedResolution(); err != nil {
		return err
	}
	payment.ClearResolution()
	if err := tx.Payments().Update(tx.Context(), payment); err != nil {
		return fmt.Errorf("persist resolved provider payment: %w", err)
	}
	order.MarkPaid()
	if err := tx.Orders().Update(tx.Context(), order); err != nil {
		return fmt.Errorf("persist re-granted paid Order: %w", err)
	}
	if err := s.generateTickets(tx.Context(), tx, order); err != nil {
		return fmt.Errorf("mint signed tickets for supervised re-grant: %w", err)
	}
	if err := tx.DeliveryJobs().Create(tx.Context(),
		entities.NewDeliveryJob(entities.DeliveryJobKindTicketEmail, order.ID)); err != nil {
		return fmt.Errorf("queue ticket delivery for supervised re-grant: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit supervised re-grant transaction: %w", err)
	}
	log.Printf("[resolve] re-granted verified captured funds payment=%s order=%s admin=%s",
		payment.ID, order.ID, *adminID)
	return nil
}
