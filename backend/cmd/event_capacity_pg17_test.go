//go:build integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database/postgres"
)

func TestEventVenueCapacityAuthorityPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict migrations: %v", err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)

	orgID, eventID, tierA, tierB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	_, err = db.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Capacity PG17 "+suffix[:8], "capacity-pg17-"+suffix[:12], suffix[:12]+"@uduxpass.test")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_, _ = db.Exec("DELETE FROM ticket_tiers WHERE event_id=$1", eventID)
		_, _ = db.Exec("DELETE FROM events WHERE id=$1", eventID)
		_, _ = db.Exec("DELETE FROM organizers WHERE id=$1", orgID)
	}()

	_, err = db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days',$5,$6,$7,$8,2)",
		eventID, orgID, "Capacity race "+suffix[:8], "capacity-race-"+suffix[:12],
		"Test Venue", "1 Test Way", "Lagos", "Nigeria")
	if err != nil {
		t.Fatal(err)
	}
	for id, name := range map[uuid.UUID]string{tierA: "A", tierB: "B"} {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count) "+
				"VALUES($1,$2,$3,1000,2,true,true,0,0)",
			id, eventID, name); err != nil {
			t.Fatal(err)
		}
	}

	repo := postgres.NewTicketTierRepository(sqlx.NewDb(db, "postgres"))
	assertTiers := func(wantA, wantB int) {
		t.Helper()
		want := map[uuid.UUID]int{tierA: wantA, tierB: wantB}
		for _, load := range []func(context.Context, uuid.UUID) ([]*entities.TicketTier, error){repo.GetActiveByEvent, repo.GetByEvent} {
			tiers, err := load(ctx, eventID)
			if err != nil || len(tiers) != 2 {
				t.Fatalf("load tier availability: %v count=%d", err, len(tiers))
			}
			for _, tier := range tiers {
				if tier.Available == nil || *tier.Available != want[tier.ID] || tier.GetAvailableQuantity() != want[tier.ID] {
					t.Fatalf("tier %s got %d, want %d", tier.Name, tier.GetAvailableQuantity(), want[tier.ID])
				}
			}
		}
		rows, err := repo.GetAvailability(ctx, eventID)
		if err != nil || len(rows) != 2 {
			t.Fatalf("load availability summary: %v count=%d", err, len(rows))
		}
		for _, row := range rows {
			if row.Available != want[row.TicketTierID] || (row.SaleStatus == "sold_out") != (row.Available == 0) {
				t.Fatalf("availability for %s: got %d (%s), want %d", row.Name, row.Available, row.SaleStatus, want[row.TicketTierID])
			}
		}
	}
	assertCommitted := func(want int64) {
		t.Helper()
		var got int64
		if err := db.QueryRowContext(ctx,
			"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1",
			eventID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("event committed=%d want=%d", got, want)
		}
	}
	assertCommitted(0)
	assertTiers(2, 2)

	tx1, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx1.ExecContext(ctx,
		"UPDATE ticket_tiers SET held_count=held_count+2 WHERE id=$1", tierA); err != nil {
		_ = tx1.Rollback()
		t.Fatal(err)
	}

	type raceResult struct{ err error }
	result := make(chan raceResult, 1)
	go func() {
		tx2, beginErr := db.BeginTx(context.Background(), nil)
		if beginErr != nil {
			result <- raceResult{beginErr}
			return
		}
		defer tx2.Rollback()
		_, updateErr := tx2.Exec(
			"UPDATE ticket_tiers SET held_count=held_count+1 WHERE id=$1", tierB)
		if updateErr == nil {
			updateErr = tx2.Commit()
		}
		result <- raceResult{updateErr}
	}()

	time.Sleep(150 * time.Millisecond)
	if err := tx1.Commit(); err != nil {
		t.Fatal(err)
	}
	raced := <-result
	if raced.err == nil {
		t.Fatal("cross-tier claim oversold finite venue capacity")
	}
	var pqErr *pq.Error
	if !errors.As(raced.err, &pqErr) || pqErr.Code != "23514" || pqErr.Constraint != "events_venue_capacity_commitment_floor" {
		t.Fatalf("unexpected cross-tier rejection: %v", raced.err)
	}
	assertCommitted(2)
	assertTiers(0, 0)

	if _, err := db.ExecContext(ctx,
		"UPDATE ticket_tiers SET held_count=held_count-1 WHERE id=$1", tierA); err != nil {
		t.Fatal(err)
	}
	assertCommitted(1)
	assertTiers(1, 1)
	if _, err := db.ExecContext(ctx,
		"UPDATE ticket_tiers SET held_count=held_count+1 WHERE id=$1", tierB); err != nil {
		t.Fatal(err)
	}
	assertCommitted(2)
	assertTiers(0, 0)

	if _, err := db.ExecContext(ctx,
		"UPDATE ticket_tiers SET held_count=held_count-1, sold=sold+1 WHERE id=$1 AND held_count>=1", tierA); err != nil {
		t.Fatalf("last-seat held-to-sold conversion failed: %v", err)
	}
	assertCommitted(2)
	assertTiers(0, 0)

	if _, err := db.ExecContext(ctx,
		"UPDATE events SET venue_capacity=1 WHERE id=$1", eventID); err == nil {
		t.Fatal("venue capacity was lowered below committed inventory")
	} else {
		var capErr *pq.Error
		if !errors.As(err, &capErr) || capErr.Code != "23514" || capErr.Constraint != "events_venue_capacity_commitment_floor" {
			t.Fatalf("unexpected capacity-floor rejection: %v", err)
		}
	}
	assertCommitted(2)
	assertTiers(0, 0)

	if _, err := db.ExecContext(ctx,
		"UPDATE events SET venue_capacity=3 WHERE id=$1", eventID); err != nil {
		t.Fatalf("safe capacity increase failed: %v", err)
	}

	if _, err := db.ExecContext(ctx,
		"UPDATE ticket_tiers SET held_count=held_count-1 WHERE id=$1", tierB); err != nil {
		t.Fatal(err)
	}
	assertCommitted(1)

	assertTiers(1, 2)
	var capacity int
	var committed int64
	if err := db.QueryRowContext(ctx,
		"SELECT capacity,committed FROM uduxpass_event_capacity_authority WHERE event_id=$1",
		eventID).Scan(&capacity, &committed); err != nil {
		t.Fatal(err)
	}
	if capacity != 3 || committed != 1 {
		t.Fatalf("final capacity authority mismatch capacity=%d committed=%d", capacity, committed)
	}

	t.Log(fmt.Sprintf("PG17 event capacity authority PASS event=%s capacity=%d committed=%d", eventID, capacity, committed))
}
