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
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/infrastructure/database"
)

func TestHistoricalTicketAuditKeysetIncludesInactiveRecordsPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	orgID := uuid.New()
	suffix := strings.ReplaceAll(orgID.String(), "-", "")
	orgEmail := suffix[:12] + "@uduxpass.test"
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Auditor "+suffix[:8], "auditor-"+suffix[:12], orgEmail); err != nil {
		t.Fatal(err)
	}
	event := entities.NewEvent(orgID, "Event Export "+suffix[:8],
		"event-export-"+suffix[:12], time.Now().UTC().Add(7*24*time.Hour),
		"Export Venue", "1 Test Road", "Lagos", "Nigeria")
	if err := manager.Events().Create(ctx, event); err != nil {
		t.Fatal(err)
	}
	tier := entities.NewTicketTier(event.ID, "General Admission", 2000)
	if err := tier.SetQuota(400); err != nil {
		t.Fatal(err)
	}
	if err := manager.TicketTiers().Create(ctx, tier); err != nil {
		t.Fatal(err)
	}
	order := entities.NewOrder(event.ID.String(), "audit-export@uduxpass.test")
	order.TotalAmount = 0
	order.MarkPaid()
	if err := manager.Orders().Create(ctx, order); err != nil {
		t.Fatal(err)
	}
	line := entities.NewOrderLine(order.ID, tier.ID, 357, 0)
	if err := manager.OrderLines().Create(ctx, line); err != nil {
		t.Fatal(err)
	}
	tickets := make([]*entities.Ticket, 0, 357)
	for i := 0; i < 357; i++ {
		id := uuid.New()
		ticket := entities.NewTicket(line.ID,
			fmt.Sprintf("TIX-AUD-%08d-%s", i, id.String()[:8]),
			"synthetic-export-"+id.String())
		ticket.ID = id
		ticket.OrderID = order.ID
		tickets = append(tickets, ticket)
	}
	if err := manager.Tickets().CreateBatch(ctx, tickets); err != nil {
		t.Fatal(err)
	}
	// These Tickets remain in the financial audit even after Event, Tier and
	// Order disappear from public/customer discovery.
	if err := manager.Tickets().MarkRedeemed(ctx, tickets[0].ID, "synthetic-gate"); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		"UPDATE ticket_tiers SET is_active=false WHERE id=$1",
		"UPDATE events SET is_active=false WHERE id=$1",
		"UPDATE orders SET is_active=false WHERE id=$1",
	} {
		var id uuid.UUID
		switch {
		case strings.Contains(stmt, "ticket_tiers"):
			id = tier.ID
		case strings.Contains(stmt, "events"):
			id = event.ID
		default:
			id = order.ID
		}
		if _, err := raw.ExecContext(ctx, stmt, id); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		_, _ = raw.Exec("DELETE FROM tickets WHERE order_id=$1", order.ID)
		_, _ = raw.Exec("DELETE FROM order_lines WHERE order_id=$1", order.ID)
		_, _ = raw.Exec("DELETE FROM orders WHERE id=$1", order.ID)
		_, _ = raw.Exec("DELETE FROM ticket_tiers WHERE event_id=$1", event.ID)
		_, _ = raw.Exec("DELETE FROM events WHERE id=$1", event.ID)
		_, _ = raw.Exec("DELETE FROM organizers WHERE id=$1", orgID)
	}()
	active, _, err := manager.Tickets().GetByEvent(ctx, event.ID,
		repositories.TicketFilter{BaseFilter: repositories.BaseFilter{Page: 1, Limit: 50}})
	if err != nil {
		t.Fatal(err)
	}
	if len(active) != 0 {
		t.Fatalf("public/customer List unexpectedly included %d soft-disabled Tickets", len(active))
	}
	after := uuid.Nil
	seen := map[uuid.UUID]struct{}{}
	received, redeemed := 0, 0
	for {
		page, err := manager.Tickets().ListEventAuditAfter(ctx, event.ID, after, 29)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) > 29 {
			t.Fatalf("audit page not bounded: %d", len(page))
		}
		for _, ticket := range page {
			if ticket.EventID != event.ID || ticket.OrderID != order.ID || ticket.OrderLineID != line.ID ||
				ticket.TierName == nil || *ticket.TierName != tier.Name ||
				ticket.CustomerEmail == nil || *ticket.CustomerEmail != "audit-export@uduxpass.test" {
				t.Fatalf("historical ticket identity/enrichment lost: %+v", ticket)
			}
			if _, ok := seen[ticket.ID]; ok {
				t.Fatalf("duplicate UUID in keyset audit %s", ticket.ID)
			}
			if after != uuid.Nil && ticket.ID.String() <= after.String() {
				t.Fatalf("UUID cursor non-monotonic %s <= %s", ticket.ID, after)
			}
			if ticket.Status == entities.TicketStatusRedeemed {
				redeemed++
			}
			seen[ticket.ID] = struct{}{}
			after = ticket.ID
			received++
		}
		if len(page) < 29 {
			break
		}
	}
	if received != 357 || redeemed != 1 {
		t.Fatalf("historical audit count=%d redeemed=%d expected357/1", received, redeemed)
	}
	t.Logf("PG17 paged historical audit PASS rows=%d including inactive Event/Tier/Order", received)
}
