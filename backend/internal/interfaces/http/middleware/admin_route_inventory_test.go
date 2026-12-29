package middleware

import (
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// Check both directions: a protected endpoint must have a policy and a retired
// endpoint must not leave a stale entry behind. Inspect Go syntax so multiline
// registrations, comments and route parameter names are handled consistently.
func TestAdminProtectedRouteInventory(t *testing.T) {
	files, err := parser.ParseFile(token.NewFileSet(), "../server/server.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	groups := map[string]bool{"adminProtected": true}
	guarded := map[string]bool{}
	routes := map[string]bool{}
	ast.Inspect(files, func(n ast.Node) bool {
		if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == 1 && len(a.Rhs) == 1 {
			if call, ok := a.Rhs[0].(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Group" {
					if parent, ok := sel.X.(*ast.Ident); ok && groups[parent.Name] {
						if id, ok := a.Lhs[0].(*ast.Ident); ok {
							groups[id.Name] = true
						}
					}
				}
			}
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		group, ok := sel.X.(*ast.Ident)
		if !ok || !groups[group.Name] {
			return true
		}
		switch method := sel.Sel.Name; method {
		case "Use":
			for _, arg := range call.Args {
				if gate, ok := arg.(*ast.CallExpr); ok {
					if check, ok := gate.Fun.(*ast.SelectorExpr); ok && (check.Sel.Name == "RequirePermission" || check.Sel.Name == "RequireAnyPermission") {
						guarded[group.Name] = true
					}
				}
			}
		case "Group":
			if len(call.Args) != 1 || !isEmptyPrefix(call.Args[0]) {
				t.Error("review nested admin path prefix")
			}
		case "POST", "GET", "DELETE", "PATCH", "PUT":
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok {
				t.Error("review dynamic admin path")
				return true
			}
			path, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			key := method + " /v1/admin" + path
			if !guarded[group.Name] {
				t.Errorf("missing action gate on %s", key)
			}
			if len(adminActionPermissions[key]) == 0 {
				t.Errorf("missing permission for %s", key)
			}
			routes[key] = true
		default:
			t.Errorf("review admin registration %s", method)
		}
		return true
	})
	for key := range adminActionPermissions {
		if !routes[key] {
			t.Errorf("policy has no matching route: %s", key)
		}
	}
	t.Logf("%d protected actions checked", len(routes))
}

func isEmptyPrefix(expr ast.Expr) bool {
	lit, ok := expr.(*ast.BasicLit)
	return ok && lit.Value == "\"\""
}

// Exercise Gin's resolved route, not the raw URL. A broad fallback must never
// substitute for a missing action grant, including explicit empty grants.
func TestAdminGrantMatrix(t *testing.T) {
	permissions := map[entities.AdminPermission]bool{"": true}
	for _, list := range adminActionPermissions {
		for _, p := range list {
			if !entities.IsValidAdminPermission(p) {
				t.Fatalf("invalid grant %s", p)
			}
			permissions[p] = true
		}
	}
	var held entities.AdminPermissionArray
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("admin_role", entities.AdminRoleAnalyst)
		c.Set("admin_permissions", held)
		c.Next()
	})
	gate := new(AdminAuthMiddleware)
	for key := range adminActionPermissions {
		method, path, _ := strings.Cut(key, " ")
		router.Handle(method, path, gate.RequireAnyPermission(entities.PermissionOrderView), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	}
	for key, allowed := range adminActionPermissions {
		method, path, _ := strings.Cut(key, " ")
		parts := strings.Split(path, "/")
		for i, part := range parts {
			if strings.HasPrefix(part, ":") {
				parts[i] = "fixture"
			}
		}
		for p := range permissions {
			held = entities.AdminPermissionArray{}
			if p != "" {
				held = append(held, p)
			}
			want := http.StatusForbidden
			for _, grant := range allowed {
				if grant == p {
					want = http.StatusNoContent
				}
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(method, strings.Join(parts, "/"), nil))
			if rec.Code != want {
				t.Fatalf("%s with %q returned %d, expected %d", key, p, rec.Code, want)
			}
		}
	}
	t.Logf("%d action/grant combinations", len(permissions)*len(adminActionPermissions))
}
