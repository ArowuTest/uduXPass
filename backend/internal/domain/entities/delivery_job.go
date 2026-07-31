package entities

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type DeliveryJobKind string

type DeliveryJobStatus string

const (
	DeliveryJobKindTicketEmail DeliveryJobKind = "ticket_email"

	DeliveryJobStatusPending    DeliveryJobStatus = "pending"
	DeliveryJobStatusProcessing DeliveryJobStatus = "processing"
	DeliveryJobStatusCompleted  DeliveryJobStatus = "completed"
	DeliveryJobStatusDead       DeliveryJobStatus = "dead"
)

// DeliveryJob is a durable outbox item. AggregateID identifies the order for a
// ticket-email job. Payload is reserved for future provider-neutral delivery
// types without requiring a schema change.
type DeliveryJob struct {
	ID          uuid.UUID         `json:"id" db:"id"`
	Kind        DeliveryJobKind   `json:"kind" db:"kind"`
	AggregateID uuid.UUID         `json:"aggregate_id" db:"aggregate_id"`
	Payload     json.RawMessage   `json:"payload" db:"payload"`
	Status      DeliveryJobStatus `json:"status" db:"status"`
	Attempts    int               `json:"attempts" db:"attempts"`
	MaxAttempts int               `json:"max_attempts" db:"max_attempts"`
	AvailableAt time.Time         `json:"available_at" db:"available_at"`
	LockedAt    *time.Time        `json:"locked_at,omitempty" db:"locked_at"`
	LockedBy    *string           `json:"locked_by,omitempty" db:"locked_by"`
	LastError   *string           `json:"last_error,omitempty" db:"last_error"`
	CompletedAt *time.Time        `json:"completed_at,omitempty" db:"completed_at"`
	CreatedAt   time.Time         `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time         `json:"updated_at" db:"updated_at"`
}

func NewDeliveryJob(kind DeliveryJobKind, aggregateID uuid.UUID) *DeliveryJob {
	now := time.Now().UTC()
	return &DeliveryJob{
		ID:          uuid.New(),
		Kind:        kind,
		AggregateID: aggregateID,
		Payload:     json.RawMessage(`{}`),
		Status:      DeliveryJobStatusPending,
		Attempts:    0,
		MaxAttempts: 10,
		AvailableAt: now,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}
