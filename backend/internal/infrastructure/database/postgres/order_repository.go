package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type orderRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
	realDB *sqlx.DB // Keep reference to actual DB for transaction management
}

func NewOrderRepository(db *sqlx.DB) repositories.OrderRepository {
	return &orderRepository{db: db, realDB: db}
}

func NewOrderRepositoryWithTx(tx *sqlx.Tx) repositories.OrderRepository {
	// When using a transaction, we don't need realDB since we're already in a transaction
	return &orderRepository{db: tx, realDB: nil}
}

func (r *orderRepository) Create(ctx context.Context, order *entities.Order) error {
	// Check if we're already in a transaction (realDB is nil when using WithTx)
	var tx interface {
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
	var shouldCommit bool

	if r.realDB != nil {
		// Not in a transaction, start one
		newTx, err := r.realDB.BeginTxx(ctx, nil)
		if err != nil {
			return fmt.Errorf("failed to begin transaction: %w", err)
		}
		defer func() { _ = newTx.Rollback() }()
		tx = newTx
		shouldCommit = true
	} else {
		// Already in a transaction, use the existing one
		tx = r.db
		shouldCommit = false
	}

	// Insert order
	orderQuery := `
		INSERT INTO orders (
			id, user_id, event_id, code, secret, status, total_amount,
			currency, email, phone, first_name, last_name,
			customer_email, customer_phone, customer_first_name,
			customer_last_name, booking_fee, paid_at, confirmed_at,
			meta_info, expires_at, created_at, updated_at
		) VALUES (
			:id, :user_id, :event_id, :code, :secret, :status, :total_amount,
			:currency, :email, :phone, :first_name, :last_name,
			:customer_email, :customer_phone, :customer_first_name,
			:customer_last_name, :booking_fee, :paid_at, :confirmed_at,
			COALESCE(:meta_info, CAST('{}' AS jsonb)), :expires_at, :created_at, :updated_at
		)`

	// PostgreSQL's orders(code) UNIQUE index, rather than a preflight read,
	// is the concurrency authority. ON CONFLICT(code) avoids poisoning the
	// current UoW when a generated reference collides, so we can retry the
	// human-friendly code without replacing the immutable Order UUID.
	// The retry bound is a defensive engineering limit, not a ticket policy.
	const maxCodeAttempts = 6
	inserted := false
	for attempt := 0; attempt < maxCodeAttempts; attempt++ {
		result, err := tx.NamedExecContext(ctx, orderQuery+" ON CONFLICT (code) DO NOTHING", order)
		if err != nil {
			var pgErr *pq.Error
			if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.Constraint == "orders_pkey" {
				return entities.ErrOrderIDExists
			}
			return fmt.Errorf("failed to create order: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("failed to confirm order insertion: %w", err)
		}
		if affected == 1 {
			inserted = true
			break
		}
		if affected != 0 {
			return fmt.Errorf("unexpected order insert rows affected: %d", affected)
		}
		order.RegenerateCode()
	}
	if !inserted {
		return entities.ErrOrderCodeExists
	}

	// Insert order lines
	if len(order.OrderLines) > 0 {
		lineQuery := `
			INSERT INTO order_lines (
				id, order_id, ticket_tier_id, quantity, unit_price,
				subtotal, total_price, fees, taxes, discount_amount,
				created_at, updated_at
			) VALUES (
				:id, :order_id, :ticket_tier_id, :quantity, :unit_price,
				:subtotal, :total_price, :fees, :taxes, :discount_amount,
				:created_at, :updated_at
			)`

		for _, line := range order.OrderLines {
			if _, err := tx.NamedExecContext(ctx, lineQuery, line); err != nil {
				return fmt.Errorf("failed to create order line: %w", err)
			}
		}
	}

	// Only commit if we started the transaction
	if shouldCommit {
		if commitTx, ok := tx.(*sqlx.Tx); ok {
			return commitTx.Commit()
		}
	}
	return nil
}

func (r *orderRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Order, error) {
	return r.getByID(ctx, id, false)
}

func (r *orderRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*entities.Order, error) {
	return r.getByID(ctx, id, true)
}

func (r *orderRepository) getByID(ctx context.Context, id uuid.UUID, forUpdate bool) (*entities.Order, error) {
	var order entities.Order

	orderQuery := `
		SELECT o.id, o.user_id, o.event_id, o.code, o.secret, o.status,
			   o.total_amount, o.currency, o.customer_email, o.customer_phone,
			   o.customer_first_name, o.customer_last_name, o.booking_fee, o.payment_method,
			   o.payment_reference, o.paid_at, o.confirmed_at, o.meta_info, o.expires_at, o.created_at, o.updated_at,
			   o.is_active`
	// Keep the transactional lock path scoped to the order. Read-only receipts
	// need the event even when all tickets belong to other attendees.
	if forUpdate {
		orderQuery += ` FROM orders o WHERE o.id = $1 AND o.is_active = true FOR UPDATE`
	} else {
		orderQuery += `, e.name AS event_title, e.event_date AS event_event_date,
                  e.doors_open, e.venue_country, e.venue_name, e.venue_city
            FROM orders o JOIN events e ON e.id = o.event_id
            WHERE o.id = $1 AND o.is_active = true`
	}

	err := r.db.GetContext(ctx, &order, orderQuery, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrOrderNotFound
		}
		return nil, fmt.Errorf("failed to get order by ID: %w", err)
	}

	// Convert timestamps to UTC (database stores without timezone)
	order.ExpiresAt = order.ExpiresAt.UTC()
	order.CreatedAt = order.CreatedAt.UTC()
	order.UpdatedAt = order.UpdatedAt.UTC()
	if order.PaidAt != nil {
		utcTime := order.PaidAt.UTC()
		order.PaidAt = &utcTime
	}

	// Load order lines
	lines, err := r.getOrderLines(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to load order lines: %w", err)
	}
	// Convert []*entities.OrderLine to []entities.OrderLine
	order.OrderLines = make([]entities.OrderLine, len(lines))
	for i, line := range lines {
		order.OrderLines[i] = *line
	}

	return &order, nil
}

func (r *orderRepository) GetByCode(ctx context.Context, code string) (*entities.Order, error) {
	var order entities.Order

	orderQuery := `
		SELECT o.id, o.user_id, o.event_id, o.code, o.secret, o.status,
			   o.total_amount, o.currency, o.customer_email, o.customer_phone,
			   o.customer_first_name, o.customer_last_name, o.booking_fee, o.payment_method,
			   o.payment_reference, o.paid_at, o.confirmed_at, o.meta_info, o.expires_at, o.created_at, o.updated_at,
			   o.is_active
		FROM orders o
		WHERE o.code = $1 AND o.is_active = true`

	err := r.db.GetContext(ctx, &order, orderQuery, code)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrOrderNotFound
		}
		return nil, fmt.Errorf("failed to get order by code: %w", err)
	}

	// Load order lines
	lines, err := r.getOrderLines(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to load order lines: %w", err)
	}
	// Convert []*entities.OrderLine to []entities.OrderLine
	order.OrderLines = make([]entities.OrderLine, len(lines))
	for i, line := range lines {
		order.OrderLines[i] = *line
	}

	return &order, nil
}

func (r *orderRepository) GetBySecret(ctx context.Context, secret string) (*entities.Order, error) {
	var order entities.Order

	orderQuery := `
		SELECT o.id, o.user_id, o.event_id, o.code, o.secret, o.status,
			   o.total_amount, o.currency, o.customer_email, o.customer_phone,
			   o.customer_first_name, o.customer_last_name, o.booking_fee, o.payment_method,
			   o.payment_reference, o.paid_at, o.confirmed_at, o.meta_info, o.expires_at, o.created_at, o.updated_at,
			   e.name as event_title, e.event_date as event_event_date,
			   e.venue_name, e.venue_city, e.doors_open, e.venue_country
		FROM orders o
		JOIN events e ON o.event_id = e.id
		WHERE o.secret = $1 AND o.is_active = true`

	err := r.db.GetContext(ctx, &order, orderQuery, secret)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrOrderNotFound
		}
		return nil, fmt.Errorf("failed to get order by secret: %w", err)
	}

	// Load order lines
	lines, err := r.getOrderLines(ctx, order.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to load order lines: %w", err)
	}
	// Convert []*entities.OrderLine to []entities.OrderLine
	order.OrderLines = make([]entities.OrderLine, len(lines))
	for i, line := range lines {
		order.OrderLines[i] = *line
	}

	return &order, nil
}

func (r *orderRepository) Update(ctx context.Context, order *entities.Order) error {
	order.UpdatedAt = time.Now()

	query := `
		UPDATE orders SET
			status = :status,
			total_amount = :total_amount,
			booking_fee = :booking_fee,
			currency = :currency,
			customer_email = :customer_email,
			customer_phone = :customer_phone,
			customer_first_name = :customer_first_name,
			customer_last_name = :customer_last_name,
			payment_method = :payment_method,
			payment_reference = :payment_reference,
			paid_at = :paid_at,
			expires_at = :expires_at,
			updated_at = :updated_at
		WHERE id = :id AND is_active = true`

	result, err := r.db.NamedExecContext(ctx, query, order)
	if err != nil {
		return fmt.Errorf("failed to update order: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrOrderNotFound
	}

	return nil
}

func (r *orderRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE orders SET is_active = false WHERE id = $1 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete order: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrOrderNotFound
	}

	return nil
}

func (r *orderRepository) List(ctx context.Context, filter repositories.OrderFilter) ([]*entities.Order, *repositories.PaginationResult, error) {
	var orders []*entities.Order
	var totalCount int

	// Build WHERE clause
	whereConditions := []string{"o.is_active = true"}
	args := []interface{}{}
	argIndex := 1

	if filter.Status != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.status = $%d", argIndex))
		args = append(args, *filter.Status)
		argIndex++
	}

	if filter.EventID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.event_id = $%d", argIndex))
		args = append(args, *filter.EventID)
		argIndex++
	}

	if filter.OrganizerID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("e.organizer_id = $%d", argIndex))
		args = append(args, *filter.OrganizerID)
		argIndex++
	}

	if filter.UserID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.user_id = $%d", argIndex))
		args = append(args, *filter.UserID)
		argIndex++
	}

	if filter.Email != "" {
		whereConditions = append(whereConditions, fmt.Sprintf("o.customer_email = $%d", argIndex))
		args = append(args, filter.Email)
		argIndex++
	}

	if filter.CreatedFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.created_at >= $%d", argIndex))
		args = append(args, *filter.CreatedFrom)
		argIndex++
	}

	if filter.CreatedTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.created_at <= $%d", argIndex))
		args = append(args, *filter.CreatedTo)
		argIndex++
	}

	whereClause := strings.Join(whereConditions, " AND ")

	// Cursor requests avoid the expensive COUNT and OFFSET work entirely.
	cursorMode := filter.Keyset
	if filter.Cursor != nil {
		op := "<"
		if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
			op = ">"
		}
		whereConditions = append(whereConditions, fmt.Sprintf("(o.created_at, o.id) %s ($%d, $%d)", op, argIndex, argIndex+1))
		args = append(args, filter.Cursor.Time, filter.Cursor.ID)
		argIndex += 2
		whereClause = strings.Join(whereConditions, " AND ")
	}

	// Count total records for legacy page-number requests only.
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*) 
		FROM orders o 
		JOIN events e ON o.event_id = e.id 
		WHERE %s`, whereClause)

	if !cursorMode {
		err := r.db.GetContext(ctx, &totalCount, countQuery, args...)
		if err != nil {
			return nil, nil, fmt.Errorf("failed to count orders: %w", err)
		}
	}

	// Sorting — whitelist permitted columns to prevent SQL injection (Fix #2)
	sortCol := "o.created_at"
	switch filter.SortBy {
	case "id":
		sortCol = "o.id"
	case "total_amount":
		sortCol = "o.total_amount"
	case "status":
		sortCol = "o.status"
	case "created_at":
		sortCol = "o.created_at"
	case "updated_at":
		sortCol = "o.updated_at"
	case "expires_at":
		sortCol = "o.expires_at"
	}
	sortDir := "DESC"
	if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
		sortDir = "ASC"
	} else if strings.ToUpper(string(filter.SortOrder)) == "DESC" {
		sortDir = "DESC"
	}
	orderBy := fmt.Sprintf("%s %s, o.id %s", sortCol, sortDir, sortDir)

	// Build main query with pagination
	offset := (filter.Page - 1) * filter.Limit
	queryLimit := filter.Limit
	if cursorMode {
		queryLimit++
	}
	query := fmt.Sprintf(`
		SELECT o.id, o.user_id, o.event_id, o.code, o.secret, o.status,
			   o.total_amount, o.currency, o.customer_email, o.customer_phone,
			   o.customer_first_name, o.customer_last_name, o.booking_fee, o.payment_method,
			   o.payment_reference, o.paid_at, o.confirmed_at, o.meta_info, o.expires_at, o.created_at, o.updated_at,
			   e.name as event_title, e.event_date as event_event_date,
			   e.venue_name, e.venue_city, e.doors_open, e.venue_country
		FROM orders o
		JOIN events e ON o.event_id = e.id
		WHERE %s 
		ORDER BY %s 
		LIMIT $%d OFFSET $%d`, whereClause, orderBy, argIndex, argIndex+1)

	args = append(args, queryLimit, offset)

	err := r.db.SelectContext(ctx, &orders, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list orders: %w", err)
	}

	hasMore := cursorMode && len(orders) > filter.Limit
	if hasMore {
		orders = orders[:filter.Limit]
	}

	// Load order lines for every order in this page with one batched query instead
	// of one query per order.
	orderIDs := make([]uuid.UUID, len(orders))
	for i, order := range orders {
		orderIDs[i] = order.ID
	}
	linesByOrder, err := r.getOrderLinesBatch(ctx, orderIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load order lines: %w", err)
	}
	for _, order := range orders {
		lines := linesByOrder[order.ID]
		order.OrderLines = make([]entities.OrderLine, len(lines))
		for i, line := range lines {
			order.OrderLines[i] = *line
		}
	}

	// Calculate pagination
	totalPages := (totalCount + filter.Limit - 1) / filter.Limit
	pagination := &repositories.PaginationResult{
		Page:       filter.Page,
		Limit:      filter.Limit,
		Total:      totalCount,
		TotalPages: totalPages,
		HasMore:    hasMore,
	}

	return orders, pagination, nil
}

func (r *orderRepository) GetByUser(ctx context.Context, userID uuid.UUID, filter repositories.OrderFilter) ([]*entities.Order, *repositories.PaginationResult, error) {
	filter.UserID = &userID
	return r.List(ctx, filter)
}

func (r *orderRepository) GetByEvent(ctx context.Context, eventID uuid.UUID, filter repositories.OrderFilter) ([]*entities.Order, *repositories.PaginationResult, error) {
	filter.EventID = &eventID
	return r.List(ctx, filter)
}

func (r *orderRepository) GetByEmail(ctx context.Context, email string, filter repositories.OrderFilter) ([]*entities.Order, *repositories.PaginationResult, error) {
	filter.Email = email
	return r.List(ctx, filter)
}

func (r *orderRepository) GetExpired(ctx context.Context, filter repositories.OrderFilter) ([]*entities.Order, *repositories.PaginationResult, error) {
	var orders []*entities.Order
	var totalCount int

	// Build WHERE clause for expired orders
	whereConditions := []string{
		"o.is_active = true",
		"o.status = 'pending'",
		"o.expires_at < NOW()",
	}
	args := []interface{}{}
	argIndex := 1

	if filter.EventID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.event_id = $%d", argIndex))
		args = append(args, *filter.EventID)
		argIndex++
	}

	whereClause := strings.Join(whereConditions, " AND ")

	// Count total records
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*) 
		FROM orders o 
		JOIN events e ON o.event_id = e.id 
		WHERE %s`, whereClause)

	err := r.db.GetContext(ctx, &totalCount, countQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to count expired orders: %w", err)
	}

	// Build main query with pagination
	offset := (filter.Page - 1) * filter.Limit
	query := fmt.Sprintf(`
		SELECT o.id, o.user_id, o.event_id, o.code, o.secret, o.status,
			   o.total_amount, o.currency, o.customer_email, o.customer_phone,
			   o.customer_first_name, o.customer_last_name, o.booking_fee, o.payment_method,
			   o.payment_reference, o.paid_at, o.confirmed_at, o.meta_info, o.expires_at, o.created_at, o.updated_at,
			   e.name as event_title, e.event_date as event_event_date,
			   e.venue_name, e.venue_city, e.doors_open, e.venue_country
		FROM orders o
		JOIN events e ON o.event_id = e.id
		WHERE %s 
		ORDER BY o.expires_at ASC 
		LIMIT $%d OFFSET $%d`, whereClause, argIndex, argIndex+1)

	args = append(args, filter.Limit, offset)

	err = r.db.SelectContext(ctx, &orders, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list expired orders: %w", err)
	}

	// Load order lines for every order in this page with one batched query instead
	// of one query per order.
	orderIDs := make([]uuid.UUID, len(orders))
	for i, order := range orders {
		orderIDs[i] = order.ID
	}
	linesByOrder, err := r.getOrderLinesBatch(ctx, orderIDs)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to load order lines: %w", err)
	}
	for _, order := range orders {
		lines := linesByOrder[order.ID]
		order.OrderLines = make([]entities.OrderLine, len(lines))
		for i, line := range lines {
			order.OrderLines[i] = *line
		}
	}

	// Calculate pagination
	totalPages := (totalCount + filter.Limit - 1) / filter.Limit
	pagination := &repositories.PaginationResult{
		Page:       filter.Page,
		Limit:      filter.Limit,
		Total:      totalCount,
		TotalPages: totalPages,
	}

	return orders, pagination, nil
}

func (r *orderRepository) UpdateStatus(ctx context.Context, orderID uuid.UUID, status entities.OrderStatus) error {
	query := `
		UPDATE orders 
		SET status = $1, updated_at = NOW()
		WHERE id = $2 AND is_active = true`

	result, err := r.db.ExecContext(ctx, query, status, orderID)
	if err != nil {
		return fmt.Errorf("failed to update order status: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrOrderNotFound
	}

	return nil
}

func (r *orderRepository) MarkExpired(ctx context.Context) (int, error) {
	query := `
		UPDATE orders 
		SET status = 'expired', updated_at = NOW()
		WHERE status = 'pending' AND expires_at < NOW() AND is_active = true`

	result, err := r.db.ExecContext(ctx, query)
	if err != nil {
		return 0, fmt.Errorf("failed to mark orders as expired: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("failed to get rows affected: %w", err)
	}

	return int(rowsAffected), nil
}

func (r *orderRepository) GetOrderStats(ctx context.Context, orderID uuid.UUID) (*repositories.OrderStats, error) {
	var stats repositories.OrderStats

	query := `
		SELECT 
			$1 as event_id,
			COALESCE(COUNT(o.id), 0) as total_orders,
			COALESCE(COUNT(CASE WHEN o.status = 'paid' THEN 1 END), 0) as paid_orders,
			COALESCE(COUNT(CASE WHEN o.status = 'pending' THEN 1 END), 0) as pending_orders,
			COALESCE(COUNT(CASE WHEN o.status = 'expired' THEN 1 END), 0) as expired_orders,
			COALESCE(COUNT(CASE WHEN o.status = 'cancelled' THEN 1 END), 0) as cancelled_orders,
			COALESCE(COUNT(CASE WHEN o.status = 'refunded' THEN 1 END), 0) as refunded_orders,
			COALESCE(SUM(CASE WHEN o.status = 'paid' THEN o.total_amount ELSE 0 END), 0) as total_revenue,
			COALESCE(AVG(CASE WHEN o.status = 'paid' THEN o.total_amount END), 0) as average_order_value,
			COALESCE(SUM(ol.quantity), 0) as total_tickets_sold,
			MIN(CASE WHEN o.status = 'paid' THEN o.created_at END) as first_sale_at,
			MAX(CASE WHEN o.status = 'paid' THEN o.created_at END) as last_sale_at
		FROM events e
		LEFT JOIN orders o ON e.id = o.event_id AND o.is_active = true
		LEFT JOIN order_lines ol ON o.id = ol.order_id AND o.status = 'paid'
		WHERE e.id = $1 AND e.is_active = true
		GROUP BY e.id`

	err := r.db.GetContext(ctx, &stats, query, orderID)
	if err != nil {
		return nil, fmt.Errorf("failed to get order stats: %w", err)
	}

	return &stats, nil
}

func (r *orderRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM orders WHERE id = $1 AND is_active = true)`

	err := r.db.GetContext(ctx, &exists, query, id)
	if err != nil {
		return false, fmt.Errorf("failed to check order existence: %w", err)
	}

	return exists, nil
}

func (r *orderRepository) ExistsByCode(ctx context.Context, code string) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM orders WHERE code = $1 AND is_active = true)`

	err := r.db.GetContext(ctx, &exists, query, code)
	if err != nil {
		return false, fmt.Errorf("failed to check order code existence: %w", err)
	}

	return exists, nil
}

// Helper function to load order lines
func (r *orderRepository) getOrderLines(ctx context.Context, orderID uuid.UUID) ([]*entities.OrderLine, error) {
	var lines []*entities.OrderLine

	query := `
		SELECT ol.id, ol.order_id, ol.ticket_tier_id, ol.quantity,
			   ol.unit_price, ol.subtotal, ol.created_at, ol.updated_at
		FROM order_lines ol
		WHERE ol.order_id = $1
		ORDER BY ol.created_at ASC`

	err := r.db.SelectContext(ctx, &lines, query, orderID)
	if err != nil {
		return nil, fmt.Errorf("failed to get order lines: %w", err)
	}

	return lines, nil
}

// getOrderLinesBatch loads order lines for many orders in a single query instead of
// one query per order — used by List/GetExpired, which previously called getOrderLines
// in a per-row loop (an N+1 that scales with page size).
func (r *orderRepository) getOrderLinesBatch(ctx context.Context, orderIDs []uuid.UUID) (map[uuid.UUID][]*entities.OrderLine, error) {
	result := make(map[uuid.UUID][]*entities.OrderLine, len(orderIDs))
	if len(orderIDs) == 0 {
		return result, nil
	}

	var lines []*entities.OrderLine
	query := `
		SELECT ol.id, ol.order_id, ol.ticket_tier_id, ol.quantity,
			   ol.unit_price, ol.subtotal, ol.created_at, ol.updated_at
		FROM order_lines ol
		WHERE ol.order_id = ANY($1)
		ORDER BY ol.created_at ASC`

	err := r.db.SelectContext(ctx, &lines, query, pq.Array(orderIDs))
	if err != nil {
		return nil, fmt.Errorf("failed to get order lines: %w", err)
	}

	for _, line := range lines {
		result[line.OrderID] = append(result[line.OrderID], line)
	}
	return result, nil
}

// GetByEventID retrieves orders by event ID (simplified version of GetByEvent)
func (r *orderRepository) GetByEventID(ctx context.Context, eventID uuid.UUID, limit, offset int) ([]*entities.Order, error) {
	var orders []*entities.Order
	query := `
		SELECT id, code, event_id, user_id, email, phone, first_name, last_name,
			   customer_first_name, customer_last_name, customer_email, customer_phone,
			   status, total_amount, currency, payment_method, payment_id, notes, confirmed_at,
			   expires_at, secret, locale, comment, meta_info, created_at, updated_at
		FROM orders 
		WHERE event_id = $1 AND is_active = true
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3`

	err := r.db.SelectContext(ctx, &orders, query, eventID.String(), limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to get orders by event ID: %w", err)
	}

	return orders, nil
}

// GetByUserID retrieves orders by user ID (simplified version of GetByUser)
func (r *orderRepository) GetByUserID(ctx context.Context, userID uuid.UUID, limit, offset int) ([]*entities.Order, error) {
	var orders []*entities.Order
	query := `
		SELECT id, code, event_id, user_id, email, phone, first_name, last_name,
			   customer_first_name, customer_last_name, customer_email, customer_phone,
			   status, total_amount, currency, payment_method, payment_id, notes, confirmed_at,
			   expires_at, secret, locale, comment, meta_info, created_at, updated_at
		FROM orders 
		WHERE user_id = $1 AND is_active = true
		ORDER BY created_at DESC
		LIMIT $2 OFFSET $3`

	err := r.db.SelectContext(ctx, &orders, query, userID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("failed to get orders by user ID: %w", err)
	}

	return orders, nil
}

// expiredOrdersBatchSize bounds GetExpiredOrders so a single tick of the background
// expiry job (every 1 minute, see ProcessExpiredOrders) can't fetch an unbounded
// number of rows as the orders table grows. Any orders past this batch are simply
// picked up on the next tick a minute later.
const expiredOrdersBatchSize = 1000

// GetExpiredOrders retrieves expired orders (simplified version of GetExpired)
func (r *orderRepository) GetExpiredOrders(ctx context.Context) ([]*entities.Order, error) {
	var orders []*entities.Order
	query := `
		SELECT id, code, event_id, user_id, email, phone, first_name, last_name,
			   customer_first_name, customer_last_name, customer_email, customer_phone,
			   status, total_amount, currency, payment_method, payment_id, notes, confirmed_at, cancelled_at,
			   expires_at, secret, locale, comment, meta_info, created_at, updated_at
		FROM orders
		WHERE status = 'pending' AND expires_at <= NOW() AND is_active = true
		ORDER BY expires_at ASC
		LIMIT $1`

	err := r.db.SelectContext(ctx, &orders, query, expiredOrdersBatchSize)
	if err != nil {
		return nil, fmt.Errorf("failed to get expired orders: %w", err)
	}

	return orders, nil
}

// ClaimComplimentaryAllocation serializes overlapping Admin uploads on the
// existing Orders repository and the database (event_id,user_id) primary key.
// The current UoW must commit both this claim and the issued Order/Ticket;
// otherwise the claim rolls back with the rest of the issuance transaction.
func (r *orderRepository) ClaimComplimentaryAllocation(ctx context.Context, grant *entities.ComplimentaryAllocation) (bool, error) {
	if grant == nil || grant.EventID == uuid.Nil || grant.UserID == uuid.Nil ||
		grant.TicketTierID == uuid.Nil || grant.OrderID == uuid.Nil ||
		grant.IssuedBy == nil || *grant.IssuedBy == uuid.Nil {
		return false, entities.ErrInvalidInput
	}
	result, err := r.db.ExecContext(ctx, `
		INSERT INTO complimentary_allocations(
			event_id,user_id,ticket_tier_id,order_id,issued_by,allocated_at
		)
		SELECT $1,$2,$3,$4,$5,clock_timestamp()
		 WHERE NOT EXISTS (
			SELECT 1 FROM orders o
			JOIN order_lines ol ON ol.order_id=o.id
			JOIN tickets t ON t.order_line_id=ol.id
			WHERE o.event_id=$1 AND o.user_id=$2
			  AND t.status IN ('active','redeemed')
		 )
		ON CONFLICT(event_id,user_id) DO NOTHING
	`, grant.EventID, grant.UserID, grant.TicketTierID, grant.OrderID, *grant.IssuedBy)
	if err != nil {
		return false, fmt.Errorf("claim complimentary allocation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read complimentary claim result: %w", err)
	}
	if affected > 1 {
		return false, fmt.Errorf("complimentary claim affected %d rows, expected at most one", affected)
	}
	return affected == 1, nil
}
