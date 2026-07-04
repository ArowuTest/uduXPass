package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type organizerUserRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
	}
}

// NewOrganizerUserRepository creates a new organizer-user (organizer portal login) repository.
func NewOrganizerUserRepository(db *sqlx.DB) repositories.OrganizerUserRepository {
	return &organizerUserRepository{db: db}
}

const organizerUserColumns = `id, organizer_id, email, password_hash, name, status,
	must_change_password, login_attempts, locked_until, last_login, created_by, created_at, updated_at`

func (r *organizerUserRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.OrganizerUser, error) {
	var ou entities.OrganizerUser
	query := fmt.Sprintf(`SELECT %s FROM organizer_users WHERE id = $1`, organizerUserColumns)
	if err := r.db.GetContext(ctx, &ou, query, id); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("organizer user not found")
		}
		return nil, fmt.Errorf("failed to get organizer user: %w", err)
	}
	return &ou, nil
}

func (r *organizerUserRepository) GetByEmail(ctx context.Context, email string) (*entities.OrganizerUser, error) {
	var ou entities.OrganizerUser
	query := fmt.Sprintf(`SELECT %s FROM organizer_users WHERE lower(email) = lower($1)`, organizerUserColumns)
	if err := r.db.GetContext(ctx, &ou, query, email); err != nil {
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("organizer user not found")
		}
		return nil, fmt.Errorf("failed to get organizer user: %w", err)
	}
	return &ou, nil
}

func (r *organizerUserRepository) Create(ctx context.Context, ou *entities.OrganizerUser) error {
	query := `
		INSERT INTO organizer_users (
			id, organizer_id, email, password_hash, name, status,
			must_change_password, login_attempts, locked_until, last_login, created_by, created_at, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`
	_, err := r.db.ExecContext(ctx, query,
		ou.ID, ou.OrganizerID, ou.Email, ou.PasswordHash, ou.Name, ou.Status,
		ou.MustChangePassword, ou.LoginAttempts, ou.LockedUntil, ou.LastLogin, ou.CreatedBy, ou.CreatedAt, ou.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to create organizer user: %w", err)
	}
	return nil
}

func (r *organizerUserRepository) Update(ctx context.Context, ou *entities.OrganizerUser) error {
	ou.UpdatedAt = time.Now()
	query := `
		UPDATE organizer_users SET
			email = $2, password_hash = $3, name = $4, status = $5,
			must_change_password = $6, updated_at = $7
		WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query,
		ou.ID, ou.Email, ou.PasswordHash, ou.Name, ou.Status, ou.MustChangePassword, ou.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to update organizer user: %w", err)
	}
	return nil
}

func (r *organizerUserRepository) UpdateLoginState(ctx context.Context, id uuid.UUID, attempts int, lockedUntil *time.Time) error {
	query := `UPDATE organizer_users SET login_attempts = $2, locked_until = $3, updated_at = NOW() WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id, attempts, lockedUntil)
	if err != nil {
		return fmt.Errorf("failed to update organizer user login state: %w", err)
	}
	return nil
}

func (r *organizerUserRepository) UpdateLastLogin(ctx context.Context, id uuid.UUID) error {
	query := `UPDATE organizer_users SET last_login = NOW(), updated_at = NOW() WHERE id = $1`
	_, err := r.db.ExecContext(ctx, query, id)
	if err != nil {
		return fmt.Errorf("failed to update organizer user last login: %w", err)
	}
	return nil
}

func (r *organizerUserRepository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM organizer_users WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("failed to delete organizer user: %w", err)
	}
	return nil
}

func (r *organizerUserRepository) List(ctx context.Context, organizerID *uuid.UUID) ([]*entities.OrganizerUser, error) {
	var rows []*entities.OrganizerUser
	var query string
	var args []interface{}
	if organizerID != nil {
		query = fmt.Sprintf(`SELECT %s FROM organizer_users WHERE organizer_id = $1 ORDER BY created_at DESC`, organizerUserColumns)
		args = []interface{}{*organizerID}
	} else {
		query = fmt.Sprintf(`SELECT %s FROM organizer_users ORDER BY created_at DESC`, organizerUserColumns)
	}
	if err := r.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, fmt.Errorf("failed to list organizer users: %w", err)
	}
	if rows == nil {
		rows = []*entities.OrganizerUser{}
	}
	return rows, nil
}
