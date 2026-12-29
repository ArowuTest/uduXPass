//go:build integration

package handlers

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"github.com/uduxpass/backend/internal/usecases/events"
)

// Inject a cancellation after the first real PostgreSQL seat insert, before
// the remaining batches. The production unit of work must roll back all rows.
type interruptedSeatWork struct {
	repositories.UnitOfWork
	inserted int
}
type interruptedSeatTransaction struct {
	repositories.Transaction
	work *interruptedSeatWork
}
type interruptedSeatRepository struct {
	repositories.SeatRepository
	work *interruptedSeatWork
}

func (w *interruptedSeatWork) Begin(ctx context.Context) (repositories.Transaction, error) {
	tx, err := w.UnitOfWork.Begin(ctx)
	if err != nil {
		return nil, err
	}
	return &interruptedSeatTransaction{tx, w}, nil
}
func (tx *interruptedSeatTransaction) Seats() repositories.SeatRepository {
	return &interruptedSeatRepository{tx.Transaction.Seats(), tx.work}
}
func (r *interruptedSeatRepository) CreateBatch(ctx context.Context, seats []*entities.Seat) error {
	if err := r.SeatRepository.CreateBatch(ctx, seats); err != nil {
		return err
	}
	r.work.inserted += len(seats)
	return context.Canceled
}

// Drop just the final status write, after the real event transaction has committed.
type interruptedCompletion struct {
	repositories.EventCreationOperationRepository
	lost bool
}

func (r *interruptedCompletion) Complete(ctx context.Context, id uuid.UUID, attempt int, status entities.EventCreationStatus, reason string) (bool, error) {
	if status == entities.EventCreationCreated {
		r.lost = true
		return false, context.Canceled
	}
	return r.EventCreationOperationRepository.Complete(ctx, id, attempt, status, reason)
}

type creationHTTPResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Data    struct {
		Operation        entities.EventCreationOperation `json:"operation"`
		StatusURL        string                          `json:"status_url"`
		IdempotentReplay bool                            `json:"idempotent_replay"`
	} `json:"data"`
}

func TestAdminAssignedCreationHTTP202ActorScopingAndFinalStatusPG17(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("UDUXPASS_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("UDUXPASS_TEST_DATABASE_URL missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Second)
	defer cancel()
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var migration bool
	if err := raw.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version='077')").Scan(&migration); err != nil || !migration {
		t.Fatalf("strict Event creation migration not applied: %v", err)
	}
	manager, err := database.NewDatabaseManager(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	orgID, actor, other := uuid.New(), uuid.New(), uuid.New()
	suffix := strings.ReplaceAll(orgID.String(), "-", "")
	if _, err := raw.ExecContext(ctx,
		"INSERT INTO organizers(id,name,slug,email) VALUES($1,$2,$3,$4)",
		orgID, "HTTP Async "+suffix[:8], "http-async-"+suffix[:12], suffix[:12]+"@uduxpass.test"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{actor, other} {
		if _, err := raw.ExecContext(ctx,
			"INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) "+
				"VALUES($1,$2,'hash','HTTP','Admin','admin','[\"event_create\"]'::jsonb,true,false)",
			id, "http-"+strings.ReplaceAll(id.String(), "-", "")[:12]+"@uduxpass.test"); err != nil {
			t.Fatal(err)
		}
	}
	service := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(), manager.TicketTiers(), manager.UnitOfWork(), nil)
	coordinator := events.NewCreationCoordinator(service, manager.EventCreationOperations(), manager.Events(), manager.AdminUsers(), nil)
	handler := &AdminHandlerExtended{eventService: service, eventCreation: coordinator}
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/v1/admin/events", func(c *gin.Context) {
		c.Set("admin_id", actor.String())
		handler.CreateEvent(c)
	})
	router.GET("/v1/admin/events/creation-operations/by-key/:key", func(c *gin.Context) {
		if c.GetHeader("X-Test-Other-Actor") == "true" {
			c.Set("admin_id", other.String())
		} else {
			c.Set("admin_id", actor.String())
		}
		handler.GetEventCreationStatusByKey(c)
	})
	router.GET("/v1/admin/events/creation-operations/:operationId", func(c *gin.Context) {
		if c.GetHeader("X-Test-Other-Actor") == "true" {
			c.Set("admin_id", other.String())
		} else {
			c.Set("admin_id", actor.String())
		}
		handler.GetEventCreationStatus(c)
	})
	reqBody := events.CreateEventRequest{
		OrganizerID: orgID, Name: "Async HTTP Event",
		Slug: "http-async-event-" + suffix[:12], EventDate: time.Now().UTC().Add(7 * 24 * time.Hour),
		VenueName: "HTTP Venue", VenueAddress: "1 Test Road", VenueCity: "Lagos", VenueCountry: "Nigeria",
		TicketTiers: []events.TicketTierRequest{{
			Name: "Assigned", Price: 2500, SeatingType: entities.SeatingTypeAssigned,
			SeatLayout: &events.SeatLayoutRequest{SectionLabel: "Arena", FlatCount: 33},
		}},
	}
	body, err := json.Marshal(reqBody)
	if err != nil {
		t.Fatal(err)
	}
	submit := func(payload []byte, key string) *httptest.ResponseRecorder {
		t.Helper()
		httpReq := httptest.NewRequest(http.MethodPost, "/v1/admin/events", bytes.NewReader(payload))
		httpReq.Header.Set("Content-Type", "application/json")
		if key != "" {
			httpReq.Header.Set("Idempotency-Key", key)
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httpReq)
		return resp
	}
	if resp := submit(body, ""); resp.Code != http.StatusBadRequest {
		t.Fatalf("assigned Event without key was accepted HTTP%d %s", resp.Code, resp.Body.String())
	}
	key := "http-assigned-" + suffix[:22]
	first := submit(body, key)
	if first.Code != http.StatusAccepted || first.Header().Get("Location") == "" {
		t.Fatalf("HTTP202 missing durable status path: %d %s", first.Code, first.Body.String())
	}
	var created creationHTTPResponse
	if err := json.Unmarshal(first.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Data.Operation.ID == uuid.Nil || created.Data.Operation.Status != entities.EventCreationQueued {
		t.Fatalf("initial creation was not queued %+v", created)
	}
	// A lost initial HTTP202 response can be recovered *only* by the same
	// Admin+Idempotency-Key, without learning or guessing the Event UUID.
	byKey := func(asOther bool) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet,
			"/v1/admin/events/creation-operations/by-key/"+key, nil)
		if asOther {
			request.Header.Set("X-Test-Other-Actor", "true")
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	if resp := byKey(true); resp.Code != http.StatusNotFound {
		t.Fatalf("other Admin recovered operation by somebody else's key: %d", resp.Code)
	}
	if resp := byKey(false); resp.Code != http.StatusOK ||
		!bytes.Contains(resp.Body.Bytes(), []byte(created.Data.Operation.ID.String())) {
		t.Fatalf("same Admin failed to recover lost-ACK operation via key: %d %s",
			resp.Code, resp.Body.String())
	}
	replay := submit(body, key)
	var again creationHTTPResponse
	if err := json.Unmarshal(replay.Body.Bytes(), &again); err != nil {
		t.Fatal(err)
	}
	if replay.Code != http.StatusAccepted || again.Data.Operation.ID != created.Data.Operation.ID ||
		!again.Data.IdempotentReplay {
		t.Fatalf("HTTP replay returned new Event identity: %d %+v", replay.Code, again)
	}
	mutated := reqBody
	mutated.Name = "different payload"
	altered, _ := json.Marshal(mutated)
	if resp := submit(altered, key); resp.Code != http.StatusConflict {
		t.Fatalf("idempotency payload mutation not rejected: %d %s", resp.Code, resp.Body.String())
	}
	status := func(asOther bool) *httptest.ResponseRecorder {
		httpReq := httptest.NewRequest(http.MethodGet, created.Data.StatusURL, nil)
		if asOther {
			httpReq.Header.Set("X-Test-Other-Actor", "true")
		}
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httpReq)
		return resp
	}
	if resp := status(true); resp.Code != http.StatusNotFound {
		t.Fatalf("other Admin could read creation operation: %d %s", resp.Code, resp.Body.String())
	}
	if resp := status(false); resp.Code != http.StatusOK {
		t.Fatalf("owner could not poll status: %d %s", resp.Code, resp.Body.String())
	}
	// Simulate a worker disappearing immediately after acquiring a lease.
	ops := manager.EventCreationOperations()
	opID := created.Data.Operation.ID
	abandoned, err := ops.ClaimNext(ctx, 180, 5)
	if err != nil || abandoned == nil || abandoned.ID != opID || abandoned.Attempts != 1 {
		t.Fatalf("initial claim: %v", err)
	}
	if worked, err := coordinator.ProcessOnce(ctx); err != nil || worked {
		t.Fatalf("active lease was not exclusive: %v", err)
	}
	expire := func(opID uuid.UUID, attempt int) {
		t.Helper()
		res, err := raw.ExecContext(ctx, "UPDATE event_creation_operations SET lease_until=clock_timestamp()-interval '1 second' WHERE id=$1 AND attempts=$2 AND status='processing'", opID, attempt)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			t.Fatalf("expected one live claim at attempt %d", attempt)
		}
	}
	expire(opID, 1)
	stale := reqBody
	stale.ReservedEventID = abandoned.EventID
	stale.ReservedAdminID = actor
	stale.ReservedAttempt = abandoned.Attempts
	stale.CreatedByRole = "admin"
	stale.ReservedTierIDs, err = abandoned.TierIDs()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateEvent(ctx, &stale); err == nil || !strings.Contains(err.Error(), "expired or superseded") {
		t.Fatalf("stale transaction should be fenced: %v", err)
	}
	if ok, err := ops.DeferRetry(ctx, opID, 1, 30); err != nil || ok {
		t.Fatalf("expired worker could extend retry: ok=%t err=%v", ok, err)
	}
	if ok, err := ops.Complete(ctx, opID, 1, entities.EventCreationCreated, ""); err != nil || ok {
		t.Fatalf("expired worker could finish an uncreated event: ok=%t err=%v", ok, err)
	}

	// A replacement commits the seats but loses the final status write.
	interrupted := &interruptedCompletion{EventCreationOperationRepository: ops}
	replacement := events.NewCreationCoordinator(service, interrupted, manager.Events(), manager.AdminUsers(), nil)
	if worked, err := replacement.ProcessOnce(ctx); !worked || err == nil || !interrupted.lost {
		t.Fatalf("expected interruption after commit: %t %v", worked, err)
	}
	var original string
	const seatSnapshot = "SELECT COALESCE(string_agg(id::text, ',' ORDER BY id),'') FROM seats WHERE event_id=$1"
	if err := raw.QueryRowContext(ctx, seatSnapshot, created.Data.Operation.EventID).Scan(&original); err != nil || len(strings.Split(original, ",")) != 33 {
		t.Fatalf("expected 33 committed seats before recovery: %v", err)
	}
	if ok, err := ops.Complete(ctx, opID, 1, entities.EventCreationReviewRequired, "stale"); err != nil || ok {
		t.Fatal("superseded attempt changed state")
	}
	if resp := submit(body, key); resp.Code != http.StatusAccepted {
		t.Fatalf("retry during recovery: %d", resp.Code)
	}
	expire(opID, 2)
	worked, err := coordinator.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("operation execution failed: %t %v", worked, err)
	}
	var recovered string
	if err := raw.QueryRowContext(ctx, seatSnapshot, created.Data.Operation.EventID).Scan(&recovered); err != nil || original != recovered {
		t.Fatalf("recovery replaced seats: %v", err)
	}
	final, err := ops.GetForActor(ctx, opID, actor)
	if err != nil || final == nil || final.Attempts != 3 || final.Status != entities.EventCreationCreated {
		t.Fatalf("unexpected recovered operation: %v", err)
	}
	t.Log("recovered on third attempt with original 33 seat IDs")
	completed := status(false)
	if completed.Code != http.StatusOK || !bytes.Contains(completed.Body.Bytes(), []byte(`"status":"created"`)) {
		t.Fatalf("HTTP owner did not observe committed result: %d %s", completed.Code, completed.Body.String())
	}
	var count int
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM seats WHERE event_id=$1",
		created.Data.Operation.EventID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 33 {
		t.Fatalf("HTTP202 completion created %d seats, want 33", count)
	}
	// Large venue: the real HTTP handler must respond with an idempotent 202
	// BEFORE its ~200K-seat PostgreSQL work begins. The separate bounded
	// worker then verifies exact source Event/Tier IDs and all physical rows.
	largeReq := reqBody
	largeReq.Name = "Large Durable 200K"
	largeReq.Slug = "http-200k-" + suffix[:12]
	largeReq.TicketTiers = []events.TicketTierRequest{{
		Name: "Arena 200K", Price: 2500, SeatingType: entities.SeatingTypeAssigned,
		SeatLayout: &events.SeatLayoutRequest{SectionLabel: "Big Arena", FlatCount: 200000},
	}}
	largeBody, err := json.Marshal(largeReq)
	if err != nil {
		t.Fatal(err)
	}
	largeKey := "http-200k-" + suffix[:24]
	acceptedAt := time.Now()
	httpAccepted := submit(largeBody, largeKey)
	ackDuration := time.Since(acceptedAt)
	if httpAccepted.Code != http.StatusAccepted {
		t.Fatalf("large Event did not return HTTP202: %d %s", httpAccepted.Code, httpAccepted.Body.String())
	}
	var large creationHTTPResponse
	if err := json.Unmarshal(httpAccepted.Body.Bytes(), &large); err != nil {
		t.Fatal(err)
	}
	if large.Data.Operation.Status != entities.EventCreationQueued || large.Data.Operation.ID == uuid.Nil {
		t.Fatalf("large Event was not durably queued %+v", large)
	}
	// This is an isolated local-lab responsiveness assertion, not a claimed
	// production p95 or a proxy/load acceptance metric.
	if ackDuration > 4*time.Second {
		t.Fatalf("HTTP202 blocked on physical seat creation; ACK took %s", ackDuration)
	}
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM seats WHERE event_id=$1", large.Data.Operation.EventID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("HTTP202 unexpectedly performed synchronous physical insertion: %d", count)
	}
	interruptedWork := &interruptedSeatWork{UnitOfWork: manager.UnitOfWork()}
	stoppedService := events.NewEventService(manager.Events(), manager.Tours(), manager.Organizers(), manager.TicketTiers(), interruptedWork, nil)
	stopped := events.NewCreationCoordinator(stoppedService, ops, manager.Events(), manager.AdminUsers(), nil)
	if worked, err := stopped.ProcessOnce(ctx); !worked || !errors.Is(err, context.Canceled) || interruptedWork.inserted <= 0 || interruptedWork.inserted >= 200000 {
		t.Fatalf("expected mid-build cancellation after a partial insert: inserted=%d err=%v", interruptedWork.inserted, err)
	}
	if err := raw.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM events WHERE id=$1)
 + (SELECT count(*) FROM ticket_tiers WHERE event_id=$1)
 + (SELECT count(*) FROM seats WHERE event_id=$1)`, large.Data.Operation.EventID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial event inventory survived interruption: %d %v", count, err)
	}
	pending, err := ops.GetForActor(ctx, large.Data.Operation.ID, actor)
	if err != nil || pending == nil || pending.Attempts != 1 || pending.Status != entities.EventCreationProcessing {
		t.Fatalf("missing retry after rollback: %v", err)
	}
	if worked, err := coordinator.ProcessOnce(ctx); worked || err != nil {
		t.Fatalf("worker ignored retry backoff: %v", err)
	}
	expire(large.Data.Operation.ID, 1)
	t.Logf("rolled back first %d physical seats and verified retry backoff", interruptedWork.inserted)
	workerAt := time.Now()
	worked, err = coordinator.ProcessOnce(ctx)
	if err != nil || !worked {
		t.Fatalf("200K physical worker failed: %v", err)
	}
	workerDuration := time.Since(workerAt)
	if err := raw.QueryRowContext(ctx,
		"SELECT count(*) FROM seats WHERE event_id=$1", large.Data.Operation.EventID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 200000 {
		t.Fatalf("HTTP202 worker physically committed %d of 200000 seats", count)
	}
	largeStatus := httptest.NewRecorder()
	check := httptest.NewRequest(http.MethodGet, large.Data.StatusURL, nil)
	router.ServeHTTP(largeStatus, check)
	if largeStatus.Code != http.StatusOK ||
		!bytes.Contains(largeStatus.Body.Bytes(), []byte(`"status":"created"`)) {
		t.Fatalf("large Event operation not completed: %d %s", largeStatus.Code, largeStatus.Body.String())
	}
	againLarge := submit(largeBody, largeKey)
	if againLarge.Code != http.StatusAccepted {
		t.Fatalf("large lost-ACK replay rejected: %d", againLarge.Code)
	}
	var largeReplay creationHTTPResponse
	if err := json.Unmarshal(againLarge.Body.Bytes(), &largeReplay); err != nil {
		t.Fatal(err)
	}
	if largeReplay.Data.Operation.ID != large.Data.Operation.ID || !largeReplay.Data.IdempotentReplay {
		t.Fatal("large completed creation replay returned another Event identity")
	}
	t.Logf("HTTP202 durable 200K physical seats PASS ack=%s worker=%s, 33-seat and key/actor negatives PASS",
		ackDuration, workerDuration)
}
