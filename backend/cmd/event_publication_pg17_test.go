//go:build integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/usecases/events"
)

func TestEventPublicationCurrentSourceAndConcurrencyPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetMaxOpenConns(12)
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	orgID := uuid.New()
	suffix := strings.ReplaceAll(orgID.String(), "-", "")
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Publication "+suffix[:8], "publication-"+suffix[:12], suffix[:12]+"@uduxpass.test",
	); err != nil {
		t.Fatal(err)
	}
	defer raw.Exec("DELETE FROM organizers WHERE id=$1", orgID)
	svc := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(),
		manager.TicketTiers(), manager.UnitOfWork(), nil)
	create := func(role string, submitted, includeTier bool) (*entities.Event, *entities.TicketTier) {
		t.Helper()
		id := uuid.New()
		e := entities.NewEvent(orgID, "Synthetic Event "+id.String()[:8],
			"publication-"+strings.ReplaceAll(id.String(), "-", ""), time.Now().UTC().Add(7*24*time.Hour),
			"Venue", "1 Test Way", "Lagos", "Nigeria")
		e.CreatedByRole = role
		if submitted {
			now := time.Now().UTC()
			e.SubmittedForReviewAt = &now
		}
		if err := manager.Events().Create(ctx, e); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = raw.Exec("DELETE FROM ticket_tiers WHERE event_id=$1", e.ID)
			_, _ = raw.Exec("DELETE FROM events WHERE id=$1", e.ID)
		})
		if !includeTier {
			return e, nil
		}
		tier := entities.NewTicketTier(e.ID, "General Admission", 2500)
		if err := tier.SetQuota(3); err != nil {
			t.Fatal(err)
		}
		if err := manager.TicketTiers().Create(ctx, tier); err != nil {
			t.Fatal(err)
		}
		return e, tier
	}
	status := func(eventID uuid.UUID) string {
		t.Helper()
		var got string
		if err := raw.QueryRowContext(ctx, "SELECT status::text FROM events WHERE id=$1", eventID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		return got
	}

	// Even a mistaken direct PostgreSQL status write cannot bypass current
	// eligibility; actual actor permission remains enforced by Admin RBAC.
	assertGuard := func(eventID uuid.UUID, newStatus, constraint string) {
		t.Helper()
		_, err := raw.ExecContext(ctx, "UPDATE events SET status=$2 WHERE id=$1", eventID, newStatus)
		var pg *pq.Error
		if !errors.As(err, &pg) || pg.Code != "23514" || pg.Constraint != constraint {
			t.Fatalf("unexpected lifecycle trigger verdict event=%s status=%s err=%v", eventID, newStatus, err)
		}
	}
	// An Organizer draft is not equivalent to an independently submitted Event.
	organizerDraft, _ := create("organizer", false, true)
	assertGuard(organizerDraft.ID, "published", "event_publication_current_source_guard")
	assertGuard(organizerDraft.ID, "on_sale", "event_sale_current_inventory_guard")
	if _, err := svc.PublishEvent(ctx, &events.PublishEventRequest{EventID: organizerDraft.ID}); err == nil {
		t.Fatal("unsubmitted Organizer Event bypassed separate checker review")
	}
	if got := status(organizerDraft.ID); got != "draft" {
		t.Fatalf("unsubmitted Organizer Event became %s", got)
	}
	submitted, err := manager.Events().GetByID(ctx, organizerDraft.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := submitted.SubmitForReview(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Events().Update(ctx, submitted); err != nil {
		t.Fatal(err)
	}

	// A draft without a currently active tier cannot be published.
	noTier, _ := create("admin", false, false)
	assertGuard(noTier.ID, "published", "event_publication_current_source_guard")
	if _, err := svc.PublishEvent(ctx, &events.PublishEventRequest{EventID: noTier.ID}); err == nil {
		t.Fatal("tierless Event became public")
	}
	if got := status(noTier.ID); got != "draft" {
		t.Fatalf("tierless Event status changed to %s", got)
	}

	// A tier change already holding the row lock must win over a stale
	// approval read. The publication waits for it, then rechecks eligibility.
	withdrawn, withdrawnTier := create("admin", false, true)
	tx, err := manager.GetDB().BeginTxx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, "UPDATE ticket_tiers SET is_active=false WHERE id=$1", withdrawnTier.ID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	publishResult := make(chan error, 1)
	go func() {
		_, e := svc.PublishEvent(ctx, &events.PublishEventRequest{EventID: withdrawn.ID})
		publishResult <- e
	}()
	time.Sleep(125 * time.Millisecond)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-publishResult; err == nil {
		t.Fatal("Event publication used a stale tier after concurrent withdrawal")
	}
	if got := status(withdrawn.ID); got != "draft" {
		t.Fatalf("withdrawn-tier Event became %s", got)
	}

	// The same source cannot be published more than once; competing checker
	// requests lock the Event and exactly one wins.
	one, tier := create("admin", false, true)
	stale, err := manager.Events().GetByID(ctx, one.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var success, rejected int
	var mu sync.Mutex
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, pubErr := svc.PublishEvent(ctx, &events.PublishEventRequest{EventID: one.ID})
			mu.Lock()
			if pubErr == nil {
				success++
			} else {
				rejected++
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if success != 1 || rejected != 15 || status(one.ID) != "published" {
		t.Fatalf("16-way publication winners=%d rejected=%d status=%s", success, rejected, status(one.ID))
	}
	// A stale draft edit is not allowed to overwrite the approval, and the
	// legacy direct status repository operation is always fail closed.
	stale.Name = "Tampered by stale editor"
	if err := manager.Events().Update(ctx, stale); err == nil {
		t.Fatal("stale generic Event edit overwrote published Event")
	}
	if err := manager.Events().UpdateStatus(ctx, one.ID, entities.EventStatusOnSale); err == nil {
		t.Fatal("generic status repository bypassed dedicated publish permission")
	}
	if status(one.ID) != "published" {
		t.Fatal("stale editor reverted published status")
	}
	var name string
	if err := raw.QueryRowContext(ctx, "SELECT name FROM events WHERE id=$1", one.ID).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name == stale.Name {
		t.Fatal("stale Event editor altered published Event fields")
	}
	// The dedicated Admin lifecycle operation (not tier editing) can safely
	// activate sales only with genuinely available, unheld inventory.
	if _, err := svc.StartSale(ctx, &events.StartSaleRequest{EventID: one.ID}); err != nil {
		t.Fatalf("published Event could not activate legitimate sales: %v", err)
	}
	if status(one.ID) != "on_sale" {
		t.Fatal("dedicated sale activation did not commit")
	}
	if _, err := raw.ExecContext(ctx, "UPDATE events SET status='sold_out' WHERE id=$1", one.ID); err != nil {
		t.Fatal(err)
	}
	if err := manager.TicketTiers().AtomicClaimCapacity(ctx, tier.ID, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartSale(ctx, &events.StartSaleRequest{EventID: one.ID}); err == nil {
		t.Fatal("SOLD_OUT Event reopened despite all capacity being held")
	}
	if status(one.ID) != "sold_out" {
		t.Fatal("failed sale reactivation modified Event status")
	}
	if err := manager.TicketTiers().ReleaseCapacity(ctx, tier.ID, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartSale(ctx, &events.StartSaleRequest{EventID: one.ID}); err != nil {
		t.Fatalf("available Event did not reopen via authorised lifecycle: %v", err)
	}
	if status(one.ID) != "on_sale" {
		t.Fatal("Event did not reopen")
	}
	// Submitted Organizer Event may be published only after its review
	// timestamp and tier eligibility have been committed.
	if _, err := svc.PublishEvent(ctx, &events.PublishEventRequest{EventID: organizerDraft.ID}); err != nil {
		t.Fatalf("submitted Organizer Event could not be approved: %v", err)
	}
	if status(organizerDraft.ID) != "published" {
		t.Fatal("submitted Organizer Event did not become public")
	}
	t.Log(fmt.Sprintf("PG17 source-locked Event publication and sale PASS 16-way winners=%d rejected=%d", success, rejected))
}
