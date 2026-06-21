package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type tourRepository struct {
	db interface {
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
}

func NewTourRepository(db *sqlx.DB) repositories.TourRepository {
	return &tourRepository{db: db}
}

func NewTourRepositoryWithTx(tx *sqlx.Tx) repositories.TourRepository {
	return &tourRepository{db: tx}
}

// tourSelectColumns lists every column that maps to entities.Tour db tags.
const tourSelectColumns = `
	t.id, t.organizer_id, t.name, t.slug, t.description,
	t.artist_name, t.tour_image_url, t.start_date, t.end_date,
	t.is_active, t.settings, t.created_at, t.updated_at`

func (r *tourRepository) Create(ctx context.Context, tour *entities.Tour) error {
	query := `
		INSERT INTO tours (
			id, organizer_id, name, slug, description, artist_name,
			tour_image_url, start_date, end_date, is_active, settings,
			created_at, updated_at
		) VALUES (
			:id, :organizer_id, :name, :slug, :description, :artist_name,
			:tour_image_url, :start_date, :end_date, :is_active, :settings,
			:created_at, :updated_at
		)`

	_, err := r.db.NamedExecContext(ctx, query, tour)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				if strings.Contains(pqErr.Detail, "slug") {
					return entities.ErrConflictError
				}
			case "23503": // foreign_key_violation
				return entities.ErrNotFoundError
			}
		}
		return fmt.Errorf("failed to create tour: %w", err)
	}

	return nil
}

func (r *tourRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Tour, error) {
	var tour entities.Tour
	query := fmt.Sprintf(`SELECT %s FROM tours t WHERE t.id = $1`, tourSelectColumns)

	err := r.db.GetContext(ctx, &tour, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get tour by ID: %w", err)
	}

	return &tour, nil
}

func (r *tourRepository) GetBySlug(ctx context.Context, organizerID uuid.UUID, slug string) (*entities.Tour, error) {
	var tour entities.Tour
	query := fmt.Sprintf(`SELECT %s FROM tours t WHERE t.organizer_id = $1 AND t.slug = $2`, tourSelectColumns)

	err := r.db.GetContext(ctx, &tour, query, organizerID, slug)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get tour by slug: %w", err)
	}

	return &tour, nil
}

func (r *tourRepository) GetByOrganizer(ctx context.Context, organizerID uuid.UUID, filter repositories.TourFilter) ([]*entities.Tour, *repositories.PaginationResult, error) {
	filter.OrganizerID = &organizerID
	return r.List(ctx, filter)
}

func (r *tourRepository) Update(ctx context.Context, tour *entities.Tour) error {
	tour.UpdatedAt = time.Now()

	query := `
		UPDATE tours SET
			organizer_id  = :organizer_id,
			name          = :name,
			slug          = :slug,
			description   = :description,
			artist_name   = :artist_name,
			tour_image_url = :tour_image_url,
			start_date    = :start_date,
			end_date      = :end_date,
			is_active     = :is_active,
			settings      = :settings,
			updated_at    = :updated_at
		WHERE id = :id`

	result, err := r.db.NamedExecContext(ctx, query, tour)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505":
				if strings.Contains(pqErr.Detail, "slug") {
					return entities.ErrConflictError
				}
			case "23503":
				return entities.ErrNotFoundError
			}
		}
		return fmt.Errorf("failed to update tour: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrNotFoundError
	}

	return nil
}

func (r *tourRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE tours SET is_active = false, updated_at = NOW() WHERE id = $1`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete tour: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrNotFoundError
	}

	return nil
}

func (r *tourRepository) List(ctx context.Context, filter repositories.TourFilter) ([]*entities.Tour, *repositories.PaginationResult, error) {
	var tours []*entities.Tour
	var totalCount int

	// Build WHERE clause
	whereConditions := []string{"1=1"}
	args := []interface{}{}
	argIndex := 1

	if filter.OrganizerID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("t.organizer_id = $%d", argIndex))
		args = append(args, *filter.OrganizerID)
		argIndex++
	}

	if filter.IsActive != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("t.is_active = $%d", argIndex))
		args = append(args, *filter.IsActive)
		argIndex++
	}

	if filter.Search != "" {
		searchPattern := "%" + filter.Search + "%"
		whereConditions = append(whereConditions, fmt.Sprintf("(t.name ILIKE $%d OR t.description ILIKE $%d OR t.artist_name ILIKE $%d)", argIndex, argIndex, argIndex))
		args = append(args, searchPattern)
		argIndex++
	}

	if filter.StartDateFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("t.start_date >= $%d", argIndex))
		args = append(args, *filter.StartDateFrom)
		argIndex++
	}

	if filter.StartDateTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("t.start_date <= $%d", argIndex))
		args = append(args, *filter.StartDateTo)
		argIndex++
	}

	if filter.EndDateFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("t.end_date >= $%d", argIndex))
		args = append(args, *filter.EndDateFrom)
		argIndex++
	}

	if filter.EndDateTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("t.end_date <= $%d", argIndex))
		args = append(args, *filter.EndDateTo)
		argIndex++
	}

	whereClause := strings.Join(whereConditions, " AND ")

	// Count total records
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM tours t WHERE %s`, whereClause)
	err := r.db.GetContext(ctx, &totalCount, countQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to count tours: %w", err)
	}

	// Pagination defaults
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 {
		filter.Limit = 20
	}

	// ORDER BY — whitelist permitted columns to prevent SQL injection (Fix #2)
	sortCol := "t.created_at"
	switch filter.SortBy {
	case "id":
		sortCol = "t.id"
	case "name":
		sortCol = "t.name"
	case "created_at":
		sortCol = "t.created_at"
	case "updated_at":
		sortCol = "t.updated_at"
	}
	sortDir := "DESC"
	if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
		sortDir = "ASC"
	}
	orderBy := sortCol + " " + sortDir

	offset := (filter.Page - 1) * filter.Limit
	query := fmt.Sprintf(`SELECT %s FROM tours t WHERE %s ORDER BY %s LIMIT $%d OFFSET $%d`,
		tourSelectColumns, whereClause, orderBy, argIndex, argIndex+1)
	args = append(args, filter.Limit, offset)

	err = r.db.SelectContext(ctx, &tours, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list tours: %w", err)
	}

	totalPages := (totalCount + filter.Limit - 1) / filter.Limit
	pagination := &repositories.PaginationResult{
		Page:       filter.Page,
		Limit:      filter.Limit,
		Total:      totalCount,
		TotalPages: totalPages,
	}

	return tours, pagination, nil
}

func (r *tourRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM tours WHERE id = $1)`
	err := r.db.GetContext(ctx, &exists, query, id)
	if err != nil {
		return false, fmt.Errorf("failed to check tour existence: %w", err)
	}
	return exists, nil
}

func (r *tourRepository) ExistsBySlug(ctx context.Context, organizerID uuid.UUID, slug string) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM tours WHERE organizer_id = $1 AND slug = $2)`
	err := r.db.GetContext(ctx, &exists, query, organizerID, slug)
	if err != nil {
		return false, fmt.Errorf("failed to check tour slug existence: %w", err)
	}
	return exists, nil
}

func (r *tourRepository) GetActive(ctx context.Context, filter repositories.TourFilter) ([]*entities.Tour, *repositories.PaginationResult, error) {
	isActive := true
	filter.IsActive = &isActive
	return r.List(ctx, filter)
}

func (r *tourRepository) GetOngoing(ctx context.Context, filter repositories.TourFilter) ([]*entities.Tour, *repositories.PaginationResult, error) {
	now := time.Now()
	filter.StartDateTo = &now
	filter.EndDateFrom = &now
	isActive := true
	filter.IsActive = &isActive
	return r.List(ctx, filter)
}

func (r *tourRepository) GetTourStats(ctx context.Context, tourID uuid.UUID) (*repositories.TourStats, error) {
	var stats repositories.TourStats

	query := `
		SELECT
			t.id as tour_id,
			COALESCE(COUNT(DISTINCT e.id), 0) as total_events,
			COALESCE(COUNT(DISTINCT CASE WHEN e.status = 'published' THEN e.id END), 0) as published_events,
			0 as on_sale_events,
			0 as sold_out_events,
			0 as completed_events,
			0 as cancelled_events,
			0 as total_tickets,
			0 as sold_tickets,
			COALESCE(SUM(CASE WHEN o.status = 'paid' THEN o.total_amount ELSE 0 END), 0) as total_revenue,
			0 as confirmed_revenue,
			MIN(e.event_date) as first_event_date,
			MAX(e.event_date) as last_event_date
		FROM tours t
		LEFT JOIN events e ON t.id = e.tour_id AND e.is_active = true
		LEFT JOIN orders o ON e.id = o.event_id AND o.is_active = true
		WHERE t.id = $1
		GROUP BY t.id`

	err := r.db.GetContext(ctx, &stats, query, tourID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get tour stats: %w", err)
	}

	return &stats, nil
}

func (r *tourRepository) GetStats(ctx context.Context, tourID uuid.UUID) (*repositories.TourStats, error) {
	return r.GetTourStats(ctx, tourID)
}

func (r *tourRepository) GetUpcoming(ctx context.Context, filter repositories.TourFilter) ([]*entities.Tour, *repositories.PaginationResult, error) {
	now := time.Now()
	filter.StartDateFrom = &now
	return r.List(ctx, filter)
}

func (r *tourRepository) GetByDateRange(ctx context.Context, startDate, endDate time.Time, filter repositories.TourFilter) ([]*entities.Tour, *repositories.PaginationResult, error) {
	filter.StartDateFrom = &startDate
	filter.EndDateTo = &endDate
	return r.List(ctx, filter)
}
