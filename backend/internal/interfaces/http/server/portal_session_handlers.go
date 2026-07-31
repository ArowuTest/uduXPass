package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/uduxpass/backend/internal/interfaces/http/handlers"
)

func (s *Server) handleAdminPortalLogout(c *gin.Context) {
	if token := handlers.ReadAdminRefreshToken(c); token != "" {
		if err := s.refreshSessions.RevokeToken(c.Request.Context(), token); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not revoke session"})
			return
		}
	}
	handlers.ClearAdminRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})
}

func (s *Server) handleOrganizerPortalLogout(c *gin.Context) {
	if token := handlers.ReadOrganizerRefreshToken(c); token != "" {
		if err := s.refreshSessions.RevokeToken(c.Request.Context(), token); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "could not revoke session"})
			return
		}
	}
	handlers.ClearOrganizerRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})
}
