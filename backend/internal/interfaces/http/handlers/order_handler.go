package handlers

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/usecases/orders"
	"github.com/uduxpass/backend/internal/usecases/payments"
)

// OrderHandler handles order-related HTTP requests
type OrderHandler struct {
	orderService   *orders.OrderService
	paymentService *payments.PaymentService
	ticketRepo     repositories.TicketRepository
}

// NewOrderHandler creates a new order handler
func NewOrderHandler(
	orderService *orders.OrderService,
	paymentService *payments.PaymentService,
	ticketRepo repositories.TicketRepository,
) *OrderHandler {
	return &OrderHandler{
		orderService:   orderService,
		paymentService: paymentService,
		ticketRepo:     ticketRepo,
	}
}

// CreateOrder handles order creation and inventory reservation.
// POST /v1/orders
func (h *OrderHandler) CreateOrder(c *gin.Context) {
	h.CreateOrderWithAdmission(c, nil)
}

func (h *OrderHandler) CreateOrderWithAdmission(c *gin.Context, admit orders.AdmissionCheck) {
	// Get user ID from context (set by auth middleware)
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "User not authenticated",
		})
		return
	}

	var req orders.CreateOrderRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request",
			"error":   err.Error(),
		})
		return
	}

	// Set user ID from authenticated user
	userIDStr, ok := userID.(string)
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Invalid user ID format",
		})
		return
	}

	userUUID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Invalid user ID",
		})
		return
	}

	req.UserID = userUUID
	req.IdempotencyKey = c.GetHeader("Idempotency-Key")

	// Create order with inventory holds
	orderResp, err := h.orderService.CreateOrderWithAdmission(c.Request.Context(), &req, admit)
	if err != nil {
		if rule, ok := err.(*entities.BusinessRuleError); ok && rule.Rule == "PRICE_CHANGED" {
			c.JSON(http.StatusConflict, gin.H{"success": false, "code": rule.Rule, "message": rule.Message})
			return
		}
		if rule, ok := err.(*entities.BusinessRuleError); ok && rule.Rule == "QUEUE_REQUIRED" {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "code": rule.Rule, "message": rule.Message})
			return
		}
		handleError(c, err)
		return
	}
	// Success: order created. Payment is initiated explicitly through
	// POST /v1/payments/initiate so the selected provider is respected.
	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Order created successfully",
		"data": gin.H{
			"order":        orderResp.Order,
			"order_id":     orderResp.Order.ID,
			"id":           orderResp.Order.ID,
			"order_lines":  orderResp.OrderLines,
			"total_amount": orderResp.TotalAmount,
			"expires_at":   orderResp.ExpiresAt,
		},
	})
}

// GetOrder retrieves an order by ID
// GET /v1/orders/:id
func (h *OrderHandler) GetOrder(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid order ID",
		})
		return
	}

	// Get user ID from context
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "User not authenticated",
		})
		return
	}

	order, orderLines, err := h.orderService.GetOrderWithLines(c.Request.Context(), orderID)
	if err != nil {
		handleError(c, err)
		return
	}

	// Verify order belongs to user (unless admin)
	// Note: userID is stored as string in auth middleware
	userRole, _ := c.Get("user_role")
	isAdmin := userRole == "admin" || userRole == "super_admin"
	userIDStr, _ := userID.(string)
	viewerID, viewerErr := uuid.Parse(userIDStr)
	if !isAdmin && (viewerErr != nil || order.UserID == nil || *order.UserID != viewerID) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"message": "Access denied",
		})
		return
	}

	// Buyer-owned recovery data is required even when inventory has expired.
	// Do not return a false empty payment state when the database is unavailable.
	var recovery []payments.PaymentRecovery
	if order.UserID != nil && *order.UserID == viewerID {
		recovery, err = h.paymentService.UnresolvedPaymentsForBuyer(c.Request.Context(), orderID, viewerID)
		if err != nil {
			handleError(c, err)
			return
		}
	}

	tickets, err := h.ticketRepo.GetByOrder(c.Request.Context(), orderID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Could not verify ticket issuance"})
		return
	}

	type ticketItem struct {
		ID           string  `json:"id"`
		SerialNumber string  `json:"serial_number"`
		TierName     string  `json:"tier_name"`
		SeatLabel    *string `json:"seat_label,omitempty"`
		Price        float64 `json:"price"`
	}
	// A payment receipt may show the purchased quantity, but it must not
	// expose a different attendee's admission serial or ticket identifier.
	ticketItems := make([]ticketItem, 0, len(tickets))
	for _, ticket := range tickets {
		if !isAdmin && !ticket.CanBeViewedBy(viewerID, order.UserID) {
			continue
		}
		tierName := ""
		if ticket.TierName != nil {
			tierName = *ticket.TierName
		}
		price := 0.0
		if ticket.TierPrice != nil {
			price = *ticket.TierPrice
		}
		ticketItems = append(ticketItems, ticketItem{
			ID:           ticket.ID.String(),
			SerialNumber: ticket.SerialNumber,
			TierName:     tierName,
			SeatLabel:    ticket.SeatLabel,
			Price:        price,
		})
	}

	eventName := ""
	if order.EventTitle != nil {
		eventName = *order.EventTitle
	}
	eventDate := ""
	if order.EventEventDate != nil {
		eventDate = order.EventEventDate.Format("2006-01-02T15:04:05Z07:00")
	}
	eventVenue := strings.Trim(strings.Join([]string{stringValue(order.VenueName), stringValue(order.VenueCity)}, ", "), ", ")
	paymentMethod := ""
	if order.PaymentMethod != nil {
		paymentMethod = string(*order.PaymentMethod)
	}
	paidAt := ""
	if order.PaidAt != nil {
		paidAt = order.PaidAt.Format("2006-01-02T15:04:05Z07:00")
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"id":          order.ID,
			"code":        order.Code,
			"event_name":  eventName,
			"event_date":  eventDate,
			"event_venue": eventVenue,
			"doors_open":  order.DoorsOpen, "venue_country": order.VenueCountry,
			"total_amount":     order.TotalAmount,
			"tickets":          ticketItems,
			"issuance":         orders.SummarizeIssuance(order.ID, orderLines, tickets),
			"payment_method":   paymentMethod,
			"paid_at":          paidAt,
			"order":            order,
			"order_lines":      orderLines,
			"payment_recovery": recovery,
		},
	})
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// GetUserOrders retrieves orders for the authenticated user
// GET /v1/orders
func (h *OrderHandler) GetUserOrders(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "User not authenticated",
		})
		return
	}

	// Parse pagination parameters strictly; malformed or abusive values are not
	// silently converted into defaults.
	limit, limitErr := ParseBoundedIntQuery(c, "limit", 20, 1, 100)
	offset, offsetErr := ParseBoundedIntQuery(c, "offset", 0, 0, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "buyer-orders")
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if limitErr != nil || offsetErr != nil || cursorErr != nil || (keyset && offset != 0) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "limit or offset is invalid"})
		return
	}

	// Note: userID is stored as string in auth middleware
	userIDStr2, _ := userID.(string)
	userUUID2, err := uuid.Parse(userIDStr2)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Invalid user ID",
		})
		return
	}
	filter := repositories.OrderFilter{BaseFilter: repositories.BaseFilter{Page: offset/limit + 1, Limit: limit, SortOrder: repositories.SortOrderDesc, Cursor: cursor, Keyset: keyset}}
	orders, pagination, err := h.orderService.GetUserOrdersPage(c.Request.Context(), userUUID2, filter)
	if err != nil {
		handleError(c, err)
		return
	}
	if pagination.HasMore && len(orders) > 0 {
		last := orders[len(orders)-1]
		pagination.NextCursor = EncodeCursor("buyer-orders", last.CreatedAt, last.ID)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"orders":     orders,
			"pagination": pagination,
		},
	})
}

// CancelOrder handles order cancellation by the authenticated user or admin
// POST /v1/orders/:id/cancel
func (h *OrderHandler) CancelOrder(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid order ID",
		})
		return
	}

	// Get user ID and role from context
	userID, exists := c.Get("user_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "User not authenticated",
		})
		return
	}

	// Parse optional cancellation reason
	var body struct {
		Reason string `json:"reason"`
	}
	if err := BindOptionalStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid cancellation request"})
		return
	}

	// Fetch the order to verify ownership before cancelling
	order, _, err := h.orderService.GetOrderWithLines(c.Request.Context(), orderID)
	if err != nil {
		handleError(c, err)
		return
	}

	// Verify the order belongs to the requesting user (unless admin/super_admin)
	userRole, _ := c.Get("user_role")
	if userRole != "admin" && userRole != "super_admin" {
		userIDStr, _ := userID.(string)
		if order.UserID == nil || order.UserID.String() != userIDStr {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "You do not have permission to cancel this order",
			})
			return
		}
		// Only pending orders can be self-cancelled; paid orders require admin refund flow
		if order.Status != "pending" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"success": false,
				"message": fmt.Sprintf("Cannot cancel an order with status '%s'. Only pending orders can be self-cancelled.", order.Status),
			})
			return
		}
	}

	if err := h.orderService.CancelOrder(c.Request.Context(), orderID, body.Reason); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Order cancelled successfully",
		"data": gin.H{
			"order_id": orderID,
			"status":   "cancelled",
		},
	})
}
