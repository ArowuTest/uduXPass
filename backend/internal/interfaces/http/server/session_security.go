package server

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/uduxpass/backend/internal/interfaces/http/handlers"
	"github.com/uduxpass/backend/internal/usecases/sessions"
)

type sessionRevocationTarget struct {
	principalType string
	principalID   uuid.UUID
}

func contextUUID(c *gin.Context, key string) (uuid.UUID, bool) {
	value, ok := c.Get(key)
	if !ok {
		return uuid.Nil, false
	}
	switch typed := value.(type) {
	case uuid.UUID:
		return typed, typed != uuid.Nil
	case string:
		id, err := uuid.Parse(typed)
		return id, err == nil && id != uuid.Nil
	default:
		return uuid.Nil, false
	}
}

// sessionRevocationTargetFor identifies successful credential/account mutations
// that must invalidate every refresh session for the affected principal. The
// mutation itself remains owned by the existing handler; this middleware closes
// the otherwise easy-to-miss session invalidation boundary consistently.
func sessionRevocationTargetFor(c *gin.Context) (sessionRevocationTarget, bool) {
	switch c.FullPath() {
	case "/v1/user/password":
		id, ok := contextUUID(c, "user_id")
		return sessionRevocationTarget{principalType: sessions.PrincipalUser, principalID: id}, ok
	case "/v1/admin/auth/change-password":
		id, ok := contextUUID(c, "admin_id")
		return sessionRevocationTarget{principalType: sessions.PrincipalAdmin, principalID: id}, ok
	case "/v1/organizer/auth/change-password":
		id, ok := contextUUID(c, "organizer_user_id")
		return sessionRevocationTarget{principalType: sessions.PrincipalOrganizer, principalID: id}, ok
	case "/v1/admin/users/:id":
		if c.Request.Method != http.MethodPut && c.Request.Method != http.MethodDelete {
			return sessionRevocationTarget{}, false
		}
		id, err := uuid.Parse(c.Param("id"))
		return sessionRevocationTarget{principalType: sessions.PrincipalUser, principalID: id}, err == nil && id != uuid.Nil
	default:
		return sessionRevocationTarget{}, false
	}
}

// SessionRevocationAfterAccountChange revokes all refresh sessions after a
// successful password, role, status, or account mutation. The refresh-session
// ledger shares PostgreSQL with the account repositories, so a failure here is a
// critical security fault and is surfaced in logs and request errors.
func (s *Server) SessionRevocationAfterAccountChange() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if c.Writer.Status() < http.StatusOK || c.Writer.Status() >= http.StatusMultipleChoices {
			return
		}
		target, ok := sessionRevocationTargetFor(c)
		if !ok || s.refreshSessions == nil {
			return
		}
		if err := s.refreshSessions.RevokePrincipal(c.Request.Context(), target.principalType, target.principalID); err != nil {
			log.Printf("[security-session] CRITICAL failed to revoke %s sessions for %s after %s %s: %v",
				target.principalType, target.principalID, c.Request.Method, c.FullPath(), err)
			_ = c.Error(err)
		}
	}
}

func (s *Server) revokeAllForContext(c *gin.Context, principalType, contextKey string, clearCookie func(*gin.Context)) {
	principalID, ok := contextUUID(c, contextKey)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authenticated principal missing"})
		return
	}
	if err := s.refreshSessions.RevokePrincipal(c.Request.Context(), principalType, principalID); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not revoke sessions"})
		return
	}
	if clearCookie != nil {
		clearCookie(c)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "all sessions revoked"})
}

func (s *Server) handleUserLogoutAll(c *gin.Context) {
	s.revokeAllForContext(c, sessions.PrincipalUser, "user_id", handlers.ClearUserRefreshTokenCookie)
}

func (s *Server) handleAdminLogoutAll(c *gin.Context) {
	s.revokeAllForContext(c, sessions.PrincipalAdmin, "admin_id", handlers.ClearAdminRefreshTokenCookie)
}

func (s *Server) handleOrganizerLogoutAll(c *gin.Context) {
	s.revokeAllForContext(c, sessions.PrincipalOrganizer, "organizer_user_id", handlers.ClearOrganizerRefreshTokenCookie)
}

func (s *Server) handleScannerLogoutAll(c *gin.Context) {
	s.revokeAllForContext(c, sessions.PrincipalScanner, "scanner_id", nil)
}
