package middleware

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/pkg/jwt"
)

// AdminAuthMiddleware handles admin authentication and authorization.
type AdminAuthMiddleware struct {
	jwtService jwt.Service
	adminRepo  repositories.AdminUserRepository
}

// NewAdminAuthMiddleware creates a new admin authentication middleware.
func NewAdminAuthMiddleware(jwtService jwt.Service, adminRepo repositories.AdminUserRepository) *AdminAuthMiddleware {
	return &AdminAuthMiddleware{
		jwtService: jwtService,
		adminRepo:  adminRepo,
	}
}

// RequireAuth requires a valid, active and unlocked admin account.
func (m *AdminAuthMiddleware) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Missing authorization header",
				"message": "Authorization header is required",
			})
			c.Abort()
			return
		}
		if !strings.HasPrefix(authHeader, "Bearer ") {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Invalid authorization header",
				"message": "Authorization header must start with 'Bearer '",
			})
			c.Abort()
			return
		}

		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Missing token",
				"message": "Bearer token is required",
			})
			c.Abort()
			return
		}

		claims, err := m.jwtService.ValidateAccessToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Invalid token",
				"message": "The provided token is invalid or expired",
			})
			c.Abort()
			return
		}

		adminID, err := uuid.Parse(claims.Subject)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Invalid token",
				"message": "Token contains invalid admin ID",
			})
			c.Abort()
			return
		}

		admin, err := m.adminRepo.GetByID(c.Request.Context(), adminID)
		if err != nil {
			if err == entities.ErrAdminUserNotFound {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error":   "Admin not found",
					"message": "The admin user associated with this token was not found",
				})
			} else {
				c.JSON(http.StatusInternalServerError, gin.H{
					"error":   "Authentication failed",
					"message": "An error occurred during authentication",
				})
			}
			c.Abort()
			return
		}
		if !admin.IsActive {
			c.JSON(http.StatusForbidden, gin.H{
				"error":   "Account deactivated",
				"message": "Your admin account has been deactivated",
			})
			c.Abort()
			return
		}
		if admin.IsLocked() {
			c.JSON(http.StatusLocked, gin.H{
				"error":   "Account locked",
				"message": "Your admin account is temporarily locked",
			})
			c.Abort()
			return
		}

		// Only fall back to role-default permissions when this row's permissions
		// have never been explicitly written by the application (legacy/seed
		// rows). Once Create/UpdateRole/UpdatePermissions has touched a row,
		// PermissionsExplicit is true and an empty array means exactly what it
		// says — e.g. an admin deliberately locked down to zero permissions —
		// so it must never be silently re-escalated back to role defaults here.
		permissions := admin.Permissions
		if len(permissions) == 0 && !admin.PermissionsExplicit {
			permissions = entities.GetRolePermissions(admin.Role)
		}
		c.Set("admin_id", admin.ID)
		c.Set("admin_email", admin.Email)
		c.Set("admin_role", admin.Role)
		c.Set("admin_permissions", permissions)
		c.Set("admin", admin)
		c.Next()
	}
}

// isSuperAdmin returns true when the authenticated admin holds the super_admin role.
func isSuperAdmin(c *gin.Context) bool {
	role, exists := c.Get("admin_role")
	if !exists {
		return false
	}
	switch value := role.(type) {
	case entities.AdminRole:
		return value == entities.AdminRoleSuperAdmin
	case string:
		return value == string(entities.AdminRoleSuperAdmin)
	default:
		return false
	}
}

func adminPermissionsFromContext(c *gin.Context) (entities.AdminPermissionArray, bool) {
	value, exists := c.Get("admin_permissions")
	if !exists {
		return nil, false
	}
	permissions, ok := value.(entities.AdminPermissionArray)
	return permissions, ok
}

// authorizeAdminAction applies the exact method+route policy when one of the
// protected /v1/admin routes is being handled. This prevents a broad route group
// such as "customer view OR customer edit" from granting DELETE access merely
// because the caller holds one permission in that group.
func authorizeAdminAction(c *gin.Context, fallback []entities.AdminPermission) bool {
	if isSuperAdmin(c) {
		return true
	}

	permissions, ok := adminPermissionsFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":   "Unauthorized",
			"message": "Admin authentication required",
		})
		c.Abort()
		return false
	}

	required := fallback
	fullPath := c.FullPath()
	if strings.HasPrefix(fullPath, "/v1/admin/") && !strings.HasPrefix(fullPath, "/v1/admin/auth/") {
		exact, known := requiredPermissionsForAdminAction(c.Request.Method, fullPath)
		if !known {
			// Fail closed. A newly added protected route must be deliberately added
			// to adminActionPermissions before it can be used by non-super-admins.
			c.JSON(http.StatusForbidden, gin.H{
				"error":   "Authorization policy missing",
				"message": "This admin action is not available for the current role",
			})
			c.Abort()
			return false
		}
		required = exact
	}

	if len(required) == 0 || !hasAnyAdminPermission(permissions, required) {
		c.JSON(http.StatusForbidden, gin.H{
			"error":   "Insufficient permissions",
			"message": "You don't have permission to perform this action",
		})
		c.Abort()
		return false
	}
	return true
}

// RequirePermission requires one specific permission, subject to the exact
// action policy above.
func (m *AdminAuthMiddleware) RequirePermission(permission entities.AdminPermission) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !authorizeAdminAction(c, []entities.AdminPermission{permission}) {
			return
		}
		c.Next()
	}
}

// RequireRole requires one exact admin role.
func (m *AdminAuthMiddleware) RequireRole(role entities.AdminRole) gin.HandlerFunc {
	return func(c *gin.Context) {
		value, exists := c.Get("admin_role")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Unauthorized",
				"message": "Admin authentication required",
			})
			c.Abort()
			return
		}

		var current entities.AdminRole
		switch typed := value.(type) {
		case entities.AdminRole:
			current = typed
		case string:
			current = entities.AdminRole(typed)
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "Role check failed",
				"message": "Unable to verify admin role",
			})
			c.Abort()
			return
		}

		if current != role {
			c.JSON(http.StatusForbidden, gin.H{
				"error":   "Insufficient role",
				"message": "You don't have the required role to perform this action",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequireAnyRole requires at least one of the supplied roles.
func (m *AdminAuthMiddleware) RequireAnyRole(roles ...entities.AdminRole) gin.HandlerFunc {
	return func(c *gin.Context) {
		value, exists := c.Get("admin_role")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Unauthorized",
				"message": "Admin authentication required",
			})
			c.Abort()
			return
		}

		var current entities.AdminRole
		switch typed := value.(type) {
		case entities.AdminRole:
			current = typed
		case string:
			current = entities.AdminRole(typed)
		default:
			c.JSON(http.StatusInternalServerError, gin.H{
				"error":   "Role check failed",
				"message": "Unable to verify admin role",
			})
			c.Abort()
			return
		}

		for _, role := range roles {
			if current == role {
				c.Next()
				return
			}
		}
		c.JSON(http.StatusForbidden, gin.H{
			"error":   "Insufficient role",
			"message": "You don't have any of the required roles to perform this action",
		})
		c.Abort()
	}
}

// RequireAnyPermission requires at least one permission. For protected admin API
// routes, the exact action policy replaces the coarse route-group permission list.
func (m *AdminAuthMiddleware) RequireAnyPermission(requiredPermissions ...entities.AdminPermission) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !authorizeAdminAction(c, requiredPermissions) {
			return
		}
		c.Next()
	}
}

// RequireSuperAdmin requires the super_admin role.
func (m *AdminAuthMiddleware) RequireSuperAdmin() gin.HandlerFunc {
	return m.RequireRole(entities.AdminRoleSuperAdmin)
}

// OptionalAuth attaches an admin identity when a valid token is supplied but does
// not reject anonymous or invalid requests.
func (m *AdminAuthMiddleware) OptionalAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			c.Next()
			return
		}
		token := strings.TrimPrefix(authHeader, "Bearer ")
		if token == "" {
			c.Next()
			return
		}

		claims, err := m.jwtService.ValidateAccessToken(token)
		if err != nil {
			c.Next()
			return
		}
		adminID, err := uuid.Parse(claims.Subject)
		if err != nil {
			c.Next()
			return
		}
		admin, err := m.adminRepo.GetByID(c.Request.Context(), adminID)
		if err != nil || !admin.IsActive || admin.IsLocked() {
			c.Next()
			return
		}

		// Only fall back to role-default permissions when this row's permissions
		// have never been explicitly written by the application (legacy/seed
		// rows). Once Create/UpdateRole/UpdatePermissions has touched a row,
		// PermissionsExplicit is true and an empty array means exactly what it
		// says — e.g. an admin deliberately locked down to zero permissions —
		// so it must never be silently re-escalated back to role defaults here.
		permissions := admin.Permissions
		if len(permissions) == 0 && !admin.PermissionsExplicit {
			permissions = entities.GetRolePermissions(admin.Role)
		}
		c.Set("admin_id", admin.ID)
		c.Set("admin_email", admin.Email)
		c.Set("admin_role", admin.Role)
		c.Set("admin_permissions", permissions)
		c.Set("admin", admin)
		c.Next()
	}
}

// ActivityLogger records enough context for an activity log service. The actual
// persistence remains owned by the audit subsystem.
func (m *AdminAuthMiddleware) ActivityLogger(action string, resourceType string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		adminID, exists := c.Get("admin_id")
		if !exists {
			return
		}
		var resourceID *uuid.UUID
		if id := c.Param("id"); id != "" {
			if parsedID, err := uuid.Parse(id); err == nil {
				resourceID = &parsedID
			}
		}
		go func() {
			_ = action
			_ = resourceType
			_ = adminID
			_ = resourceID
		}()
	}
}

// RateLimitByAdmin is retained for API compatibility. Distributed admin rate
// limiting is implemented by the shared rate-limit middleware at route level.
func (m *AdminAuthMiddleware) RateLimitByAdmin(requestsPerMinute int) gin.HandlerFunc {
	return func(c *gin.Context) {
		_ = requestsPerMinute
		c.Next()
	}
}
