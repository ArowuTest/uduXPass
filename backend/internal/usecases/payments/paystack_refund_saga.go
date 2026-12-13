package payments

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	providerpayments "github.com/uduxpass/backend/internal/infrastructure/payments"
)

// RequestPaystackRefund persists the one durable financial instruction.
// Provider network I/O is NEVER performed while holding PostgreSQL row locks.
func (s *PaymentService) RequestPaystackRefund(
	ctx context.Context, paymentID uuid.UUID, reason string, adminID *uuid.UUID,
) (*entities.RefundOperation, error) {
	if adminID == nil || *adminID == uuid.Nil {
		return nil, entities.NewValidationError("admin_id", "authenticated Admin authority required")
	}
	previous, err := s.paymentRepo.GetByID(ctx, paymentID)
	if err != nil {
		return nil, fmt.Errorf("locate refund payment: %w", err)
	}
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("start refund request transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// Lock Order before Payment to agree with payment completion and refund
	// finalisation and prevent inverted two-transaction lock ordering.
	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), previous.OrderID)
	if err != nil {
		return nil, fmt.Errorf("lock refund Order: %w", err)
	}
	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return nil, fmt.Errorf("lock refund Payment: %w", err)
	}
	if payment.OrderID != order.ID || payment.Provider != entities.PaymentMethodPaystack {
		return nil, entities.NewBusinessRuleError("refund_not_allowed", "payment identity/provider changed", nil)
	}
	if op, e := tx.Payments().GetRefundOperationByPayment(tx.Context(), payment.ID, false); e == nil {
		if op.OrderID != order.ID {
			return nil, entities.ErrConflictError
		}
		if err := tx.Commit(); err != nil {
			return nil, fmt.Errorf("commit idempotent refund intent: %w", err)
		}
		return op, nil
	} else if !errors.Is(e, entities.ErrNotFoundError) {
		return nil, fmt.Errorf("read existing refund intent: %w", e)
	}

	if (payment.Status != entities.PaymentStatusCompleted || order.Status != entities.OrderStatusPaid) &&
		!payment.CanResolveVerifiedCapture() {
		return nil, entities.NewBusinessRuleError("refund_not_allowed",
			"only paid or independently verified captured funds may enter refund processing", nil)
	}
	op, err := entities.NewRefundOperation(payment, *adminID, reason)
	if err != nil {
		return nil, err
	}
	persisted, _, err := tx.Payments().ClaimRefundOperation(tx.Context(), op)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit unique refund request: %w", err)
	}
	return persisted, nil
}

func (s *PaymentService) RequestPaystackRefundForOrder(
	ctx context.Context, orderID uuid.UUID, reason string, adminID *uuid.UUID,
) (*entities.RefundOperation, error) {
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return nil, fmt.Errorf("load Order for refund: %w", err)
	}
	if order.Status != entities.OrderStatusPaid {
		return nil, entities.NewBusinessRuleError("refund_not_allowed", "only a paid Order can request full refund", nil)
	}
	payments, err := s.paymentRepo.GetByOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	for _, payment := range payments {
		if payment.Provider == entities.PaymentMethodPaystack && payment.Status == entities.PaymentStatusCompleted {
			return s.RequestPaystackRefund(ctx, payment.ID, reason, adminID)
		}
	}
	return nil, entities.NewBusinessRuleError("refund_not_allowed", "Order lacks a completed Paystack payment", nil)
}

// checkRefundSource obtains authoritative source transaction evidence BEFORE
// acquiring the one-time POST right. Paystack IDs and minor units are checked
// against the durable local Payment; a forged refund cannot target another
// customer's transaction.
func (s *PaymentService) checkRefundSource(op *entities.RefundOperation) (int64, error) {
	if !s.paystackProvider.RefundAuthorityConfigured() {
		return 0, errors.New("paystack provider is not configured")
	}
	status, err := s.paystackProvider.VerifyPayment(op.PaymentReference)
	if err != nil {
		return 0, err
	}
	if status == nil || status.Status != providerpayments.PaymentStatusSuccess ||
		status.Reference != op.PaymentReference ||
		!strings.EqualFold(status.Currency, op.Currency) ||
		!settlementMinorUnitsMatch(status.Amount, op.AmountMinor) {
		return 0, providerpayments.ErrRefundProviderEvidence
	}
	id, err := strconv.ParseInt(status.ID, 10, 64)
	if err != nil || id <= 0 {
		return 0, providerpayments.ErrRefundProviderEvidence
	}
	return id, nil
}

func settlementMinorUnitsMatch(amount float64, want int64) bool {
	return want > 0 && amount > 0 && !math.IsNaN(amount) && !math.IsInf(amount, 0) &&
		amount <= float64(math.MaxInt64)/100 && int64(math.Round(amount*100)) == want
}

func refundEvidenceMatches(op *entities.RefundOperation, ev *providerpayments.RefundProviderEvidence) error {
	if op == nil || ev == nil || ev.ID <= 0 || ev.Reference != op.ProviderReference ||
		op.ProviderTransactionID == nil || ev.TransactionID != *op.ProviderTransactionID ||
		ev.AmountMinor != op.AmountMinor || !strings.EqualFold(ev.Currency, op.Currency) ||
		(ev.TransactionReference != "" && ev.TransactionReference != op.PaymentReference) {
		return providerpayments.ErrRefundProviderEvidence
	}
	if op.ProviderRefundID != nil && *op.ProviderRefundID != ev.ID {
		return providerpayments.ErrRefundProviderEvidence
	}
	return nil
}

// DrivePaystackRefund is called by the durable reconciler, not by a browser
// callback. For status=requested it wins one DB initiation claim after fresh
// source verification and invokes Paystack once with the persisted reference.
// For any other status it ONLY queries that reference; it cannot POST again
// after lost ACK, process restart or lease expiry.
func (s *PaymentService) DrivePaystackRefund(ctx context.Context, paymentID uuid.UUID) error {
	op, err := s.paymentRepo.GetRefundOperationByPayment(ctx, paymentID, false)
	if err != nil {
		return err
	}
	if op.Status == entities.RefundOperationProcessed || op.Status == entities.RefundOperationFailed {
		return nil
	}
	if !s.paystackProvider.RefundAuthorityConfigured() {
		return errors.New("paystack provider is not configured")
	}
	var ev *providerpayments.RefundProviderEvidence
	if op.Status == entities.RefundOperationRequested {
		numeric, sourceErr := s.checkRefundSource(op)
		if sourceErr != nil {
			return fmt.Errorf("verify original Paystack charge before refund: %w", sourceErr)
		}
		claimed, claimErr := s.paymentRepo.ClaimRefundInitiation(ctx, op.ID, numeric)
		if claimErr != nil {
			return claimErr
		}
		if !claimed {
			return nil
		}
		op.ProviderTransactionID = &numeric
		// A network timeout here is ambiguous. The reference was persisted before
		// POST: next reconciliation MUST fetch only; never issue a second POST.
		ev, err = s.paystackProvider.CreateRefundWithReference(ctx, op.PaymentReference,
			op.ProviderReference, op.AmountMinor, op.Currency)
		if err != nil {
			return fmt.Errorf("Paystack refund initiation unknown; reconcile by stable reference: %w", err)
		}
		if err := refundEvidenceMatches(op, ev); err != nil {
			return err
		}
		// Even an initiation response claiming 'processed' is not finality proof:
		// independently fetch current refund status from the provider.
		if ev.Status == "processed" {
			ev, err = s.paystackProvider.FetchRefundByReference(ctx, op.ProviderReference)
		}
	} else {
		ev, err = s.paystackProvider.FetchRefundByReference(ctx, op.ProviderReference)
	}
	if err != nil {
		if errors.Is(err, providerpayments.ErrRefundReferenceNotFound) {
			// Potential lost request before the network call or eventual provider
			// consistency. Never re-POST automatically; preserve the original intent.
			return fmt.Errorf("refund reference not yet visible: %w", err)
		}
		return err
	}
	if err := refundEvidenceMatches(op, ev); err != nil {
		log.Printf("CRITICAL: mismatched Paystack refund evidence operation=%s: %v", op.ID, err)
		return err
	}
	if ev.Status == "processed" {
		return s.finalizeProcessedPaystackRefund(ctx, op, ev)
	}
	return s.recordPaystackRefundObservation(ctx, op, ev)
}

func (s *PaymentService) recordPaystackRefundObservation(
	ctx context.Context, original *entities.RefundOperation, ev *providerpayments.RefundProviderEvidence,
) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	op, err := tx.Payments().GetRefundOperationByPayment(tx.Context(), original.PaymentID, true)
	if err != nil {
		return err
	}
	if op.Status == entities.RefundOperationProcessed {
		return tx.Commit()
	}
	if err := refundEvidenceMatches(op, ev); err != nil {
		return err
	}
	refundID, transactionID := ev.ID, ev.TransactionID
	op.ProviderRefundID = &refundID
	op.ProviderTransactionID = &transactionID
	op.Status = entities.RefundOperationStatus(ev.Status)
	op.Evidence = entities.JSONB{
		"provider_state": ev.Status, "provider_refund_id": ev.ID,
		"provider_transaction_id": ev.TransactionID,
		"verified_reference":      ev.Reference,
	}
	if err := tx.Payments().UpdateRefundOperation(tx.Context(), op); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PaymentService) finalizeProcessedPaystackRefund(
	ctx context.Context, original *entities.RefundOperation, ev *providerpayments.RefundProviderEvidence,
) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// Canonical lock order used by payment settlement: Order -> Payment ->
	// RefundOperation -> Tickets. Scanner also locks Ticket rows before redeem.
	order, err := tx.Orders().GetByIDForUpdate(tx.Context(), original.OrderID)
	if err != nil {
		return err
	}
	payment, err := tx.Payments().GetByIDForUpdate(tx.Context(), original.PaymentID)
	if err != nil {
		return err
	}
	op, err := tx.Payments().GetRefundOperationByPayment(tx.Context(), original.PaymentID, true)
	if err != nil {
		return err
	}
	if op.Status == entities.RefundOperationProcessed {
		if order.Status != entities.OrderStatusRefunded || payment.Status != entities.PaymentStatusRefunded {
			return fmt.Errorf("processed refund operation inconsistent with financial finality")
		}
		return tx.Commit()
	}
	if err := refundEvidenceMatches(op, ev); err != nil {
		return err
	}
	if payment.ID != op.PaymentID || payment.OrderID != order.ID ||
		payment.Provider != entities.PaymentMethodPaystack ||
		payment.ProviderTransactionID == nil || *payment.ProviderTransactionID != op.PaymentReference ||
		!settlementMinorUnitsMatch(payment.Amount, op.AmountMinor) {
		return providerpayments.ErrRefundProviderEvidence
	}
	tickets, err := tx.Tickets().GetByOrderForUpdate(tx.Context(), order.ID)
	if err != nil {
		return err
	}
	switch {
	case payment.Status == entities.PaymentStatusCompleted && order.Status == entities.OrderStatusPaid:
		activeByLine := make(map[uuid.UUID]int)
		activeSeats := make([]uuid.UUID, 0)
		for _, ticket := range tickets {
			if ticket.Status == entities.TicketStatusActive {
				activeByLine[ticket.OrderLineID]++
				if ticket.SeatID != nil {
					activeSeats = append(activeSeats, *ticket.SeatID)
				}
			}
			if ticket.Status != entities.TicketStatusVoided {
				if err := tx.Tickets().MarkVoided(tx.Context(), ticket.ID); err != nil {
					return err
				}
			}
		}
		lines, err := tx.OrderLines().GetByOrder(tx.Context(), order.ID)
		if err != nil {
			return err
		}
		for _, line := range lines {
			if qty := activeByLine[line.ID]; qty > 0 {
				if err := tx.TicketTiers().DecrementSold(tx.Context(), line.TicketTierID, qty); err != nil {
					return err
				}
			}
		}
		if err := tx.Seats().ReleaseByIDsForOrder(tx.Context(), order.ID, activeSeats); err != nil {
			return err
		}
		if err := payment.Refund(); err != nil {
			return err
		}
		payment.SetRefundDetails(op.ProviderReference, payment.Amount, op.Reason, &op.ActorAdminID)
		if err := order.Refund(); err != nil {
			return err
		}
		if err := tx.Orders().Update(tx.Context(), order); err != nil {
			return err
		}
	case payment.CanResolveVerifiedCapture():
		if len(tickets) > 0 {
			return fmt.Errorf("captured-funds refund has ticket rows; human investigation required")
		}
		if err := payment.RefundResolvedPending(); err != nil {
			return err
		}
		payment.SetRefundDetails(op.ProviderReference, payment.Amount, op.Reason, &op.ActorAdminID)
		payment.ClearResolution()
		if order.Status == entities.OrderStatusPending {
			holds, err := tx.InventoryHolds().GetByOrderID(tx.Context(), order.ID)
			if err != nil {
				return err
			}
			for _, hold := range holds {
				if hold.Status != entities.InventoryHoldStatusActive {
					continue
				}
				if err := tx.TicketTiers().ReleaseCapacity(tx.Context(), hold.TicketTierID, hold.Quantity); err != nil {
					return err
				}
				hold.Status = entities.InventoryHoldStatusReleased
				if err := tx.InventoryHolds().Update(tx.Context(), hold); err != nil {
					return err
				}
			}
			if err := tx.Seats().ReleaseByOrder(tx.Context(), order.ID); err != nil {
				return err
			}
			if err := order.Cancel(); err != nil {
				return err
			}
			if err := tx.Orders().Update(tx.Context(), order); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("refund finality denied for payment=%s order=%s", payment.Status, order.Status)
	}
	if err := tx.Payments().Update(tx.Context(), payment); err != nil {
		return err
	}
	refID, sourceID := ev.ID, ev.TransactionID
	op.Status = entities.RefundOperationProcessed
	op.ProviderRefundID = &refID
	op.ProviderTransactionID = &sourceID
	op.Evidence = entities.JSONB{
		"provider_state": "processed", "provider_refund_id": ev.ID,
		"provider_transaction_id": ev.TransactionID, "verified_reference": ev.Reference,
	}
	if err := tx.Payments().UpdateRefundOperation(tx.Context(), op); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	log.Printf("[refund] provider-verified processed refund finalized payment=%s order=%s operation=%s", payment.ID, order.ID, op.ID)
	return nil
}

// RefundOrderWithPolicy reuses the public Admin refund entrypoint. The
// operational flag comes from the single typed Admin settings registry, not a
// hardcoded alternate Payment or Order implementation. Unknown/disabled
// Paystack refund authority remains fail-closed.
func (s *PaymentService) RefundOrderWithPolicy(
	ctx context.Context, orderID uuid.UUID, reason string, actor *uuid.UUID, enabled bool,
) error {
	if !enabled {
		return s.RefundOrder(ctx, orderID, reason, actor)
	}
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return err
	}
	if order.Status != entities.OrderStatusPaid {
		return s.RefundOrder(ctx, orderID, reason, actor)
	}
	payments, err := s.paymentRepo.GetByOrder(ctx, orderID)
	if err != nil {
		return err
	}
	for _, p := range payments {
		if p.Provider == entities.PaymentMethodPaystack && p.Status == entities.PaymentStatusCompleted {
			if _, err := s.RequestPaystackRefund(ctx, p.ID, reason, actor); err != nil {
				return err
			}
			return entities.NewBusinessRuleError("refund_processing",
				"Refund operation recorded. Provider settlement is not yet confirmed; the Order and Tickets remain unchanged until verified processing completes.", nil)
		}
	}
	return s.RefundOrder(ctx, orderID, reason, actor)
}

func (s *PaymentService) ResolveExpiredPaymentWithPolicy(
	ctx context.Context, paymentID uuid.UUID, action ResolveAction, reason string, actor *uuid.UUID, enabled bool,
) error {
	if action == ResolveActionRefund && enabled {
		p, err := s.paymentRepo.GetByID(ctx, paymentID)
		if err != nil {
			return err
		}
		if p.Provider == entities.PaymentMethodPaystack {
			if _, err := s.RequestPaystackRefund(ctx, p.ID, reason, actor); err != nil {
				return err
			}
			return entities.NewBusinessRuleError("refund_processing",
				"Captured-funds refund operation recorded; external processing is pending verification.", nil)
		}
	}
	return s.ResolveExpiredPayment(ctx, paymentID, action, reason, actor)
}

func (s *PaymentService) GetRefundOperationForOrder(
	ctx context.Context, orderID uuid.UUID,
) (*entities.RefundOperation, error) {
	order, err := s.orderRepo.GetByID(ctx, orderID)
	if err != nil {
		return nil, err
	}
	ps, err := s.paymentRepo.GetByOrder(ctx, order.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Provider != entities.PaymentMethodPaystack {
			continue
		}
		op, err := s.paymentRepo.GetRefundOperationByPayment(ctx, p.ID, false)
		if err == nil {
			return op, nil
		}
		if !errors.Is(err, entities.ErrNotFoundError) {
			return nil, err
		}
	}
	return nil, entities.ErrNotFoundError
}

func (s *PaymentService) flagUnconfirmedRefundForReview(
	ctx context.Context, paymentID uuid.UUID, minAge time.Duration,
) error {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	op, err := tx.Payments().GetRefundOperationByPayment(tx.Context(), paymentID, true)
	if err != nil {
		return err
	}
	if op.Status == entities.RefundOperationProcessed ||
		op.Status == entities.RefundOperationFailed {
		return tx.Commit()
	}
	if op.InitiatedAt == nil || time.Since(*op.InitiatedAt) < minAge {
		return tx.Commit()
	}
	op.Status = entities.RefundOperationReviewRequired
	op.Evidence = entities.JSONB{
		"review_reason":             "provider refund reference not found after durable initiation",
		"provider_refund_reference": op.ProviderReference,
		"money_returned":            false,
	}
	if err := tx.Payments().UpdateRefundOperation(tx.Context(), op); err != nil {
		return err
	}
	return tx.Commit()
}
