package server

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// handleAdminGetRefundOperation reads the durable operational status. It does
// not initiate a provider refund or infer that the customer's bank was paid.
// The existing Admin auth, RBAC and CSRF middleware owns this route boundary.
func (s *Server) handleAdminGetRefundOperation(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid order ID"})
		return
	}
	if _, ok := s.adminActorID(c); !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin authentication required"})
		return
	}
	op, err := s.paymentService.GetRefundOperationForOrder(c.Request.Context(), id)
	if err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			c.JSON(http.StatusNotFound, gin.H{"error": "no refund operation for this Order"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "refund operation unavailable"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{
		"success":          true,
		"data":             op,
		"refund_completed": op.Status == entities.RefundOperationProcessed,
	})
}
