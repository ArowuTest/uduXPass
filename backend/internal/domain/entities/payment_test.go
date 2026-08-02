package entities

import (
	"testing"

	"github.com/google/uuid"
)

func newPendingPayment() *Payment {
	return NewPayment(uuid.New(), PaymentMethodPaystack, 15000, "NGN")
}

func TestPayment_MarkResolutionRequired(t *testing.T) {
	p := newPendingPayment()
	p.MarkResolutionRequired("confirmed after expiry")

	if !p.ResolutionRequired {
		t.Fatal("expected ResolutionRequired to be true")
	}
	if p.ResolutionNote == nil || *p.ResolutionNote != "confirmed after expiry" {
		t.Fatalf("expected resolution note to be set, got %v", p.ResolutionNote)
	}
	if p.ReconciledAt == nil {
		t.Fatal("expected ReconciledAt to be stamped")
	}
	// Parking must not change the payment status — funds are captured but not yet
	// reconciled into a ticket or refund.
	if p.Status != PaymentStatusPending {
		t.Fatalf("expected status to remain pending, got %s", p.Status)
	}
}

func TestPayment_ClearResolution(t *testing.T) {
	p := newPendingPayment()
	p.MarkResolutionRequired("x")
	p.ClearResolution()
	if p.ResolutionRequired {
		t.Fatal("expected ResolutionRequired to be cleared")
	}
}

func TestPayment_RefundResolvedPending_OnlyWhenParked(t *testing.T) {
	// Not parked → rejected.
	p := newPendingPayment()
	if err := p.RefundResolvedPending(); err == nil {
		t.Fatal("expected error refunding a non-parked pending payment")
	}

	// Parked → allowed, transitions to refunded.
	p.MarkResolutionRequired("expired")
	if err := p.RefundResolvedPending(); err != nil {
		t.Fatalf("expected parked payment to refund, got %v", err)
	}
	if p.Status != PaymentStatusRefunded {
		t.Fatalf("expected refunded, got %s", p.Status)
	}

	// A completed payment is not a parked-pending case and must be rejected here.
	c := newPendingPayment()
	if err := c.MarkCompleted(); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := c.RefundResolvedPending(); err == nil {
		t.Fatal("expected error: completed payments do not refund via the resolution path")
	}
}

func TestPayment_Refund_RequiresCompleted(t *testing.T) {
	p := newPendingPayment()
	if err := p.Refund(); err == nil {
		t.Fatal("expected error refunding a pending payment")
	}
	if err := p.MarkCompleted(); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := p.Refund(); err != nil {
		t.Fatalf("expected completed payment to refund, got %v", err)
	}
	if p.Status != PaymentStatusRefunded {
		t.Fatalf("expected refunded, got %s", p.Status)
	}
}

func TestPayment_SetRefundDetails(t *testing.T) {
	p := newPendingPayment()
	admin := uuid.New()
	p.SetRefundDetails("RF-123", 15000, "duplicate charge", &admin)

	if p.RefundReference == nil || *p.RefundReference != "RF-123" {
		t.Fatalf("expected refund reference set, got %v", p.RefundReference)
	}
	if p.RefundAmount == nil || *p.RefundAmount != 15000 {
		t.Fatalf("expected refund amount set, got %v", p.RefundAmount)
	}
	if p.RefundedAt == nil {
		t.Fatal("expected RefundedAt stamped")
	}
	if p.RefundedBy == nil || *p.RefundedBy != admin {
		t.Fatalf("expected refunded_by set, got %v", p.RefundedBy)
	}
}

func TestPayment_RecordReconcileAttempt(t *testing.T) {
	p := newPendingPayment()
	p.RecordReconcileAttempt()
	p.RecordReconcileAttempt()
	if p.ReconcileAttempts != 2 {
		t.Fatalf("expected 2 attempts, got %d", p.ReconcileAttempts)
	}
	if p.ReconciledAt == nil {
		t.Fatal("expected ReconciledAt stamped")
	}
}
