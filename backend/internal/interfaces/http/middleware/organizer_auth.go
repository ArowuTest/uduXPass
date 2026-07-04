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

// OrganizerAuthMiddleware authenticates organizer-portal requests. Unlike admin (which
// has a full RBAC permission matrix), organizers only ever act on their own resources —
// so this middleware's job is simply: validate the token, load the live account record
// (re-checking active/lockout status on every request, not just trusting a stale JWT
// claim), and place the organizer's tenant id in context for ownership scoping.
type OrganizerAuthMiddleware struct {
	jwtService        jwt.Service // must be constructed with audience=uduxpass:organizer
	organizerUserRepo repositories.OrganizerUserRepository
}

// NewOrganizerAuthMiddleware creates the organizer-portal auth middleware.
func NewOrganizerAuthMiddleware(jwtService jwt.Service, organizerUserRepo repositories.OrganizerUserRepository) *OrganizerAuthMiddleware {
	return &OrganizerAuthMiddleware{jwtService: jwtService, organizerUserRepo: organizerUserRepo}
}

// RequireAuth validates the bearer token and loads the organizer_user + its tenant id
// into gin context as "organizer_user_id" and "organizer_id" (both uuid.UUID).
func (m *OrganizerAuthMiddleware) RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Missing or invalid authorization header"})
			c.Abort()
			return
		}
		token := strings.TrimPrefix(authHeader, "Bearer ")

		claims, err := m.jwtService.ValidateAccessToken(token)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired token"})
			c.Abort()
			return
		}

		organizerUserID, err := uuid.Parse(claims.UserID)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Token contains an invalid subject"})
			c.Abort()
			return
		}

		ou, err := m.organizerUserRepo.GetByID(c.Request.Context(), organizerUserID)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Organizer account not found"})
			c.Abort()
			return
		}
		if ou.Status != entities.OrganizerUserStatusActive {
			c.JSON(http.StatusForbidden, gin.H{"error": "Your organizer account has been deactivated"})
			c.Abort()
			return
		}
		if ou.IsLocked() {
			c.JSON(http.StatusLocked, gin.H{"error": "Your organizer account is temporarily locked"})
			c.Abort()
			return
		}

		c.Set("organizer_user_id", ou.ID)
		c.Set("organizer_id", ou.OrganizerID)
		c.Set("organizer_must_change_password", ou.MustChangePassword)
		c.Next()
	}
}

// RequirePasswordChanged blocks access to everything except the change-password
// endpoint until a forced first-login password reset is completed — mirrors the
// admin must_change_password gate.
func (m *OrganizerAuthMiddleware) RequirePasswordChanged() gin.HandlerFunc {
	return func(c *gin.Context) {
		if must, ok := c.Get("organizer_must_change_password"); ok && must == true {
			c.JSON(http.StatusForbidden, gin.H{
				"error": "Password change required",
				"code":  "MUST_CHANGE_PASSWORD",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
