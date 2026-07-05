package entities

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func newValidEvent(t *testing.T, eventDate time.Time) *Event {
	t.Helper()
	e := NewEvent(uuid.New(), "Test Event", "test-event", eventDate, "Venue", "1 Main St", "Lagos", "Nigeria")
	return e
}

// ─── EffectiveEndDate ────────────────────────────────────────────────────────

func TestEffectiveEndDate_FallsBackToEventDateWhenUnset(t *testing.T) {
	start := time.Now().Add(48 * time.Hour)
	e := newValidEvent(t, start)

	if got := e.EffectiveEndDate(); !got.Equal(start) {
		t.Fatalf("expected EffectiveEndDate to fall back to EventDate %v, got %v", start, got)
	}
}

func TestEffectiveEndDate_UsesExplicitEndDateWhenSet(t *testing.T) {
	start := time.Now().Add(48 * time.Hour)
	end := start.Add(72 * time.Hour) // 3-day festival
	e := newValidEvent(t, start)
	e.EventEndDate = &end

	if got := e.EffectiveEndDate(); !got.Equal(end) {
		t.Fatalf("expected EffectiveEndDate to use explicit EventEndDate %v, got %v", end, got)
	}
}

func TestEffectiveEndDate_MultiDayEventStillLiveAfterDayOne(t *testing.T) {
	// The exact scenario the owner flagged: a 3-day festival must not look
	// "over" just because day 1's date has passed.
	dayOneStart := time.Now().Add(-6 * time.Hour) // started 6h ago (day 1 underway)
	dayThreeEnd := time.Now().Add(66 * time.Hour)  // ends in ~3 days
	e := newValidEvent(t, dayOneStart)
	e.EventEndDate = &dayThreeEnd

	if e.EffectiveEndDate().Before(time.Now()) {
		t.Fatalf("multi-day event should not appear ended while EventEndDate is still in the future")
	}
}

// ─── Validate: end date vs start date ────────────────────────────────────────

func TestValidate_RejectsEndDateBeforeStartDate(t *testing.T) {
	start := time.Now().Add(48 * time.Hour)
	end := start.Add(-time.Hour) // before start
	e := newValidEvent(t, start)
	e.EventEndDate = &end

	err := e.Validate()
	if err == nil {
		t.Fatal("expected validation error when EventEndDate is before EventDate")
	}
}

func TestValidate_AllowsEndDateEqualToStartDate(t *testing.T) {
	start := time.Now().Add(48 * time.Hour)
	e := newValidEvent(t, start)
	e.EventEndDate = &start

	if err := e.Validate(); err != nil {
		t.Fatalf("expected end date equal to start date to be valid, got %v", err)
	}
}

func TestValidate_AllowsEndDateAfterStartDate(t *testing.T) {
	start := time.Now().Add(48 * time.Hour)
	end := start.Add(72 * time.Hour)
	e := newValidEvent(t, start)
	e.EventEndDate = &end

	if err := e.Validate(); err != nil {
		t.Fatalf("expected end date after start date to be valid, got %v", err)
	}
}

func TestValidate_AllowsNilEndDate(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))

	if err := e.Validate(); err != nil {
		t.Fatalf("expected nil EventEndDate to be valid (single-day event), got %v", err)
	}
}

// ─── CanBeEdited ──────────────────────────────────────────────────────────────

func TestCanBeEdited_TrueForFreshDraft(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))

	if !e.CanBeEdited() {
		t.Fatal("expected a fresh draft event to be editable")
	}
}

func TestCanBeEdited_FalseOnceSubmittedForReview(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))
	if err := e.SubmitForReview(); err != nil {
		t.Fatalf("expected SubmitForReview to succeed, got %v", err)
	}

	if e.CanBeEdited() {
		t.Fatal("expected event to lock for editing immediately on submission, not just once published")
	}
}

func TestCanBeEdited_FalseOncePublished(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))
	if err := e.Publish(); err != nil {
		t.Fatalf("expected Publish to succeed, got %v", err)
	}

	if e.CanBeEdited() {
		t.Fatal("expected published event to no longer be editable")
	}
}

// ─── SubmitForReview ──────────────────────────────────────────────────────────

func TestSubmitForReview_SucceedsOnDraft(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))

	if err := e.SubmitForReview(); err != nil {
		t.Fatalf("expected SubmitForReview on a draft to succeed, got %v", err)
	}
	if e.SubmittedForReviewAt == nil {
		t.Fatal("expected SubmittedForReviewAt to be set")
	}
	if !e.IsSubmittedForReview() {
		t.Fatal("expected IsSubmittedForReview to report true after submission")
	}
}

func TestSubmitForReview_FailsIfAlreadySubmitted(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))
	if err := e.SubmitForReview(); err != nil {
		t.Fatalf("expected first submission to succeed, got %v", err)
	}

	if err := e.SubmitForReview(); err == nil {
		t.Fatal("expected second SubmitForReview call to fail (already submitted)")
	}
}

func TestSubmitForReview_FailsOnNonDraftEvent(t *testing.T) {
	e := newValidEvent(t, time.Now().Add(48*time.Hour))
	if err := e.Publish(); err != nil {
		t.Fatalf("expected Publish to succeed, got %v", err)
	}

	if err := e.SubmitForReview(); err == nil {
		t.Fatal("expected SubmitForReview to fail on a non-draft (published) event")
	}
}
