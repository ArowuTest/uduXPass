package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// DeliveryJobRepository persists and leases durable post-commit delivery work.
type DeliveryJobRepository interface {
	// Create is idempotent for the same kind + aggregate_id.
	Create(ctx context.Context, job *entities.DeliveryJob) error

	// ClaimAvailable atomically leases available jobs to a worker. Expired
	// processing leases are reclaimable, making process termination recoverable.
	ClaimAvailable(ctx context.Context, workerID string, limit int, leaseTimeout time.Duration) ([]*entities.DeliveryJob, error)

	// MarkCompleted and MarkRetry are lease-fenced: workerID must match the
	// current lease holder (locked_by). A worker whose lease expired and was
	// reclaimed by another worker cannot finalize a job it no longer owns.
	MarkCompleted(ctx context.Context, id uuid.UUID, workerID string) error
	MarkRetry(ctx context.Context, id uuid.UUID, workerID string, availableAt time.Time, lastError string, dead bool) error

	// ListRecipientReceipts returns previously accepted recipient deliveries
	// for a single leased order-level ticket_email job. A subsequent retry
	// must never knowingly resend those signed admission tokens.
	ListRecipientReceipts(ctx context.Context, jobID uuid.UUID) (map[uuid.UUID]bool, error)
	// RecordRecipientSent is fenced by the current worker and job claim attempt.
	// The destination is stored only as a SHA-256 digest, never raw recipient PII.
	RecordRecipientSent(ctx context.Context, jobID, recipientID uuid.UUID, workerID string, attempt int, verifiedEmail string) error
}
