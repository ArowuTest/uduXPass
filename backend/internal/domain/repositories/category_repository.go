package repositories

import (
	"context"

	"github.com/uduxpass/backend/internal/domain/entities"
)

// CategoryRepository defines the contract for category data access.
// All implementations must live in infrastructure/database/postgres.
type CategoryRepository interface {
	// GetActive returns all active categories ordered by display_order, name.
	GetActive(ctx context.Context) ([]*entities.Category, error)
}
