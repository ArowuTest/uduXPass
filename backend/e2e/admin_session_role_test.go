//go:build e2e

package e2e

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/infrastructure/database"
	"golang.org/x/crypto/bcrypt"
)

func TestAdminSessionRoleChanges(t *testing.T) {
	for _, address := range []string{base(), auditDatabaseURL()} {
		u, e := url.Parse(address)
		if e != nil || (u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1") {
			t.Skip("requires local disposable lab")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	db, err := database.NewDatabaseManager(auditDatabaseURL())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	pass := uuid.NewString() + "Aa1!"
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	mail := "role-" + id.String() + "@example.test"
	_, err = db.GetDB().ExecContext(ctx, "INSERT INTO admin_users(id,email,password_hash,first_name,last_name,role,permissions,is_active,must_change_password) VALUES($1,$2,$3,'Lab','Staff','analyst','[]'::jsonb,true,false)", id, mail, string(hash))
	if err != nil {
		t.Fatal(err)
	}
	login := func() (string, string) {
		t.Helper()
		st, b := req(t, "POST", "/v1/admin/auth/login", "", map[string]string{"email": mail, "password": pass})
		tok, _ := dataMap(b)["access_token"].(string)
		refresh, _ := dataMap(b)["refresh_token"].(string)
		if st != 200 || tok == "" || refresh == "" {
			t.Fatalf("staff login returned %d", st)
		}
		return tok, refresh
	}
	check := func(tok, path string, want int) {
		t.Helper()
		st, _ := req(t, "GET", "/v1/admin/"+path, tok, nil)
		if st != want {
			t.Errorf("%s status %d, want %d", path, st, want)
		}
	}
	change := func(role entities.AdminRole) {
		t.Helper()
		if err := db.AdminUsers().UpdateRole(ctx, id, role); err != nil {
			t.Fatal(err)
		}
	}
	change(entities.AdminRoleAnalyst)
	old, refresh := login()
	check(old, "orders", 200)
	check(old, "users", 403)
	check(old, "scanner-users", 403)
	check(old, "settings", 403)
	change(entities.AdminRoleSupport)
	check(old, "orders", 401)
	if st, _ := req(t, "POST", "/v1/admin/auth/refresh", "", map[string]string{"refresh_token": refresh}); st != 401 {
		t.Errorf("old role refresh status %d", st)
	}
	support, _ := login()
	check(support, "orders", 200)
	check(support, "users", 200)
	check(support, "scanner-users", 403)
	if err := db.AdminUsers().UpdatePermissions(ctx, id, []entities.AdminPermission{}); err != nil {
		t.Fatal(err)
	}
	check(support, "users", 403)
	check(support, "orders", 403)
	change(entities.AdminRoleEventManager)
	check(support, "orders", 401)
	events, _ := login()
	check(events, "scanner-users", 200)
	check(events, "users", 403)
	check(events, "settings", 403)
	change(entities.AdminRoleAnalyst)
	check(events, "orders", 401)
	_, valid := login()
	st, body := req(t, "POST", "/v1/admin/auth/refresh", "", map[string]string{"refresh_token": valid})
	if st != 200 {
		t.Fatalf("unchanged role refresh returned %d", st)
	}
	rotated, _ := dataMap(body)["refresh_token"].(string)
	if rotated == "" {
		t.Fatal("missing rotated session")
	}
	if _, err = db.GetDB().ExecContext(ctx, "UPDATE admin_users SET locked_until=now()+interval '5 minutes' WHERE id=$1", id); err != nil {
		t.Fatal(err)
	}
	if st, _ := req(t, "POST", "/v1/admin/auth/refresh", "", map[string]string{"refresh_token": rotated}); st != 401 {
		t.Errorf("locked account refresh status %d", st)
	}
}
