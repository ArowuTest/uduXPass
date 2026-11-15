package postgres

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// These tests exercise only the quantity<=0 guard clauses in IncrementSold,
// AtomicClaimCapacity, and ReleaseCapacity — the "last line of defense at the
// data-mutation boundary" documented on AtomicClaimCapacity. Each guard returns
// before touching r.db, so a nil *sqlx.DB is safe here; a real Postgres
// connection would be needed to test the SQL itself.

func TestIncrementSold_RejectsZeroAndNegativeQuantity(t *testing.T) {
	repo := NewTicketTierRepository(nil)

	for _, qty := range []int{0, -1, -100} {
		if err := repo.IncrementSold(context.Background(), uuid.New(), qty); err != entities.ErrInvalidQuantity {
			t.Errorf("quantity=%d: expected ErrInvalidQuantity, got %v", qty, err)
		}
	}
}

func TestAtomicClaimCapacity_RejectsZeroAndNegativeQuantity(t *testing.T) {
	repo := NewTicketTierRepository(nil)

	for _, qty := range []int{0, -1, -100} {
		if err := repo.AtomicClaimCapacity(context.Background(), uuid.New(), qty); err != entities.ErrInvalidQuantity {
			t.Errorf("quantity=%d: expected ErrInvalidQuantity, got %v", qty, err)
		}
	}
}

func TestReleaseCapacity_RejectsZeroAndNegativeQuantity(t *testing.T) {
	repo := NewTicketTierRepository(nil)

	for _, qty := range []int{0, -1, -100} {
		if err := repo.ReleaseCapacity(context.Background(), uuid.New(), qty); err != entities.ErrInvalidQuantity {
			t.Errorf("quantity=%d: expected ErrInvalidQuantity, got %v", qty, err)
		}
	}
}

func TestDecrementSold_RejectsZeroAndNegativeQuantity(t *testing.T) {
	repo := NewTicketTierRepository(nil)

	for _, qty := range []int{0, -1, -100} {
		if err := repo.DecrementSold(context.Background(), uuid.New(), qty); err != entities.ErrInvalidQuantity {
			t.Errorf("quantity=%d: expected ErrInvalidQuantity, got %v", qty, err)
		}
	}
}

func TestConvertHeldToSold_RejectsZeroAndNegativeQuantity(t *testing.T) {
	repo := NewTicketTierRepository(nil)

	for _, qty := range []int{0, -1, -100} {
		if err := repo.ConvertHeldToSold(context.Background(), uuid.New(), qty); err != entities.ErrInvalidQuantity {
			t.Errorf("quantity=%d: expected ErrInvalidQuantity, got %v", qty, err)
		}
	}
}
