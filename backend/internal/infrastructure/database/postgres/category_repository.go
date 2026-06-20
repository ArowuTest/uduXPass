package postgres

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type categoryRepository struct {
	db *sqlx.DB
}

// NewCategoryRepository creates a new CategoryRepository backed by PostgreSQL.
func NewCategoryRepository(db *sqlx.DB) repositories.CategoryRepository {
	return &categoryRepository{db: db}
}

// GetActive returns all active categories ordered by display_order then name.
func (r *categoryRepository) GetActive(ctx context.Context) ([]*entities.Category, error) {
	var categories []*entities.Category
	query := `
		SELECT id, name, slug, description, icon, color, display_order, is_active, created_at, updated_at
		FROM categories
		WHERE is_active = true
		ORDER BY display_order ASC, name ASC`
	if err := r.db.SelectContext(ctx, &categories, query); err != nil {
		return nil, fmt.Errorf("categoryRepository.GetActive: %w", err)
	}
	if categories == nil {
		categories = []*entities.Category{}
	}
	return categories, nil
}
