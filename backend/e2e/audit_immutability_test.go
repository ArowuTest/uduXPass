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

func requireEvidenceRow(t *testing.T, db *sql.DB, table, id string) {
	t.Helper()
	var remaining int
	query := `SELECT COUNT(*) FROM ` + table + ` WHERE id = $1`
	if err := db.QueryRow(query, id).Scan(&remaining); err != nil {
		t.Fatalf("verify %s evidence: %v", table, err)
	}
	if remaining != 1 {
		t.Fatalf("%s evidence remaining=%d, want 1", table, remaining)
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
	requireEvidenceRow(t, db, "admin_activity_log", adminAuditID)

	var scannerID string
	if err := db.QueryRow(`SELECT id::text FROM scanner_users ORDER BY created_at LIMIT 1`).Scan(&scannerID); err != nil {
		t.Fatalf("select seeded scanner: %v", err)
	}

	// Exercise the repaired database function as well as the authoritative plural
	// scanner_audit_logs table used by the repository.
	_, err = db.Exec(`
		SELECT log_scanner_activity(
			$1::uuid,
			'e2e.audit.immutability',
			NULL,
			'security_test',
			NULL,
			'{"source":"e2e"}'::jsonb,
			'127.0.0.1'::inet,
			'e2e-test'
		)
	`, scannerID)
	if err != nil {
		t.Fatalf("insert scanner activity through log_scanner_activity: %v", err)
	}

	var scannerAuditID string
	if err := db.QueryRow(`
		SELECT id::text
		FROM scanner_audit_logs
		WHERE scanner_id = $1::uuid AND action = 'e2e.audit.immutability'
		ORDER BY created_at DESC
		LIMIT 1
	`, scannerID).Scan(&scannerAuditID); err != nil {
		t.Fatalf("locate scanner audit evidence: %v", err)
	}

	_, err = db.Exec(`UPDATE scanner_audit_logs SET action = action WHERE id = $1`, scannerAuditID)
	requireAppendOnlyError(t, "scanner activity audit update", err)
	_, err = db.Exec(`DELETE FROM scanner_audit_logs WHERE id = $1`, scannerAuditID)
	requireAppendOnlyError(t, "scanner activity audit delete", err)
	_, err = db.Exec(`TRUNCATE TABLE scanner_audit_logs`)
	requireAppendOnlyError(t, "scanner activity audit truncate", err)
	requireEvidenceRow(t, db, "scanner_audit_logs", scannerAuditID)

	var scannerLoginID string
	err = db.QueryRow(`
		INSERT INTO scanner_login_history (scanner_id, login_at, ip_address, user_agent, success)
		VALUES ($1::uuid, NOW(), '127.0.0.1'::inet, 'e2e-test', true)
		RETURNING id::text
	`, scannerID).Scan(&scannerLoginID)
	if err != nil {
		t.Fatalf("insert scanner login evidence: %v", err)
	}

	_, err = db.Exec(`UPDATE scanner_login_history SET success = success WHERE id = $1`, scannerLoginID)
	requireAppendOnlyError(t, "scanner login history update", err)
	_, err = db.Exec(`DELETE FROM scanner_login_history WHERE id = $1`, scannerLoginID)
	requireAppendOnlyError(t, "scanner login history delete", err)
	requireEvidenceRow(t, db, "scanner_login_history", scannerLoginID)

	var scannerSessionID string
	err = db.QueryRow(`
		INSERT INTO scanner_sessions (
			scanner_id, event_id, start_time, scans_count, valid_scans,
			invalid_scans, total_revenue, is_active
		)
		SELECT $1::uuid, id, NOW(), 0, 0, 0, 0, false
		FROM events
		ORDER BY created_at
		LIMIT 1
		RETURNING id::text
	`, scannerID).Scan(&scannerSessionID)
	if err != nil {
		t.Fatalf("insert scanner session for validation evidence: %v", err)
	}

	var validationID string
	err = db.QueryRow(`
		INSERT INTO ticket_validations (
			ticket_id, scanner_id, session_id, validation_result,
			validation_timestamp, notes, is_offline
		)
		VALUES (NULL, $1::uuid, $2::uuid, 'invalid', NOW(), 'e2e audit test', false)
		RETURNING id::text
	`, scannerID, scannerSessionID).Scan(&validationID)
	if err != nil {
		t.Fatalf("insert ticket-validation evidence: %v", err)
	}

	_, err = db.Exec(`UPDATE ticket_validations SET notes = notes WHERE id = $1`, validationID)
	requireAppendOnlyError(t, "ticket-validation ledger update", err)
	_, err = db.Exec(`DELETE FROM ticket_validations WHERE id = $1`, validationID)
	requireAppendOnlyError(t, "ticket-validation ledger delete", err)
	requireEvidenceRow(t, db, "ticket_validations", validationID)

	_, err = db.Exec(`SELECT cleanup_admin_activity_log()`)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "cleanup is disabled") {
		t.Fatalf("legacy administrator audit cleanup did not fail closed: %v", err)
	}
}
