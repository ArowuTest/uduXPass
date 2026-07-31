//go:build e2e

package e2e

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

func auditDatabaseURL() string {
	if value := os.Getenv("E2E_DATABASE_URL"); value != "" {
		return value
	}
	return "postgres://postgres:postgres@127.0.0.1:5432/uduxpass_e2e?sslmode=disable"
}

func requireAppendOnlyError(t *testing.T, operation string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s unexpectedly succeeded against append-only audit evidence", operation)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "append-only") {
		t.Fatalf("%s returned unexpected error: %v", operation, err)
	}
}

func TestSecurityAuditEvidenceIsAppendOnly(t *testing.T) {
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatalf("open audit database: %v", err)
	}
	defer db.Close()
	if err := db.Ping(); err != nil {
		t.Fatalf("ping audit database: %v", err)
	}

	var adminAuditID string
	err = db.QueryRow(`
		INSERT INTO admin_activity_log
			(admin_id, action, resource_type, details, created_at)
		SELECT id, 'e2e.audit.immutability', 'security_test',
			'{"source":"e2e"}'::jsonb, NOW()
		FROM admin_users
		ORDER BY created_at
		LIMIT 1
		RETURNING id::text
	`).Scan(&adminAuditID)
	if err != nil {
		t.Fatalf("insert administrator audit evidence: %v", err)
	}

	_, err = db.Exec(`UPDATE admin_activity_log SET action = action WHERE id = $1`, adminAuditID)
	requireAppendOnlyError(t, "administrator audit update", err)

	_, err = db.Exec(`DELETE FROM admin_activity_log WHERE id = $1`, adminAuditID)
	requireAppendOnlyError(t, "administrator audit delete", err)

	_, err = db.Exec(`TRUNCATE TABLE admin_activity_log`)
	requireAppendOnlyError(t, "administrator audit truncate", err)

	var scannerAuditID string
	err = db.QueryRow(`
		INSERT INTO scanner_audit_log
			(scanner_id, action, resource_type, details, created_at)
		SELECT id, 'e2e.audit.immutability', 'security_test',
			'{"source":"e2e"}'::jsonb, NOW()
		FROM scanner_users
		ORDER BY created_at
		LIMIT 1
		RETURNING id::text
	`).Scan(&scannerAuditID)
	if err != nil {
		t.Fatalf("insert scanner audit evidence: %v", err)
	}

	_, err = db.Exec(`UPDATE scanner_audit_log SET action = action WHERE id = $1`, scannerAuditID)
	requireAppendOnlyError(t, "scanner audit update", err)

	_, err = db.Exec(`DELETE FROM scanner_audit_log WHERE id = $1`, scannerAuditID)
	requireAppendOnlyError(t, "scanner audit delete", err)

	_, err = db.Exec(`TRUNCATE TABLE scanner_audit_log`)
	requireAppendOnlyError(t, "scanner audit truncate", err)

	_, err = db.Exec(`SELECT cleanup_admin_activity_log()`)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "cleanup is disabled") {
		t.Fatalf("legacy administrator audit cleanup did not fail closed: %v", err)
	}

	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM admin_activity_log WHERE id = $1`, adminAuditID).Scan(&remaining); err != nil {
		t.Fatalf("verify administrator evidence: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("administrator audit evidence remaining=%d, want 1", remaining)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM scanner_audit_log WHERE id = $1`, scannerAuditID).Scan(&remaining); err != nil {
		t.Fatalf("verify scanner evidence: %v", err)
	}
	if remaining != 1 {
		t.Fatalf("scanner audit evidence remaining=%d, want 1", remaining)
	}
}
