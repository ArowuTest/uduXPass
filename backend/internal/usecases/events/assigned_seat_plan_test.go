package events

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestAssignedSeatLayoutStreamsTwoHundredThousandWithoutFullHeapSlice(t *testing.T) {
	for _, tc := range []struct {
		name        string
		layout      *SeatLayoutRequest
		first, last string
	}{
		{"flat", &SeatLayoutRequest{SectionLabel: "Arena", FlatCount: 200000},
			"ARENA-1", "ARENA-200000"},
		{"rowed", &SeatLayoutRequest{SectionLabel: "VIP", RowCount: 1000, SeatsPerRow: 200},
			"VIP-A-1", "VIP-ALL-200"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := planAssignedSeats(tc.name, tc.layout)
			if err != nil {
				t.Fatal(err)
			}
			if plan.total != 200000 {
				t.Fatalf("plan total=%d", plan.total)
			}
			var count, batches, peak int
			var first, last string
			err = plan.eachBatch(context.Background(), uuid.New(), uuid.New(), func(rows []*entities.Seat) error {
				batches++
				if len(rows) > peak {
					peak = len(rows)
				}
				if len(rows) > seatGenerationBatchSize {
					t.Fatalf("unbounded batch len=%d", len(rows))
				}
				for _, seat := range rows {
					if count == 0 {
						first = seat.Label
					}
					last = seat.Label
					if seat.Status != entities.SeatStatusAvailable || seat.ID == uuid.Nil || seat.SeatNumber <= 0 {
						t.Fatalf("invalid canonical Seat %+v", seat)
					}
					count++
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if count != 200000 || batches != 200 || peak > 1000 ||
				first != tc.first || last != tc.last {
				t.Fatalf("stream mismatch count=%d batches=%d peak=%d first=%s last=%s", count, batches, peak, first, last)
			}
		})
	}
}

func TestAssignedSeatLayoutRejectsContradictoryUnsafePlans(t *testing.T) {
	for _, tc := range []struct {
		name   string
		layout *SeatLayoutRequest
	}{
		{"nil layout", nil},
		{"empty", &SeatLayoutRequest{}},
		{"flat negative", &SeatLayoutRequest{FlatCount: -1}},
		{"flat and row", &SeatLayoutRequest{FlatCount: 3, RowCount: 2, SeatsPerRow: 1}},
		{"flat overflow", &SeatLayoutRequest{FlatCount: math.MaxInt32 + 1}},
		{"row total overflows", &SeatLayoutRequest{RowCount: math.MaxInt32, SeatsPerRow: 2}},
		{"row no seats", &SeatLayoutRequest{RowCount: 10}},
		{"row duplicate", &SeatLayoutRequest{Rows: []string{"A", "a"}, SeatsPerRow: 2}},
		{"row blank", &SeatLayoutRequest{Rows: []string{"A", " "}, SeatsPerRow: 2}},
		{"row label exceeds column", &SeatLayoutRequest{Rows: []string{strings.Repeat("L", 21)}, SeatsPerRow: 2}},
		{"mixed row source", &SeatLayoutRequest{Rows: []string{"A"}, RowCount: 2, SeatsPerRow: 2}},
		{"section exceeds column", &SeatLayoutRequest{SectionLabel: strings.Repeat("S", 61), FlatCount: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := planAssignedSeats("Tier", tc.layout); err == nil {
				t.Fatal("unsafe assigned-seat layout passed validation")
			}
		})
	}
}

func TestAssignedSeatStreamHonorsCancellationAndSinkFailure(t *testing.T) {
	plan, err := planAssignedSeats("Arena", &SeatLayoutRequest{FlatCount: 200000})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	commits := 0
	if err := plan.eachBatch(ctx, uuid.New(), uuid.New(), func(rows []*entities.Seat) error {
		commits++
		return nil
	}); !errors.Is(err, context.Canceled) || commits != 0 {
		t.Fatalf("cancelled seat generator created rows commits=%d err=%v", commits, err)
	}
	stop := errors.New("synthetic repository batch rejection")
	err = plan.eachBatch(context.Background(), uuid.New(), uuid.New(), func(rows []*entities.Seat) error {
		commits++
		if commits == 3 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || commits != 3 {
		t.Fatalf("seat sink failure was ignored commits=%d err=%v", commits, err)
	}
}
