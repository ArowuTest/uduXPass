package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestOrdinaryAdminCannotCreateAnotherAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	middleware := &AdminAuthMiddleware{}
	reached := false
	router := gin.New()
	router.POST("/v1/admin/admin-users",
		func(c *gin.Context) {
			c.Set("admin_role", entities.AdminRoleAdmin)
			c.Set("admin_permissions", entities.AdminPermissionArray{entities.PermissionAdminManagement})
			c.Next()
		},
		middleware.RequirePermission(entities.PermissionAdminManagement),
		middleware.RequireRole(entities.AdminRoleSuperAdmin),
		func(c *gin.Context) { reached = true; c.Status(http.StatusCreated) },
	)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/admin/admin-users", nil))
	if response.Code != http.StatusForbidden || reached {
		t.Fatalf("ordinary admin creation gate status=%d reached=%v", response.Code, reached)
	}
}

func TestSuperAdminCanReachAdminCreationHandler(t *testing.T) {
	middleware := &AdminAuthMiddleware{}
	reached := false
	router := gin.New()
	router.POST("/v1/admin/admin-users",
		func(c *gin.Context) {
			c.Set("admin_role", entities.AdminRoleSuperAdmin)
			c.Set("admin_permissions", entities.GetRolePermissions(entities.AdminRoleSuperAdmin))
			c.Next()
		},
		middleware.RequirePermission(entities.PermissionAdminManagement),
		middleware.RequireRole(entities.AdminRoleSuperAdmin),
		func(c *gin.Context) { reached = true; c.Status(http.StatusCreated) },
	)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/admin/admin-users", nil))
	if response.Code != http.StatusCreated || !reached {
		t.Fatalf("super-admin creation gate status=%d reached=%v", response.Code, reached)
	}
}
