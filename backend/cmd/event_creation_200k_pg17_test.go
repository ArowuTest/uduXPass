//go:build integration

package main

import (
	"context"
	"database/sql"
	"fmt"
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

func TestAssignedTierPhysicalTwoHundredThousandSeatsPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
	defer cancel()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	org := uuid.New()
	suffix := strings.ReplaceAll(org.String(), "-", "")
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		org, "Large Seating "+suffix[:8], "large-seats-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = raw.Exec("DELETE FROM organizers WHERE id=$1", org) })

	service := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(),
		manager.TicketTiers(), manager.UnitOfWork(), nil)
	capacity := 200000
	created := time.Now()
	response, err := service.CreateEvent(ctx, &events.CreateEventRequest{
		OrganizerID: org,
		Name:        "200K Assigned Seats " + suffix[:8],
		Slug:        "large-assigned-" + suffix[:12],
		EventDate:   time.Now().Add(7 * 24 * time.Hour),
		VenueName:   "Synthetic 200K", VenueAddress: "1 Synthetic Way",
		VenueCity: "Lagos", VenueCountry: "Nigeria",
		VenueCapacity: &capacity, Status: entities.EventStatusDraft,
		TicketTiers: []events.TicketTierRequest{{
			Name: "Arena", Price: 2500, SeatingType: entities.SeatingTypeAssigned,
			SeatLayout: &events.SeatLayoutRequest{SectionLabel: "Arena", FlatCount: capacity},
		}},
	})
	if err != nil {
		t.Fatalf("atomic large assigned-seat CreateEvent: %v", err)
	}
	if response == nil || response.Event == nil {
		t.Fatal("committed Event missing from response")
	}
	t.Cleanup(func() { _, _ = raw.Exec("DELETE FROM events WHERE id=$1", response.Event.ID) })
	var tierID uuid.UUID
	var quota, sold, held int
	if err := raw.QueryRowContext(ctx,
		"SELECT id,quota,sold,held_count FROM ticket_tiers WHERE event_id=$1",
		response.Event.ID).Scan(&tierID, &quota, &sold, &held); err != nil {
		t.Fatal(err)
	}
	var count, distinct int
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*),count(DISTINCT label) FROM seats WHERE ticket_tier_id=$1",
		tierID).Scan(&count, &distinct); err != nil {
		t.Fatal(err)
	}
	var first, last int
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FILTER (WHERE label='ARENA-1'),count(*) FILTER (WHERE label='ARENA-200000') FROM seats WHERE event_id=$1",
		response.Event.ID).Scan(&first, &last); err != nil {
		t.Fatal(err)
	}
	var committed int64
	if err := raw.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1",
		response.Event.ID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := raw.QueryRowContext(ctx,
		"SELECT status::text FROM events WHERE id=$1",
		response.Event.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if count != capacity || distinct != capacity || quota != capacity || sold != 0 || held != 0 ||
		first != 1 || last != 1 || committed != 0 || status != "draft" {
		t.Fatalf("physical large layout drift seats=%d unique=%d quota=%d sold=%d held=%d first=%d last=%d committed=%d status=%s",
			count, distinct, quota, sold, held, first, last, committed, status)
	}
	t.Log(fmt.Sprintf("PG17 200K physical assigned seating committed atomically and bounded in memory: %s", time.Since(created)))
}
