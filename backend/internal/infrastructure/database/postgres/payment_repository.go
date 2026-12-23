package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type paymentRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
	}
}

func NewPaymentRepository(db *sqlx.DB) repositories.PaymentRepository {
	return &paymentRepository{db: db}
}

func NewPaymentRepositoryWithTx(tx *sqlx.Tx) repositories.PaymentRepository {
	return &paymentRepository{db: tx}
}

func (r *paymentRepository) Create(ctx context.Context, payment *entities.Payment) error {
	query := `
		INSERT INTO payments (
			id, order_id, provider, provider_transaction_id, 
			amount, currency, status, 
			webhook_received_at, created_at, updated_at
		) VALUES (
			:id, :order_id, :provider, :provider_transaction_id,
			:amount, :currency, :status,
			:webhook_received_at, :created_at, :updated_at
		)`

	_, err := r.db.NamedExecContext(ctx, query, payment)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				if strings.Contains(pqErr.Detail, "reference") {
					return entities.ErrConflictError
				}
				if strings.Contains(pqErr.Detail, "provider_transaction_id") {
					return entities.ErrConflictError
				}
				if pqErr.Constraint == "idx_payments_one_pending_per_order" || strings.Contains(pqErr.Detail, "order_id") {
					// Two concurrent InitiatePayment calls raced past the Redis
					// SET NX guard (or Redis wasn't configured) — this unique
					// partial index is the last line of defense. Translate it
					// into the same business error the Redis guard returns,
					// instead of a generic wrapped 500.
					return entities.ErrPaymentAlreadyInProgress
				}
			case "23503": // foreign_key_violation
				if strings.Contains(pqErr.Detail, "order_id") {
					return entities.ErrOrderNotFound
				}
			}
		}
		return fmt.Errorf("failed to create payment: %w", err)
	}

	return nil
}

func (r *paymentRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Payment, error) {
	return r.getByID(ctx, id, false)
}

func (r *paymentRepository) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (*entities.Payment, error) {
	return r.getByID(ctx, id, true)
}

func (r *paymentRepository) getByID(ctx context.Context, id uuid.UUID, forUpdate bool) (*entities.Payment, error) {
	var payment entities.Payment
	query := fmt.Sprintf(`SELECT %s FROM payments p WHERE p.id = $1`, paymentSelectColumns)
	if forUpdate {
		query += ` FOR UPDATE`
	}

	err := r.db.GetContext(ctx, &payment, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrPaymentNotFound
		}
		return nil, fmt.Errorf("failed to get payment by ID: %w", err)
	}

	return &payment, nil
}

func (r *paymentRepository) GetByReference(ctx context.Context, reference string) (*entities.Payment, error) {
	var payment entities.Payment
	query := fmt.Sprintf(`SELECT %s FROM payments p WHERE p.provider_transaction_id = $1`, paymentSelectColumns)

	err := r.db.GetContext(ctx, &payment, query, reference)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrPaymentNotFound
		}
		return nil, fmt.Errorf("failed to get payment by reference: %w", err)
	}

	return &payment, nil
}

func (r *paymentRepository) GetByProviderTransactionID(ctx context.Context, provider entities.PaymentMethod, transactionID string) (*entities.Payment, error) {
	var payment entities.Payment
	query := fmt.Sprintf(`SELECT %s FROM payments p WHERE p.provider = $1 AND p.provider_transaction_id = $2`, paymentSelectColumns)

	err := r.db.GetContext(ctx, &payment, query, provider, transactionID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrPaymentNotFound
		}
		return nil, fmt.Errorf("failed to get payment by provider transaction ID: %w", err)
	}

	return &payment, nil
}

func (r *paymentRepository) GetByOrder(ctx context.Context, orderID uuid.UUID) ([]*entities.Payment, error) {
	var payments []*entities.Payment
	query := fmt.Sprintf(`SELECT %s FROM payments p WHERE p.order_id = $1 ORDER BY p.created_at DESC, p.id`, paymentSelectColumns)

	err := r.db.SelectContext(ctx, &payments, query, orderID)
	if err != nil {
		return nil, fmt.Errorf("failed to get payments by order: %w", err)
	}

	return payments, nil
}

func (r *paymentRepository) Update(ctx context.Context, payment *entities.Payment) error {
	payment.UpdatedAt = time.Now()

	query := `
		UPDATE payments SET
			provider_transaction_id = :provider_transaction_id,
			status = :status,
			provider_response = :provider_response,
			webhook_received_at = :webhook_received_at,
			reconciled_at = :reconciled_at,
			reconcile_attempts = :reconcile_attempts,
			resolution_required = :resolution_required,
			resolution_note = :resolution_note,
			refund_reference = :refund_reference,
			refund_amount = :refund_amount,
			refunded_at = :refunded_at,
			refund_reason = :refund_reason,
			refunded_by = :refunded_by,
			updated_at = :updated_at
		WHERE id = :id`

	result, err := r.db.NamedExecContext(ctx, query, payment)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok {
			switch pqErr.Code {
			case "23505": // unique_violation
				if strings.Contains(pqErr.Detail, "reference") {
					return entities.ErrConflictError
				}
				if strings.Contains(pqErr.Detail, "provider_transaction_id") {
					return entities.ErrConflictError
				}
			case "23503": // foreign_key_violation
				if strings.Contains(pqErr.Detail, "order_id") {
					return entities.ErrOrderNotFound
				}
			}
		}
		return fmt.Errorf("failed to update payment: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrPaymentNotFound
	}

	return nil
}

func (r *paymentRepository) Delete(ctx context.Context, id uuid.UUID) error {
	query := `DELETE FROM payments WHERE id = $1`

	result, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to delete payment: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrPaymentNotFound
	}

	return nil
}

func (r *paymentRepository) List(ctx context.Context, filter repositories.PaymentFilter) ([]*entities.Payment, *repositories.PaginationResult, error) {
	var payments []*entities.Payment
	var totalCount int

	// Build WHERE clause
	whereConditions := []string{"o.is_active = true", "e.is_active = true"}
	args := []interface{}{}
	argIndex := 1

	if filter.OrderID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.order_id = $%d", argIndex))
		args = append(args, *filter.OrderID)
		argIndex++
	}

	if filter.EventID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.event_id = $%d", argIndex))
		args = append(args, *filter.EventID)
		argIndex++
	}

	if filter.Provider != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.provider = $%d", argIndex))
		args = append(args, *filter.Provider)
		argIndex++
	}

	if filter.Status != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.status = $%d", argIndex))
		args = append(args, *filter.Status)
		argIndex++
	}

	if filter.PaymentMethod != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.payment_method = $%d", argIndex))
		args = append(args, *filter.PaymentMethod)
		argIndex++
	}

	if filter.Currency != "" {
		whereConditions = append(whereConditions, fmt.Sprintf("p.currency = $%d", argIndex))
		args = append(args, filter.Currency)
		argIndex++
	}

	if filter.MinAmount != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.amount >= $%d", argIndex))
		args = append(args, *filter.MinAmount)
		argIndex++
	}

	if filter.MaxAmount != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.amount <= $%d", argIndex))
		args = append(args, *filter.MaxAmount)
		argIndex++
	}

	if filter.Search != "" {
		searchPattern := "%" + filter.Search + "%"
		whereConditions = append(whereConditions, fmt.Sprintf("(p.reference ILIKE $%d OR p.provider_transaction_id ILIKE $%d OR o.email ILIKE $%d)", argIndex, argIndex, argIndex))
		args = append(args, searchPattern)
		argIndex++
	}

	if filter.CreatedFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.created_at >= $%d", argIndex))
		args = append(args, *filter.CreatedFrom)
		argIndex++
	}

	if filter.CreatedTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.created_at <= $%d", argIndex))
		args = append(args, *filter.CreatedTo)
		argIndex++
	}

	if filter.ProcessedFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.processed_at >= $%d", argIndex))
		args = append(args, *filter.ProcessedFrom)
		argIndex++
	}

	if filter.ProcessedTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.processed_at <= $%d", argIndex))
		args = append(args, *filter.ProcessedTo)
		argIndex++
	}

	whereClause := strings.Join(whereConditions, " AND ")

	// Count total records
	countQuery := fmt.Sprintf(`
		SELECT COUNT(*) 
		FROM payments p
		JOIN orders o ON p.order_id = o.id
		JOIN events e ON o.event_id = e.id
		WHERE %s`, whereClause)

	err := r.db.GetContext(ctx, &totalCount, countQuery, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to count payments: %w", err)
	}

	// Sorting — whitelist permitted columns to prevent SQL injection (Fix #2)
	sortCol := "p.created_at"
	switch filter.SortBy {
	case "id":
		sortCol = "p.id"
	case "amount":
		sortCol = "p.amount"
	case "status":
		sortCol = "p.status"
	case "created_at":
		sortCol = "p.created_at"
	case "updated_at":
		sortCol = "p.updated_at"
	case "provider":
		sortCol = "p.provider"
	}
	sortDir := "DESC"
	if strings.ToUpper(string(filter.SortOrder)) == "ASC" {
		sortDir = "ASC"
	} else if strings.ToUpper(string(filter.SortOrder)) == "DESC" {
		sortDir = "DESC"
	}
	orderBy := fmt.Sprintf("%s %s", sortCol, sortDir)

	// Build main query with pagination
	offset := (filter.Page - 1) * filter.Limit
	query := fmt.Sprintf(`
			SELECT p.id, p.order_id, p.provider, p.provider_transaction_id,
				   p.amount, p.currency, p.status,
				   p.provider_response, p.webhook_received_at,
				   p.created_at, p.updated_at
			FROM payments p
			JOIN orders o ON p.order_id = o.id
			JOIN events e ON o.event_id = e.id
			WHERE %s 
			ORDER BY %s 
			LIMIT $%d OFFSET $%d`, whereClause, orderBy, argIndex, argIndex+1)

	args = append(args, filter.Limit, offset)

	err = r.db.SelectContext(ctx, &payments, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to list payments: %w", err)
	}

	// Calculate pagination
	totalPages := (totalCount + filter.Limit - 1) / filter.Limit
	pagination := &repositories.PaginationResult{
		Page:       filter.Page,
		Limit:      filter.Limit,
		Total:      totalCount,
		TotalPages: totalPages,
	}

	return payments, pagination, nil
}

func (r *paymentRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM payments WHERE id = $1)`

	err := r.db.GetContext(ctx, &exists, query, id)
	if err != nil {
		return false, fmt.Errorf("failed to check payment existence: %w", err)
	}

	return exists, nil
}

func (r *paymentRepository) ExistsByReference(ctx context.Context, reference string) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM payments WHERE provider_transaction_id = $1)`

	err := r.db.GetContext(ctx, &exists, query, reference)
	if err != nil {
		return false, fmt.Errorf("failed to check payment reference existence: %w", err)
	}

	return exists, nil
}

// ExistsByProviderTransactionID checks if a payment exists by provider transaction ID
func (r *paymentRepository) ExistsByProviderTransactionID(ctx context.Context, provider entities.PaymentMethod, transactionID string) (bool, error) {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM payments WHERE provider = $1 AND provider_transaction_id = $2)`

	err := r.db.GetContext(ctx, &exists, query, provider, transactionID)
	if err != nil {
		return false, fmt.Errorf("failed to check payment provider transaction ID existence: %w", err)
	}

	return exists, nil
}

func (r *paymentRepository) UpdateStatus(ctx context.Context, paymentID uuid.UUID, status entities.PaymentStatus) error {
	now := time.Now()
	query := `
			UPDATE payments 
			SET status = $1, updated_at = $2
			WHERE id = $3`

	result, err := r.db.ExecContext(ctx, query, status, now, paymentID)
	if err != nil {
		return fmt.Errorf("failed to update payment status: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrPaymentNotFound
	}

	return nil
}

// MarkTerminalStatusIfPending atomically moves a payment to a terminal status
// only while it is still pending. The WHERE status='pending' guard makes this
// safe against a concurrent/late negative webhook: if a success path already
// completed the payment, 0 rows are affected and the completed state is left
// intact (returns false, no error) instead of being blind-overwritten to
// failed/cancelled.
func (r *paymentRepository) MarkTerminalStatusIfPending(ctx context.Context, paymentID uuid.UUID, status entities.PaymentStatus, providerResponse map[string]interface{}) (bool, error) {
	if paymentID == uuid.Nil || (status != entities.PaymentStatusFailed && status != entities.PaymentStatusCancelled) {
		return false, entities.ErrInvalidInput
	}
	encoded, err := json.Marshal(providerResponse)
	if err != nil {
		return false, fmt.Errorf("encode provider terminal webhook evidence: %w", err)
	}
	query := `
		UPDATE payments
		SET status = $2,
		    provider_response = COALESCE(provider_response, CAST('{}' AS jsonb)) || CAST($3 AS jsonb),
		    webhook_received_at = clock_timestamp(), updated_at = clock_timestamp()
		WHERE id = $1 AND status = 'pending' AND resolution_required = false`
	result, err := r.db.ExecContext(ctx, query, paymentID, status, string(encoded))
	if err != nil {
		return false, fmt.Errorf("failed to mark terminal payment status: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("failed to get rows affected: %w", err)
	}
	return rowsAffected > 0, nil
}

// MarkWebhookReceived marks when a webhook was received
func (r *paymentRepository) MarkWebhookReceived(ctx context.Context, paymentID uuid.UUID) error {
	now := time.Now()
	query := `
		UPDATE payments 
		SET updated_at = $1
		WHERE id = $2`

	result, err := r.db.ExecContext(ctx, query, now, paymentID)
	if err != nil {
		return fmt.Errorf("failed to mark webhook received: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrPaymentNotFound
	}

	return nil
}

func (r *paymentRepository) UpdateWebhookData(ctx context.Context, paymentID uuid.UUID, webhookData map[string]interface{}) error {
	query := `
			UPDATE payments 
			SET provider_response = $1, webhook_received_at = NOW(), updated_at = NOW()
			WHERE id = $2`

	result, err := r.db.ExecContext(ctx, query, webhookData, paymentID)
	if err != nil {
		return fmt.Errorf("failed to update payment webhook data: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return entities.ErrPaymentNotFound
	}

	return nil
}

func (r *paymentRepository) GetSuccessful(ctx context.Context, filter repositories.PaymentFilter) ([]*entities.Payment, *repositories.PaginationResult, error) {
	status := entities.PaymentStatusCompleted
	filter.Status = &status
	return r.List(ctx, filter)
}

func (r *paymentRepository) GetFailed(ctx context.Context, filter repositories.PaymentFilter) ([]*entities.Payment, *repositories.PaginationResult, error) {
	status := entities.PaymentStatusFailed
	filter.Status = &status
	return r.List(ctx, filter)
}

func (r *paymentRepository) GetPending(ctx context.Context, filter repositories.PaymentFilter) ([]*entities.Payment, *repositories.PaginationResult, error) {
	status := entities.PaymentStatusPending
	filter.Status = &status
	return r.List(ctx, filter)
}

func (r *paymentRepository) GetByProvider(ctx context.Context, provider entities.PaymentMethod, filter repositories.PaymentFilter) ([]*entities.Payment, *repositories.PaginationResult, error) {
	filter.Provider = &provider
	return r.List(ctx, filter)
}

const paymentSelectColumns = `p.id, p.order_id, p.provider, p.provider_transaction_id,
	p.amount, p.currency, p.status,
	p.provider_response, p.webhook_received_at,
	p.created_at, p.updated_at,
	p.reconciled_at, p.reconcile_attempts, p.resolution_required, p.resolution_note,
	p.refund_reference, p.refund_amount, p.refunded_at, p.refund_reason, p.refunded_by`

// ListStalePending schedules unresolved pending payments by last observation
// (or creation for never-checked rows). The M085 index supports fair scheduling
// without immediately selecting the same overdue rows on every tick.
func (r *paymentRepository) ListStalePending(ctx context.Context, olderThan time.Time, limit int) ([]*entities.Payment, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	var payments []*entities.Payment
	query := fmt.Sprintf(`
		SELECT %s
		FROM payments p
		WHERE p.status = 'pending' AND p.resolution_required = false
		  AND COALESCE(p.reconciled_at,p.created_at) <= $1
		ORDER BY COALESCE(p.reconciled_at,p.created_at), p.id
		LIMIT $2`, paymentSelectColumns)
	if err := r.db.SelectContext(ctx, &payments, query, olderThan.UTC(), limit); err != nil {
		return nil, fmt.Errorf("failed to list stale pending payments: %w", err)
	}
	return payments, nil
}

// ListResolutionRequired returns payments the provider confirmed after the order
// expired, awaiting an admin re-grant/refund decision. Backed by
// idx_payments_resolution (migration 065). Oldest first.
func (r *paymentRepository) ListResolutionRequired(ctx context.Context, limit, offset int) ([]*entities.Payment, error) {
	if limit < 1 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	var payments []*entities.Payment
	query := fmt.Sprintf(`
		SELECT %s
		FROM payments p
		WHERE p.resolution_required = true
		ORDER BY p.created_at ASC
		LIMIT $1 OFFSET $2`, paymentSelectColumns)
	if err := r.db.SelectContext(ctx, &payments, query, limit, offset); err != nil {
		return nil, fmt.Errorf("failed to list resolution-required payments: %w", err)
	}
	return payments, nil
}

// ListOverduePending is an investigation queue, not evidence of capture.
// Include never-observed rows even when the reconciliation worker is disabled.
func (r *paymentRepository) ListOverduePending(ctx context.Context, cutoff time.Time, limit, offset int) ([]*entities.Payment, error) {
	if limit < 1 || limit > 200 || offset < 0 {
		return nil, fmt.Errorf("invalid overdue payment pagination")
	}
	var rows []*entities.Payment
	query := fmt.Sprintf(`SELECT %s FROM payments p
 WHERE p.status = 'pending' AND p.resolution_required = false AND p.created_at <= $1
 ORDER BY p.created_at, p.id LIMIT $2 OFFSET $3`, paymentSelectColumns)
	if err := r.db.SelectContext(ctx, &rows, query, cutoff, limit, offset); err != nil {
		return nil, fmt.Errorf("list overdue pending payments: %w", err)
	}
	return rows, nil
}

// GetPaymentStats retrieves payment statistics
func (r *paymentRepository) GetPaymentStats(ctx context.Context, filter repositories.PaymentStatsFilter) (*repositories.PaymentStats, error) {
	var stats repositories.PaymentStats

	// Build WHERE clause for stats
	whereConditions := []string{"o.is_active = true", "e.is_active = true"}
	args := []interface{}{}
	argIndex := 1

	if filter.EventID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.event_id = $%d", argIndex))
		args = append(args, *filter.EventID)
		argIndex++
	}

	if filter.DateFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.created_at >= $%d", argIndex))
		args = append(args, *filter.DateFrom)
		argIndex++
	}

	if filter.DateTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.created_at <= $%d", argIndex))
		args = append(args, *filter.DateTo)
	}

	whereClause := strings.Join(whereConditions, " AND ")

	query := fmt.Sprintf(`
		SELECT 
			COUNT(*) as total_payments,
			COUNT(CASE WHEN p.status = 'completed' THEN 1 END) as successful_payments,
			COUNT(CASE WHEN p.status = 'failed' THEN 1 END) as failed_payments,
			COALESCE(SUM(CASE WHEN p.status = 'completed' THEN p.amount ELSE 0 END), 0) as total_revenue,
			COALESCE(AVG(CASE WHEN p.status = 'completed' THEN p.amount END), 0) as average_payment_amount
		FROM payments p
		JOIN orders o ON p.order_id = o.id
		JOIN events e ON o.event_id = e.id
		WHERE %s`, whereClause)

	err := r.db.GetContext(ctx, &stats, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get payment stats: %w", err)
	}

	return &stats, nil
}

func (r *paymentRepository) GetStats(ctx context.Context, filter repositories.PaymentFilter) (*repositories.PaymentStats, error) {
	var stats repositories.PaymentStats

	// Build WHERE clause for stats
	whereConditions := []string{"o.is_active = true", "e.is_active = true"}
	args := []interface{}{}
	argIndex := 1

	if filter.EventID != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("o.event_id = $%d", argIndex))
		args = append(args, *filter.EventID)
		argIndex++
	}

	if filter.Provider != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.provider = $%d", argIndex))
		args = append(args, *filter.Provider)
		argIndex++
	}

	if filter.CreatedFrom != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.created_at >= $%d", argIndex))
		args = append(args, *filter.CreatedFrom)
		argIndex++
	}

	if filter.CreatedTo != nil {
		whereConditions = append(whereConditions, fmt.Sprintf("p.created_at <= $%d", argIndex))
		args = append(args, *filter.CreatedTo)
	}

	whereClause := strings.Join(whereConditions, " AND ")

	query := fmt.Sprintf(`
			SELECT 
				COALESCE(COUNT(*), 0) as total_payments,
				COALESCE(COUNT(CASE WHEN p.status = 'completed' THEN 1 END), 0) as successful_payments,
				COALESCE(COUNT(CASE WHEN p.status = 'failed' THEN 1 END), 0) as failed_payments,
				COALESCE(COUNT(CASE WHEN p.status = 'pending' THEN 1 END), 0) as pending_payments,
				COALESCE(COUNT(CASE WHEN p.status = 'cancelled' THEN 1 END), 0) as cancelled_payments,
				COALESCE(SUM(CASE WHEN p.status = 'completed' THEN p.amount ELSE 0 END), 0) as total_successful_amount,
				COALESCE(SUM(p.amount), 0) as total_attempted_amount,
				COALESCE(AVG(CASE WHEN p.status = 'completed' THEN p.amount END), 0) as avg_successful_amount,
				COALESCE(MIN(CASE WHEN p.status = 'completed' THEN p.amount END), 0) as min_successful_amount,
				COALESCE(MAX(CASE WHEN p.status = 'completed' THEN p.amount END), 0) as max_successful_amount,
				COALESCE(COUNT(DISTINCT p.provider), 0) as unique_providers,
				COALESCE(COUNT(DISTINCT p.currency), 0) as unique_currencies,
				ROUND(
					CASE 
						WHEN COUNT(*) > 0 THEN 
							(COUNT(CASE WHEN p.status = 'completed' THEN 1 END)::float / COUNT(*)::float) * 100
						ELSE 0 
					END, 2
				) as success_rate
			FROM payments p
			JOIN orders o ON p.order_id = o.id
			JOIN events e ON o.event_id = e.id
			WHERE %s`, whereClause)

	err := r.db.GetContext(ctx, &stats, query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to get payment stats: %w", err)
	}

	return &stats, nil
}

// UpdateProviderEvidenceIfPending is the only permitted write for a negative
// or incomplete *verification* result. An optimistic Payment snapshot can be
// minutes old after slow network I/O. A single conditional PostgreSQL UPDATE
// prevents that snapshot from reverting completed/refunded financial finality.
//
// The provider's new facts are merged into the existing JSONB evidence; no
// status, money, inventory, or provider-identity column is changed.
func (r *paymentRepository) UpdateProviderEvidenceIfPending(
	ctx context.Context, paymentID uuid.UUID, evidence map[string]interface{},
) (bool, error) {
	if paymentID == uuid.Nil || evidence == nil {
		return false, entities.ErrInvalidInput
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return false, fmt.Errorf("encode payment verification evidence: %w", err)
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE payments
		   SET provider_response=COALESCE(provider_response, CAST('{}' AS jsonb)) || CAST($2 AS jsonb),
		       reconciled_at=clock_timestamp(), updated_at=clock_timestamp()
		 WHERE id=$1 AND status='pending'
	`, paymentID, string(encoded))
	if err != nil {
		return false, fmt.Errorf("persist pending payment verification evidence: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read payment verification evidence update result: %w", err)
	}
	if affected > 1 {
		return false, fmt.Errorf("unexpected payment verification update count %d", affected)
	}
	return affected == 1, nil
}

// ListTerminalForReverification rechecks bounded-age negative provider results.
// The service's configured window bounds network traffic and permits providers
// to deliver delayed/contradictory success without stranded captured funds.
// Current resolution queue rows and already refunded/completed payments are not
// candidates for an automatic provider requery.
func (r *paymentRepository) ListTerminalForReverification(
	ctx context.Context, createdAfter, recheckedBefore time.Time, limit int,
) ([]*entities.Payment, error) {
	if limit < 1 || limit > 500 {
		return nil, entities.ErrInvalidInput
	}
	var rows []*entities.Payment
	query := fmt.Sprintf(`
		SELECT %s
		  FROM payments p
		 WHERE p.status IN ('failed','cancelled')
		   AND p.resolution_required=false
		   AND p.created_at >= $1
		   AND (p.reconciled_at IS NULL OR p.reconciled_at < $2)
		 ORDER BY COALESCE(p.reconciled_at,p.created_at), p.id
		 LIMIT $3
	`, paymentSelectColumns)
	if err := r.db.SelectContext(ctx, &rows, query, createdAfter.UTC(), recheckedBefore.UTC(), limit); err != nil {
		return nil, fmt.Errorf("list terminal payments for bounded verification: %w", err)
	}
	return rows, nil
}

// RecordTerminalRecheck only records current verified observations, retaining
// negative state until positive settlement is independently confirmed. A
// terminal-payment recheck never authorizes automatic ticket issuance.
func (r *paymentRepository) RecordTerminalRecheck(
	ctx context.Context, paymentID uuid.UUID, evidence map[string]interface{},
) (bool, error) {
	if paymentID == uuid.Nil {
		return false, entities.ErrInvalidInput
	}
	if evidence == nil {
		evidence = map[string]interface{}{}
	}
	encoded, err := json.Marshal(evidence)
	if err != nil {
		return false, fmt.Errorf("encode terminal payment verification evidence: %w", err)
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE payments
		   SET provider_response=COALESCE(provider_response, CAST('{}' AS jsonb)) || CAST($2 AS jsonb),
		       reconciled_at=clock_timestamp(), reconcile_attempts=reconcile_attempts+1,
		       updated_at=clock_timestamp()
		 WHERE id=$1 AND status IN ('failed','cancelled') AND resolution_required=false
	`, paymentID, string(encoded))
	if err != nil {
		return false, fmt.Errorf("record terminal payment recheck: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read terminal recheck result: %w", err)
	}
	if affected > 1 {
		return false, fmt.Errorf("unexpected terminal recheck rows affected %d", affected)
	}
	return affected == 1, nil
}

// ClaimManualPayoutRequest records one immutable request for an external MoMo
// refund. It does not change Payment/Order finality or Ticket admission rights.
// The caller must hold current Order/Payment row locks in the same UnitOfWork.
func (r *paymentRepository) ClaimManualPayoutRequest(ctx context.Context, request *entities.ManualPayoutRequest) (bool, error) {
	if request == nil || request.ID == uuid.Nil || request.PaymentID == uuid.Nil ||
		request.OrderID == uuid.Nil || request.RequestedBy == uuid.Nil ||
		request.Amount <= 0 || request.Currency == "" || request.Reason == "" {
		return false, entities.ErrInvalidInput
	}
	result, err := r.db.NamedExecContext(ctx, `
		INSERT INTO payment_manual_payout_requests(
			id,payment_id,order_id,requested_by,amount,currency,reason,requested_at
		)
		SELECT :id,:payment_id,:order_id,:requested_by,:amount,:currency,:reason,:requested_at
		 WHERE EXISTS (
		  SELECT 1 FROM payments p JOIN orders o ON o.id=p.order_id
		  WHERE p.id=:payment_id AND o.id=:order_id
		    AND p.provider='momo'
		    AND ((p.status='completed' AND o.status='paid')
		      OR (p.resolution_required=true AND p.status IN ('pending','failed','cancelled')))
		)
		ON CONFLICT(payment_id) DO NOTHING
	`, request)
	if err != nil {
		return false, fmt.Errorf("claim immutable manual payout request: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("read manual payout claim result: %w", err)
	}
	if affected > 1 {
		return false, fmt.Errorf("manual payout claim affected %d rows", affected)
	}
	return affected == 1, nil
}

const refundOperationColumns = `
 id,payment_id,order_id,actor_admin_id,provider_reference,payment_reference,
 amount_minor,currency,status,provider_refund_id,provider_transaction_id,
 reason,evidence,initiation_attempts,initiated_at,checked_at,created_at,updated_at
`

func (r *paymentRepository) GetRefundOperationByPayment(ctx context.Context, paymentID uuid.UUID, forUpdate bool) (*entities.RefundOperation, error) {
	if paymentID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	query := "SELECT " + refundOperationColumns + " FROM payment_refund_operations WHERE payment_id=$1"
	if forUpdate {
		query += " FOR UPDATE"
	}
	var op entities.RefundOperation
	if err := r.db.GetContext(ctx, &op, query, paymentID); err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("get refund by payment: %w", err)
	}
	return &op, nil
}

func (r *paymentRepository) GetRefundOperationByReference(ctx context.Context, reference string) (*entities.RefundOperation, error) {
	if reference == "" {
		return nil, entities.ErrInvalidInput
	}
	var op entities.RefundOperation
	if err := r.db.GetContext(ctx, &op,
		"SELECT "+refundOperationColumns+" FROM payment_refund_operations WHERE provider_reference=$1", reference); err != nil {
		if err == sql.ErrNoRows {
			return nil, entities.ErrNotFoundError
		}
		return nil, fmt.Errorf("get refund by reference: %w", err)
	}
	return &op, nil
}

func (r *paymentRepository) ClaimRefundOperation(ctx context.Context, op *entities.RefundOperation) (*entities.RefundOperation, bool, error) {
	if op == nil || op.ID == uuid.Nil || op.PaymentID == uuid.Nil || op.OrderID == uuid.Nil ||
		op.ActorAdminID == uuid.Nil || op.ProviderReference == "" || op.PaymentReference == "" ||
		op.AmountMinor <= 0 || op.Status != entities.RefundOperationRequested {
		return nil, false, entities.ErrInvalidInput
	}
	result, err := r.db.NamedExecContext(ctx, `
  INSERT INTO payment_refund_operations(
   id,payment_id,order_id,actor_admin_id,provider_reference,payment_reference,
   amount_minor,currency,status,reason,evidence,created_at,updated_at
  )
  SELECT :id,:payment_id,:order_id,:actor_admin_id,:provider_reference,:payment_reference,
         :amount_minor,:currency,:status,:reason,CAST('{}' AS jsonb),:created_at,:updated_at
   WHERE EXISTS (
     SELECT 1 FROM payments p JOIN orders o ON o.id=p.order_id
      WHERE p.id=:payment_id AND o.id=:order_id AND p.provider='paystack'
        AND ((p.status='completed' AND o.status='paid')
          OR (p.resolution_required=true AND p.status IN ('pending','failed','cancelled')))
   )
  ON CONFLICT(payment_id) DO NOTHING
 `, op)
	if err != nil {
		return nil, false, fmt.Errorf("claim unique Paystack refund operation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("read refund claim result: %w", err)
	}
	if affected > 1 {
		return nil, false, fmt.Errorf("refund claim unexpectedly wrote %d rows", affected)
	}
	existing, err := r.GetRefundOperationByPayment(ctx, op.PaymentID, false)
	if err != nil {
		return nil, false, fmt.Errorf("reload refund intent: %w", err)
	}
	if existing.OrderID != op.OrderID || existing.PaymentReference != op.PaymentReference ||
		existing.AmountMinor != op.AmountMinor || existing.Currency != op.Currency {
		return nil, false, fmt.Errorf("refund operation identity differs from current payment")
	}
	return existing, affected == 1, nil
}

// Only the first successful database claim is allowed to POST to Paystack.
// A crashed worker's initiating state is looked up by its persisted reference;
// never replay the POST with a new provider reference on ambiguous ACK.
func (r *paymentRepository) ClaimRefundInitiation(ctx context.Context, id uuid.UUID, verifiedTransactionID int64) (bool, error) {
	if id == uuid.Nil || verifiedTransactionID <= 0 {
		return false, entities.ErrInvalidInput
	}
	result, err := r.db.ExecContext(ctx, `
  UPDATE payment_refund_operations SET status='initiating',
    initiation_attempts=1,initiated_at=clock_timestamp(),
    checked_at=clock_timestamp(),updated_at=clock_timestamp(),
    provider_transaction_id=$2
  WHERE id=$1 AND status='requested' AND initiation_attempts=0
 `, id, verifiedTransactionID)
	if err != nil {
		return false, fmt.Errorf("claim single refund initiation: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	if count > 1 {
		return false, fmt.Errorf("refund initiation updated multiple rows")
	}
	return count == 1, nil
}

// UpdateRefundOperation performs the provider-state UPDATE and immutable audit
// INSERT inside one PostgreSQL statement. An audit write failure rolls back
// the operation update even when this repository is used outside a UoW.
// Already-processed or failed states are immutable and cannot be rewritten by
// delayed/out-of-order provider observations.
func (r *paymentRepository) UpdateRefundOperation(ctx context.Context, op *entities.RefundOperation) error {
	if op == nil || op.ID == uuid.Nil || op.ProviderReference == "" ||
		op.Evidence == nil {
		return entities.ErrInvalidInput
	}
	const query = `
		WITH updated AS (
			UPDATE payment_refund_operations
			   SET status=$2,provider_refund_id=$3,
			       provider_transaction_id=$4,
			       evidence=CAST($5 AS jsonb),
			       checked_at=clock_timestamp(),updated_at=clock_timestamp()
			 WHERE id=$1 AND status NOT IN ('processed','failed')
			RETURNING id,status,provider_refund_id,
			          provider_transaction_id,evidence
		), audit AS (
			INSERT INTO payment_refund_observations (
				id,operation_id,provider_state,provider_refund_id,
				provider_transaction_id,evidence,observed_at
			)
			SELECT public.uuid_generate_v4(),id,status,
			       provider_refund_id,provider_transaction_id,
			       evidence,clock_timestamp()
			  FROM updated
			RETURNING id
		)
		SELECT count(*) FROM audit
	`
	var count int
	if err := r.db.GetContext(ctx, &count, query, op.ID, op.Status,
		op.ProviderRefundID, op.ProviderTransactionID, op.Evidence); err != nil {
		return fmt.Errorf("atomically persist refund observation and immutable audit: %w", err)
	}
	if count != 1 {
		return entities.ErrConflictError
	}
	return nil
}

func (r *paymentRepository) ListRefundOperationsForCheck(ctx context.Context, before time.Time, limit int) ([]*entities.RefundOperation, error) {
	if limit < 1 || limit > 500 {
		return nil, entities.ErrInvalidInput
	}
	rows := make([]*entities.RefundOperation, 0)
	err := r.db.SelectContext(ctx, &rows,
		"SELECT "+refundOperationColumns+` FROM payment_refund_operations
   WHERE status IN ('requested','initiating','pending','processing','needs-attention','review_required')
    AND (checked_at IS NULL OR checked_at<$1)
   ORDER BY COALESCE(checked_at,created_at),id LIMIT $2
 `, before.UTC(), limit)
	if err != nil {
		return nil, fmt.Errorf("list stale refund operations: %w", err)
	}
	return rows, nil
}
