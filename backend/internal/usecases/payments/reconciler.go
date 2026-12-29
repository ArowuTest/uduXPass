package payments

import (
	"context"
	"errors"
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
//   - still PENDING past max age      → retains custody and flags overdue verification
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

	// Refund REQUESTS have a default-OFF release switch; however, once a
	// durable request exists, its provider settlement custody must continue
	// even if an Admin disables new requests or charge reconciliation.
	// Disabling initiation can never strand already-issued refund money.
	r.reconcileRefundOperations(ctx)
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
	now := time.Now().UTC()
	olderThan := now.Add(-time.Duration(staleSecs) * time.Second)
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
	// Recheck negative statuses for a bounded operational window. Terminal
	// provider events can arrive out of order (failure then later success).
	// Any captured funds confirmed here enter supervised financial custody,
	// never an automatic status flip or ticket mint.
	windowSecs := reconcileDefaultTerminalRecheckWindowSeconds
	if r.cfg != nil {
		if n := r.cfg.GetInt(ctx, "payment_terminal_recheck_window_seconds"); n > 0 {
			windowSecs = n
		}
	}
	terminal, err := r.svc.paymentRepo.ListTerminalForReverification(
		ctx, now.Add(-time.Duration(windowSecs)*time.Second), olderThan, reconcileBatchSize,
	)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("[reconcile] list terminal payments failed: %v", err)
		}
		return
	}
	for _, p := range terminal {
		if ctx.Err() != nil {
			return
		}
		r.svc.reconcilePayment(ctx, p, maxAge)
	}
}

const (
	reconcileDefaultStaleSeconds                 = 180
	reconcileDefaultMaxAgeSeconds                = 3600
	reconcileDefaultTerminalRecheckWindowSeconds = 72 * 3600
)

// reconcilePayment re-verifies one stale pending payment and applies the outcome.
func (s *PaymentService) reconcilePayment(ctx context.Context, payment *entities.Payment, maxAge time.Duration) {
	if payment == nil || ctx.Err() != nil {
		return
	}
	verified, resp, err := s.verifyPaymentStatus(ctx, payment)
	negative := payment.Status == entities.PaymentStatusFailed ||
		payment.Status == entities.PaymentStatusCancelled

	if err != nil {
		// A provider outage is neither evidence of failure nor proof of funds.
		// Record a bounded negative-state retry without reopening the payment.
		if negative {
			if _, rerr := s.paymentRepo.RecordTerminalRecheck(ctx, payment.ID, map[string]interface{}{
				"recheck_transport_error": true,
			}); rerr != nil {
				log.Printf("[reconcile] record terminal provider error payment=%s: %v", payment.ID, rerr)
			}
		} else {
			s.recordPendingRecheck(ctx, payment.ID, map[string]interface{}{"recheck_transport_error": true}, maxAge)
		}
		return
	}

	if verified {
		// One row-locked transaction decides whether to mint or park captured
		// funds. It checks current Payment + Order status rather than a stale
		// pre-provider snapshot. FAILED/CANCELLED never auto-generate Tickets.
		resolved, order, generated, cerr := s.completeVerifiedPayment(ctx, payment.ID, resp)
		if cerr != nil {
			log.Printf("[reconcile] verified payment custody/fulfilment error payment=%s: %v", payment.ID, cerr)
			return
		}
		if resolved.ResolutionRequired {
			log.Printf("CRITICAL: captured funds require Admin decision payment=%s order=%s original_status=%s",
				payment.ID, payment.OrderID, payment.Status)
		} else if generated {
			log.Printf("[reconcile] recovered verified ticket issuance payment=%s order=%s", payment.ID, order.ID)
		}
		return
	}

	if negative {
		// Provider still reports a terminal/pending outcome. Never reset the
		// old failed/cancelled state or silently lose the recheck evidence.
		if _, rerr := s.paymentRepo.RecordTerminalRecheck(ctx, payment.ID, resp); rerr != nil {
			log.Printf("[reconcile] terminal recheck evidence payment=%s: %v", payment.ID, rerr)
		}
		return
	}

	switch providerReportedStatus(resp) {
	case payments.PaymentStatusFailed, payments.PaymentStatusCancelled, payments.PaymentStatusExpired:
		if _, ferr := s.paymentRepo.MarkTerminalStatusIfPending(ctx, payment.ID, entities.PaymentStatusFailed, resp); ferr != nil {
			log.Printf("[reconcile] mark terminal provider status payment=%s: %v", payment.ID, ferr)
		}
	default:
		// A local clock, provider outage, missing reference, or amount mismatch
		// is not proof of rejection. Keep the one-pending-payment fence until
		// authoritative provider evidence permits a terminal transition.
		s.recordPendingRecheck(ctx, payment.ID, resp, maxAge)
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

// recordPendingRecheck persists observation and scheduling state under the
// current payment lock. The age threshold is an operational escalation, not
// financial finality. It never sets resolution_required (captured funds only).
func (s *PaymentService) recordPendingRecheck(ctx context.Context, paymentID uuid.UUID, evidence map[string]interface{}, maxAge time.Duration) {
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()

	p, err := tx.Payments().GetByIDForUpdate(tx.Context(), paymentID)
	if err != nil {
		return
	}
	if p.Status != entities.PaymentStatusPending || p.ResolutionRequired {
		return
	}
	p.UpdateProviderResponse(evidence)
	overdue := time.Since(p.CreatedAt) > maxAge
	alreadyOverdue, _ := p.ProviderResponse["reconciliation_overdue"].(bool)
	if overdue {
		p.ProviderResponse["reconciliation_overdue"] = true
	}
	p.RecordReconcileAttempt()
	if err := tx.Payments().Update(tx.Context(), p); err != nil {
		log.Printf("[reconcile] record pending observation payment=%s: %v", paymentID, err)
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("[reconcile] commit pending observation payment=%s: %v", paymentID, err)
		return
	}
	if overdue && !alreadyOverdue {
		log.Printf("CRITICAL: unresolved provider payment exceeded verification age payment=%s order=%s; pending custody retained", paymentID, p.OrderID)
	}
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

// reconcileRefundOperations handles only durable, independently verifiable
// provider refund evidence. It never creates a new reference or re-POSTs after
// an ambiguous initiation acknowledgement; each operation owns one reference.
func (r *Reconciler) reconcileRefundOperations(ctx context.Context) {
	if r == nil || r.svc == nil || r.cfg == nil {
		return
	}
	pollSecs := r.cfg.GetInt(ctx, "paystack_refund_reconcile_seconds")
	if pollSecs < 30 {
		pollSecs = 120
	}
	batch := r.cfg.GetInt(ctx, "paystack_refund_batch_size")
	if batch <= 0 || batch > 500 {
		batch = 50
	}
	reviewMinutes := r.cfg.GetInt(ctx, "paystack_refund_review_after_minutes")
	if reviewMinutes < 5 {
		reviewMinutes = 30
	}
	list, err := r.svc.paymentRepo.ListRefundOperationsForCheck(
		ctx, time.Now().UTC().Add(-time.Duration(pollSecs)*time.Second), batch,
	)
	if err != nil {
		log.Printf("[refund] load durable operation backlog: %v", err)
		return
	}
	for _, op := range list {
		if ctx.Err() != nil {
			return
		}
		err := r.svc.DrivePaystackRefund(ctx, op.PaymentID)
		if err != nil {
			if errors.Is(err, payments.ErrRefundReferenceNotFound) {
				if reviewErr := r.svc.flagUnconfirmedRefundForReview(ctx, op.PaymentID,
					time.Duration(reviewMinutes)*time.Minute); reviewErr != nil {
					log.Printf("[refund] flag unknown provider acknowledgement: %v", reviewErr)
				}
			}
			log.Printf("[refund] retryable provider reconciliation payment=%s status=%s: %v",
				op.PaymentID, op.Status, err)
		}
	}
}
