package server

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/uduxpass/backend/internal/interfaces/http/handlers"
)

func (s *Server) handleAdminPortalLogout(c *gin.Context) {
	handlers.ClearAdminRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})
}

func (s *Server) handleOrganizerPortalLogout(c *gin.Context) {
	handlers.ClearOrganizerRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})
}
