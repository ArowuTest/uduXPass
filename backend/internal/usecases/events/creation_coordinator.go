package events

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

var eventCreationIdempotencyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)

// CreationCoordinator is a bounded, durable worker around the EXISTING
// EventService.CreateEvent UoW. Operation status uses its own typed PostgreSQL
// repository; no duplicated Event/Tier/Seat SQL or direct DB access.
type CreationCoordinator struct {
	service    *EventService
	operations repositories.EventCreationOperationRepository
	events     repositories.EventRepository
	admins     repositories.AdminUserRepository
	cfg        *config.Service
}

func NewCreationCoordinator(
	service *EventService,
	operations repositories.EventCreationOperationRepository,
	events repositories.EventRepository,
	admins repositories.AdminUserRepository,
	cfg *config.Service,
) *CreationCoordinator {
	return &CreationCoordinator{service: service, operations: operations, events: events, admins: admins, cfg: cfg}
}

func (c *CreationCoordinator) setting(ctx context.Context, key string, fallback, min, max int) int {
	if c == nil || c.cfg == nil {
		return fallback
	}
	n := c.cfg.GetInt(ctx, key)
	if n < min || n > max {
		return fallback
	}
	return n
}

func HasAssignedSeats(req *CreateEventRequest) bool {
	if req == nil {
		return false
	}
	for _, tier := range req.TicketTiers {
		if tier.SeatingType == entities.SeatingTypeAssigned {
			return true
		}
	}
	return false
}

func (c *CreationCoordinator) actorCanCreate(ctx context.Context, id uuid.UUID) (bool, error) {
	if c == nil || c.admins == nil || id == uuid.Nil {
		return false, entities.ErrInvalidInput
	}
	admin, err := c.admins.GetByID(ctx, id)
	if err != nil {
		return false, err
	}
	if !admin.IsActive || admin.MustChangePassword ||
		(admin.LockedUntil != nil && admin.LockedUntil.After(time.Now().UTC())) {
		return false, nil
	}
	for _, permission := range admin.Permissions {
		if permission == entities.PermissionEventCreate {
			return true, nil
		}
	}
	return false, nil
}

// QueueAssigned records an immutable Actor+key+payload claim before any
// 200K-seat database work begins. A lost HTTP response returns the SAME
// operation ID upon retry; a reused key with modified payload is rejected.
func (c *CreationCoordinator) QueueAssigned(
	ctx context.Context, adminID uuid.UUID, idempotencyKey string, request *CreateEventRequest,
) (*entities.EventCreationOperation, bool, error) {
	if c == nil || c.operations == nil || c.service == nil {
		return nil, false, fmt.Errorf("creation coordinator is unavailable")
	}
	if !eventCreationIdempotencyPattern.MatchString(idempotencyKey) {
		return nil, false, entities.NewValidationError("Idempotency-Key",
			"assigned-seat Event creation requires a 16–128 character URL-safe Idempotency-Key")
	}
	if request == nil || !HasAssignedSeats(request) || request.OrganizerID == uuid.Nil ||
		strings.TrimSpace(request.Name) == "" || request.EventDate.IsZero() ||
		len(request.TicketTiers) == 0 {
		return nil, false, entities.NewValidationError("event",
			"valid assigned-seat Event and Organizer are required")
	}
	if request.Status != "" && request.Status != entities.EventStatusDraft {
		return nil, false, entities.NewBusinessRuleError("event_publish_required",
			"Event creation must start in draft", nil)
	}
	allowed, err := c.actorCanCreate(ctx, adminID)
	if err != nil {
		return nil, false, fmt.Errorf("reload requesting Admin: %w", err)
	}
	if !allowed {
		return nil, false, entities.NewBusinessRuleError("admin_authority_revoked",
			"Admin does not currently have event_create permission", nil)
	}
	req := *request
	req.CreatedByRole = "admin"
	req.ReservedAdminID = uuid.Nil
	req.ReservedEventID = uuid.Nil
	req.ReservedAttempt = 0
	req.ReservedTierIDs = nil
	if req.Slug == "" {
		req.Slug = generateSlug(req.Name)
	}
	var physical int64
	sections := make(map[string]struct{})
	for _, tier := range req.TicketTiers {
		switch tier.SeatingType {
		case entities.SeatingTypeAssigned:
			plan, err := planAssignedSeats(tier.Name, tier.SeatLayout)
			if err != nil {
				return nil, false, entities.NewValidationError("seat_layout", err.Error())
			}
			if _, ok := sections[plan.prefix]; ok {
				return nil, false, entities.NewValidationError("seat_layout", "assigned tier sections must be unique within an Event")
			}
			sections[plan.prefix] = struct{}{}
			physical += int64(plan.total)
			if physical > int64(maximumPhysicalSeats) {
				return nil, false, entities.NewValidationError("seat_layout", "physical seating exceeds PostgreSQL representation")
			}
		case "", entities.SeatingTypeGeneralAdmission:
			if tier.SeatLayout != nil {
				return nil, false, entities.NewValidationError("seat_layout", "general-admission tier cannot have assigned seating layout")
			}
		default:
			return nil, false, entities.NewValidationError("seating_type", "unrecognized seating type")
		}
	}
	if req.VenueCapacity != nil && physical > int64(*req.VenueCapacity) {
		return nil, false, entities.NewValidationError("venue_capacity", "venue is smaller than physical seating layout")
	}
	body, err := json.Marshal(&req)
	if err != nil {
		return nil, false, fmt.Errorf("encode Event creation request: %w", err)
	}
	digest := sha256.Sum256(body)
	tiers := make([]uuid.UUID, len(req.TicketTiers))
	for i := range tiers {
		tiers[i] = uuid.New()
	}
	encodedTiers, err := json.Marshal(tiers)
	if err != nil {
		return nil, false, err
	}
	op := &entities.EventCreationOperation{
		ID: uuid.New(), AdminID: adminID, OrganizerID: req.OrganizerID,
		EventID: uuid.New(), IdempotencyKey: idempotencyKey,
		PayloadHash: hex.EncodeToString(digest[:]), RequestJSON: string(body),
		TierIDsJSON: string(encodedTiers), Status: entities.EventCreationQueued,
	}
	limit := c.setting(ctx, "event_creation_max_pending", 32, 1, 500)
	return c.operations.Claim(ctx, op, limit)
}

func (c *CreationCoordinator) GetForActor(ctx context.Context, id, adminID uuid.UUID) (*entities.EventCreationOperation, error) {
	if c == nil || c.operations == nil {
		return nil, fmt.Errorf("creation coordinator unavailable")
	}
	// Even status reads require current Admin identity; actor scoping is
	// enforced again by the repository WHERE admin_id=$2.
	allowed, err := c.actorCanCreate(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, entities.NewBusinessRuleError("admin_authority_revoked",
			"Admin no longer has access to creation status", nil)
	}
	return c.operations.GetForActor(ctx, id, adminID)
}

// ProcessOnce can run on any API replica. A PostgreSQL SKIP LOCKED claim
// ensures one worker per operation attempt; deterministic reserved identities
// protect all retries and crash recovery.
func (c *CreationCoordinator) ProcessOnce(ctx context.Context) (bool, error) {
	if c == nil || c.operations == nil || c.service == nil {
		return false, fmt.Errorf("creation worker unavailable")
	}
	lease := c.setting(ctx, "event_creation_worker_lease_seconds", 180, 30, 3600)
	budget := c.setting(ctx, "event_creation_execution_budget_seconds", 120, 30, 300)
	// Independent Admin settings must not create a worker whose lease expires
	// while its authorised physical-seat transaction is still executing.
	// Refuse to claim work rather than permitting concurrent duplicate workers.
	if lease <= budget {
		return false, fmt.Errorf("event creation lease must exceed the execution budget")
	}
	attempts := c.setting(ctx, "event_creation_max_attempts", 5, 1, 20)
	op, err := c.operations.ClaimNext(ctx, lease, attempts)
	if err != nil {
		return false, err
	}
	if op == nil {
		return false, nil
	}
	if err := c.processClaim(ctx, op, attempts, budget); err != nil {
		return true, err
	}
	return true, nil
}

func (c *CreationCoordinator) processClaim(ctx context.Context, op *entities.EventCreationOperation, maxAttempts, budget int) error {
	finish := func(status entities.EventCreationStatus, reason string) error {
		ok, err := c.operations.Complete(ctx, op.ID, op.Attempts, status, reason)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("creation completion lease expired or was superseded op=%s attempt=%d", op.ID, op.Attempts)
		}
		return nil
	}
	var req CreateEventRequest
	if err := json.Unmarshal([]byte(op.RequestJSON), &req); err != nil {
		return finish(entities.EventCreationReviewRequired, "corrupt_creation_payload")
	}
	tierIDs, err := op.TierIDs()
	if err != nil || len(tierIDs) != len(req.TicketTiers) {
		return finish(entities.EventCreationReviewRequired, "invalid_reserved_tier_identities")
	}
	if req.OrganizerID != op.OrganizerID || req.EventDate.IsZero() ||
		!HasAssignedSeats(&req) {
		return finish(entities.EventCreationReviewRequired, "creation_payload_identity_drift")
	}
	expectedSeats := make([]int, len(req.TicketTiers))
	for i, tier := range req.TicketTiers {
		if tier.SeatingType == entities.SeatingTypeAssigned {
			plan, err := planAssignedSeats(tier.Name, tier.SeatLayout)
			if err != nil {
				return finish(entities.EventCreationReviewRequired, "invalid_persisted_seat_layout")
			}
			expectedSeats[i] = plan.total
		}
	}
	// After a previous worker committed Event/Tiers/Seats but lost the
	// completion ACK, recover from exact Event/Tier UUIDs and seat counts.
	matched, err := c.operations.EventSnapshotMatches(ctx, op, tierIDs, expectedSeats)
	if err != nil {
		return fmt.Errorf("check reserved Event completion: %w", err)
	}
	if matched {
		return finish(entities.EventCreationCreated, "")
	}
	exists, err := c.events.Exists(ctx, op.EventID)
	if err != nil {
		return fmt.Errorf("check reserved Event collision: %w", err)
	}
	if exists {
		// A partial/wrong Event must never be silently reported complete.
		return finish(entities.EventCreationReviewRequired, "reserved_event_incomplete")
	}
	allowed, err := c.actorCanCreate(ctx, op.AdminID)
	if err != nil {
		return fmt.Errorf("recheck worker Admin permissions: %w", err)
	}
	if !allowed {
		return finish(entities.EventCreationReviewRequired, "admin_authority_revoked")
	}
	if op.Attempts > maxAttempts {
		return finish(entities.EventCreationReviewRequired, "attempts_exhausted")
	}
	req.ReservedAdminID = op.AdminID
	req.ReservedEventID = op.EventID
	req.ReservedAttempt = op.Attempts
	req.ReservedTierIDs = tierIDs
	req.CreatedByRole = "admin"
	workCtx, cancel := context.WithTimeout(ctx, time.Duration(budget)*time.Second)
	defer cancel()
	_, createErr := c.service.CreateEvent(workCtx, &req)
	// Even if the client or database returned an ambiguous error, query the
	// authoritative committed state before deciding the operation's outcome.
	matched, checkErr := c.operations.EventSnapshotMatches(ctx, op, tierIDs, expectedSeats)
	if checkErr != nil {
		return fmt.Errorf("verify Event completion: %w", checkErr)
	}
	if matched {
		return finish(entities.EventCreationCreated, "")
	}
	exists, checkErr = c.events.Exists(ctx, op.EventID)
	if checkErr != nil {
		return fmt.Errorf("verify incomplete reserved Event: %w", checkErr)
	}
	if exists {
		return finish(entities.EventCreationReviewRequired, "reserved_event_incomplete")
	}
	if createErr == nil {
		return finish(entities.EventCreationReviewRequired, "created_event_not_visible")
	}
	var validation *entities.ValidationError
	var business *entities.BusinessRuleError
	if errors.As(createErr, &validation) {
		return finish(entities.EventCreationReviewRequired, "creation_validation_rejected")
	}
	if errors.As(createErr, &business) {
		return finish(entities.EventCreationReviewRequired, "creation_business_rule_rejected")
	}
	if op.Attempts >= maxAttempts {
		return finish(entities.EventCreationReviewRequired, "attempts_exhausted")
	}
	// Retry only against identical reserved IDs, after a bounded backoff.
	delay := c.setting(ctx, "event_creation_retry_backoff_seconds", 30, 10, 3600)
	if deferred, retryErr := c.operations.DeferRetry(ctx, op.ID, op.Attempts, delay); retryErr != nil {
		return fmt.Errorf("defer retry of creation op %s: %w", op.ID, retryErr)
	} else if !deferred {
		return fmt.Errorf("retry lease expired or was superseded op=%s attempt=%d", op.ID, op.Attempts)
	}
	return fmt.Errorf("retryable Event creation failure op=%s: %w", op.ID, createErr)
}

func (c *CreationCoordinator) Run(ctx context.Context) {
	if c == nil {
		return
	}
	interval := time.Duration(c.setting(ctx, "event_creation_poll_seconds", 5, 1, 60)) * time.Second
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, err := c.ProcessOnce(ctx)
			if err != nil {
				log.Printf("[event-creation] worker: %v", err)
			}
		}
	}
}

func (c *CreationCoordinator) GetByActorKey(ctx context.Context, adminID uuid.UUID, key string) (
	*entities.EventCreationOperation, error,
) {
	if c == nil || c.operations == nil {
		return nil, fmt.Errorf("creation coordinator unavailable")
	}
	if !eventCreationIdempotencyPattern.MatchString(key) {
		return nil, entities.NewValidationError("Idempotency-Key", "invalid operation recovery key")
	}
	allowed, err := c.actorCanCreate(ctx, adminID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, entities.NewBusinessRuleError("admin_authority_revoked",
			"Admin no longer has event_create permission", nil)
	}
	return c.operations.GetByActorKey(ctx, adminID, key)
}
