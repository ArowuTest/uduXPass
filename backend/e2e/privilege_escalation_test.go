//go:build e2e

package e2e

import (
	"database/sql"
	"strings"
	"testing"

	_ "github.com/lib/pq"
)

func TestDatabaseRejectsGenericAdminPrivilegeUpdate(t *testing.T) {
	db, err := sql.Open("postgres", auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var userAdminColumns int
	if err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema='public' AND table_name='users' AND column_name IN ('is_admin','role','permissions')`).Scan(&userAdminColumns); err != nil {
		t.Fatal(err)
	}
	if userAdminColumns != 0 {
		t.Fatalf("buyer users table exposes %d privilege-bearing columns", userAdminColumns)
	}

	_, err = db.Exec(`UPDATE admin_users SET role='analyst' WHERE email='tunde@uduxpass.com'`)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "dedicated privileged transaction") {
		t.Fatalf("generic privilege update did not fail closed: %v", err)
	}
	var role string
	if err := db.QueryRow(`SELECT role::text FROM admin_users WHERE email='tunde@uduxpass.com'`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != "super_admin" {
		t.Fatalf("admin role changed after rejected update: %s", role)
	}
}
