package repositories

import "context"

// SystemSettingsRepository defines the contract for system configuration key-value storage.
// Settings are stored as JSON values keyed by a string name.
// All implementations must live in infrastructure/database/postgres.
type SystemSettingsRepository interface {
	// GetAll returns all settings as a map of key → decoded value.
	GetAll(ctx context.Context) (map[string]interface{}, error)

	// Set upserts a single setting by key with a JSON-serialisable value.
	Set(ctx context.Context, key string, value interface{}) error

	// SetBulk upserts multiple settings in a single transaction.
	SetBulk(ctx context.Context, settings map[string]interface{}) error
}
