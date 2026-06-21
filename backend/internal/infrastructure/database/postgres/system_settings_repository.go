package postgres

import (
	"context"
	"fmt"

	"github.com/jmoiron/sqlx"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type systemSettingsRepository struct {
	db *sqlx.DB
}

// NewSystemSettingsRepository creates a new SystemSettingsRepository backed by PostgreSQL.
func NewSystemSettingsRepository(db *sqlx.DB) repositories.SystemSettingsRepository {
	return &systemSettingsRepository{db: db}
}

// GetAll returns all settings as a map of key → string value.
func (r *systemSettingsRepository) GetAll(ctx context.Context) (map[string]string, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT key, value FROM system_settings ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("systemSettingsRepository.GetAll: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := map[string]string{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			continue
		}
		result[key] = value
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("systemSettingsRepository.GetAll rows: %w", err)
	}
	return result, nil
}

// Set upserts a single setting by key.
func (r *systemSettingsRepository) Set(ctx context.Context, key string, value string) error {
	_, err := r.db.ExecContext(ctx,
		`INSERT INTO system_settings (key, value, updated_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		key, value,
	)
	if err != nil {
		return fmt.Errorf("systemSettingsRepository.Set upsert: %w", err)
	}
	return nil
}

// SetBulk upserts multiple settings. Each key is upserted individually.
// For true atomicity, wrap in a UnitOfWork transaction if needed.
func (r *systemSettingsRepository) SetBulk(ctx context.Context, settings map[string]string) error {
	for key, val := range settings {
		if err := r.Set(ctx, key, val); err != nil {
			return fmt.Errorf("systemSettingsRepository.SetBulk key=%q: %w", key, err)
		}
	}
	return nil
}
