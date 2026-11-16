package entities

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// EventCreationStatus separates durable job custody from Event publication.
// Only a COMPLETE operation proves an Event and all physical seats committed.
type EventCreationStatus string

const (
	EventCreationQueued         EventCreationStatus = "queued"
	EventCreationProcessing     EventCreationStatus = "processing"
	EventCreationCreated        EventCreationStatus = "created"
	EventCreationReviewRequired EventCreationStatus = "review_required"
)

// EventCreationOperation is source for one actor-scoped idempotent Admin
// creation, with immutable server-generated Event and Tier identities.
type EventCreationOperation struct {
	ID             uuid.UUID           `json:"id" db:"id"`
	AdminID        uuid.UUID           `json:"admin_id" db:"admin_id"`
	OrganizerID    uuid.UUID           `json:"organizer_id" db:"organizer_id"`
	EventID        uuid.UUID           `json:"event_id" db:"event_id"`
	IdempotencyKey string              `json:"-" db:"idempotency_key"`
	PayloadHash    string              `json:"-" db:"payload_hash"`
	RequestJSON    string              `json:"-" db:"request_json"`
	TierIDsJSON    string              `json:"-" db:"tier_ids_json"`
	Status         EventCreationStatus `json:"status" db:"status"`
	Attempts       int                 `json:"attempts" db:"attempts"`
	LeaseUntil     *time.Time          `json:"lease_until,omitempty" db:"lease_until"`
	ErrorCode      *string             `json:"error_code,omitempty" db:"error_code"`
	CreatedAt      time.Time           `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at" db:"updated_at"`
}

func (o *EventCreationOperation) TierIDs() ([]uuid.UUID, error) {
	var ids []uuid.UUID
	if o == nil {
		return nil, NewValidationError("operation", "creation operation missing")
	}
	if err := json.Unmarshal([]byte(o.TierIDsJSON), &ids); err != nil {
		return nil, err
	}
	return ids, nil
}
