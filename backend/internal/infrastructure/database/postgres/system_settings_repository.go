package postgres

import (
	"context"
	"encoding/json"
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

// GetAll returns all settings as a map of key → decoded value.
func (r *systemSettingsRepository) GetAll(ctx context.Context) (map[string]interface{}, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT key, value FROM system_settings ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("systemSettingsRepository.GetAll: %w", err)
	}
	defer func() { _ = rows.Close() }()

	result := map[string]interface{}{}
	for rows.Next() {
		var key string
		var rawValue []byte
		if err := rows.Scan(&key, &rawValue); err != nil {
			continue
		}
		var val interface{}
		if err := json.Unmarshal(rawValue, &val); err != nil {
			// Fall back to raw string if value is not valid JSON
			result[key] = string(rawValue)
		} else {
			result[key] = val
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("systemSettingsRepository.GetAll rows: %w", err)
	}
	return result, nil
}

// Set upserts a single setting by key.
func (r *systemSettingsRepository) Set(ctx context.Context, key string, value interface{}) error {
	valBytes, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("systemSettingsRepository.Set marshal: %w", err)
	}
	_, err = r.db.ExecContext(ctx,
		`INSERT INTO system_settings (key, value, updated_at)
		 VALUES ($1, $2, NOW())
		 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
		key, valBytes,
	)
	if err != nil {
		return fmt.Errorf("systemSettingsRepository.Set upsert: %w", err)
	}
	return nil
}

// SetBulk upserts multiple settings. Each key is upserted individually.
// For true atomicity, wrap in a UnitOfWork transaction if needed.
func (r *systemSettingsRepository) SetBulk(ctx context.Context, settings map[string]interface{}) error {
	for key, val := range settings {
		if err := r.Set(ctx, key, val); err != nil {
			return fmt.Errorf("systemSettingsRepository.SetBulk key=%q: %w", key, err)
		}
	}
	return nil
}
