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

	MarkCompleted(ctx context.Context, id uuid.UUID) error
	MarkRetry(ctx context.Context, id uuid.UUID, availableAt time.Time, lastError string, dead bool) error
}
