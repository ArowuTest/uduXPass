package entities

import (
	"testing"
	"time"
)

func TestPublicVisibilityAndSaleBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	start, end := now.Add(time.Hour), now.Add(2*time.Hour)
	event := Event{IsActive: true, EventDate: now.Add(24 * time.Hour), SaleStart: &start, SaleEnd: &end}
	for _, status := range []EventStatus{EventStatusDraft, EventStatusCancelled, "unknown"} {
		event.Status = status
		if event.VisibleToPublic(now, 30) || event.CheckReservationWindow(start) == nil {
			t.Fatalf("exposed %s", status)
		}
	}
	for _, status := range []EventStatus{EventStatusSoldOut, EventStatusCompleted} {
		event.Status = status
		if !event.VisibleToPublic(now, 30) || event.CheckReservationWindow(start) == nil {
			t.Fatalf("bad visibility for %s", status)
		}
	}
	for _, status := range []EventStatus{EventStatusPublished, EventStatusOnSale} {
		event.Status = status
		if !event.VisibleToPublic(now, 30) || event.CheckReservationWindow(now) != ErrEventSalePending || event.CheckReservationWindow(start) != nil || event.CheckReservationWindow(end) != ErrEventExpired {
			t.Fatalf("bad sale window for %s", status)
		}
	}
	event.SaleEnd = nil
	if event.CheckReservationWindow(event.EventDate) != ErrEventExpired {
		t.Fatal("event end did not close sales")
	}
	event.EventDate = now.AddDate(0, 0, -32)
	if event.VisibleToPublic(now, 30) {
		t.Fatal("archive exposed")
	}
	event.EventEndDate = &end
	if !event.VisibleToPublic(now, 30) {
		t.Fatal("multi-day event archived early")
	}
	event.IsActive = false
	if event.VisibleToPublic(now, 30) || event.CheckReservationWindow(start) == nil {
		t.Fatal("disabled event exposed")
	}
}
