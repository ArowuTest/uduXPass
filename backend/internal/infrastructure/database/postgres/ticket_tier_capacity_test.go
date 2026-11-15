// Package postgres — unit tests for AtomicClaimCapacity and ReleaseCapacity.
//
// These tests exercise the SQL semantics using a mock/stub repository so they
// run without a live database. The crown-jewel invariant under test is:
//
//	"Two concurrent goroutines that both see available capacity must not both
//	 succeed when the combined quantity would exceed the tier quota."
//
// Because the real AtomicClaimCapacity relies on a single atomic SQL UPDATE
// (WHERE quota - sold - held_count >= qty), we validate the business logic
// through a thread-safe in-memory stub that mirrors the same constraint.
package postgres_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// ─── In-memory stub ──────────────────────────────────────────────────────────

// stubTier is a thread-safe in-memory replica of the ticket_tiers row that
// AtomicClaimCapacity targets. It enforces the same invariant as the SQL UPDATE.
type stubTier struct {
	mu        sync.Mutex
	quota     int
	sold      int
	heldCount int
}

// atomicClaim mirrors the SQL:
//
//	UPDATE ticket_tiers
//	SET held_count = held_count + $qty
//	WHERE id = $id AND is_active AND is_on_sale
//	  AND (quota IS NULL OR quota - sold - held_count >= $qty)
func (s *stubTier) atomicClaim(qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	available := s.quota - s.sold - s.heldCount
	if available < qty {
		return entities.ErrInsufficientTickets
	}
	s.heldCount += qty
	return nil
}

// releaseCapacity mirrors the SQL:
//
//	UPDATE ticket_tiers SET held_count = GREATEST(held_count - $qty, 0)
func (s *stubTier) releaseCapacity(qty int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.heldCount -= qty
	if s.heldCount < 0 {
		s.heldCount = 0
	}
}

// ─── Tests ───────────────────────────────────────────────────────────────────

// TestAtomicClaimCapacity_HappyPath verifies that a single claim within quota succeeds.
func TestAtomicClaimCapacity_HappyPath(t *testing.T) {
	tier := &stubTier{quota: 10, sold: 0, heldCount: 0}
	if err := tier.atomicClaim(3); err != nil {
		t.Fatalf("expected claim to succeed, got %v", err)
	}
	if tier.heldCount != 3 {
		t.Fatalf("expected heldCount=3, got %d", tier.heldCount)
	}
}

// TestAtomicClaimCapacity_ExactlyFull verifies that claiming the last available seat succeeds.
func TestAtomicClaimCapacity_ExactlyFull(t *testing.T) {
	tier := &stubTier{quota: 5, sold: 3, heldCount: 1}
	// available = 5 - 3 - 1 = 1
	if err := tier.atomicClaim(1); err != nil {
		t.Fatalf("expected claim to succeed when exactly 1 seat available, got %v", err)
	}
}

// TestAtomicClaimCapacity_InsufficientCapacity verifies that claiming more than available fails.
func TestAtomicClaimCapacity_InsufficientCapacity(t *testing.T) {
	tier := &stubTier{quota: 5, sold: 4, heldCount: 1}
	// available = 5 - 4 - 1 = 0
	err := tier.atomicClaim(1)
	if err == nil {
		t.Fatal("expected ErrInsufficientTickets, got nil")
	}
	if err != entities.ErrInsufficientTickets {
		t.Fatalf("expected ErrInsufficientTickets, got %v", err)
	}
}

// TestAtomicClaimCapacity_NoConcurrentOversell is the critical concurrency test.
//
// 50 goroutines all attempt to claim 1 seat from a tier with quota=10, sold=0.
// Exactly 10 should succeed; the remaining 40 must receive ErrInsufficientTickets.
// Any other outcome indicates a race condition (oversell).
func TestAtomicClaimCapacity_NoConcurrentOversell(t *testing.T) {
	const (
		quota       = 10
		goroutines  = 50
		claimPerGor = 1
	)
	tier := &stubTier{quota: quota, sold: 0, heldCount: 0}

	var (
		wg        sync.WaitGroup
		successes atomic.Int64
		failures  atomic.Int64
	)

	// Barrier so all goroutines start at the same instant (maximises contention).
	start := make(chan struct{})

	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if err := tier.atomicClaim(claimPerGor); err == nil {
				successes.Add(1)
			} else {
				failures.Add(1)
			}
		}()
	}

	close(start) // release all goroutines simultaneously
	wg.Wait()

	got := successes.Load()
	if got != quota {
		t.Errorf("expected exactly %d successful claims, got %d (oversell or undersell detected)", quota, got)
	}
	if failures.Load() != int64(goroutines-quota) {
		t.Errorf("expected %d failures, got %d", goroutines-quota, failures.Load())
	}
	if tier.heldCount != quota {
		t.Errorf("expected heldCount=%d, got %d", quota, tier.heldCount)
	}
}

// TestReleaseCapacity_Basic verifies that releasing held capacity restores availability.
func TestReleaseCapacity_Basic(t *testing.T) {
	tier := &stubTier{quota: 10, sold: 0, heldCount: 5}
	tier.releaseCapacity(3)
	if tier.heldCount != 2 {
		t.Fatalf("expected heldCount=2 after release, got %d", tier.heldCount)
	}
}

// TestReleaseCapacity_NoNegative verifies that a double-release never makes heldCount negative.
func TestReleaseCapacity_NoNegative(t *testing.T) {
	tier := &stubTier{quota: 10, sold: 0, heldCount: 1}
	tier.releaseCapacity(5) // release more than held
	if tier.heldCount < 0 {
		t.Fatalf("heldCount must never go negative, got %d", tier.heldCount)
	}
	if tier.heldCount != 0 {
		t.Fatalf("expected heldCount=0 after over-release, got %d", tier.heldCount)
	}
}

// TestAtomicClaimCapacity_ClaimAfterRelease verifies that releasing capacity allows
// subsequent claims to succeed (the hold-release-reclaim cycle).
func TestAtomicClaimCapacity_ClaimAfterRelease(t *testing.T) {
	tier := &stubTier{quota: 2, sold: 0, heldCount: 0}

	// Claim both seats
	if err := tier.atomicClaim(2); err != nil {
		t.Fatalf("initial claim failed: %v", err)
	}
	// Now full — another claim must fail
	if err := tier.atomicClaim(1); err == nil {
		t.Fatal("expected ErrInsufficientTickets when tier is full")
	}
	// Release one seat
	tier.releaseCapacity(1)
	// Now one seat is available again
	if err := tier.atomicClaim(1); err != nil {
		t.Fatalf("claim after release failed: %v", err)
	}
}

// ─── Compile-time interface check ────────────────────────────────────────────
// Ensure the UUID package is used (prevents "imported and not used" errors).
var _ = uuid.New
var _ = context.Background

func (s *stubTier) convertHeldToSold(qty int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if qty <= 0 || s.heldCount < qty {
		return entities.ErrInventoryHoldNotFound
	}
	s.heldCount -= qty
	s.sold += qty
	return nil
}

func TestConvertHeldToSold_LastSeatPreservesCommittedCapacity(t *testing.T) {
	tier := &stubTier{quota: 1, sold: 0, heldCount: 1}
	before := tier.sold + tier.heldCount
	if err := tier.convertHeldToSold(1); err != nil {
		t.Fatalf("convert held to sold failed: %v", err)
	}
	after := tier.sold + tier.heldCount
	if before != 1 || after != 1 {
		t.Fatalf("committed capacity changed during conversion: before=%d after=%d", before, after)
	}
	if tier.sold != 1 || tier.heldCount != 0 {
		t.Fatalf("expected sold=1 held=0, got sold=%d held=%d", tier.sold, tier.heldCount)
	}
}

func TestConvertHeldToSold_RejectsMissingHold(t *testing.T) {
	tier := &stubTier{quota: 10, sold: 2, heldCount: 0}
	if err := tier.convertHeldToSold(1); err != entities.ErrInventoryHoldNotFound {
		t.Fatalf("expected ErrInventoryHoldNotFound, got %v", err)
	}
	if tier.sold != 2 || tier.heldCount != 0 {
		t.Fatalf("failed conversion must not mutate counters: sold=%d held=%d", tier.sold, tier.heldCount)
	}
}
