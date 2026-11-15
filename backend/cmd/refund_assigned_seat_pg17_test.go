//go:build integration

package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
)

func TestAssignedSeatRefundNeverReopensRedeemedSeatPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(5)
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	orgID, eventID, tierID := uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(eventID.String(), "-", "")
	if _, err := db.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Refund Seats "+suffix[:8], "refund-seats-"+suffix[:12],
		suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO events(id,organizer_id,name,slug,event_date,venue_name,venue_address,venue_city,venue_country,venue_capacity) "+
			"VALUES($1,$2,$3,$4,now()+interval '7 days','Synthetic Venue','1 Test Way','Lagos','Nigeria',2)",
		eventID, orgID, "Refund Seats "+suffix[:8], "refund-seat-event-"+suffix[:12]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"INSERT INTO ticket_tiers(id,event_id,name,price,quota,is_active,is_on_sale,sold,held_count,seating_type) "+
			"VALUES($1,$2,'Assigned',2500,2,true,true,2,0,'assigned')",
		tierID, eventID); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(eventID.String(), "assigned-refund@uduxpass.test")
	order.TotalAmount = 5000
	order.MarkPaid()
	if err := manager.Orders().Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	line := entities.NewOrderLine(order.ID, tierID, 2, 2500)
	if err := manager.OrderLines().Create(ctx, line); err != nil {
		t.Fatal(err)
	}
	activeID, redeemedID, activeSeatID, consumedSeatID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, record := range []struct {
		ticketID uuid.UUID
		seatID   uuid.UUID
		status   string
		label    string
		seatNum  int
	}{
		{activeID, activeSeatID, "active", "A-1", 1},
		{redeemedID, consumedSeatID, "redeemed", "A-2", 2},
	} {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO seats(id,event_id,ticket_tier_id,section_label,row_label,seat_number,label,status,order_id) "+
				"VALUES($1,$2,$3,'A','A',$4,$5,'sold',$6)",
			record.seatID, eventID, tierID, record.seatNum, record.label, order.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx,
			"INSERT INTO tickets(id,order_line_id,serial_number,qr_code_data,status,order_id,ticket_tier_id,seat_id,seat_label) "+
				"VALUES($1,$2,$3,$4,CAST($5 AS ticket_status),$6,$7,$8,$9)",
			record.ticketID, line.ID, "TIX-REF-"+record.ticketID.String()[:10], "synthetic-qr-"+record.ticketID.String(),
			record.status, order.ID, tierID, record.seatID, record.label); err != nil {
			t.Fatal(err)
		}
	}

	// Financial refund custody must see Tickets even if an Event or Tier was
	// soft-disabled after purchase. Public discovery filters are not allowed
	// to hide financial records from an authoritative refund transaction.
	if _, err := db.ExecContext(ctx,
		"UPDATE ticket_tiers SET is_active=false WHERE id=$1", tierID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		"UPDATE events SET is_active=false WHERE id=$1", eventID); err != nil {
		t.Fatal(err)
	}

	tx, err := manager.UnitOfWork().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	tickets, err := tx.Tickets().GetByOrderForUpdate(tx.Context(), order.ID)
	if err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if len(tickets) != 2 {
		_ = tx.Rollback()
		t.Fatalf("locked %d tickets, expected 2", len(tickets))
	}
	scanResult := make(chan error, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanResult <- manager.Tickets().MarkRedeemed(ctx, activeID, "scanner-race")
	}()
	// The ticket lock prevents the other connection's active->redeemed UPDATE
	// from committing until the refund finalizes or rolls back.
	time.Sleep(120 * time.Millisecond)
	active := make([]uuid.UUID, 0, 1)
	for _, ticket := range tickets {
		if ticket.Status == entities.TicketStatusActive {
			active = append(active, *ticket.SeatID)
		}
		if err := tx.Tickets().MarkVoided(tx.Context(), ticket.ID); err != nil {
			_ = tx.Rollback()
			t.Fatal(err)
		}
	}
	if err := tx.TicketTiers().DecrementSold(tx.Context(), tierID, 1); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Seats().ReleaseByIDsForOrder(tx.Context(), order.ID, active); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if err := <-scanResult; err == nil {
		t.Fatal("Scanner redeemed a ticket after refund atomically voided it")
	}
	var available, stillSold int
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM seats WHERE id=$1 AND status='available' AND order_id IS NULL",
		activeSeatID).Scan(&available); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT count(*) FROM seats WHERE id=$1 AND status='sold' AND order_id=$2",
		consumedSeatID, order.ID).Scan(&stillSold); err != nil {
		t.Fatal(err)
	}
	var sold, held int
	var committed int64
	if err := db.QueryRowContext(ctx,
		"SELECT sold,held_count FROM ticket_tiers WHERE id=$1", tierID).Scan(&sold, &held); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx,
		"SELECT committed FROM uduxpass_event_capacity_authority WHERE event_id=$1",
		eventID).Scan(&committed); err != nil {
		t.Fatal(err)
	}
	if available != 1 || stillSold != 1 || sold != 1 || held != 0 || committed != 1 {
		t.Fatalf("refund/seat ledger divergence available=%d consumed=%d sold=%d held=%d committed=%d",
			available, stillSold, sold, held, committed)
	}
	t.Log(fmt.Sprintf("PG17 locked refund/Scanner race preserved consumed physical seat %s", consumedSeatID))
}
