package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// eventCreationRepository owns only durable operation state. Business Event,
// TicketTier and physical Seat writes remain in EventService's existing UoW.
type eventCreationRepository struct{ db *sqlx.DB }

func NewEventCreationRepository(db *sqlx.DB) repositories.EventCreationOperationRepository {
	return &eventCreationRepository{db: db}
}

const eventCreationColumns = `
	id,admin_id,organizer_id,event_id,idempotency_key,payload_hash,
	request_json::text AS request_json,tier_ids_json::text AS tier_ids_json,
	status,attempts,lease_until,error_code,created_at,updated_at
`

func (r *eventCreationRepository) Claim(
	ctx context.Context, op *entities.EventCreationOperation, maxPending int,
) (*entities.EventCreationOperation, bool, error) {
	if op == nil || op.ID == uuid.Nil || op.AdminID == uuid.Nil ||
		op.OrganizerID == uuid.Nil || op.EventID == uuid.Nil ||
		op.IdempotencyKey == "" || len(op.PayloadHash) != 64 || op.RequestJSON == "" ||
		op.TierIDsJSON == "" || maxPending < 1 || maxPending > 1000 {
		return nil, false, entities.ErrInvalidInput
	}
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, false, fmt.Errorf("begin creation operation claim: %w", err)
	}
	defer tx.Rollback()
	// A transaction-scoped advisory lock serializes outstanding-queue limit
	// across all API instances. Existing identical requests remain idempotent
	// even when the outstanding queue has already reached its limit.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext('uduxpass_event_creation_queue'))"); err != nil {
		return nil, false, fmt.Errorf("serialize Event creation queue capacity: %w", err)
	}
	var existing entities.EventCreationOperation
	query := "SELECT " + eventCreationColumns + " FROM event_creation_operations WHERE admin_id=$1 AND idempotency_key=$2"
	err = tx.GetContext(ctx, &existing, query, op.AdminID, op.IdempotencyKey)
	if err == nil {
		if existing.PayloadHash != op.PayloadHash || existing.OrganizerID != op.OrganizerID {
			return nil, false, entities.ErrConflictError
		}
		if err := tx.Commit(); err != nil {
			return nil, false, err
		}
		return &existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, fmt.Errorf("read prior Event creation operation: %w", err)
	}

	var outstanding int
	if err := tx.GetContext(ctx, &outstanding, `
		SELECT COUNT(*) FROM event_creation_operations WHERE status IN ('queued','processing')
	`); err != nil {
		return nil, false, fmt.Errorf("count outstanding Event creation: %w", err)
	}
	if outstanding >= maxPending {
		return nil, false, entities.NewBusinessRuleError("creation_queue_full",
			"Event creation queue is full; retry after outstanding operations finish", nil)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO event_creation_operations(
			id,admin_id,organizer_id,event_id,idempotency_key,payload_hash,
			request_json,tier_ids_json,status,attempts,created_at,updated_at
		) VALUES($1,$2,$3,$4,$5,$6,CAST($7 AS jsonb),CAST($8 AS jsonb),
			'queued',0,clock_timestamp(),clock_timestamp())
	`, op.ID, op.AdminID, op.OrganizerID, op.EventID, op.IdempotencyKey,
		op.PayloadHash, op.RequestJSON, op.TierIDsJSON); err != nil {
		return nil, false, fmt.Errorf("persist durable Event creation: %w", err)
	}
	if err := tx.GetContext(ctx, &existing, "SELECT "+eventCreationColumns+
		" FROM event_creation_operations WHERE id=$1", op.ID); err != nil {
		return nil, false, fmt.Errorf("reload Event creation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, false, fmt.Errorf("commit Event creation claim: %w", err)
	}
	return &existing, true, nil
}

func (r *eventCreationRepository) GetForActor(ctx context.Context, operationID, adminID uuid.UUID) (*entities.EventCreationOperation, error) {
	if operationID == uuid.Nil || adminID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	var op entities.EventCreationOperation
	err := r.db.GetContext(ctx, &op, "SELECT "+eventCreationColumns+
		" FROM event_creation_operations WHERE id=$1 AND admin_id=$2", operationID, adminID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entities.ErrNotFoundError
	}
	if err != nil {
		return nil, fmt.Errorf("load actor-scoped creation status: %w", err)
	}
	return &op, nil
}

func (r *eventCreationRepository) ClaimNext(
	ctx context.Context, leaseSeconds, maxAttempts int,
) (*entities.EventCreationOperation, error) {
	if leaseSeconds < 30 || leaseSeconds > 3600 || maxAttempts < 1 || maxAttempts > 20 {
		return nil, entities.ErrInvalidInput
	}
	// Expired leases remain recoverable even at maxAttempts: a previous
	// worker may have committed Event+Seats before losing the completion ACK.
	// The coordinator first verifies reserved IDs. After maxAttempts it may
	// recover an existing exact Event but cannot execute another create.
	var op entities.EventCreationOperation
	err := r.db.GetContext(ctx, &op, `
		WITH chosen AS (
			SELECT id FROM event_creation_operations
			 WHERE status='queued' OR
			      (status='processing' AND lease_until <= clock_timestamp())
			 ORDER BY created_at,id FOR UPDATE SKIP LOCKED LIMIT 1
		), claimed AS (
			UPDATE event_creation_operations e
			   SET status='processing',attempts=e.attempts+1,
			       lease_until=clock_timestamp()+make_interval(secs=>$1),
			       updated_at=clock_timestamp(),error_code=NULL
			  FROM chosen WHERE e.id=chosen.id
			RETURNING e.*
		)
		SELECT id,admin_id,organizer_id,event_id,idempotency_key,payload_hash,
		       request_json::text AS request_json,tier_ids_json::text AS tier_ids_json,
		       status,attempts,lease_until,error_code,created_at,updated_at
		  FROM claimed
	`, leaseSeconds)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lease queued Event creation: %w", err)
	}
	return &op, nil
}

func (r *eventCreationRepository) Complete(ctx context.Context, id uuid.UUID, attempt int,
	status entities.EventCreationStatus, errorCode string,
) (bool, error) {
	if id == uuid.Nil || attempt < 1 ||
		(status != entities.EventCreationCreated && status != entities.EventCreationReviewRequired) {
		return false, entities.ErrInvalidInput
	}
	var reason interface{}
	if status == entities.EventCreationReviewRequired {
		if errorCode == "" {
			errorCode = "manual_review"
		}
		reason = errorCode
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE event_creation_operations
		   SET status=$3, error_code=$4,lease_until=NULL,updated_at=clock_timestamp()
		 WHERE id=$1 AND attempts=$2 AND status='processing' AND lease_until > clock_timestamp()
	`, id, attempt, status, reason)
	if err != nil {
		return false, fmt.Errorf("complete fenced Event operation: %w", err)
	}
	count, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if count > 1 {
		return false, fmt.Errorf("invalid creation completion count %d", count)
	}
	return count == 1, nil
}

// EventSnapshotMatches is a conservative no-duplicate recovery oracle.
// The reserved Event/Tier UUIDs (not slug) must exist in the exact organizer
// and all physical assigned seats must match the recorded layout counts.
func (r *eventCreationRepository) EventSnapshotMatches(
	ctx context.Context, op *entities.EventCreationOperation, tierIDs []uuid.UUID,
	physicalSeatCounts []int,
) (bool, error) {
	if op == nil || op.EventID == uuid.Nil || len(tierIDs) != len(physicalSeatCounts) {
		return false, entities.ErrInvalidInput
	}
	var exists bool
	if err := r.db.GetContext(ctx, &exists, `
		SELECT EXISTS (
			SELECT 1 FROM events e
			 WHERE e.id=$1 AND e.organizer_id=$2
			   AND e.created_by_role='admin'
		)
	`, op.EventID, op.OrganizerID); err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	var actualTiers int
	if err := r.db.GetContext(ctx, &actualTiers, `
		SELECT COUNT(*) FROM ticket_tiers WHERE event_id=$1
	`, op.EventID); err != nil {
		return false, err
	}
	// The originally reserved Tier identities must all exist. Legitimate
	// Admin tier additions after a committed Event are not a reason to
	// misreport a lost Finish ACK as an incomplete Event creation.
	if actualTiers < len(tierIDs) {
		return false, nil
	}
	for i, tierID := range tierIDs {
		if tierID == uuid.Nil {
			return false, entities.ErrInvalidInput
		}
		var row struct {
			Seats   int    `db:"seats"`
			Quota   int    `db:"quota"`
			Seating string `db:"seating_type"`
		}
		err := r.db.GetContext(ctx, &row, `
			SELECT COUNT(s.id) AS seats,tt.quota,tt.seating_type
			  FROM ticket_tiers tt
			  LEFT JOIN seats s ON s.ticket_tier_id=tt.id
			 WHERE tt.id=$1 AND tt.event_id=$2
			 GROUP BY tt.id
		`, tierID, op.EventID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if row.Seats != physicalSeatCounts[i] {
			return false, nil
		}
		if physicalSeatCounts[i] > 0 && (row.Quota != physicalSeatCounts[i] || row.Seating != "assigned") {
			return false, nil
		}
		if physicalSeatCounts[i] == 0 && row.Seating != "general_admission" {
			return false, nil
		}
	}
	return true, nil
}

var _ repositories.EventCreationOperationRepository = (*eventCreationRepository)(nil)

func (r *eventCreationRepository) DeferRetry(ctx context.Context, id uuid.UUID, attempt, delaySeconds int) (bool, error) {
	if id == uuid.Nil || attempt < 1 || delaySeconds < 10 || delaySeconds > 3600 {
		return false, entities.ErrInvalidInput
	}
	res, err := r.db.ExecContext(ctx, `
		UPDATE event_creation_operations
		   SET lease_until=clock_timestamp()+make_interval(secs=>$3),
		       error_code='retryable_execution',updated_at=clock_timestamp()
		 WHERE id=$1 AND status='processing' AND attempts=$2 AND lease_until > clock_timestamp()
	`, id, attempt, delaySeconds)
	if err != nil {
		return false, fmt.Errorf("defer creation for bounded retry: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

func (r *eventCreationRepository) GetByActorKey(
	ctx context.Context, adminID uuid.UUID, key string,
) (*entities.EventCreationOperation, error) {
	if adminID == uuid.Nil || len(key) < 16 || len(key) > 128 {
		return nil, entities.ErrInvalidInput
	}
	var op entities.EventCreationOperation
	err := r.db.GetContext(ctx, &op, "SELECT "+eventCreationColumns+
		" FROM event_creation_operations WHERE admin_id=$1 AND idempotency_key=$2",
		adminID, key)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entities.ErrNotFoundError
	}
	if err != nil {
		return nil, fmt.Errorf("read actor-scoped Event operation by recovery key: %w", err)
	}
	return &op, nil
}
