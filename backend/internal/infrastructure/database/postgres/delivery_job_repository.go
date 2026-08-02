package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type deliveryJobRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
}

func NewDeliveryJobRepository(db *sqlx.DB) repositories.DeliveryJobRepository {
	return &deliveryJobRepository{db: db}
}

func NewDeliveryJobRepositoryWithTx(tx *sqlx.Tx) repositories.DeliveryJobRepository {
	return &deliveryJobRepository{db: tx}
}

func (r *deliveryJobRepository) Create(ctx context.Context, job *entities.DeliveryJob) error {
	query := `
		INSERT INTO delivery_jobs (
			id, kind, aggregate_id, payload, status, attempts, max_attempts,
			available_at, locked_at, locked_by, last_error, completed_at,
			created_at, updated_at
		) VALUES (
			:id, :kind, :aggregate_id, :payload, :status, :attempts, :max_attempts,
			:available_at, :locked_at, :locked_by, :last_error, :completed_at,
			:created_at, :updated_at
		)
		ON CONFLICT (kind, aggregate_id) DO NOTHING`
	if _, err := r.db.NamedExecContext(ctx, query, job); err != nil {
		return fmt.Errorf("create delivery job: %w", err)
	}
	return nil
}

func (r *deliveryJobRepository) ClaimAvailable(
	ctx context.Context,
	workerID string,
	limit int,
	leaseTimeout time.Duration,
) ([]*entities.DeliveryJob, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		return nil, fmt.Errorf("worker id is required")
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	leaseSeconds := int64(leaseTimeout.Seconds())
	if leaseSeconds < 30 {
		leaseSeconds = 30
	}

	query := `
		WITH candidates AS (
			SELECT id
			FROM delivery_jobs
			WHERE attempts < max_attempts
			  AND (
				(status = 'pending' AND available_at <= NOW())
				OR
				(status = 'processing' AND locked_at < NOW() - ($3 * INTERVAL '1 second'))
			  )
			ORDER BY available_at ASC, created_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $1
		)
		UPDATE delivery_jobs AS job
		SET status = 'processing',
			locked_at = NOW(),
			locked_by = $2,
			attempts = job.attempts + 1,
			updated_at = NOW()
		FROM candidates
		WHERE job.id = candidates.id
		RETURNING job.id, job.kind, job.aggregate_id, job.payload, job.status,
			job.attempts, job.max_attempts, job.available_at, job.locked_at,
			job.locked_by, job.last_error, job.completed_at,
			job.created_at, job.updated_at`

	var jobs []*entities.DeliveryJob
	if err := r.db.SelectContext(ctx, &jobs, query, limit, workerID, leaseSeconds); err != nil {
		return nil, fmt.Errorf("claim delivery jobs: %w", err)
	}
	return jobs, nil
}

func (r *deliveryJobRepository) MarkCompleted(ctx context.Context, id uuid.UUID, workerID string) error {
	result, err := r.db.ExecContext(ctx, `
		UPDATE delivery_jobs
		SET status = 'completed', completed_at = NOW(), locked_at = NULL,
			locked_by = NULL, last_error = NULL, updated_at = NOW()
		WHERE id = $1 AND status = 'processing' AND locked_by = $2`, id, workerID)
	if err != nil {
		return fmt.Errorf("complete delivery job: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delivery completion rows affected: %w", err)
	}
	if rows == 0 {
		// Either the job is no longer processing, or this worker's lease was
		// reclaimed by another worker. Do not force-complete a job we no longer own.
		return fmt.Errorf("delivery job %s is not held by this worker", id)
	}
	return nil
}

func (r *deliveryJobRepository) MarkRetry(
	ctx context.Context,
	id uuid.UUID,
	workerID string,
	availableAt time.Time,
	lastError string,
	dead bool,
) error {
	status := entities.DeliveryJobStatusPending
	if dead {
		status = entities.DeliveryJobStatusDead
	}
	if len(lastError) > 1000 {
		lastError = lastError[:1000]
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE delivery_jobs
		SET status = $2, available_at = $3, locked_at = NULL, locked_by = NULL,
			last_error = $4, updated_at = NOW()
		WHERE id = $1 AND status = 'processing' AND locked_by = $5`, id, status, availableAt.UTC(), lastError, workerID)
	if err != nil {
		return fmt.Errorf("retry delivery job: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delivery retry rows affected: %w", err)
	}
	if rows == 0 {
		// Lease no longer held by this worker (reclaimed after expiry) or job
		// already finalized. Skip rather than overwrite another worker's state.
		return fmt.Errorf("delivery job %s is not held by this worker", id)
	}
	return nil
}
