package repositories

import (
	"context"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

type EventCreationOperationRepository interface {
	// Claim uses PostgreSQL actor+key uniqueness and a transaction-serialised
	// configurable queue limit. A repeated identical claim returns created=false.
	Claim(ctx context.Context, operation *entities.EventCreationOperation, maxPending int) (*entities.EventCreationOperation, bool, error)
	// GetForActor is the only status read permitted to the Admin HTTP handler.
	GetForActor(ctx context.Context, operationID, adminID uuid.UUID) (*entities.EventCreationOperation, error)
	// GetByActorKey allows safe recovery when the original HTTP202 ACK was
	// lost before the browser learned the operation UUID.
	GetByActorKey(ctx context.Context, adminID uuid.UUID, idempotencyKey string) (*entities.EventCreationOperation,error)
	// ClaimNext uses an expiring lease, FOR UPDATE SKIP LOCKED and attempt fencing.
	ClaimNext(ctx context.Context, leaseSeconds, maxAttempts int) (*entities.EventCreationOperation, error)
	// Complete records final state only for the exact claimed attempt.
	Complete(ctx context.Context, operationID uuid.UUID, attempt int, status entities.EventCreationStatus, errorCode string) (bool, error)
	// DeferRetry retains same Event/Tier UUIDs after a retryable pre-commit
	// error and delays lease reclaim; it never silently creates new identities.
	DeferRetry(ctx context.Context, operationID uuid.UUID, attempt, delaySeconds int) (bool,error)
	// EventSnapshotMatches checks reserved IDs and physical counts after a lost
	// completion ACK, never infers completion from slug or a partial Event row.
	EventSnapshotMatches(ctx context.Context, operation *entities.EventCreationOperation, tierIDs []uuid.UUID, physicalSeatCounts []int) (bool, error)
}
