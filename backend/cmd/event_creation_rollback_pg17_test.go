//go:build integration

package main

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/usecases/events"
)

func TestRejectedAssignedSeatLayoutRollsBackEventCreationPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	orgID := uuid.New()
	suffix := strings.ReplaceAll(orgID.String(), "-", "")
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Rollback PG17 "+suffix[:8], "rollback-pg17-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	defer raw.Exec("DELETE FROM organizers WHERE id=$1", orgID)
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	// One pooled connection makes leaked transactions observable as a time-out
	// on the very next valid repository operation.
	manager.GetDB().SetMaxOpenConns(1)
	svc := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(),
		manager.TicketTiers(), manager.UnitOfWork(), nil)
	failedSlug := "bad-seat-layout-" + suffix[:12]
	invalid := &events.CreateEventRequest{
		OrganizerID: orgID, Name: "Invalid Assigned Seating",
		Slug: failedSlug, EventDate: time.Now().Add(7 * 24 * time.Hour),
		VenueName: "Synthetic Venue", VenueAddress: "1 Synthetic Way",
		VenueCity: "Lagos", VenueCountry: "Nigeria",
		TicketTiers: []events.TicketTierRequest{{
			Name: "Assigned", Price: 2500, Quota: 1,
			SeatingType: "assigned",
			SeatLayout:  &events.SeatLayoutRequest{SectionLabel: "A"},
		}},
	}
	if _, err := svc.CreateEvent(ctx, invalid); err == nil {
		t.Fatal("invalid assigned-seat layout unexpectedly succeeded")
	}
	checkCtx, checkCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer checkCancel()
	var stored int
	if err := manager.GetDB().QueryRowxContext(checkCtx,
		"SELECT count(*) FROM events WHERE organizer_id=$1 AND slug=$2", orgID, failedSlug).Scan(&stored); err != nil {
		t.Fatalf("invalid create left transaction/connection locked: %v", err)
	}
	if stored != 0 {
		t.Fatalf("invalid tier layout left %d Event rows", stored)
	}

	// Invalid multi-tier physical overlap and venue-size mismatch must be
	// rejected in preflight, without beginning a transaction or inserting
	// Event/Tier/Seat rows.
	for _, bad := range []struct {
		slug     string
		capacity int
		tiers    []events.TicketTierRequest
	}{
		{
			slug: "duplicate-seat-section-" + suffix[:12], capacity: 20,
			tiers: []events.TicketTierRequest{
				{Name: "Early VIP", SeatingType: entities.SeatingTypeAssigned,
					SeatLayout: &events.SeatLayoutRequest{SectionLabel: "VIP", FlatCount: 2}},
				{Name: "Late VIP", SeatingType: entities.SeatingTypeAssigned,
					SeatLayout: &events.SeatLayoutRequest{SectionLabel: "VIP", FlatCount: 2}},
			},
		},
		{
			slug: "venue-too-small-" + suffix[:12], capacity: 1,
			tiers: []events.TicketTierRequest{{
				Name: "Assigned", SeatingType: entities.SeatingTypeAssigned,
				SeatLayout: &events.SeatLayoutRequest{SectionLabel: "Arena", FlatCount: 2},
			}},
		},
	} {
		badRequest := &events.CreateEventRequest{
			OrganizerID: orgID, Name: "Unsafe Physical Seat Plan", Slug: bad.slug,
			EventDate: time.Now().Add(7 * 24 * time.Hour),
			VenueName: "Synthetic Venue", VenueAddress: "1 Synthetic Way",
			VenueCity: "Lagos", VenueCountry: "Nigeria",
			VenueCapacity: &bad.capacity, TicketTiers: bad.tiers,
		}
		if _, err := svc.CreateEvent(ctx, badRequest); err == nil {
			t.Fatalf("unsafe physical seat plan %s passed preflight", bad.slug)
		}
		if err := manager.GetDB().QueryRowxContext(checkCtx,
			"SELECT count(*) FROM events WHERE organizer_id=$1 AND slug=$2",
			orgID, bad.slug).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != 0 {
			t.Fatalf("unsafe physical layout %s left %d Event rows", bad.slug, stored)
		}
	}

	// The same one-connection pool must still be able to create and commit a
	// valid GA Event, proving rollback is unconditional for shadowed errors.
	goodSlug := "after-rollback-" + suffix[:12]
	good := &events.CreateEventRequest{
		OrganizerID: orgID, Name: "After Rollback", Slug: goodSlug,
		EventDate: time.Now().Add(7 * 24 * time.Hour),
		VenueName: "Synthetic Venue", VenueAddress: "1 Synthetic Way",
		VenueCity: "Lagos", VenueCountry: "Nigeria",
		TicketTiers: []events.TicketTierRequest{{Name: "GA", Price: 2500, Quota: 3}},
	}
	response, err := svc.CreateEvent(ctx, good)
	if err != nil {
		t.Fatalf("valid CreateEvent blocked after rejected layout: %v", err)
	}
	if response == nil || response.Event == nil {
		t.Fatal("valid Event not returned")
	}
	if err := manager.GetDB().QueryRowxContext(ctx,
		"SELECT count(*) FROM events WHERE organizer_id=$1 AND slug=$2", orgID, goodSlug).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 1 {
		t.Fatalf("GA Event was not committed, count=%d", stored)
	}
	var tierID uuid.UUID
	if err := manager.GetDB().QueryRowxContext(ctx,
		"SELECT id FROM ticket_tiers WHERE event_id=$1", response.Event.ID).Scan(&tierID); err != nil {
		t.Fatal(err)
	}
	if err := manager.TicketTiers().AtomicClaimCapacity(ctx, tierID, 2); err != nil {
		t.Fatal(err)
	}
	tier, err := manager.TicketTiers().GetByID(ctx, tierID)
	if err != nil {
		t.Fatal(err)
	}
	if tier.Quota != 3 || tier.Sold != 0 || tier.HeldCount != 2 {
		t.Fatalf("canonical repository lost held inventory: %+v", tier)
	}
	if err := manager.TicketTiers().ReleaseCapacity(ctx, tierID, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"DELETE FROM ticket_tiers WHERE event_id=$1", response.Event.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"DELETE FROM events WHERE organizer_id=$1 AND slug=$2", orgID, goodSlug); err != nil {
		t.Fatal(err)
	}
	t.Log("PG17 invalid layout rolled back Event+ledger and returned DB connection")
}
