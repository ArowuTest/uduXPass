//go:build integration

package main

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/usecases/events"
)

func TestAssignedEventCreationIdempotentWorkerAndLostFinishACKPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL not configured")
	}
	t.Setenv("MIGRATIONS_DIR", "../migrations")
	ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
	defer cancel()
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict migrations through 077: %v", err)
	}
	if err := runMigrationsStrict(ctx, dsn); err != nil {
		t.Fatalf("strict 077 checksum replay: %v", err)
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
	orgID, adminID, otherAdmin := uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(orgID.String(), "-", "")
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "Async E2E "+suffix[:8], "async-e2e-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{adminID, otherAdmin} {
		if _, err := raw.ExecContext(ctx,
			"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
				"VALUES($1,$2,'hash','Async','Admin','admin','[\"event_create\"]'::jsonb,true,false)",
			id, "async-"+strings.ReplaceAll(id.String(), "-", "")[:12]+"@uduxpass.test"); err != nil {
			t.Fatal(err)
		}
	}
	service := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(),
		manager.TicketTiers(), manager.UnitOfWork(), nil)
	coord := events.NewCreationCoordinator(service, manager.EventCreationOperations(),
		manager.Events(), manager.AdminUsers(), nil)
	makeReq := func(slug string, count int) *events.CreateEventRequest {
		return &events.CreateEventRequest{
			OrganizerID: orgID, Name: "Idempotent Physical Event",
			Slug: slug, EventDate: time.Now().UTC().Add(7 * 24 * time.Hour),
			VenueName: "Synthetic Arena", VenueAddress: "1 Synthetic Way",
			VenueCity: "Lagos", VenueCountry: "Nigeria",
			TicketTiers: []events.TicketTierRequest{
				{Name: "Assigned", Price: 2000, SeatingType: entities.SeatingTypeAssigned,
					SeatLayout: &events.SeatLayoutRequest{SectionLabel: "Arena", FlatCount: count}},
			},
		}
	}
	key := "async-" + suffix[:22]
	req := makeReq("durable-async-"+suffix[:12], 1250)
	var wg sync.WaitGroup
	ids := make(chan uuid.UUID, 16)
	created := make(chan bool, 16)
	failures := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			op, isNew, e := coord.QueueAssigned(ctx, adminID, key, req)
			if e != nil {
				failures <- e
				return
			}
			ids <- op.ID
			created <- isNew
		}()
	}
	wg.Wait()
	close(ids)
	close(created)
	close(failures)
	for e := range failures {
		t.Fatal(e)
	}
	var opID uuid.UUID
	for id := range ids {
		if opID == uuid.Nil {
			opID = id
		}
		if opID != id {
			t.Fatalf("16 identical actor/key requests produced multiple operations")
		}
	}
	newCount := 0
	for isNew := range created {
		if isNew {
			newCount++
		}
	}
	if newCount != 1 {
		t.Fatalf("16 concurrent Admin claims produced %d new jobs", newCount)
	}
	if _, e := coord.GetForActor(ctx, opID, otherAdmin); !errors.Is(e, entities.ErrNotFoundError) {
		t.Fatalf("other Admin read actor-owned creation job: %v", e)
	}
	tampered := *req
	tampered.Name = "Mutated payload with same idempotency key"
	if _, _, e := coord.QueueAssigned(ctx, adminID, key, &tampered); !errors.Is(e, entities.ErrConflictError) {
		t.Fatalf("idempotency key reused with another payload: %v", e)
	}
	worked, err := coord.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("durable worker failed: worked=%v err=%v", worked, err)
	}
	op, err := coord.GetForActor(ctx, opID, adminID)
	if err != nil {
		t.Fatal(err)
	}
	if op.Status != entities.EventCreationCreated || op.Attempts != 1 {
		t.Fatalf("creation not durable COMPLETE: %+v", op)
	}
	var eventCount, tierCount, seats int
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM events WHERE id=$1 AND status='draft'", op.EventID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM ticket_tiers WHERE event_id=$1", op.EventID).Scan(&tierCount); err != nil {
		t.Fatal(err)
	}
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM seats WHERE event_id=$1", op.EventID).Scan(&seats); err != nil {
		t.Fatal(err)
	}
	if eventCount != 1 || tierCount != 1 || seats != 1250 {
		t.Fatalf("event/tier/physical seat count mismatch %d/%d/%d", eventCount, tierCount, seats)
	}
	repeated, wasNew, err := coord.QueueAssigned(ctx, adminID, key, req)
	if err != nil || wasNew || repeated.ID != opID {
		t.Fatalf("lost HTTP acknowledgement caused duplicate job wasNew=%v err=%v", wasNew, err)
	}

	// Simulate an exact Event+Tier+Seat commit with a LOST operation-finish ACK.
	// Reserved source IDs must recover without creating a second Event.
	req2 := makeReq("lost-finish-"+suffix[:12], 321)
	op2, _, err := coord.QueueAssigned(ctx, adminID, "lost-finish-"+suffix[:22], req2)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := manager.EventCreationOperations().ClaimNext(ctx, 180, 5)
	if err != nil || claim == nil || claim.ID != op2.ID {
		t.Fatalf("lost ACK claim: %+v %v", claim, err)
	}
	tierIDs, err := claim.TierIDs()
	if err != nil {
		t.Fatal(err)
	}
	reserved := *req2
	reserved.ReservedAdminID = adminID
	reserved.ReservedEventID = claim.EventID
	reserved.ReservedAttempt = claim.Attempts
	reserved.ReservedTierIDs = tierIDs
	reserved.CreatedByRole = "admin"
	if _, err := service.CreateEvent(ctx, &reserved); err != nil {
		t.Fatalf("create Event before lost finish ACK: %v", err)
	}
	// The Event's own UoW is already committed, so an independent authorised
	// Admin action could publish it or add a Tier while the worker's Finish ACK
	// is lost. Recovery must rely on reserved identity/physical rows, not a
	// now-stale expectation that the Event remains a pristine draft forever.
	if _, err := service.PublishEvent(ctx, &events.PublishEventRequest{EventID: claim.EventID}); err != nil {
		t.Fatalf("independently publish committed Event before Finish ACK recovery: %v", err)
	}
	additional := entities.NewTicketTier(claim.EventID, "Supplemental General Admission", 1000)
	if err := additional.SetQuota(12); err != nil {
		t.Fatal(err)
	}
	if err := manager.TicketTiers().Create(ctx, additional); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"UPDATE event_creation_operations SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1", op2.ID); err != nil {
		t.Fatal(err)
	}
	worked, err = coord.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("lost completion acknowledgement recovery: %v", err)
	}
	op2, err = coord.GetForActor(ctx, op2.ID, adminID)
	if err != nil {
		t.Fatal(err)
	}
	if op2.Status != entities.EventCreationCreated || op2.Attempts != 2 {
		t.Fatalf("lost ACK recovery did not confirm exact source %+v", op2)
	}
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM seats WHERE event_id=$1", op2.EventID).Scan(&seats); err != nil {
		t.Fatal(err)
	}
	if seats != 321 {
		t.Fatalf("lost ACK duplicated physical inventory: %d", seats)
	}

	// Revoke current Admin permission BEFORE the third job's worker lock.
	// The queued operation enters manual review, with no issued Event rows.
	op3, _, err := coord.QueueAssigned(ctx, adminID, "revoked-admin-"+suffix[:22],
		makeReq("revoked-"+suffix[:12], 18))
	if err != nil {
		t.Fatal(err)
	}
	// Follow the canonical privileged account lifecycle: ordinary SQL
	// permission updates are intentionally blocked by migration 059.
	if err := manager.AdminUsers().Deactivate(ctx, adminID); err != nil {
		t.Fatal(err)
	}
	worked, err = coord.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("revoked Admin worker: %v", err)
	}
	var thirdStatus string
	if err := raw.QueryRowContext(ctx,
		"SELECT status FROM event_creation_operations WHERE id=$1", op3.ID).Scan(&thirdStatus); err != nil {
		t.Fatal(err)
	}
	if thirdStatus != "review_required" {
		t.Fatalf("revoked Admin worker status=%s", thirdStatus)
	}
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM events WHERE id=$1", op3.EventID).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 0 {
		t.Fatal("revoked Admin created public Event or seat rows")
	}
	// Once the configured automatic execution attempts are exhausted, the
	// worker may re-lease only to reconcile a previous commit. It must not
	// physically create another Event under the same operation.
	op4, _, err := coord.QueueAssigned(ctx, otherAdmin, "exhausted-"+suffix[:22],
		makeReq("exhausted-"+suffix[:12], 19))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err := manager.EventCreationOperations().ClaimNext(ctx, 180, 5)
	if err != nil || claimed == nil || claimed.ID != op4.ID {
		t.Fatalf("claim exhaustion probe: %+v %v", claimed, err)
	}
	if _, err := raw.ExecContext(ctx,
		"UPDATE event_creation_operations SET attempts=5,lease_until=clock_timestamp()-interval '1 second' WHERE id=$1",
		op4.ID); err != nil {
		t.Fatal(err)
	}
	worked, err = coord.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("exhausted operation recovery: %v", err)
	}
	var exhaustedStatus string
	if err := raw.QueryRowContext(ctx, "SELECT status FROM event_creation_operations WHERE id=$1",
		op4.ID).Scan(&exhaustedStatus); err != nil {
		t.Fatal(err)
	}
	if exhaustedStatus != "review_required" {
		t.Fatalf("exhausted operation resumed physical creation: %s", exhaustedStatus)
	}
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM events WHERE id=$1", op4.EventID).
		Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 0 {
		t.Fatal("exhausted retry created a duplicate physical Event")
	}

	// Conversely, a fully committed Event whose fifth attempt lost Finish()
	// must remain recoverable by exact source even after its execution limit.
	op5, _, err := coord.QueueAssigned(ctx, otherAdmin, "exhausted-ack-"+suffix[:22],
		makeReq("max-ack-"+suffix[:12], 17))
	if err != nil {
		t.Fatal(err)
	}
	claimed, err = manager.EventCreationOperations().ClaimNext(ctx, 180, 5)
	if err != nil || claimed == nil || claimed.ID != op5.ID {
		t.Fatalf("claim last-ACK probe: %+v %v", claimed, err)
	}
	tierIDs, err = claimed.TierIDs()
	if err != nil {
		t.Fatal(err)
	}
	req5 := makeReq("max-ack-"+suffix[:12], 17)
	req5.ReservedAdminID = otherAdmin
	req5.ReservedEventID = claimed.EventID
	req5.ReservedAttempt = claimed.Attempts
	req5.ReservedTierIDs = tierIDs
	req5.CreatedByRole = "admin"
	if _, err := service.CreateEvent(ctx, req5); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ExecContext(ctx,
		"UPDATE event_creation_operations SET attempts=5,lease_until=clock_timestamp()-interval '1 second' WHERE id=$1",
		op5.ID); err != nil {
		t.Fatal(err)
	}
	worked, err = coord.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("max-attempt lost commit ACK recovery: %v", err)
	}
	var lastStatus string
	if err := raw.QueryRowContext(ctx, "SELECT status FROM event_creation_operations WHERE id=$1",
		op5.ID).Scan(&lastStatus); err != nil {
		t.Fatal(err)
	}
	if lastStatus != "created" {
		t.Fatalf("committed Event at attempt limit was rejected: %s", lastStatus)
	}
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM seats WHERE event_id=$1",
		op5.EventID).Scan(&seats); err != nil {
		t.Fatal(err)
	}
	if seats != 17 {
		t.Fatalf("max-attempt recovery generated duplicate seats %d", seats)
	}

	// Authoritative Admin row locks are held through physical creation.
	// A concurrent deactivation waits rather than racing mid-commit.
	unit, err := manager.UnitOfWork().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unit.AdminUsers().GetByIDForShare(unit.Context(), otherAdmin); err != nil {
		_ = unit.Rollback()
		t.Fatal(err)
	}
	deactivation := make(chan error, 1)
	go func() { deactivation <- manager.AdminUsers().Deactivate(ctx, otherAdmin) }()
	select {
	case err := <-deactivation:
		_ = unit.Rollback()
		t.Fatalf("Admin authority mutation bypassed worker row lock: %v", err)
	case <-time.After(90 * time.Millisecond):
	}
	if err := unit.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-deactivation; err != nil {
		t.Fatal(err)
	}
	t.Logf("PG17 16-way idempotency, lost completion ACK, exhausted-attempt recovery, Admin revocation/lock PASS")
}
