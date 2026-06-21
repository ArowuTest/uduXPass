package repositories

import "context"

// SystemSettingsRepository defines the contract for system configuration key-value storage.
// All values are stored and returned as plain strings. Callers are responsible for
// parsing numeric or boolean values (e.g. strconv.ParseFloat for booking_fee_percentage).
// All implementations must live in infrastructure/database/postgres.
type SystemSettingsRepository interface {
	// GetAll returns all settings as a map of key → string value.
	GetAll(ctx context.Context) (map[string]string, error)

	// Set upserts a single setting by key.
	Set(ctx context.Context, key string, value string) error

	// SetBulk upserts multiple settings in a single transaction.
	SetBulk(ctx context.Context, settings map[string]string) error
}
