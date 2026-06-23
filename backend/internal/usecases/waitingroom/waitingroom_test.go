package waitingroom

import (
	"context"
	"testing"
)

func TestMemoryStore_FIFOAdmission(t *testing.T) {
	ctx := context.Background()
	s := newMemoryStore()
	// Three users join in order.
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.Join(ctx, "evt", id, 0); err != nil {
			t.Fatalf("join %s: %v", id, err)
		}
	}
	// a is rank 0, c is rank 2.
	if snap, _ := s.Snapshot(ctx, "evt", "a"); snap.Rank != 0 || snap.Total != 3 {
		t.Fatalf("a: got rank=%d total=%d, want 0/3", snap.Rank, snap.Total)
	}
	if snap, _ := s.Snapshot(ctx, "evt", "c"); snap.Rank != 2 {
		t.Fatalf("c: got rank=%d, want 2", snap.Rank)
	}
	// Re-join must not change position (idempotent).
	if snap, _ := s.Join(ctx, "evt", "a", 0); snap.Rank != 0 {
		t.Fatalf("re-join moved a to rank %d", snap.Rank)
	}
	// Advance admission by 2 → ranks 0 and 1 are admitted, rank 2 is not.
	if err := s.Advance(ctx, "evt", 2); err != nil {
		t.Fatalf("advance: %v", err)
	}
	snap, _ := s.Snapshot(ctx, "evt", "a")
	if !(snap.Rank >= 0 && snap.Rank < snap.Admitted) {
		t.Fatalf("a should be admitted: rank=%d admitted=%d", snap.Rank, snap.Admitted)
	}
	snapC, _ := s.Snapshot(ctx, "evt", "c")
	if snapC.Rank < snapC.Admitted {
		t.Fatalf("c should NOT be admitted yet: rank=%d admitted=%d", snapC.Rank, snapC.Admitted)
	}
}

func TestEntryToken_RoundTripAndScoping(t *testing.T) {
	svc := New(nil, nil, "test-secret-key") // nil redis → memory; nil cfg → defaults
	ctx := context.Background()
	tok := svc.issueToken(ctx, "event-1", "user-1")

	if !svc.ValidateToken(tok, "event-1", "user-1") {
		t.Fatal("valid token rejected")
	}
	// Wrong event or user must fail (no cross-event / cross-user reuse).
	if svc.ValidateToken(tok, "event-2", "user-1") {
		t.Fatal("token accepted for wrong event")
	}
	if svc.ValidateToken(tok, "event-1", "user-2") {
		t.Fatal("token accepted for wrong user")
	}
	// Tampered token must fail.
	if svc.ValidateToken(tok+"x", "event-1", "user-1") {
		t.Fatal("tampered token accepted")
	}
}

func TestService_DisabledWhenNoConfig(t *testing.T) {
	svc := New(nil, nil, "s")
	if svc.Enabled(context.Background(), "any-event") {
		t.Fatal("waiting room must be disabled when cfg is nil")
	}
	// Status on a disabled room reports admitted (no gating).
	st, err := svc.Status(context.Background(), "any-event", "user-1")
	if err != nil || !st.Admitted || st.Enabled {
		t.Fatalf("disabled room should be admitted/!enabled, got %+v err=%v", st, err)
	}
}
