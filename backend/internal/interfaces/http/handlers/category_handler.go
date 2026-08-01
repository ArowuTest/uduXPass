package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

// CategoryHandler handles category-related HTTP requests.
// It depends only on the CategoryRepository interface — no direct DB access.
type CategoryHandler struct {
	categoryRepo repositories.CategoryRepository
}

// NewCategoryHandler creates a new CategoryHandler.
func NewCategoryHandler(categoryRepo repositories.CategoryRepository) *CategoryHandler {
	return &CategoryHandler{categoryRepo: categoryRepo}
}

// GetCategories returns all active event categories.
func (h *CategoryHandler) GetCategories(c *gin.Context) {
	categories, err := h.categoryRepo.GetActive(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Failed to fetch categories",
			"message": "The request could not be completed",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    categories,
	})
}
