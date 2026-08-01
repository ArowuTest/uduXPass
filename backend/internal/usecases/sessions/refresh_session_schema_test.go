package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRefreshSessionReconciliationMigrationRestoresRequiredSchema(t *testing.T) {
	t.Parallel()

	path := filepath.Join("..", "..", "..", "migrations", "061_reconcile_refresh_sessions.sql")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read reconciliation migration: %v", err)
	}
	sql := string(data)
	for _, required := range []string{
		"CREATE TABLE IF NOT EXISTS refresh_sessions",
		"token_hash CHAR(64) NOT NULL UNIQUE",
		"CHECK (principal_type IN ('user', 'admin', 'organizer', 'scanner'))",
		"CREATE INDEX IF NOT EXISTS idx_refresh_sessions_family",
		"CREATE INDEX IF NOT EXISTS idx_refresh_sessions_principal",
		"CREATE INDEX IF NOT EXISTS idx_refresh_sessions_active_expiry",
	} {
		if !strings.Contains(sql, required) {
			t.Fatalf("migration is missing required contract %q", required)
		}
	}
}
