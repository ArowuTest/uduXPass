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

type eventRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
}

func NewEventRepository(db *sqlx.DB) repositories.EventRepository {
	return &eventRepository{db: db}
}

func NewEventRepositoryWithTx(tx *sqlx.Tx) repositories.EventRepository {
	return &eventRepository{db: tx}
}

// The operation row is unique per reserved event. A worker holding the lock
// is skipped by ClaimNext until its entire event transaction commits or rolls back.
func (r *eventRepository) LockCreationAttempt(ctx context.Context, eventID, adminID, organizerID uuid.UUID, attempt int) error {
	var active bool
	err := r.db.GetContext(ctx, &active, `SELECT lease_until > clock_timestamp()
 FROM event_creation_operations
 WHERE event_id=$1 AND admin_id=$2 AND organizer_id=$3
 AND attempts=$4 AND status='processing' AND lease_until IS NOT NULL FOR UPDATE`,
		eventID, adminID, organizerID, attempt)
	if err == sql.ErrNoRows || (err == nil && !active) {
		return fmt.Errorf("event creation attempt expired or superseded")
	}
	if err != nil {
		return fmt.Errorf("lock event creation attempt: %w", err)
	}
	return nil
}

func (r *eventRepository) Create(ctx context.Context, event *entities.Event) error {
	query := `
			INSERT INTO events (
				id, organizer_id, category_id, name, slug, description,
				event_date, doors_open, venue_name, venue_address,
				venue_city, venue_state, venue_country, venue_capacity,
				event_image_url, thumbnail_url, promo_video_url, gallery_images, status, created_by_role, submitted_for_review_at, event_end_date, sale_start, sale_end,
				enable_momo, enable_paystack, livestream_url, seating_chart_url,
				momo_discount_percent,
				settings, is_active, created_at, updated_at
			) VALUES (
				:id, :organizer_id, :category_id, :name, :slug, :description,
				:event_date, :doors_open, :venue_name, :venue_address,
				:venue_city, :venue_state, :venue_country, :venue_capacity,
				:event_image_url, :thumbnail_url, :promo_video_url, :gallery_images, :status, :created_by_role, :submitted_for_review_at, :event_end_date, :sale_start, :sale_end,
				:enable_momo, :enable_paystack, :livestream_url, :seating_chart_url,
				:momo_discount_percent,
				:settings, :is_active, :created_at, :updated_at
			)`

	_, err := r.db.NamedExecContext(ctx, query, event)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				if strings.Contains(pqErr.Detail, "slug") {
					return entities.ErrConflictError
				}
			}
		}
		return fmt.Errorf("failed to create event: %w", err)
	}

	// Explicit positional UPDATE for toggle fields — safeguards against sqlx named-param
	// binding issues with bool fields in mixed-type structs (JSONB + bool).
	_, err = r.db.ExecContext(ctx,
		`UPDATE events SET enable_momo = $1, enable_paystack = $2, has_livestream = $3, momo_discount_enabled = $4 WHERE id = $5`,
		event.EnableMomo, event.EnablePaystack, event.HasLivestream, event.MoMoDiscountEnabled, event.ID)
	if err != nil {
		return fmt.Errorf("failed to set payment toggles: %w", err)
	}

	return nil
}

func (r *eventRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Event, error) {
	return r.getByID(ctx, id, "")
}

// GetByIDForUpdate provides a current PostgreSQL row lock for the duration
// of the canonical Event publishing UnitOfWork.
func (r *eventRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*entities.Event, error) {
	return r.getByID(ctx, id, " FOR UPDATE OF e")
}

// Shared locks allow concurrent reservations but serialize event edits with the hold.
func (r *eventRepository) GetByIDForShare(ctx context.Context, id uuid.UUID) (*entities.Event, error) {
	return r.getByID(ctx, id, " FOR SHARE OF e")
}

func (r *eventRepository) getByID(ctx context.Context, id uuid.UUID, lock string) (*entities.Event, error) {
	var event entities.Event
	query := `
		SELECT e.id, e.organizer_id, e.category_id, e.name, e.slug, e.description,
			   e.event_date, e.doors_open, e.venue_name, e.venue_address,
			   e.venue_city, e.venue_state, e.venue_country, e.venue_capacity,
			   e.event_image_url, e.thumbnail_url, e.promo_video_url, e.gallery_images,
			   e.status, e.created_by_role, e.submitted_for_review_at,
			   e.event_end_date, e.sale_start, e.sale_end,
			   e.enable_momo, e.enable_paystack, e.has_livestream,
			   e.livestream_url, e.seating_chart_url, e.momo_discount_enabled,
			   e.momo_discount_percent, e.settings, e.created_at, e.updated_at, e.is_active
		  FROM events e
		 WHERE e.id = $1 AND e.is_active = true`
	query += lock
	if err := r.db.GetContext(ctx, &event, query, id); err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrEventNotFound
		}
		return nil, fmt.Errorf("load current Event publication authority: %w", err)
	}
	return &event, nil
}

// LockEligibleTierForPublication prevents a stale tier eligibility snapshot
// from authorizing publication after a concurrent tier change. Lock the
// canonical active tier row in this Event UoW before conditional publish.
func (r *eventRepository) LockEligibleTierForPublication(ctx context.Context, eventID uuid.UUID) (bool, error) {
	var tierID uuid.UUID
	err := r.db.GetContext(ctx, &tierID, `
		SELECT id
		  FROM ticket_tiers
		 WHERE event_id=$1 AND is_active=true AND quota>0
		   AND (sale_end IS NULL OR sale_end >= clock_timestamp())
		 ORDER BY id
		 LIMIT 1
		 FOR UPDATE
	`, eventID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock current publishable tier: %w", err)
	}
	return tierID != uuid.Nil, nil
}

// PublishIfEligible is a compare-and-set against the *current* Event and
// source tiers. A duplicate checker or a tier deleted during review cannot
// succeed through a stale Event struct or full-column repository update.
func (r *eventRepository) PublishIfEligible(ctx context.Context, eventID uuid.UUID) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE events e
		   SET status='published', updated_at=clock_timestamp()
		 WHERE e.id=$1 AND e.is_active=true AND e.status='draft'
		   AND (e.created_by_role <> 'organizer' OR e.submitted_for_review_at IS NOT NULL)
		   AND EXISTS (
		    SELECT 1 FROM ticket_tiers tt
		     WHERE tt.event_id=e.id AND tt.is_active=true AND tt.quota>0
		       AND (tt.sale_end IS NULL OR tt.sale_end>=clock_timestamp())
		   )
	`, eventID)
	if err != nil {
		return false, fmt.Errorf("conditionally publish eligible Event: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read conditional publication result: %w", err)
	}
	if count > 1 {
		return false, fmt.Errorf("publication unexpectedly updated %d Events", count)
	}
	return count == 1, nil
}

func (r *eventRepository) GetBySlug(ctx context.Context, organizerID uuid.UUID, slug string) (*entities.Event, error) {
	var event entities.Event
	query := `
		SELECT e.id, e.organizer_id, e.category_id, e.name, e.slug, e.description,
			   e.event_date, e.doors_open, e.venue_name, e.venue_address,
			   e.venue_city, e.venue_state, e.venue_country, e.venue_capacity,
			   e.event_image_url, e.thumbnail_url, e.promo_video_url, e.gallery_images, e.status, e.event_end_date, e.sale_start, e.sale_end,
			   e.enable_momo, e.enable_paystack, e.has_livestream, e.livestream_url, e.seating_chart_url, e.momo_discount_enabled, e.momo_discount_percent, e.settings, e.created_at, e.updated_at, e.is_active
		FROM events e
		WHERE e.organizer_id = $1 AND e.slug = $2 AND e.is_active = true`

	err := r.db.GetContext(ctx, &event, query, organizerID, slug)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrEventNotFound
		}
		return nil, fmt.Errorf("failed to get event by slug: %w", err)
	}

	return &event, nil
}

// GetBySlugAny retrieves an event by slug across all organizers.
// Used by the public GET /events/:id endpoint which accepts either a UUID or a slug.
func (r *eventRepository) GetBySlugAny(ctx context.Context, slug string) (*entities.Event, error) {
	var event entities.Event
	query := `
		SELECT e.id, e.organizer_id, e.category_id, e.name, e.slug, e.description,
			   e.event_date, e.doors_open, e.venue_name, e.venue_address,
			   e.venue_city, e.venue_state, e.venue_country, e.venue_capacity,
			   e.event_image_url, e.thumbnail_url, e.promo_video_url, e.gallery_images,
			   e.status, e.event_end_date, e.sale_start, e.sale_end,
			   e.enable_momo, e.enable_paystack, e.has_livestream, e.livestream_url, e.seating_chart_url, e.momo_discount_enabled, e.momo_discount_percent, e.settings, e.created_at, e.updated_at, e.is_active
		FROM events e
		WHERE e.slug = $1 AND e.is_active = true
		ORDER BY e.created_at DESC
		LIMIT 1`

	err := r.db.GetContext(ctx, &event, query, slug)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrEventNotFound
		}
		return nil, fmt.Errorf("failed to get event by slug: %w", err)
	}

	return &event, nil
}

func (r *eventRepository) buildEventQuery(baseQuery string, filter repositories.EventFilter) (string, []interface{}) {
	query := baseQuery + " WHERE e.is_active = true"
	args := []interface{}{}
	argIndex := 1

	if filter.OrganizerID != nil {
		query += fmt.Sprintf(" AND e.organizer_id = $%d", argIndex)
		args = append(args, *filter.OrganizerID)
		argIndex++
	}

	if filter.TourID != nil {
		query += fmt.Sprintf(" AND e.tour_id = $%d", argIndex)
		args = append(args, *filter.TourID)
		argIndex++
	}

	if filter.Status != nil {
		query += fmt.Sprintf(" AND e.status = $%d", argIndex)
		args = append(args, *filter.Status)
		argIndex++
	}
	if len(filter.Statuses) > 0 {
		query += fmt.Sprintf(" AND e.status::text = ANY($%d)", argIndex)
		args = append(args, pq.Array(filter.Statuses))
		argIndex++
	}

	if filter.CreatedByRole != "" {
		query += fmt.Sprintf(" AND e.created_by_role = $%d", argIndex)
		args = append(args, filter.CreatedByRole)
		argIndex++
	}

	if filter.SubmittedForReview != nil {
		if *filter.SubmittedForReview {
			query += " AND e.submitted_for_review_at IS NOT NULL"
		} else {
			query += " AND e.submitted_for_review_at IS NULL"
		}
	}

	if filter.City != "" {
		query += fmt.Sprintf(" AND e.venue_city ILIKE $%d", argIndex)
		args = append(args, "%"+filter.City+"%")
		argIndex++
	}

	if filter.Country != "" {
		query += fmt.Sprintf(" AND e.venue_country ILIKE $%d", argIndex)
		args = append(args, "%"+filter.Country+"%")
		argIndex++
	}

	if filter.Search != "" {
		query += fmt.Sprintf(" AND (e.name ILIKE $%d OR e.description ILIKE $%d OR e.venue_name ILIKE $%d)", argIndex, argIndex, argIndex)
		searchTerm := "%" + filter.Search + "%"
		args = append(args, searchTerm)
		argIndex++
	}
	if filter.EventDateFrom != nil {
		query += fmt.Sprintf(" AND e.event_date >= $%d", argIndex)
		args = append(args, *filter.EventDateFrom)
		argIndex++
	}

	if filter.EventDateTo != nil {
		query += fmt.Sprintf(" AND e.event_date <= $%d", argIndex)
		args = append(args, *filter.EventDateTo)
		argIndex++
	}
	if filter.EffectiveEndBefore != nil {
		query += fmt.Sprintf(" AND COALESCE(e.event_end_date, e.event_date) < $%d", argIndex)
		args = append(args, *filter.EffectiveEndBefore)
	}

	return query, args
}

func (r *eventRepository) List(ctx context.Context, filter repositories.EventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	var events []*entities.Event

	baseQuery := `
		SELECT e.id, e.organizer_id, e.category_id, e.name, e.slug, e.description,
			   e.event_date, e.doors_open, e.venue_name, e.venue_address,
			   e.venue_city, e.venue_state, e.venue_country, e.venue_capacity,
			   e.event_image_url, e.thumbnail_url, e.promo_video_url, e.gallery_images, e.status, e.created_by_role, e.submitted_for_review_at, e.event_end_date, e.sale_start, e.sale_end,
			   e.enable_momo, e.enable_paystack, e.has_livestream, e.livestream_url, e.seating_chart_url, e.momo_discount_enabled, e.momo_discount_percent, e.settings, e.created_at, e.updated_at, e.is_active
		FROM events e`

	query, args := r.buildEventQuery(baseQuery, filter)
	cursorMode := filter.Keyset
	if filter.Cursor != nil {
		op := "<"
		if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
			op = ">"
		}
		query += fmt.Sprintf(" AND (e.created_at, e.id) %s ($%d, $%d)", op, len(args)+1, len(args)+2)
		args = append(args, filter.Cursor.Time, filter.Cursor.ID)
	}

	// Add ordering — whitelist permitted columns to prevent SQL injection (Fix #2)
	sortCol := "e.created_at"
	if !cursorMode {
		sortCol = "e.event_date"
		switch filter.SortBy {
		case "id":
			sortCol = "e.id"
		case "title", "name":
			sortCol = "e.name"
		case "event_date":
			sortCol = "e.event_date"
		case "created_at":
			sortCol = "e.created_at"
		case "updated_at":
			sortCol = "e.updated_at"
		case "status":
			sortCol = "e.status"
		}
	}
	sortDir := "DESC"
	if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
		sortDir = "ASC"
	}
	query += " ORDER BY " + sortCol + " " + sortDir + ", e.id " + sortDir

	// Count total records
	countQuery := "SELECT COUNT(*) FROM events e"
	countQuery, countArgs := r.buildEventQuery(countQuery, filter)

	var total int
	if !cursorMode {
		err := r.db.GetContext(ctx, &total, countQuery, countArgs...)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to count events: %w", err)
		}
	}

	// Add pagination
	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", len(args)+1)
		queryLimit := filter.Limit
		if cursorMode {
			queryLimit++
		}
		args = append(args, queryLimit)

		offset := (filter.Page - 1) * filter.Limit
		if offset > 0 {
			query += fmt.Sprintf(" OFFSET $%d", len(args)+1)
			args = append(args, offset)
		}
	}

	err := r.db.SelectContext(ctx, &events, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list events: %w", err)
	}

	hasMore := cursorMode && len(events) > filter.Limit
	if hasMore {
		events = events[:filter.Limit]
	}
	pagination := repositories.NewPaginationResult(filter.Page, filter.Limit, total)
	pagination.HasMore = hasMore
	return events, pagination, nil
}

// publicEventDateWindowClause builds the SQL fragment (and its args) that scopes
// ListPublic to the "live" or "completed" date window, based on each event's
// effective end date (event_end_date if set, else event_date). Shared between the
// main query and the count query so both stay in sync — see PublicEventFilter.When.
func publicEventDateWindowClause(filter repositories.PublicEventFilter, argIndex int) (string, []interface{}, int) {
	if filter.When == "completed" {
		clause := " AND COALESCE(e.event_end_date, e.event_date) < NOW()"
		args := []interface{}{}
		if filter.CompletedWindowStart != nil {
			clause += fmt.Sprintf(" AND COALESCE(e.event_end_date, e.event_date) >= $%d", argIndex)
			args = append(args, *filter.CompletedWindowStart)
			argIndex++
		}
		return clause, args, argIndex
	}
	// Default ("live"): effective end hasn't passed yet.
	return " AND COALESCE(e.event_end_date, e.event_date) >= NOW()", nil, argIndex
}

func (r *eventRepository) ListPublic(ctx context.Context, filter repositories.PublicEventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	var events []*entities.Event
	cursorMode := filter.Keyset

	query := `
		SELECT e.id, e.organizer_id, e.category_id, e.name, e.slug, e.description,
			   e.event_date, e.doors_open, e.venue_name, e.venue_address, 
			   e.venue_city, e.venue_state, e.venue_country, e.venue_capacity,
			   e.event_image_url, e.thumbnail_url, e.promo_video_url, e.gallery_images, e.status, e.event_end_date, e.sale_start, e.sale_end,
			   e.enable_momo, e.enable_paystack, e.has_livestream, e.livestream_url, e.seating_chart_url, e.momo_discount_enabled, e.momo_discount_percent, e.settings, e.created_at, e.updated_at, e.is_active,
			   (
				   SELECT MIN(tt.price)
				   FROM ticket_tiers tt
				   WHERE tt.event_id = e.id
				     AND tt.is_active = true
				     AND COALESCE(tt.is_on_sale, true) = true
			   ) AS min_price,
			   (
				   SELECT MAX(tt.price)
				   FROM ticket_tiers tt
				   WHERE tt.event_id = e.id
				     AND tt.is_active = true
				     AND COALESCE(tt.is_on_sale, true) = true
			   ) AS max_price
		FROM events e
		WHERE e.is_active = true AND e.status IN ('published', 'on_sale')`

	argIndex := 1
	dateWindowClause, args, argIndex := publicEventDateWindowClause(filter, argIndex)
	query += dateWindowClause

	if filter.City != "" {
		query += fmt.Sprintf(" AND e.venue_city ILIKE $%d", argIndex)
		args = append(args, "%"+filter.City+"%")
		argIndex++
	}

	if filter.Country != "" {
		query += fmt.Sprintf(" AND e.venue_country ILIKE $%d", argIndex)
		args = append(args, "%"+filter.Country+"%")
		argIndex++
	}

	if filter.Search != "" {
		query += fmt.Sprintf(" AND (e.name ILIKE $%d OR e.description ILIKE $%d)", argIndex, argIndex)
		searchTerm := "%" + filter.Search + "%"
		args = append(args, searchTerm)
	}
	if filter.Cursor != nil {
		op := ">"
		if filter.When == "completed" {
			op = "<"
		}
		query += fmt.Sprintf(" AND (e.event_date, e.id) %s ($%d, $%d)", op, argIndex, argIndex+1)
		args = append(args, filter.Cursor.Time, filter.Cursor.ID)
	}

	// Count total records with same filters
	countQuery := "SELECT COUNT(*) FROM events e WHERE e.is_active = true AND e.status IN ('published', 'on_sale')"
	countArgIndex := 1
	countDateWindowClause, countArgs, countArgIndex := publicEventDateWindowClause(filter, countArgIndex)
	countQuery += countDateWindowClause

	if filter.City != "" {
		countQuery += fmt.Sprintf(" AND e.venue_city ILIKE $%d", countArgIndex)
		countArgs = append(countArgs, "%"+filter.City+"%")
		countArgIndex++
	}

	if filter.Country != "" {
		countQuery += fmt.Sprintf(" AND e.venue_country ILIKE $%d", countArgIndex)
		countArgs = append(countArgs, "%"+filter.Country+"%")
		countArgIndex++
	}

	if filter.Search != "" {
		countQuery += fmt.Sprintf(" AND (e.name ILIKE $%d OR e.description ILIKE $%d)", countArgIndex, countArgIndex)
		searchTerm := "%" + filter.Search + "%"
		countArgs = append(countArgs, searchTerm)
	}

	var total int
	if !cursorMode {
		err := r.db.GetContext(ctx, &total, countQuery, countArgs...)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to count public events: %w", err)
		}
	}

	// Add ordering and pagination — "completed" shows most-recently-ended first,
	// "live" (default) shows soonest-upcoming first.
	if filter.When == "completed" {
		query += " ORDER BY e.event_date DESC, e.id DESC"
	} else {
		query += " ORDER BY e.event_date ASC, e.id ASC"
	}

	if filter.Limit > 0 {
		query += fmt.Sprintf(" LIMIT $%d", len(args)+1)
		queryLimit := filter.Limit
		if cursorMode {
			queryLimit++
		}
		args = append(args, queryLimit)

		offset := (filter.Page - 1) * filter.Limit
		if offset > 0 {
			query += fmt.Sprintf(" OFFSET $%d", len(args)+1)
			args = append(args, offset)
		}
	}

	err := r.db.SelectContext(ctx, &events, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list public events: %w", err)
	}
	hasMore := cursorMode && len(events) > filter.Limit
	if hasMore {
		events = events[:filter.Limit]
	}

	pagination := repositories.NewPaginationResult(filter.Page, filter.Limit, total)
	pagination.HasMore = hasMore
	return events, pagination, nil
}

func (r *eventRepository) GetByOrganizer(ctx context.Context, organizerID uuid.UUID, filter repositories.EventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	filter.OrganizerID = &organizerID
	return r.List(ctx, filter)
}

func (r *eventRepository) GetByTour(ctx context.Context, tourID uuid.UUID, filter repositories.EventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	filter.TourID = &tourID
	return r.List(ctx, filter)
}

func (r *eventRepository) GetUpcoming(ctx context.Context, filter repositories.EventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	now := time.Now()
	filter.EventDateFrom = &now
	return r.List(ctx, filter)
}

func (r *eventRepository) GetByCity(ctx context.Context, city string, filter repositories.EventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	filter.City = city
	return r.List(ctx, filter)
}

func (r *eventRepository) GetByDateRange(ctx context.Context, startDate, endDate time.Time, filter repositories.EventFilter) ([]*entities.Event, *repositories.PaginationResult, error) {
	filter.EventDateFrom = &startDate
	filter.EventDateTo = &endDate
	return r.List(ctx, filter)
}

func (r *eventRepository) Update(ctx context.Context, event *entities.Event) error {
	query := `
		UPDATE events SET
			category_id = :category_id,
			name = :name,
			slug = :slug,
			description = :description,
			event_date = :event_date,
			doors_open = :doors_open,
			venue_name = :venue_name,
			venue_address = :venue_address,
			venue_city = :venue_city,
			venue_state = :venue_state,
			venue_country = :venue_country,
			venue_capacity = :venue_capacity,
			event_image_url = :event_image_url,
			thumbnail_url = :thumbnail_url,
			promo_video_url = :promo_video_url,
			gallery_images = :gallery_images,
			-- Lifecycle status is owned by PublishIfEligible and dedicated
			-- transition methods, never by a generic Event field update.
			submitted_for_review_at = COALESCE(submitted_for_review_at, :submitted_for_review_at),
			event_end_date = :event_end_date,
			sale_start = :sale_start,
			sale_end = :sale_end,
			enable_momo = :enable_momo,
			enable_paystack = :enable_paystack,
			livestream_url = :livestream_url,
			seating_chart_url = :seating_chart_url,
			momo_discount_percent = :momo_discount_percent,
			settings = :settings,
			updated_at = :updated_at
		WHERE id = :id AND is_active = true AND status = :status`

	result, err := r.db.NamedExecContext(ctx, query, event)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				if strings.Contains(pqErr.Detail, "slug") {
					return entities.ErrConflictError
				}
			case "23514": // authoritative venue-capacity floor
				if pqErr.Constraint == "events_venue_capacity_commitment_floor" {
					return entities.ErrEventCapacityExceeded
				}
			}
		}
		return fmt.Errorf("failed to update event: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrEventNotFound
	}

	// Explicit positional UPDATE for toggle fields (same safeguard as Create).
	_, err = r.db.ExecContext(ctx,
		`UPDATE events SET enable_momo = $1, enable_paystack = $2, has_livestream = $3, momo_discount_enabled = $4 WHERE id = $5`,
		event.EnableMomo, event.EnablePaystack, event.HasLivestream, event.MoMoDiscountEnabled, event.ID)
	if err != nil {
		return fmt.Errorf("failed to set payment toggles: %w", err)
	}

	return nil
}

func (r *eventRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE events SET is_active = false, updated_at = NOW() WHERE id = $1 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete event: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrEventNotFound
	}

	return nil
}

func (r *eventRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM events WHERE id = $1 AND is_active = true)`

	err := r.db.GetContext(ctx, &exists, query, id)
	if err != nil {
		return false, fmt.Errorf("failed to check if event exists: %w", err)
	}

	return exists, nil
}

func (r *eventRepository) ExistsBySlug(ctx context.Context, organizerID uuid.UUID, slug string) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM events WHERE organizer_id = $1 AND slug = $2 AND is_active = true)`

	err := r.db.GetContext(ctx, &exists, query, organizerID, slug)
	if err != nil {
		return false, fmt.Errorf("failed to check if event exists by slug: %w", err)
	}

	return exists, nil
}

func (r *eventRepository) GetEventStats(ctx context.Context, eventID uuid.UUID) (*repositories.EventStats, error) {
	stats := &repositories.EventStats{EventID: eventID}

	// Aggregate order stats for this event
	orderStatsQuery := `
		SELECT
			COUNT(*) AS total_orders,
			COUNT(CASE WHEN status = 'paid' THEN 1 END) AS paid_orders,
			COUNT(CASE WHEN status = 'pending' THEN 1 END) AS pending_orders,
			COUNT(CASE WHEN status = 'cancelled' THEN 1 END) AS cancelled_orders,
			COUNT(CASE WHEN status = 'refunded' THEN 1 END) AS refunded_orders,
			COALESCE(SUM(total_amount), 0) AS total_revenue,
			COALESCE(SUM(CASE WHEN status = 'paid' THEN total_amount ELSE 0 END), 0) AS confirmed_revenue,
			COALESCE(SUM(CASE WHEN status = 'pending' THEN total_amount ELSE 0 END), 0) AS pending_revenue,
			COALESCE(SUM(CASE WHEN status = 'refunded' THEN total_amount ELSE 0 END), 0) AS refunded_revenue,
			MAX(CASE WHEN status = 'paid' THEN created_at END) AS last_sale_at
		FROM orders
		WHERE event_id = $1 AND is_active = true`

	var orderRow struct {
		TotalOrders      int        `db:"total_orders"`
		PaidOrders       int        `db:"paid_orders"`
		PendingOrders    int        `db:"pending_orders"`
		CancelledOrders  int        `db:"cancelled_orders"`
		RefundedOrders   int        `db:"refunded_orders"`
		TotalRevenue     float64    `db:"total_revenue"`
		ConfirmedRevenue float64    `db:"confirmed_revenue"`
		PendingRevenue   float64    `db:"pending_revenue"`
		RefundedRevenue  float64    `db:"refunded_revenue"`
		LastSaleAt       *time.Time `db:"last_sale_at"`
	}
	if err := r.db.GetContext(ctx, &orderRow, orderStatsQuery, eventID); err != nil {
		return nil, fmt.Errorf("failed to get event order stats: %w", err)
	}
	stats.TotalOrders = orderRow.TotalOrders
	stats.PaidOrders = orderRow.PaidOrders
	stats.PendingOrders = orderRow.PendingOrders
	stats.CancelledOrders = orderRow.CancelledOrders
	stats.RefundedOrders = orderRow.RefundedOrders
	stats.TotalRevenue = orderRow.TotalRevenue
	stats.ConfirmedRevenue = orderRow.ConfirmedRevenue
	stats.PendingRevenue = orderRow.PendingRevenue
	stats.RefundedRevenue = orderRow.RefundedRevenue
	stats.LastSaleAt = orderRow.LastSaleAt

	// Aggregate ticket stats via order_lines -> orders join
	ticketStatsQuery := `
		SELECT
			COUNT(*) AS total_tickets,
			COUNT(CASE WHEN t.status = 'active' THEN 1 END) AS sold_tickets,
			COUNT(CASE WHEN t.status = 'redeemed' THEN 1 END) AS redeemed_tickets,
			COUNT(CASE WHEN t.status = 'voided' THEN 1 END) AS voided_tickets,
			MAX(CASE WHEN t.status = 'redeemed' THEN t.redeemed_at END) AS last_redemption_at
		FROM tickets t
		JOIN order_lines ol ON t.order_line_id = ol.id
		JOIN orders o ON ol.order_id = o.id
		WHERE o.event_id = $1 AND o.is_active = true`

	var ticketRow struct {
		TotalTickets     int        `db:"total_tickets"`
		SoldTickets      int        `db:"sold_tickets"`
		RedeemedTickets  int        `db:"redeemed_tickets"`
		VoidedTickets    int        `db:"voided_tickets"`
		LastRedemptionAt *time.Time `db:"last_redemption_at"`
	}
	if err := r.db.GetContext(ctx, &ticketRow, ticketStatsQuery, eventID); err != nil {
		return nil, fmt.Errorf("failed to get event ticket stats: %w", err)
	}
	stats.SoldTickets = ticketRow.SoldTickets + ticketRow.RedeemedTickets
	stats.RedeemedTickets = ticketRow.RedeemedTickets
	stats.VoidedTickets = ticketRow.VoidedTickets
	stats.LastRedemptionAt = ticketRow.LastRedemptionAt

	// Get total capacity and available tickets from ticket_tiers
	capacityQuery := `
		SELECT
			COALESCE(SUM(quota), 0) AS total_tickets,
			COALESCE(SUM(GREATEST(quota - sold, 0)), 0) AS available_tickets,
			COALESCE(SUM(sold), 0) AS reserved_tickets
		FROM ticket_tiers
		WHERE event_id = $1 AND is_active = true AND quota IS NOT NULL`

	var capRow struct {
		TotalTickets     int `db:"total_tickets"`
		AvailableTickets int `db:"available_tickets"`
		ReservedTickets  int `db:"reserved_tickets"`
	}
	if err := r.db.GetContext(ctx, &capRow, capacityQuery, eventID); err == nil {
		stats.TotalTickets = capRow.TotalTickets
		stats.AvailableTickets = capRow.AvailableTickets
		stats.ReservedTickets = capRow.ReservedTickets
	}

	return stats, nil
}

func (r *eventRepository) UpdateStatus(ctx context.Context, eventID uuid.UUID, status entities.EventStatus) error {
	// A caller without lifecycle permission could otherwise bypass all
	// approval, source eligibility and maker/checker controls by invoking a
	// direct repository status write. Keep the legacy interface fail-closed.
	return entities.NewBusinessRuleError("event_lifecycle_permission",
		"use the authorised Event publication/sales lifecycle transition", nil)
}

// LockEligibleTierForSale locks a currently sellable tier before changing an
// Event from published/sold_out to on_sale. Counts include pending holds.
func (r *eventRepository) LockEligibleTierForSale(ctx context.Context, eventID uuid.UUID) (bool, error) {
	var tierID uuid.UUID
	err := r.db.GetContext(ctx, &tierID, `
		SELECT id FROM ticket_tiers
		 WHERE event_id=$1 AND is_active=true AND quota > sold+held_count
		   AND (sale_end IS NULL OR sale_end>=clock_timestamp())
		 ORDER BY id LIMIT 1 FOR UPDATE
	`, eventID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lock live tier inventory for sale activation: %w", err)
	}
	return tierID != uuid.Nil, nil
}

// ActivateSaleIfEligible only transitions previously Admin-published or
// sold_out Events when a currently active tier still has uncommitted capacity.
// Neither draft nor cancelled Events can be activated through this path.
func (r *eventRepository) ActivateSaleIfEligible(ctx context.Context, eventID uuid.UUID) (bool, error) {
	result, err := r.db.ExecContext(ctx, `
		UPDATE events e
		   SET status='on_sale', updated_at=clock_timestamp()
		 WHERE e.id=$1 AND e.is_active=true
		   AND e.status IN ('published','sold_out')
		   AND e.event_date >= clock_timestamp()
		   AND (e.sale_end IS NULL OR e.sale_end>=clock_timestamp())
		   AND EXISTS (
		    SELECT 1 FROM ticket_tiers tt
		     WHERE tt.event_id=e.id AND tt.is_active=true
		       AND tt.quota > tt.sold+tt.held_count
		       AND (tt.sale_end IS NULL OR tt.sale_end>=clock_timestamp())
		   )
	`, eventID)
	if err != nil {
		return false, fmt.Errorf("conditionally activate current Event sale: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read sale activation result: %w", err)
	}
	if count > 1 {
		return false, fmt.Errorf("unexpected Event sale activation count %d", count)
	}
	return count == 1, nil
}
