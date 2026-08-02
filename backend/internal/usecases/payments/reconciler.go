package payments

import (
	"context"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/payments"
)

// Reconciler is a background worker that re-verifies payments stuck in `pending`.
//
// It closes the "money captured but no ticket" gap: if a provider webhook is lost
// and the buyer never re-hits verify, the payment would otherwise sit pending
// forever while the order-expiry sweep releases its inventory. Each tick this
// worker re-verifies stale pending payments with the provider and:
//   - SUCCESS + order still payable  → completes the order (recovers the ticket)
//   - SUCCESS + order already expired → parks for admin resolution (never mints
//     automatically, to avoid overselling — an admin chooses re-grant or refund)
//   - FAILED at provider             → marks the payment failed
//   - still PENDING past max age      → marks the payment failed (abandoned)
//
// Safe to run on multiple instances: completion is FOR UPDATE + idempotent, and
// provider verification is read-only.
type Reconciler struct {
	svc *PaymentService
	cfg *config.Service
}

// NewReconciler builds a payment reconciliation worker.
func NewReconciler(svc *PaymentService, cfg *config.Service) *Reconciler {
	return &Reconciler{svc: svc, cfg: cfg}
}

const (
	reconcileDefaultInterval = 120 * time.Second
	reconcileBatchSize       = 100
)

// Run blocks until ctx is cancelled, scanning on the admin-configured interval.
// A first pass runs immediately so a process restart picks up backlog promptly.
func (r *Reconciler) Run(ctx context.Context) {
	if r == nil || r.svc == nil {
		return
	}
	r.runOnce(ctx)
	timer := time.NewTimer(r.interval(ctx))
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			r.runOnce(ctx)
			timer.Reset(r.interval(ctx))
		}
	}
}

func (r *Reconciler) interval(ctx context.Context) time.Duration {
	if r.cfg == nil {
		return reconcileDefaultInterval
	}
	secs := r.cfg.GetInt(ctx, "payment_reconcile_interval_seconds")
	if secs < 30 {
		return reconcileDefaultInterval
	}
	return time.Duration(secs) * time.Second
}

// runOnce processes a single batch. Panics are recovered so a bad row can never
// kill the ticker (same discipline as the order-expiry sweep).
func (r *Reconciler) runOnce(ctx context.Context) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[reconcile] recovered from panic: %v", rec)
		}
	}()

	if r.cfg != nil && !r.cfg.GetBool(ctx, "payment_reconcile_enabled") {
		return
	}

	staleSecs := reconcileDefaultStaleSeconds
	maxAgeSecs := reconcileDefaultMaxAgeSeconds
	if r.cfg != nil {
		if v := r.cfg.GetInt(ctx, "payment_pending_stale_seconds"); v > 0 {
			staleSecs = v
		}
		if v := r.cfg.GetInt(ctx, "payment_pending_max_age_seconds"); v > 0 {
			maxAgeSecs = v
		}
	}
	olderThan := time.Now().UTC().Add(-time.Duration(staleSecs) * time.Second)
	maxAge := time.Duration(maxAgeSecs) * time.Second

	pending, err := r.svc.paymentRepo.ListStalePending(ctx, olderThan, reconcileBatchSize)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[reconcile] list stale pending failed: %v", err)
		}
		return
	}
	for _, p := range pending {
		if ctx.Err() != nil {
			return
		}
		r.svc.reconcilePayment(ctx, p, maxAge)
	}
}

const (
	reconcileDefaultStaleSeconds  = 180
	reconcileDefaultMaxAgeSeconds = 3600
)

// reconcilePayment re-verifies one stale pending payment and applies the outcome.
func (s *PaymentService) reconcilePayment(ctx context.Context, payment *entities.Payment, maxAge time.Duration) {
	verified, resp, err := s.verifyPaymentStatus(ctx, payment)
	if err != nil {
		// Transient provider/network error — back off, leave pending for a later pass.
		s.bumpReconcileAttempt(ctx, payment.ID)
		return
	}

	if verified {
		order, oerr := s.orderRepo.GetByID(ctx, payment.OrderID)
		if oerr != nil {
			log.Printf("[reconcile] load order failed payment=%s: %v", payment.ID, oerr)
			return
		}
		if order.CanBePaid() {
			if _, _, _, cerr := s.completeVerifiedPayment(ctx, payment.ID, resp); cerr != nil {
				// The order may have expired between the check above and the FOR UPDATE
				// lock inside completeVerifiedPayment. If it is no longer payable, park
				// for admin resolution instead of dropping the confirmed payment.
				if o2, e2 := s.orderRepo.GetByID(ctx, payment.OrderID); e2 == nil && o2 != nil && !o2.CanBePaid() {
					s.parkForResolution(ctx, payment.ID, resp)
					return
				}
				log.Printf("[reconcile] complete failed payment=%s: %v", payment.ID, cerr)
				return
			}
			log.Printf("[reconcile] recovered lost-webhook payment=%s order=%s", payment.ID, payment.OrderID)
			return
		}
		// Provider confirmed AFTER the order expired: funds captured, no ticket can
		// be minted automatically (would risk overselling). Park for an admin to
		// re-grant or refund.
		log.Printf("CRITICAL: payment %s confirmed after order %s expired — parked for admin resolution", payment.ID, payment.OrderID)
		s.parkForResolution(ctx, payment.ID, resp)
		return
	}

	// Not verified: the provider reports either a terminal failure or still-pending.
	switch providerReportedStatus(resp) {
	case payments.PaymentStatusFailed, payments.PaymentStatusCancelled, payments.PaymentStatusExpired:
		if _, ferr := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, entities.PaymentStatusFailed, resp); ferr != nil {
			log.Printf("[reconcile] mark failed error payment=%s: %v", payment.ID, ferr)
		}
	default:
		// Still pending at the provider. Abandon it once it exceeds max age;
		// otherwise record the attempt and try again next pass.
		if time.Since(payment.CreatedAt) > maxAge {
			log.Printf("[reconcile] abandoning payment %s (pending > max age)", payment.ID)
			if _, ferr := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, entities.PaymentStatusFailed, resp); ferr != nil {
				log.Printf("[reconcile] mark abandoned error payment=%s: %v", payment.ID, ferr)
			}
		} else {
			s.bumpReconcileAttempt(ctx, payment.ID)
		}
	}
}

// verifyPaymentStatus dispatches to the provider-specific verifier (amount-matched).
func (s *PaymentService) verifyPaymentStatus(ctx context.Context, payment *entities.Payment) (bool, map[string]interface{}, error) {
	switch payment.Provider {
	case entities.PaymentMethodMoMo:
		return s.verifyMoMoPayment(ctx, payment)
	case entities.PaymentMethodPaystack:
		return s.verifyPaystackPayment(ctx, payment)
	default:
		return false, nil, nil
	}
}

// parkForResolution flags a pending payment for admin resolution, under a row
// lock so a concurrent completion (late webhook) is never clobbered.
func (s *PaymentService) parkForResolution(ctx context.Context, paymentID uuid.UUID, resp map[string]interface{}) {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		log.Printf("[reconcile] park begin tx failed payment=%s: %v", paymentID, err)
		return
	}
	defer func() { _ = tx.Rollback() }()

	p, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return
	}
	if p.Status != entities.PaymentStatusPending || p.ResolutionRequired {
		return // already completed/failed or already parked
	}
	p.UpdateProviderResponse(resp)
	p.MarkResolutionRequired("Provider confirmed payment after the order expired. Choose re-grant (mint tickets) or refund.")
	if err := tx.Payments().Update(tx.Context(), p); err != nil {
		log.Printf("[reconcile] park update failed payment=%s: %v", paymentID, err)
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("[reconcile] park commit failed payment=%s: %v", paymentID, err)
	}
}

// bumpReconcileAttempt records a reconciliation pass that left the payment pending.
func (s *PaymentService) bumpReconcileAttempt(ctx context.Context, paymentID uuid.UUID) {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()

	p, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return
	}
	if p.Status != entities.PaymentStatusPending {
		return
	}
	p.RecordReconcileAttempt()
	if err := tx.Payments().Update(tx.Context(), p); err != nil {
		return
	}
	_ = tx.Commit()
}

// providerReportedStatus extracts the normalized provider status from a verify
// response map (stored as payments.PaymentStatus, tolerant of a plain string).
func providerReportedStatus(resp map[string]interface{}) payments.PaymentStatus {
	if resp == nil {
		return ""
	}
	switch v := resp["status"].(type) {
	case payments.PaymentStatus:
		return v
	case string:
		return payments.PaymentStatus(v)
	default:
		return ""
	}
}
