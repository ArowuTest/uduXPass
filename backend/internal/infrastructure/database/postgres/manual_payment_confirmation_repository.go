package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type manualPaymentConfirmationDB interface {
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
}

type manualPaymentConfirmationRepository struct {
	db manualPaymentConfirmationDB
}

func NewManualPaymentConfirmationRepositoryWithTx(tx *sqlx.Tx) repositories.ManualPaymentConfirmationRepository {
	return &manualPaymentConfirmationRepository{db: tx}
}

func (r *manualPaymentConfirmationRepository) Create(ctx context.Context, confirmation *entities.ManualPaymentConfirmation) error {
	if confirmation == nil {
		return fmt.Errorf("manual payment confirmation is required")
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO manual_payment_confirmations (
			id, order_id, admin_id, payment_reference, amount, currency,
			reason, ip_address, user_agent, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		confirmation.ID,
		confirmation.OrderID,
		confirmation.AdminID,
		confirmation.PaymentReference,
		confirmation.Amount,
		confirmation.Currency,
		confirmation.Reason,
		confirmation.IPAddress,
		confirmation.UserAgent,
		confirmation.CreatedAt,
	)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23505" {
			return entities.ErrConflictError
		}
		return fmt.Errorf("create manual payment confirmation: %w", err)
	}
	return nil
}
