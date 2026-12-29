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

// Read the tier and venue ledger in the same PostgreSQL snapshot. LEAST
// ignores a NULL venue limit. A tier can never advertise negative capacity.
const tierAvailableSQL = `GREATEST(0, LEAST(
	COALESCE(tt.quota, 999999) - tt.sold - COALESCE(tt.held_count, 0),
	vc.capacity - vc.committed))`

type ticketTierRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
}

func NewTicketTierRepository(db *sqlx.DB) repositories.TicketTierRepository {
	return &ticketTierRepository{db: db}
}

func NewTicketTierRepositoryWithTx(tx *sqlx.Tx) repositories.TicketTierRepository {
	return &ticketTierRepository{db: tx}
}

func (r *ticketTierRepository) Create(ctx context.Context, tier *entities.TicketTier) error {
	if tier.SeatingType == "" {
		tier.SeatingType = entities.SeatingTypeGeneralAdmission
	}
	query := `
		INSERT INTO ticket_tiers (
			id, event_id, name, description, price, currency,
			quota, sold, min_per_order, max_per_order,
			sale_start, sale_end,
			is_active, position, seating_type, created_at, updated_at
		) VALUES (
			:id, :event_id, :name, :description, :price, :currency,
			:quota, :sold, :min_per_order, :max_per_order,
			:sale_start, :sale_end,
			:is_active, :position, :seating_type, :created_at, :updated_at
		)`

	_, err := r.db.NamedExecContext(ctx, query, tier)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				return entities.ErrConflictError
			case "23503": // foreign_key_violation
				return entities.ErrEventNotFound
			}
		}
		return fmt.Errorf("failed to create ticket tier: %w", err)
	}

	return nil
}

func (r *ticketTierRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.TicketTier, error) {
	var tier entities.TicketTier
	query := `
			SELECT tt.id, tt.event_id, tt.name, tt.description, tt.price, tt.currency,
				   tt.quota, tt.sold, tt.held_count, ` + tierAvailableSQL + ` AS available,
				   tt.min_per_order, tt.max_per_order, tt.sale_start, tt.sale_end,
			   tt.is_active, tt.seating_type, tt.created_at, tt.updated_at
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		WHERE tt.id = $1 AND tt.is_active = true`

	err := r.db.GetContext(ctx, &tier, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get ticket tier by ID: %w", err)
	}

	return &tier, nil
}

func (r *ticketTierRepository) GetByEvent(ctx context.Context, eventID uuid.UUID) ([]*entities.TicketTier, error) {
	filter := repositories.TicketTierFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  1,
			Limit: 1000,
		},
		EventID: &eventID,
	}
	tiers, _, err := r.List(ctx, filter)
	return tiers, err
}

// LockSaleTiers locks only the requested rows, in the same order for every
// cart. A concurrent price, limit or sale edit must finish before we quote
// the order or wait for its commit. Capacity is still claimed atomically.
func (r *ticketTierRepository) LockSaleTiers(ctx context.Context, eventID uuid.UUID, ids []uuid.UUID) ([]*entities.TicketTier, error) {
	const query = `
        SELECT id, event_id, name, price, currency, min_per_order, max_per_order,
               sale_start, sale_end, is_active, seating_type
          FROM ticket_tiers
         WHERE event_id = $1 AND id = ANY($2::uuid[]) AND is_active AND is_on_sale
         ORDER BY id FOR UPDATE`
	var tiers []*entities.TicketTier
	if err := r.db.SelectContext(ctx, &tiers, query, eventID, pq.Array(ids)); err != nil {
		return nil, fmt.Errorf("lock selected ticket tiers: %w", err)
	}
	return tiers, nil
}

// GetActiveByEvent retrieves active ticket tiers for a specific event
func (r *ticketTierRepository) GetActiveByEvent(ctx context.Context, eventID uuid.UUID) ([]*entities.TicketTier, error) {
	var tiers []*entities.TicketTier

	query := `
		SELECT tt.id, tt.event_id, tt.name, tt.description, tt.price, tt.currency,
			   tt.quota, tt.sold, tt.held_count, ` + tierAvailableSQL + ` AS available,
			   tt.min_per_order, tt.max_per_order,
			   tt.sale_start, tt.sale_end, tt.is_active, tt.position, tt.seating_type,
			   tt.created_at, tt.updated_at
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		WHERE tt.event_id = $1
		AND tt.is_active = true AND tt.is_on_sale = true
		AND (tt.sale_start IS NULL OR tt.sale_start <= NOW())
		AND (tt.sale_end IS NULL OR tt.sale_end > NOW())
		ORDER BY tt.position ASC, tt.created_at ASC`

	err := r.db.SelectContext(ctx, &tiers, query, eventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get active ticket tiers by event: %w", err)
	}

	return tiers, nil
}

func (r *ticketTierRepository) Update(ctx context.Context, tier *entities.TicketTier) error {
	tier.UpdatedAt = time.Now()

	query := `
		UPDATE ticket_tiers SET
			event_id = :event_id,
			name = :name,
			description = :description,
			price = :price,
			currency = :currency,
			quota = :quota,
			max_per_order = :max_per_order,
			sale_start = :sale_start,
			sale_end = :sale_end,
			is_active = :is_active,
			position = :position,
			seating_type = :seating_type,
			meta_info = :meta_info,
			updated_at = :updated_at
		WHERE id = :id AND is_active = true`

	result, err := r.db.NamedExecContext(ctx, query, tier)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23503": // foreign_key_violation
				return entities.ErrEventNotFound
			case "23514": // check_violation
				if pqErr.Constraint == "ticket_tiers_commitment_floor" {
					return entities.ErrTicketTierCapacityCommitted
				}
				if pqErr.Constraint == "events_venue_capacity_commitment_floor" {
					return entities.ErrEventCapacityExceeded
				}
			}
		}
		return fmt.Errorf("failed to update ticket tier: %w", err)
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

func (r *ticketTierRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE ticket_tiers SET is_active = false WHERE id = $1 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete ticket tier: %w", err)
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

func (r *ticketTierRepository) List(ctx context.Context, filter repositories.TicketTierFilter) ([]*entities.TicketTier, *repositories.PaginationResult, error) {
	var tiers []*entities.TicketTier
	var totalCount int

	// Apply default pagination to prevent divide-by-zero
	if filter.Limit <= 0 {
		filter.Limit = 20
	}
	if filter.Page <= 0 {
		filter.Page = 1
	}

	// Build WHERE clause
	whereConditions := []string{"tt.is_active = true", "e.is_active = true"}
	args := []interface{}{}
	argIndex := 1

	if filter.EventID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.event_id = $%d", argIndex))
		args = append(args, *filter.EventID)
		argIndex++
	}

	if filter.IsActive != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.is_active = $%d", argIndex))
		args = append(args, *filter.IsActive)
		argIndex++
	}

	if filter.MinPrice != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.price >= $%d", argIndex))
		args = append(args, *filter.MinPrice)
		argIndex++
	}

	if filter.MaxPrice != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.price <= $%d", argIndex))
		args = append(args, *filter.MaxPrice)
		argIndex++
	}

	if filter.Search != "" {
		searchPattern := "%" + filter.Search + "%"
		whereConditions = append(whereConditions, fmt.Sprintf("(tt.name ILIKE $%d OR tt.description ILIKE $%d)", argIndex, argIndex))
		args = append(args, searchPattern)
		argIndex++
	}

	if filter.SaleStartFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.sale_start >= $%d", argIndex))
		args = append(args, *filter.SaleStartFrom)
		argIndex++
	}

	if filter.SaleStartTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.sale_start <= $%d", argIndex))
		args = append(args, *filter.SaleStartTo)
		argIndex++
	}

	if filter.SaleEndFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.sale_end >= $%d", argIndex))
		args = append(args, *filter.SaleEndFrom)
		argIndex++
	}

	if filter.SaleEndTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("tt.sale_end <= $%d", argIndex))
		args = append(args, *filter.SaleEndTo)
		argIndex++
	}

	if filter.AvailableOnly {
		whereConditions = append(whereConditions,
			"tt.is_on_sale = true",
			"(tt.sale_start IS NULL OR tt.sale_start <= NOW())",
			"(tt.sale_end IS NULL OR tt.sale_end > NOW())",
			tierAvailableSQL+" > 0")
	}

	whereClause := strings.Join(whereConditions, " AND ")

	// Count total records
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*) 
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		JOIN events e ON tt.event_id = e.id 
		WHERE %s`, whereClause)

	err := r.db.GetContext(ctx, &totalCount, countQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to count ticket tiers: %w", err)
	}

	// Sorting — whitelist permitted columns to prevent SQL injection (Fix #2)
	sortCol := "tt.position"
	switch filter.SortBy {
	case "id":
		sortCol = "tt.id"
	case "name":
		sortCol = "tt.name"
	case "price":
		sortCol = "tt.price"
	case "position":
		sortCol = "tt.position"
	case "created_at":
		sortCol = "tt.created_at"
	case "updated_at":
		sortCol = "tt.updated_at"
	}
	sortDir := "ASC"
	if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
		sortDir = "ASC"
	} else if strings.ToUpper(string(filter.SortOrder)) == "DESC" {
		sortDir = "DESC"
	}
	orderBy := fmt.Sprintf("%s %s", sortCol, sortDir)

	// Build main query with pagination
	offset := (filter.Page - 1) * filter.Limit
	query := fmt.Sprintf(`
		SELECT tt.id, tt.event_id, tt.name, tt.description, tt.price, tt.currency,
			   tt.quota, tt.sold, tt.held_count, `+tierAvailableSQL+` AS available, tt.min_per_order, tt.max_per_order, tt.sale_start, tt.sale_end,
			   tt.image_url, tt.meta_info, tt.is_active, tt.position, tt.seating_type, tt.created_at, tt.updated_at
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		LEFT JOIN events e ON tt.event_id = e.id
		WHERE %s 
		ORDER BY %s 
		LIMIT $%d OFFSET $%d`, whereClause, orderBy, argIndex, argIndex+1)

	args = append(args, filter.Limit, offset)

	err = r.db.SelectContext(ctx, &tiers, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list ticket tiers: %w", err)
	}

	// Calculate pagination
	totalPages := (totalCount + filter.Limit - 1) / filter.Limit
	pagination := &repositories.PaginationResult{
		Page:       filter.Page,
		Limit:      filter.Limit,
		Total:      totalCount,
		TotalPages: totalPages,
	}

	return tiers, pagination, nil
}

func (r *ticketTierRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM ticket_tiers WHERE id = $1 AND is_active = true)`

	err := r.db.GetContext(ctx, &exists, query, id)
	if err != nil {
		return false, fmt.Errorf("failed to check ticket tier existence: %w", err)
	}

	return exists, nil
}

func (r *ticketTierRepository) GetAvailable(ctx context.Context, eventID uuid.UUID) ([]*entities.TicketTier, error) {
	filter := repositories.TicketTierFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  1,
			Limit: 100,
		},
		EventID:       &eventID,
		AvailableOnly: true,
	}

	tiers, _, err := r.List(ctx, filter)
	return tiers, err
}

func (r *ticketTierRepository) GetAvailability(ctx context.Context, eventID uuid.UUID) ([]*repositories.TicketTierAvailability, error) {
	var availability []*repositories.TicketTierAvailability

	query := `
		SELECT 
			tt.id as ticket_tier_id,
			tt.name,
			tt.price,
			tt.currency,
			tt.quota as quota,
			tt.sold as sold,
			tt.held_count as reserved,
			` + tierAvailableSQL + ` as available,
			(tt.is_active AND tt.is_on_sale AND (tt.sale_start IS NULL OR tt.sale_start <= NOW()) AND (tt.sale_end IS NULL OR tt.sale_end > NOW())) as is_on_sale,
			CASE 
				WHEN NOT tt.is_active OR NOT tt.is_on_sale THEN 'inactive'
				WHEN tt.sale_start IS NOT NULL AND tt.sale_start > NOW() THEN 'not_started'
				WHEN tt.sale_end IS NOT NULL AND tt.sale_end <= NOW() THEN 'ended'
				WHEN ` + tierAvailableSQL + ` = 0 THEN 'sold_out'
				ELSE 'available'
			END as sale_status
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		WHERE tt.event_id = $1 AND tt.is_active = true
		ORDER BY tt.position ASC, tt.created_at ASC`

	err := r.db.SelectContext(ctx, &availability, query, eventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get ticket tier availability: %w", err)
	}

	return availability, nil
}

// GetTierStats retrieves statistics for a specific ticket tier
func (r *ticketTierRepository) GetTierStats(ctx context.Context, tierID uuid.UUID) (*repositories.TicketTierStats, error) {
	var stats repositories.TicketTierStats

	query := `
		SELECT 
			tt.id as tier_id,
			tt.name as tier_name,
			tt.price,
			tt.currency,
			tt.quota,
			tt.sold as sold_count,
			COALESCE((
				SELECT SUM(ol.subtotal)
				FROM order_lines ol
				JOIN orders o ON ol.order_id = o.id
				WHERE ol.ticket_tier_id = tt.id
				AND o.status IN ('confirmed', 'paid') AND o.is_active = true
			), 0) as revenue,
			tt.held_count as reserved_count,
			` + tierAvailableSQL + ` as available_count
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		WHERE tt.id = $1 AND tt.is_active = true`

	err := r.db.GetContext(ctx, &stats, query, tierID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("failed to get ticket tier stats: %w", err)
	}

	return &stats, nil
}

func (r *ticketTierRepository) UpdatePosition(ctx context.Context, positions map[uuid.UUID]int) error {
	// Use individual updates since we can't guarantee transaction support in interface
	query := `UPDATE ticket_tiers SET position = $1, updated_at = NOW() WHERE id = $2`

	for tierID, position := range positions {
		_, err := r.db.ExecContext(ctx, query, position, tierID)
		if err != nil {
			return fmt.Errorf("failed to update ticket tier position: %w", err)
		}
	}

	return nil
}

func (r *ticketTierRepository) UpdateCapacity(ctx context.Context, tierID uuid.UUID, quota int) error {
	query := `
		UPDATE ticket_tiers 
		SET quota = $1, updated_at = NOW()
		WHERE id = $2 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, quota, tierID)
	if err != nil {
		return fmt.Errorf("failed to update ticket tier quota: %w", err)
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

func (r *ticketTierRepository) GetStats(ctx context.Context, tierID uuid.UUID) (*repositories.TicketTierStats, error) {
	var stats repositories.TicketTierStats

	query := `
		SELECT 
			tt.id as tier_id,
			tt.name as tier_name,
			tt.quota,
			tt.price,
			COALESCE(COUNT(DISTINCT o.id), 0) as total_orders,
			COALESCE(COUNT(DISTINCT CASE WHEN o.status = 'paid' THEN o.id END), 0) as paid_orders,
			COALESCE(SUM(CASE WHEN o.status = 'paid' THEN ol.quantity ELSE 0 END), 0) as tickets_sold,
			COALESCE(SUM(CASE WHEN o.status = 'pending' THEN ol.quantity ELSE 0 END), 0) as tickets_reserved,
			COALESCE(SUM(CASE WHEN o.status = 'paid' THEN ol.subtotal ELSE 0 END), 0) as total_revenue,
			COALESCE(AVG(CASE WHEN o.status = 'paid' THEN ol.quantity END), 0) as avg_quantity_per_order,
			MIN(CASE WHEN o.status = 'paid' THEN o.created_at END) as first_sale_at,
			MAX(CASE WHEN o.status = 'paid' THEN o.created_at END) as last_sale_at
		FROM ticket_tiers tt
		LEFT JOIN order_lines ol ON tt.id = ol.ticket_tier_id
		LEFT JOIN orders o ON ol.order_id = o.id AND o.is_active = true
		WHERE tt.id = $1 AND tt.is_active = true
		GROUP BY tt.id, tt.name, tt.quota, tt.price`

	err := r.db.GetContext(ctx, &stats, query, tierID)
	if err != nil {
		return nil, fmt.Errorf("failed to get ticket tier stats: %w", err)
	}

	return &stats, nil
}

// GetAvailableQuantity retrieves the available quantity for a ticket tier
func (r *ticketTierRepository) GetAvailableQuantity(ctx context.Context, ticketTierID uuid.UUID) (int, error) {
	query := `
		SELECT 
			` + tierAvailableSQL + ` as available_quantity
		FROM ticket_tiers tt
		JOIN uduxpass_event_capacity_authority vc ON vc.event_id = tt.event_id
		WHERE tt.id = $1 AND tt.is_active = true`

	var availableQuantity int
	err := r.db.GetContext(ctx, &availableQuantity, query, ticketTierID)
	if err != nil {
		if err == sql.ErrNoRows {
			return 0, entities.ErrTicketTierNotFound
		}
		return 0, fmt.Errorf("failed to get available quantity for ticket tier: %w", err)
	}

	// Ensure we don't return negative quantities
	if availableQuantity < 0 {
		availableQuantity = 0
	}

	return availableQuantity, nil
}

// IncrementSold atomically increments the sold count for a ticket tier by the given quantity.
// Uses a single atomic UPDATE to prevent race conditions under concurrent load.
func (r *ticketTierRepository) IncrementSold(ctx context.Context, tierID uuid.UUID, quantity int) error {
	if quantity <= 0 {
		return entities.ErrInvalidQuantity
	}
	query := `
		UPDATE ticket_tiers
		SET sold = sold + $1, updated_at = NOW()
		WHERE id = $2 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, quantity, tierID)
	if err != nil {
		return fmt.Errorf("failed to increment sold count for tier %s: %w", tierID, err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrTicketTierNotFound
	}

	return nil
}

// DecrementSold atomically returns sold capacity to the sellable pool, floored
// at zero so a bad quantity can never drive sold negative. Used when a paid order
// is refunded/voided so the freed seats can be resold (migration 065 flow).
func (r *ticketTierRepository) DecrementSold(ctx context.Context, tierID uuid.UUID, quantity int) error {
	if quantity <= 0 {
		return entities.ErrInvalidQuantity
	}
	// NOTE: intentionally NOT filtered by is_active. Capacity must be returnable
	// even for a tier that was soft-deleted (is_active=false) after tickets were
	// sold — otherwise a refund of such an order would fail and roll back after the
	// provider refund already moved money (see refund.go). GREATEST floors at 0.
	query := `
		UPDATE ticket_tiers
		SET sold = GREATEST(sold - $1, 0), updated_at = NOW()
		WHERE id = $2`

	result, err := r.db.ExecContext(ctx, query, quantity, tierID)
	if err != nil {
		return fmt.Errorf("failed to decrement sold count for tier %s: %w", tierID, err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrTicketTierNotFound
	}

	return nil
}

// AtomicClaimCapacity atomically claims capacity for a ticket tier (ISSUE-013 fix).
//
// Replaces the non-atomic two-step read-then-hold that was vulnerable to TOCTOU
// race conditions under concurrent load (two goroutines could both read "3 available",
// both proceed, and both create holds — overselling the tier).
//
// This implementation executes a SINGLE UPDATE that:
//  1. Increments held_count by the requested quantity
//  2. Only succeeds if (quota - sold - held_count) >= quantity
//
// The WHERE clause enforces atomicity — any concurrent claim that would violate the
// capacity constraint will affect 0 rows and return ErrInsufficientTickets.
//
// Column assumptions (add via migration if not present):
//   - ticket_tiers.held_count INT NOT NULL DEFAULT 0
//   - ticket_tiers.sold       INT NOT NULL DEFAULT 0
//   - ticket_tiers.quota      INT NOT NULL
func (r *ticketTierRepository) AtomicClaimCapacity(ctx context.Context, tierID uuid.UUID, quantity int) error {
	if quantity <= 0 {
		// A zero/negative quantity would trivially satisfy the capacity WHERE
		// clause below and, for negative values, actively *reduce* held_count —
		// an uncontrolled capacity-release primitive if ever reachable. Callers
		// already validate quantity > 0 (DTO binding + MinPurchase), but this is
		// the last line of defense at the data-mutation boundary.
		return entities.ErrInvalidQuantity
	}
	query := `
		UPDATE ticket_tiers
		SET    held_count = held_count + $1,
		       updated_at = NOW()
		WHERE  id         = $2
		  AND  is_active  = true
		  AND  is_on_sale = true
		  AND  (quota IS NULL OR (quota - sold - held_count) >= $1)`

	result, err := r.db.ExecContext(ctx, query, quantity, tierID)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23514" && pqErr.Constraint == "events_venue_capacity_commitment_floor" {
			return entities.ErrEventCapacityExceeded
		}
		return fmt.Errorf("atomic claim failed for tier %s: %w", tierID, err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to read rows affected for tier %s: %w", tierID, err)
	}

	switch rowsAffected {
	case 0:
		// Either tier not found, not on sale, or insufficient capacity
		return entities.ErrInsufficientTickets
	case 1:
		return nil
	default:
		// Should never happen (WHERE id = $2 is unique)
		return fmt.Errorf("unexpected rows affected (%d) for tier %s", rowsAffected, tierID)
	}
}

// ReleaseCapacity decrements held_count when an order expires or is cancelled (PF-01 fix).
// Uses GREATEST(held_count - qty, 0) as a safety floor so a double-release never goes negative.
func (r *ticketTierRepository) ReleaseCapacity(ctx context.Context, tierID uuid.UUID, quantity int) error {
	if quantity <= 0 {
		return entities.ErrInvalidQuantity
	}
	query := `
		UPDATE ticket_tiers
		SET    held_count = GREATEST(held_count - $1, 0),
		       updated_at = NOW()
		WHERE  id = $2`

	_, err := r.db.ExecContext(ctx, query, quantity, tierID)
	if err != nil {
		return fmt.Errorf("release capacity failed for tier %s: %w", tierID, err)
	}
	return nil
}

// ConvertHeldToSold atomically moves reserved inventory from held_count to sold.
//
// A two-step IncrementSold followed by ReleaseCapacity temporarily counts the
// same unit twice. That transient over-commit becomes observable once event-wide
// capacity constraints/triggers are enforced and can reject a legitimate last
// seat. A single UPDATE preserves total committed capacity at every database
// statement boundary and fails closed if the expected hold is missing.
func (r *ticketTierRepository) ConvertHeldToSold(ctx context.Context, tierID uuid.UUID, quantity int) error {
	if quantity <= 0 {
		return entities.ErrInvalidQuantity
	}
	query := `
		UPDATE ticket_tiers
		SET held_count = held_count - $1,
		    sold = sold + $1,
		    updated_at = NOW()
		WHERE id = $2
		  AND held_count >= $1`

	result, err := r.db.ExecContext(ctx, query, quantity, tierID)
	if err != nil {
		return fmt.Errorf("convert held capacity to sold failed for tier %s: %w", tierID, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to read converted rows for tier %s: %w", tierID, err)
	}
	if rowsAffected != 1 {
		return entities.ErrInventoryHoldNotFound
	}
	return nil
}
