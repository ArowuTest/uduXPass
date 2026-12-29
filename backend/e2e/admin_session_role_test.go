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
	t.Run("denied operations preserve buyer sessions", func(t *testing.T) {
		email := "buyer-" + uuid.NewString() + "@example.test"
		st, signed := req(t, "POST", "/v1/auth/register", "", map[string]string{"firstName": "Buyer", "lastName": "Test", "email": email, "password": pass})
		token, _ := signed["refresh_token"].(string)
		if st != 201 || token == "" {
			t.Fatalf("signup returned %d", st)
		}
		buyer, err := db.Users().GetByEmail(ctx, email)
		if err != nil {
			t.Fatal(err)
		}
		for _, method := range []string{"PUT", "DELETE"} {
			if st, _ := req(t, method, "/v1/admin/users/"+buyer.ID.String(), old, nil); st != 403 {
				t.Fatalf("denied mutation returned %d", st)
			}
		}
		if st, _ := req(t, "POST", "/v1/auth/refresh", "", map[string]string{"refresh_token": token}); st != 200 {
			t.Errorf("unrelated buyer refresh returned %d", st)
		}
	})
	t.Run("new staff must change temporary password", func(t *testing.T) {
		root := adminLogin(t)
		email := "staff-" + uuid.NewString() + "@example.test"
		st, _ := req(t, "POST", "/v1/admin/admin-users", root, map[string]string{"first_name": "Test", "last_name": "Analyst", "role": "analyst", "email": email, "password": pass})
		if st != 201 {
			t.Fatalf("create returned %d", st)
		}
		st, b := req(t, "POST", "/v1/admin/auth/login", "", map[string]string{"email": email, "password": pass})
		tmp, _ := dataMap(b)["access_token"].(string)
		if st != 200 || tmp == "" {
			t.Fatalf("temporary login returned %d", st)
		}
		check(tmp, "orders", 403)
		if st, _ := req(t, "POST", "/v1/admin/auth/change-password", tmp, map[string]string{"current_password": pass, "new_password": pass}); st != 400 {
			t.Fatalf("temporary password reuse returned %d", st)
		}
		check(tmp, "orders", 403)
		next := uuid.NewString() + "Az1!"
		if st, _ := req(t, "POST", "/v1/admin/auth/change-password", tmp, map[string]string{"current_password": pass, "new_password": next}); st != 200 {
			t.Fatalf("password change returned %d", st)
		}
		check(tmp, "orders", 401)
		st, b = req(t, "POST", "/v1/admin/auth/login", "", map[string]string{"email": email, "password": next})
		fresh, _ := dataMap(b)["access_token"].(string)
		if st != 200 || fresh == "" {
			t.Fatalf("fresh login returned %d", st)
		}
		check(fresh, "orders", 200)
		account, err := db.AdminUsers().GetByEmail(ctx, email)
		if err != nil {
			t.Fatal(err)
		}
		path := "/v1/admin/admin-users/" + account.ID.String()
		if st, _ := req(t, "PATCH", path+"/status", root, map[string]bool{}); st != 400 {
			t.Errorf("missing status returned %d", st)
		}
		check(fresh, "orders", 200)
		for _, active := range []bool{false, true} {
			if st, _ := req(t, "PATCH", path+"/status", root, map[string]bool{"is_active": active}); st != 200 {
				t.Fatalf("status change returned %d", st)
			}
		}
		check(fresh, "orders", 401)
		if err := db.AdminUsers().Update(ctx, account); err == nil {
			t.Fatal("stale account write accepted")
		}
		if st, _ := req(t, "POST", path+"/reset-password", root, map[string]string{"password": pass}); st != 200 {
			t.Fatalf("reset returned %d", st)
		}
		st, b = req(t, "POST", "/v1/admin/auth/login", "", map[string]string{"email": email, "password": pass})
		reset, _ := dataMap(b)["access_token"].(string)
		if st != 200 || reset == "" {
			t.Fatalf("reset login returned %d", st)
		}
		check(reset, "orders", 403)
		emptyMail := "empty-" + uuid.NewString() + "@example.test"
		st, _ = req(t, "POST", "/v1/admin/admin-users", root, map[string]any{"first_name": "Test", "last_name": "Empty", "role": "analyst", "email": emptyMail, "password": pass, "permissions": []string{}})
		if st != 201 {
			t.Fatalf("explicit empty grants create returned %d", st)
		}
		empty, err := db.AdminUsers().GetByEmail(ctx, emptyMail)
		if err != nil || !empty.PermissionsExplicit || len(empty.Permissions) != 0 {
			t.Fatal("empty grants replaced by role defaults")
		}
		st, roster := req(t, "GET", "/v1/admin/admin-users?page=1&limit=1", root, nil)
		data := dataMap(roster)
		rows, _ := data["adminUsers"].([]any)
		total, _ := data["total"].(float64)
		if st != 200 || len(rows) != 1 || total < 2 {
			t.Fatalf("invalid roster page %d total %.0f", st, total)
		}
		row := rows[0].(map[string]any)
		grants, ok := row["effective_permissions"].([]any)
		if row["email"] != emptyMail || row["permissions_explicit"] != true || !ok || len(grants) != 0 || row["password_hash"] != nil || row["two_factor_secret"] != nil {
			t.Fatal("admin roster did not preserve safe empty grants")
		}
		if st, _ := req(t, "PUT", "/v1/admin/admin-users/"+empty.ID.String(), root, map[string]string{"role": "analyst"}); st != 200 {
			t.Fatalf("same role returned %d", st)
		}
		empty, err = db.AdminUsers().GetByEmail(ctx, emptyMail)
		if err != nil || len(empty.Permissions) != 0 {
			t.Fatal("same role restored default grants")
		}
	})
	restoreAccess, restoreRefresh := login()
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
	st, profile := req(t, "GET", "/v1/admin/auth/me", support, nil)
	grants, ok := dataMap(profile)["permissions"].([]any)
	if st != 200 || !ok || len(grants) != 0 {
		t.Fatal("staff profile must preserve explicit empty permissions")
	}
	change(entities.AdminRoleEventManager)
	check(support, "orders", 401)
	events, _ := login()
	check(events, "scanner-users", 200)
	check(events, "users", 403)
	check(events, "settings", 403)
	change(entities.AdminRoleAnalyst)
	check(events, "orders", 401)
	check(restoreAccess, "orders", 401)
	if st, _ := req(t, "POST", "/v1/admin/auth/refresh", "", map[string]string{"refresh_token": restoreRefresh}); st != 401 {
		t.Errorf("restored role refresh returned %d", st)
	}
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
