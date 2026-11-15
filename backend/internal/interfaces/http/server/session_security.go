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

// sessionRevocationTargetFor identifies credential/account mutations that must
// invalidate every refresh session for the affected principal.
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

// SessionRevocationBeforeAccountChange revokes all refresh sessions before a
// password, role, status, or account mutation executes. This is deliberately
// fail-closed: if the session ledger is unavailable the sensitive mutation is
// refused, preventing old refresh credentials from surviving the change.
func (s *Server) SessionRevocationBeforeAccountChange() gin.HandlerFunc {
	return func(c *gin.Context) {
		target, ok := sessionRevocationTargetFor(c)
		if !ok {
			c.Next()
			return
		}
		if s.refreshSessions == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "session security unavailable"})
			return
		}
		if err := s.refreshSessions.RevokePrincipal(c.Request.Context(), target.principalType, target.principalID); err != nil {
			log.Printf("[security-session] refusing %s %s because %s session revocation failed for %s: %v",
				c.Request.Method, c.FullPath(), target.principalType, target.principalID, err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "session security unavailable"})
			return
		}
		c.Next()
	}
}

func (s *Server) revokeAllForContext(c *gin.Context, principalType, contextKey string, clearCookie func(*gin.Context)) {
	principalID, ok := contextUUID(c, contextKey)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authenticated principal missing"})
		return
	}
	if s.refreshSessions == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "session security unavailable"})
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
	scannerID, ok := contextUUID(c, "scanner_id")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authenticated principal missing"})
		return
	}
	if s.refreshSessions == nil || s.scannerHandler == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "scanner session security unavailable"})
		return
	}
	if err := s.refreshSessions.RevokePrincipal(c.Request.Context(), sessions.PrincipalScanner, scannerID); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not revoke scanner sessions"})
		return
	}
	if err := s.scannerHandler.RevokeOfflineAuthority(c.Request.Context(), scannerID); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not revoke offline scanner authority"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "all scanner sessions and offline authority revoked"})
}
