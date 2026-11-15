package postgres

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
)

type capacityErrorDB struct {
	execErr  error
	namedErr error
}

func (d *capacityErrorDB) ExecContext(context.Context, string, ...interface{}) (sql.Result, error) {
	return nil, d.execErr
}
func (d *capacityErrorDB) GetContext(context.Context, interface{}, string, ...interface{}) error {
	return nil
}
func (d *capacityErrorDB) SelectContext(context.Context, interface{}, string, ...interface{}) error {
	return nil
}
func (d *capacityErrorDB) NamedExecContext(context.Context, string, interface{}) (sql.Result, error) {
	return nil, d.namedErr
}

func TestAtomicClaimCapacityMapsEventVenueConstraint(t *testing.T) {
	repo := &ticketTierRepository{db: &capacityErrorDB{
		execErr: &pq.Error{Code: "23514", Constraint: "events_venue_capacity_commitment_floor"},
	}}
	if err := repo.AtomicClaimCapacity(context.Background(), uuid.New(), 1); !errors.Is(err, entities.ErrEventCapacityExceeded) {
		t.Fatalf("got %v want ErrEventCapacityExceeded", err)
	}
}

func TestTicketTierUpdateMapsCommitmentFloor(t *testing.T) {
	repo := &ticketTierRepository{db: &capacityErrorDB{
		namedErr: &pq.Error{Code: "23514", Constraint: "ticket_tiers_commitment_floor"},
	}}
	tier := entities.NewTicketTier(uuid.New(), "General", 1000)
	tier.Quota = 1
	if err := repo.Update(context.Background(), tier); !errors.Is(err, entities.ErrTicketTierCapacityCommitted) {
		t.Fatalf("got %v want ErrTicketTierCapacityCommitted", err)
	}
}
