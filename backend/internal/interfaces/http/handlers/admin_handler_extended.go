package handlers

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/usecases/admin"
	"github.com/uduxpass/backend/internal/usecases/events"
	"golang.org/x/crypto/bcrypt"
)

// AdminHandlerExtended handles all admin-related HTTP requests
type AdminHandlerExtended struct {
	adminAuthService *admin.AdminAuthService
	eventService     *events.EventService
	userRepo         repositories.UserRepository
	orderRepo        repositories.OrderRepository
	ticketRepo       repositories.TicketRepository
	scannerUserRepo  repositories.ScannerUserRepository
	organizerRepo    repositories.OrganizerRepository
	eventRepo        repositories.EventRepository
	adminUserRepo    repositories.AdminUserRepository
	ticketTierRepo   repositories.TicketTierRepository
	tourRepo         repositories.TourRepository
	db               *sqlx.DB
}

// NewAdminHandlerExtended creates a new extended admin handler
func NewAdminHandlerExtended(
	adminAuthService *admin.AdminAuthService,
	eventService *events.EventService,
	userRepo repositories.UserRepository,
	orderRepo repositories.OrderRepository,
	ticketRepo repositories.TicketRepository,
	scannerUserRepo repositories.ScannerUserRepository,
	organizerRepo repositories.OrganizerRepository,
	eventRepo repositories.EventRepository,
	adminUserRepo repositories.AdminUserRepository,
	ticketTierRepo repositories.TicketTierRepository,
	tourRepo repositories.TourRepository,
	db *sqlx.DB,
) *AdminHandlerExtended {
	return &AdminHandlerExtended{
		adminAuthService: adminAuthService,
		eventService:     eventService,
		userRepo:         userRepo,
		orderRepo:        orderRepo,
		ticketRepo:       ticketRepo,
		scannerUserRepo:  scannerUserRepo,
		organizerRepo:    organizerRepo,
		eventRepo:        eventRepo,
		adminUserRepo:    adminUserRepo,
		ticketTierRepo:   ticketTierRepo,
		tourRepo:         tourRepo,
		db:               db,
	}
}

// Login handles admin login requests
func (h *AdminHandlerExtended) Login(c *gin.Context) {
	var req admin.AdminLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request",
			"message": err.Error(),
		})
		return
	}

	// Add IP address and user agent
	req.IPAddress = c.ClientIP()
	req.UserAgent = c.GetHeader("User-Agent")

	response, err := h.adminAuthService.Login(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    response,
	})
}

// RefreshToken handles admin token refresh requests
func (h *AdminHandlerExtended) RefreshToken(c *gin.Context) {
	var req struct {
		RefreshToken string `json:"refresh_token" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request",
			"message": err.Error(),
		})
		return
	}
	refreshReq := &admin.RefreshTokenRequest{
		RefreshToken: req.RefreshToken,
	}
	response, err := h.adminAuthService.RefreshToken(c.Request.Context(), refreshReq)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":   "Token refresh failed",
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    response,
	})
}

// Event Management Methods

func (h *AdminHandlerExtended) GetEvents(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	// Fetch events list from the event repository (all statuses for admin)
	filter := repositories.EventFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  page,
			Limit: limit,
		},
	}
	eventList, pagination, err := h.eventRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}

	// Enrich each event with per-event stats via a single bulk query
	// Build a map of eventID -> stats using a single aggregation query
	type eventStatsRow struct {
		EventID     string  `db:"event_id"`
		TicketsSold int     `db:"tickets_sold"`
		Revenue     float64 `db:"revenue"`
	}
	bulkStatsQuery := `
		SELECT
			o.event_id::text AS event_id,
			COUNT(t.id) AS tickets_sold,
			COALESCE(SUM(CASE WHEN o.status = 'paid' THEN o.total_amount ELSE 0 END), 0) AS revenue
		FROM orders o
		LEFT JOIN order_lines ol ON ol.order_id = o.id
		LEFT JOIN tickets t ON t.order_line_id = ol.id
		WHERE o.is_active = true
		GROUP BY o.event_id`

	var statsRows []eventStatsRow
	_ = h.db.SelectContext(ctx, &statsRows, bulkStatsQuery) // ignore error — stats are optional

	statsMap := map[string]eventStatsRow{}
	for _, row := range statsRows {
		statsMap[row.EventID] = row
	}

	// Build enriched event list
	type adminEventItem struct {
		ID            interface{} `json:"id"`
		Name          string      `json:"name"`
		Slug          string      `json:"slug"`
		Description   interface{} `json:"description,omitempty"`
		EventDate     interface{} `json:"event_date"`
		VenueName     string      `json:"venue_name"`
		VenueCity     string      `json:"venue_city"`
		VenueState    interface{} `json:"venue_state,omitempty"`
		VenueCountry  interface{} `json:"venue_country,omitempty"`
		VenueCapacity interface{} `json:"venue_capacity,omitempty"`
		EventImageURL interface{} `json:"event_image_url,omitempty"`
		Status        interface{} `json:"status"`
		SaleStart     interface{} `json:"sale_start,omitempty"`
		SaleEnd       interface{} `json:"sale_end,omitempty"`
		CreatedAt     interface{} `json:"created_at"`
		UpdatedAt     interface{} `json:"updated_at"`
		TicketsSold   int         `json:"ticketsSold"`
		Revenue       float64     `json:"revenue"`
		Capacity      int         `json:"capacity"`
	}

	enrichedEvents := make([]adminEventItem, 0, len(eventList))
	for _, ev := range eventList {
		row := statsMap[ev.ID.String()]
		cap := 0
		if ev.VenueCapacity != nil {
			cap = *ev.VenueCapacity
		}
		enrichedEvents = append(enrichedEvents, adminEventItem{
			ID:            ev.ID,
			Name:          ev.Name,
			Slug:          ev.Slug,
			Description:   ev.Description,
			EventDate:     ev.EventDate,
			VenueName:     ev.VenueName,
			VenueCity:     ev.VenueCity,
			VenueState:    ev.VenueState,
			VenueCountry:  ev.VenueCountry,
			VenueCapacity: ev.VenueCapacity,
			EventImageURL: ev.EventImageURL,
			Status:        ev.Status,
			SaleStart:     ev.SaleStart,
			SaleEnd:       ev.SaleEnd,
			CreatedAt:     ev.CreatedAt,
			UpdatedAt:     ev.UpdatedAt,
			TicketsSold:   row.TicketsSold,
			Revenue:       row.Revenue,
			Capacity:      cap,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"events":     enrichedEvents,
			"pagination": pagination,
		},
	})
}

func (h *AdminHandlerExtended) CreateEvent(c *gin.Context) {
	var req events.CreateEventRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request",
			"message": err.Error(),
		})
		return
	}

	response, err := h.eventService.CreateEvent(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    response,
	})
}

func (h *AdminHandlerExtended) GetEvent(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	req := &events.GetEventDetailsRequest{
		EventID: eventID,
	}

	response, err := h.eventService.GetEventDetails(c.Request.Context(), req)
	if err != nil {
		handleError(c, err)
		return
	}

	event := response.Event
	// Merge ticket tiers into the event data for the frontend
	type EventWithTiers struct {
		*events.EventInfo
		TicketTiers interface{} `json:"ticket_tiers"`
		Stats       interface{} `json:"stats,omitempty"`
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": EventWithTiers{
			EventInfo:   event,
			TicketTiers: response.TicketTiers,
			Stats:       response.Stats,
		},
	})
}

func (h *AdminHandlerExtended) UpdateEvent(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	ctx := c.Request.Context()
	event, err := h.eventRepo.GetByID(ctx, eventID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Event not found"})
		return
	}
	var req struct {
		Name           *string `json:"name,omitempty"`
		Description    *string `json:"description,omitempty"`
		VenueName      *string `json:"venue_name,omitempty"`
		VenueAddress   *string `json:"venue_address,omitempty"`
		VenueCity      *string `json:"venue_city,omitempty"`
		VenueState     *string `json:"venue_state,omitempty"`
		VenueCountry   *string `json:"venue_country,omitempty"`
		VenueCapacity  *int    `json:"venue_capacity,omitempty"`
		EventImageURL  *string `json:"event_image_url,omitempty"`
		Status         *string `json:"status,omitempty"`
		EnableMomo     *bool   `json:"enable_momo,omitempty"`
		EnablePaystack *bool   `json:"enable_paystack,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Name != nil {
		event.Name = *req.Name
	}
	if req.Description != nil {
		event.Description = req.Description
	}
	if req.VenueName != nil {
		event.VenueName = *req.VenueName
	}
	if req.VenueAddress != nil {
		event.VenueAddress = *req.VenueAddress
	}
	if req.VenueCity != nil {
		event.VenueCity = *req.VenueCity
	}
	if req.VenueState != nil {
		event.VenueState = req.VenueState
	}
	if req.VenueCountry != nil {
		event.VenueCountry = req.VenueCountry
	}
	if req.VenueCapacity != nil {
		event.VenueCapacity = req.VenueCapacity
	}
	if req.EventImageURL != nil {
		event.EventImageURL = req.EventImageURL
	}
	if req.Status != nil {
		event.Status = entities.EventStatus(*req.Status)
	}
	if req.EnableMomo != nil {
		event.EnableMomo = *req.EnableMomo
	}
	if req.EnablePaystack != nil {
		event.EnablePaystack = *req.EnablePaystack
	}
	event.UpdatedAt = time.Now()
	if err := h.eventRepo.Update(ctx, event); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update event: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": event})
}

func (h *AdminHandlerExtended) DeleteEvent(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	ctx := c.Request.Context()

	// Verify event exists
	event, err := h.eventRepo.GetByID(ctx, eventID)
	if err != nil {
		handleError(c, err)
		return
	}

	// Guard: prevent deletion of published events that have paid orders
	// (they have issued tickets — require explicit cancellation of all orders first)
	if event.Status == "published" {
		var paidOrderCount int
		countQuery := `SELECT COUNT(*) FROM orders WHERE event_id = $1 AND status IN ('paid', 'completed')`
		if err := h.db.GetContext(ctx, &paidOrderCount, countQuery, eventID); err == nil && paidOrderCount > 0 {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"error": fmt.Sprintf("Cannot delete a published event with %d paid order(s). Cancel all orders first.", paidOrderCount),
			})
			return
		}
	}

	if err := h.eventRepo.Delete(ctx, eventID); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Event '%s' deleted successfully.", event.Name),
	})
}

func (h *AdminHandlerExtended) PublishEvent(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	req := &events.PublishEventRequest{
		EventID: eventID,
	}

	if _, err := h.eventService.PublishEvent(c.Request.Context(), req); err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Event published successfully",
	})
}

func (h *AdminHandlerExtended) GetEventAnalytics(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	ctx := c.Request.Context()
	stats, err := h.eventRepo.GetEventStats(ctx, eventID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get event analytics: " + err.Error()})
		return
	}
	scanStats, _ := h.scannerUserRepo.GetEventScanStats(ctx, eventID)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"stats":      stats,
			"scan_stats": scanStats,
		},
	})
}

// User Management Methods

func (h *AdminHandlerExtended) GetUsers(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := repositories.UserFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  page,
			Limit: limit,
		},
	}

	users, pagination, err := h.userRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"users":      users,
			"pagination": pagination,
		},
	})
}

func (h *AdminHandlerExtended) CreateUser(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) GetUser(c *gin.Context) {
	userIDStr := c.Param("id")
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}

	user, err := h.userRepo.GetByID(c.Request.Context(), userID)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    user,
	})
}

func (h *AdminHandlerExtended) UpdateUser(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) DeleteUser(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

// Order Management Methods

func (h *AdminHandlerExtended) GetOrders(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := repositories.OrderFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  page,
			Limit: limit,
		},
	}

	orders, pagination, err := h.orderRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"orders":     orders,
			"pagination": pagination,
		},
	})
}

func (h *AdminHandlerExtended) GetOrder(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}

	order, err := h.orderRepo.GetByID(c.Request.Context(), orderID)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    order,
	})
}

func (h *AdminHandlerExtended) UpdateOrder(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	var req struct {
		Status string  `json:"status"`
		Notes  *string `json:"notes,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	// Map frontend status values to backend entity statuses
	statusMap := map[string]entities.OrderStatus{
		"completed": entities.OrderStatusPaid,
		"confirmed": entities.OrderStatusPaid,
		"cancelled": entities.OrderStatusCancelled,
		"pending":   entities.OrderStatusPending,
		"paid":      entities.OrderStatusPaid,
		"refunded":  entities.OrderStatusRefunded,
	}
	backendStatus, ok := statusMap[req.Status]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid status value: " + req.Status})
		return
	}
	ctx := c.Request.Context()
	if err := h.orderRepo.UpdateStatus(ctx, orderID, backendStatus); err != nil {
		if err == entities.ErrOrderNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update order: " + err.Error()})
		return
	}
	order, _ := h.orderRepo.GetByID(ctx, orderID)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Order status updated to " + req.Status,
		"data":    order,
	})
}

func (h *AdminHandlerExtended) DeleteOrder(c *gin.Context) {
	orderIDStr := c.Param("id")
	orderID, err := uuid.Parse(orderIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid order ID"})
		return
	}
	if err := h.orderRepo.Delete(c.Request.Context(), orderID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete order: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Order deleted"})
}

// Ticket Management Methods

func (h *AdminHandlerExtended) GetTickets(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := repositories.TicketFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  page,
			Limit: limit,
		},
	}

	// Apply status filter — critical for admin reconciliation (Bug #3 fix)
	if statusStr := c.Query("status"); statusStr != "" {
		status := entities.TicketStatus(statusStr)
		filter.Status = &status
	}

	// Apply event filter
	if eventIDStr := c.Query("event_id"); eventIDStr != "" {
		if eventID, err := uuid.Parse(eventIDStr); err == nil {
			filter.EventID = &eventID
		}
	}

	// Apply user filter
	if userIDStr := c.Query("user_id"); userIDStr != "" {
		if userID, err := uuid.Parse(userIDStr); err == nil {
			filter.UserID = &userID
		}
	}

	// Apply order filter
	if orderIDStr := c.Query("order_id"); orderIDStr != "" {
		if orderID, err := uuid.Parse(orderIDStr); err == nil {
			filter.OrderID = &orderID
		}
	}

	// Apply search filter
	if search := c.Query("search"); search != "" {
		filter.Search = search
	}

	// Apply sort parameters
	if sortBy := c.Query("sort_by"); sortBy != "" {
		filter.SortBy = sortBy
	}
	if sortOrder := c.Query("sort_order"); sortOrder != "" {
		filter.SortOrder = repositories.SortOrder(sortOrder)
	}

	tickets, pagination, err := h.ticketRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"tickets":    tickets,
			"pagination": pagination,
		},
	})
}

func (h *AdminHandlerExtended) GetTicket(c *gin.Context) {
	ticketIDStr := c.Param("id")
	ticketID, err := uuid.Parse(ticketIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid ticket ID"})
		return
	}

	ticket, err := h.ticketRepo.GetByID(c.Request.Context(), ticketID)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    ticket,
	})
}

func (h *AdminHandlerExtended) UpdateTicket(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) ValidateTicket(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

// Analytics Methods

func (h *AdminHandlerExtended) GetDashboard(c *gin.Context) {
	ctx := c.Request.Context()

	// --- Total events (all statuses) ---
	_, allEventsPagination, _ := h.eventRepo.List(ctx, repositories.EventFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
	})
	totalEvents := 0
	if allEventsPagination != nil {
		totalEvents = allEventsPagination.Total
	}

	// --- Active events (published or on_sale) ---
	onSaleStatus := entities.EventStatusOnSale
	_, onSalePagination, _ := h.eventRepo.List(ctx, repositories.EventFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
		Status:     &onSaleStatus,
	})
	activeEvents := 0
	if onSalePagination != nil {
		activeEvents = onSalePagination.Total
	}
	publishedStatus := entities.EventStatusPublished
	_, publishedPagination, _ := h.eventRepo.List(ctx, repositories.EventFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
		Status:     &publishedStatus,
	})
	if publishedPagination != nil {
		activeEvents += publishedPagination.Total
	}

	// --- Total orders (all statuses) ---
	_, allOrdersPagination, _ := h.orderRepo.List(ctx, repositories.OrderFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
	})
	totalOrders := 0
	if allOrdersPagination != nil {
		totalOrders = allOrdersPagination.Total
	}

	// --- Paid orders and revenue ---
	paidStatus := entities.OrderStatusPaid
	paidOrders, paidPagination, _ := h.orderRepo.List(ctx, repositories.OrderFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1000},
		Status:     &paidStatus,
	})
	totalPaidOrders := 0
	if paidPagination != nil {
		totalPaidOrders = paidPagination.Total
	}
	totalRevenue := 0.0
	for _, o := range paidOrders {
		totalRevenue += o.TotalAmount
	}

	// --- Monthly stats (current month) ---
	now := time.Now()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	_, monthOrdersPagination, _ := h.orderRepo.List(ctx, repositories.OrderFilter{
		BaseFilter:  repositories.BaseFilter{Page: 1, Limit: 1000},
		Status:      &paidStatus,
		CreatedFrom: &monthStart,
	})
	ordersThisMonth := 0
	if monthOrdersPagination != nil {
		ordersThisMonth = monthOrdersPagination.Total
	}
	monthPaidOrders, _, _ := h.orderRepo.List(ctx, repositories.OrderFilter{
		BaseFilter:  repositories.BaseFilter{Page: 1, Limit: 1000},
		Status:      &paidStatus,
		CreatedFrom: &monthStart,
	})
	revenueThisMonth := 0.0
	for _, o := range monthPaidOrders {
		revenueThisMonth += o.TotalAmount
	}

	// --- Total tickets sold (active + redeemed) ---
	_, allTicketsPagination, _ := h.ticketRepo.List(ctx, repositories.TicketFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
	})
	totalTicketsSold := 0
	if allTicketsPagination != nil {
		totalTicketsSold = allTicketsPagination.Total
	}

	// --- Total tickets scanned (redeemed) ---
	redeemedStatus := entities.TicketStatusRedeemed
	_, redeemedPagination, _ := h.ticketRepo.List(ctx, repositories.TicketFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
		Status:     &redeemedStatus,
	})
	totalTicketsScanned := 0
	if redeemedPagination != nil {
		totalTicketsScanned = redeemedPagination.Total
	}

	// --- Top events (by tickets sold) ---
	topEventsList, _, _ := h.eventRepo.List(ctx, repositories.EventFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 10},
	})
	topEvents := make([]gin.H, 0)
	for _, ev := range topEventsList {
		// Count tickets sold for this event
		evID := ev.ID
		eventTickets, _, _ := h.ticketRepo.List(ctx, repositories.TicketFilter{
			BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1},
			EventID:    &evID,
		})
		_ = eventTickets
		// Get paid orders for this event to calculate revenue
		paidSt := entities.OrderStatusPaid
		eventOrders, _, _ := h.orderRepo.List(ctx, repositories.OrderFilter{
			BaseFilter: repositories.BaseFilter{Page: 1, Limit: 1000},
			EventID:    &evID,
			Status:     &paidSt,
		})
		eventRevenue := 0.0
		eventTicketCount := 0
		for _, ord := range eventOrders {
			eventRevenue += ord.TotalAmount
			eventTicketCount++
		}
		topEvents = append(topEvents, gin.H{
			"id":           ev.ID,
			"name":         ev.Name,
			"event_date":   ev.EventDate,
			"venue_city":   ev.VenueCity,
			"status":       ev.Status,
			"tickets_sold": eventTicketCount,
			"revenue":      eventRevenue,
		})
	}
	// Sort by tickets_sold descending and take top 5
	for i := 0; i < len(topEvents)-1; i++ {
		for j := i + 1; j < len(topEvents); j++ {
			if topEvents[j]["tickets_sold"].(int) > topEvents[i]["tickets_sold"].(int) {
				topEvents[i], topEvents[j] = topEvents[j], topEvents[i]
			}
		}
	}
	if len(topEvents) > 5 {
		topEvents = topEvents[:5]
	}

	// --- Recent orders (last 5 paid orders) ---
	recentOrdersList, _, _ := h.orderRepo.List(ctx, repositories.OrderFilter{
		BaseFilter: repositories.BaseFilter{Page: 1, Limit: 5, SortBy: "created_at", SortOrder: repositories.SortOrderDesc},
		Status:     &paidStatus,
	})
	recentOrders := make([]gin.H, 0)
	for _, o := range recentOrdersList {
		recentOrders = append(recentOrders, gin.H{
			"id":             o.ID,
			"code":           o.Code,
			"customer_email": o.CustomerEmail,
			"total_amount":   o.TotalAmount,
			"currency":       o.Currency,
			"status":         o.Status,
			"created_at":     o.CreatedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"total_events":          totalEvents,
			"active_events":         activeEvents,
			"total_orders":          totalOrders,
			"paid_orders":           totalPaidOrders,
			"total_revenue":         totalRevenue,
			"total_tickets_sold":    totalTicketsSold,
			"total_tickets_scanned": totalTicketsScanned,
			"revenue_this_month":    revenueThisMonth,
			"orders_this_month":     ordersThisMonth,
			"top_events":            topEvents,
			"recent_orders":         recentOrders,
		},
	})
}

func (h *AdminHandlerExtended) GetSalesAnalytics(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse optional date range filters
	startDateStr := c.Query("start_date")
	endDateStr := c.Query("end_date")

	startDate := time.Now().AddDate(0, -1, 0)
	endDate := time.Now()
	if startDateStr != "" {
		if t, err := time.Parse("2006-01-02", startDateStr); err == nil {
			startDate = t
		}
	}
	if endDateStr != "" {
		if t, err := time.Parse("2006-01-02", endDateStr); err == nil {
			endDate = t
		}
	}

	// Daily sales breakdown
	type SalesRow struct {
		Date         string  `db:"sale_date"`
		OrderCount   int     `db:"order_count"`
		TotalRevenue float64 `db:"total_revenue"`
	}
	var dailySales []SalesRow
	dailyQuery := `
		SELECT
			TO_CHAR(DATE(created_at), 'YYYY-MM-DD') AS sale_date,
			COUNT(*) AS order_count,
			COALESCE(SUM(total_amount), 0) AS total_revenue
		FROM orders
		WHERE status IN ('confirmed', 'completed', 'paid')
			AND created_at >= $1
			AND created_at <= $2
		GROUP BY DATE(created_at)
		ORDER BY sale_date ASC
	`
	_ = h.db.SelectContext(ctx, &dailySales, dailyQuery, startDate, endDate)
	if dailySales == nil {
		dailySales = []SalesRow{}
	}

	// Summary totals
	type SummaryRow struct {
		TotalOrders  int     `db:"total_orders"`
		TotalRevenue float64 `db:"total_revenue"`
	}
	var summary SummaryRow
	summaryQuery := `
		SELECT
			COUNT(*) AS total_orders,
			COALESCE(SUM(total_amount), 0) AS total_revenue
		FROM orders
		WHERE status IN ('confirmed', 'completed', 'paid')
			AND created_at >= $1
			AND created_at <= $2
	`
	_ = h.db.GetContext(ctx, &summary, summaryQuery, startDate, endDate)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"period": gin.H{
				"start_date": startDate.Format("2006-01-02"),
				"end_date":   endDate.Format("2006-01-02"),
			},
			"summary": gin.H{
				"total_orders":  summary.TotalOrders,
				"total_revenue": summary.TotalRevenue,
			},
			"daily_sales": dailySales,
		},
	})
}

func (h *AdminHandlerExtended) GetUserAnalytics(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse optional date range (default: last 30 days)
	startDateStr := c.Query("start_date")
	endDateStr := c.Query("end_date")
	startDate := time.Now().AddDate(0, -1, 0)
	endDate := time.Now()
	if startDateStr != "" {
		if t, err := time.Parse("2006-01-02", startDateStr); err == nil {
			startDate = t
		}
	}
	if endDateStr != "" {
		if t, err := time.Parse("2006-01-02", endDateStr); err == nil {
			endDate = t
		}
	}

	// --- Total & active user counts ---
	type UserSummary struct {
		TotalUsers  int `db:"total_users"`
		ActiveUsers int `db:"active_users"`
		NewUsers    int `db:"new_users"`
	}
	var summary UserSummary
	_ = h.db.GetContext(ctx, &summary, `
		SELECT
			COUNT(*) AS total_users,
			COUNT(*) FILTER (WHERE is_active = true) AS active_users,
			COUNT(*) FILTER (WHERE created_at >= $1 AND created_at <= $2) AS new_users
		FROM users`, startDate, endDate)

	// --- Auth provider breakdown ---
	type ProviderRow struct {
		Provider string `db:"auth_provider"`
		Count    int    `db:"count"`
	}
	var providerBreakdown []ProviderRow
	_ = h.db.SelectContext(ctx, &providerBreakdown, `
		SELECT auth_provider, COUNT(*) AS count
		FROM users
		GROUP BY auth_provider
		ORDER BY count DESC`)
	if providerBreakdown == nil {
		providerBreakdown = []ProviderRow{}
	}

	// --- Daily new user registrations over the period ---
	type DailyRow struct {
		Date  string `db:"reg_date"`
		Count int    `db:"count"`
	}
	var dailyRegistrations []DailyRow
	_ = h.db.SelectContext(ctx, &dailyRegistrations, `
		SELECT
			TO_CHAR(DATE(created_at), 'YYYY-MM-DD') AS reg_date,
			COUNT(*) AS count
		FROM users
		WHERE created_at >= $1 AND created_at <= $2
		GROUP BY DATE(created_at)
		ORDER BY reg_date ASC`, startDate, endDate)
	if dailyRegistrations == nil {
		dailyRegistrations = []DailyRow{}
	}

	// --- Verified vs unverified ---
	type VerificationRow struct {
		EmailVerified int `db:"email_verified_count"`
		PhoneVerified int `db:"phone_verified_count"`
	}
	var verification VerificationRow
	_ = h.db.GetContext(ctx, &verification, `
		SELECT
			COUNT(*) FILTER (WHERE email_verified = true) AS email_verified_count,
			COUNT(*) FILTER (WHERE phone_verified = true) AS phone_verified_count
		FROM users`)

	// --- Users with at least one paid order (buyers) ---
	var buyerCount int
	_ = h.db.GetContext(ctx, &buyerCount, `
		SELECT COUNT(DISTINCT user_id)
		FROM orders
		WHERE status IN ('paid', 'completed') AND user_id IS NOT NULL`)

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"period": gin.H{
				"start_date": startDate.Format("2006-01-02"),
				"end_date":   endDate.Format("2006-01-02"),
			},
			"summary": gin.H{
				"total_users":         summary.TotalUsers,
				"active_users":        summary.ActiveUsers,
				"new_users_in_period": summary.NewUsers,
				"email_verified":      verification.EmailVerified,
				"phone_verified":      verification.PhoneVerified,
				"buyers":              buyerCount,
			},
			"auth_provider_breakdown": providerBreakdown,
			"daily_registrations":     dailyRegistrations,
		},
	})
}

// Scanner User Management Methods

func (h *AdminHandlerExtended) GetScannerUsers(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := &repositories.ScannerUserFilter{
		BaseFilter: repositories.BaseFilter{
			Page:  page,
			Limit: limit,
		},
	}

	scannerUsers, pagination, err := h.scannerUserRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"scannerUsers": scannerUsers,
			"pagination":   pagination,
		},
	})
}

func (h *AdminHandlerExtended) CreateScannerUser(c *gin.Context) {
	var req entities.ScannerCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Set default role
	role := req.Role
	if role == "" {
		role = entities.ScannerRoleOperator
	}

	// Build permissions list
	var permStrs []string
	if len(req.Permissions) > 0 {
		permStrs = make([]string, len(req.Permissions))
		for i, p := range req.Permissions {
			permStrs[i] = string(p)
		}
	} else {
		defaults := entities.GetDefaultScannerPermissions(role)
		permStrs = make([]string, len(defaults))
		for i, p := range defaults {
			permStrs[i] = string(p)
		}
	}

	// Get admin user ID from context (set by admin auth middleware)
	var createdBy *uuid.UUID
	if adminIDVal, exists := c.Get("adminID"); exists {
		if adminIDStr, ok := adminIDVal.(string); ok {
			if adminID, err2 := uuid.Parse(adminIDStr); err2 == nil {
				createdBy = &adminID
			}
		}
	}

	scanner := &entities.ScannerUser{
		Username:     req.Username,
		PasswordHash: string(hashedPassword),
		Name:         req.Name,
		Email:        req.Email,
		Role:         role,
		Permissions:  permStrs,
		Status:       entities.ScannerStatusActive,
		CreatedBy:    createdBy,
	}

	if err := h.scannerUserRepo.Create(c.Request.Context(), scanner); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create scanner user: " + err.Error()})
		return
	}

	// Assign events if provided
	for _, eventID := range req.EventIDs {
		assignedBy := uuid.Nil
		if createdBy != nil {
			assignedBy = *createdBy
		}
		_ = h.scannerUserRepo.AssignToEvent(c.Request.Context(), scanner.ID, eventID, assignedBy)
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    scanner,
	})
}

func (h *AdminHandlerExtended) GetScannerUser(c *gin.Context) {
	scannerUserIDStr := c.Param("id")
	scannerUserID, err := uuid.Parse(scannerUserIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}

	scannerUser, err := h.scannerUserRepo.GetByID(c.Request.Context(), scannerUserID)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    scannerUser,
	})
}

func (h *AdminHandlerExtended) UpdateScannerUser(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	ctx := c.Request.Context()
	scanner, err := h.scannerUserRepo.GetByID(ctx, scannerID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Scanner user not found"})
		return
	}
	var req struct {
		Name   *string                 `json:"name,omitempty"`
		Email  *string                 `json:"email,omitempty"`
		Role   *entities.ScannerRole   `json:"role,omitempty"`
		Status *entities.ScannerStatus `json:"status,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Name != nil {
		scanner.Name = *req.Name
	}
	if req.Email != nil {
		scanner.Email = *req.Email
	}
	if req.Role != nil {
		scanner.Role = *req.Role
	}
	if req.Status != nil {
		scanner.Status = *req.Status
	}
	scanner.UpdatedAt = time.Now()
	if err := h.scannerUserRepo.Update(ctx, scanner); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update scanner user: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": scanner})
}

// GetScannerUserEvents returns all events assigned to a scanner user
func (h *AdminHandlerExtended) GetScannerUserEvents(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	events, err := h.scannerUserRepo.GetAssignedEvents(c.Request.Context(), scannerID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch assigned events: " + err.Error()})
		return
	}
	if events == nil {
		events = []*entities.ScannerAssignedEvent{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    events,
	})
}

// AssignScannerUserEvent assigns an event to a scanner user
func (h *AdminHandlerExtended) AssignScannerUserEvent(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	var req struct {
		EventID string `json:"event_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	// Get admin ID from context
	assignedBy := uuid.Nil
	if adminIDVal, exists := c.Get("admin_id"); exists {
		if adminIDStr, ok := adminIDVal.(string); ok {
			if adminID, err2 := uuid.Parse(adminIDStr); err2 == nil {
				assignedBy = adminID
			}
		}
	}
	if err := h.scannerUserRepo.AssignToEvent(c.Request.Context(), scannerID, eventID, assignedBy); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to assign event: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Event assigned successfully",
	})
}

// UnassignScannerUserEvent removes an event assignment from a scanner user
func (h *AdminHandlerExtended) UnassignScannerUserEvent(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	eventIDStr := c.Param("eventId")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	if err := h.scannerUserRepo.UnassignFromEvent(c.Request.Context(), scannerID, eventID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to unassign event: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Event unassigned successfully",
	})
}

func (h *AdminHandlerExtended) DeleteScannerUser(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	if err := h.scannerUserRepo.Delete(c.Request.Context(), scannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete scanner user: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Scanner user deleted"})
}

func (h *AdminHandlerExtended) ResetScannerUserPassword(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	var req struct {
		NewPassword string `json:"new_password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new_password is required"})
		return
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}
	ctx := c.Request.Context()
	scanner, err := h.scannerUserRepo.GetByID(ctx, scannerID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Scanner user not found"})
		return
	}
	scanner.PasswordHash = string(hashedPassword)
	scanner.UpdatedAt = time.Now()
	if err := h.scannerUserRepo.Update(ctx, scanner); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reset password: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Password reset successfully"})
}

func (h *AdminHandlerExtended) UpdateScannerUserStatus(c *gin.Context) {
	scannerIDStr := c.Param("id")
	scannerID, err := uuid.Parse(scannerIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	var req struct {
		Status entities.ScannerStatus `json:"status" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	scanner, err := h.scannerUserRepo.GetByID(ctx, scannerID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Scanner user not found"})
		return
	}
	scanner.Status = req.Status
	scanner.UpdatedAt = time.Now()
	if err := h.scannerUserRepo.Update(ctx, scanner); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update scanner status: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": scanner})
}

// Settings Methods

func (h *AdminHandlerExtended) GetSettings(c *gin.Context) {
	ctx := c.Request.Context()

	// Fetch all settings from the system_settings table
	rows, err := h.db.QueryContext(ctx, `SELECT key, value FROM system_settings ORDER BY key`)
	if err != nil {
		log.Printf("error: GetSettings query err=%v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch settings", "detail": err.Error()})
		return
	}
	defer func() { _ = rows.Close() }()

	settingsMap := map[string]interface{}{}
	for rows.Next() {
		var key string
		var rawValue []byte
		if err := rows.Scan(&key, &rawValue); err != nil {
			continue
		}
		var val interface{}
		if err := json.Unmarshal(rawValue, &val); err != nil {
			// Store as string if not valid JSON
			settingsMap[key] = string(rawValue)
		} else {
			settingsMap[key] = val
		}
	}
	if err := rows.Err(); err != nil {
		log.Printf("error: GetSettings rows err=%v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to read settings", "detail": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    settingsMap,
	})
}

func (h *AdminHandlerExtended) UpdateSettings(c *gin.Context) {
	ctx := c.Request.Context()

	var payload map[string]interface{}
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}

	for key, val := range payload {
		valBytes, err := json.Marshal(val)
		if err != nil {
			continue
		}
		_, err = h.db.ExecContext(ctx,
			`INSERT INTO system_settings (key, value, updated_at)
			 VALUES ($1, $2, NOW())
			 ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()`,
			key, valBytes,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save setting: " + key})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Settings saved successfully",
	})
}

// Export Methods — SRS FR-4.5: export sales and attendee data to CSV

// ExportOrders streams a CSV of all orders with optional event_id filtering.
// Uses a direct SQL query to avoid issues with aliased JOIN columns in orderRepo.List.
func (h *AdminHandlerExtended) ExportOrders(c *gin.Context) {
	ctx := c.Request.Context()

	query := `
		SELECT o.id, o.code, o.event_id::text, COALESCE(o.user_id::text,''),
		       COALESCE(o.customer_email,''), COALESCE(o.customer_phone,''),
		       o.total_amount, o.currency, o.status,
		       COALESCE(o.payment_method::text,''), o.created_at, o.expires_at
		FROM orders o
		WHERE o.is_active = true`
	args := []interface{}{}
	if eventID := c.Query("event_id"); eventID != "" {
		if _, err := uuid.Parse(eventID); err == nil {
			query += " AND o.event_id = $1"
			args = append(args, eventID)
		}
	}
	query += " ORDER BY o.created_at DESC LIMIT 10000"

	rows, err := h.db.QueryContext(ctx, query, args...)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch orders", "message": err.Error()})
		return
	}
	defer rows.Close()

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=orders.csv")

	w := csv.NewWriter(c.Writer)
	defer w.Flush()

	_ = w.Write([]string{
		"order_id", "order_code", "event_id", "user_id",
		"customer_email", "customer_phone", "total_amount", "currency",
		"status", "payment_method", "created_at", "expires_at",
	})

	for rows.Next() {
		var (
			id, code, evID, usrID, email, phone string
			total                               float64
			currency, status, payMethod         string
			createdAt, expiresAt                time.Time
		)
		if err := rows.Scan(&id, &code, &evID, &usrID, &email, &phone,
			&total, &currency, &status, &payMethod, &createdAt, &expiresAt); err != nil {
			continue
		}
		_ = w.Write([]string{
			id, code, evID, usrID, email, phone,
			fmt.Sprintf("%.2f", total), currency, status, payMethod,
			createdAt.Format(time.RFC3339), expiresAt.Format(time.RFC3339),
		})
	}
}

// ExportTickets streams a CSV of all tickets (attendee list) for an event.
// Query params: event_id (required)
func (h *AdminHandlerExtended) ExportTickets(c *gin.Context) {
	ctx := c.Request.Context()

	eventIDStr := c.Query("event_id")
	if eventIDStr == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "event_id query parameter required"})
		return
	}
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_id"})
		return
	}

	tickets, _, err := h.ticketRepo.GetByEvent(ctx, eventID, repositories.TicketFilter{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch tickets"})
		return
	}

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=attendees_%s.csv", eventIDStr[:8]))

	w := csv.NewWriter(c.Writer)
	defer w.Flush()

	_ = w.Write([]string{
		"ticket_id", "serial_number", "order_id", "order_line_id",
		"tier_name", "customer_email",
		"status", "redeemed_at", "created_at",
	})

	for _, t := range tickets {
		redeemedAt := ""
		if t.RedeemedAt != nil {
			redeemedAt = t.RedeemedAt.Format(time.RFC3339)
		}
		_ = w.Write([]string{
			t.ID.String(), t.SerialNumber, t.OrderID.String(), t.OrderLineID.String(),
			derefStr(t.TierName), derefStr(t.CustomerEmail),
			string(t.Status), redeemedAt, t.CreatedAt.Format(time.RFC3339),
		})
	}
}

// ExportUsers streams a CSV of all registered users.
func (h *AdminHandlerExtended) ExportUsers(c *gin.Context) {
	ctx := c.Request.Context()

	users, _, err := h.userRepo.List(ctx, repositories.UserFilter{BaseFilter: repositories.BaseFilter{Limit: 50000}})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch users"})
		return
	}

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=users.csv")

	w := csv.NewWriter(c.Writer)
	defer w.Flush()

	_ = w.Write([]string{
		"user_id", "email", "phone", "first_name", "last_name",
		"email_verified", "auth_provider", "created_at",
	})

	for _, u := range users {
		_ = w.Write([]string{
			u.ID.String(), derefStr(u.Email), derefStr(u.Phone), derefStr(u.FirstName), derefStr(u.LastName),
			fmt.Sprintf("%v", u.EmailVerified), string(u.AuthProvider), u.CreatedAt.Format(time.RFC3339),
		})
	}
}

// ExportEvents streams a CSV of all events.
func (h *AdminHandlerExtended) ExportEvents(c *gin.Context) {
	ctx := c.Request.Context()

	evList, _, err := h.eventRepo.List(ctx, repositories.EventFilter{BaseFilter: repositories.BaseFilter{Limit: 1000}})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch events"})
		return
	}

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=events.csv")

	w := csv.NewWriter(c.Writer)
	defer w.Flush()

	_ = w.Write([]string{
		"event_id", "name", "slug", "city", "venue", "event_date",
		"status", "created_at",
	})

	for _, e := range evList {
		_ = w.Write([]string{
			e.ID.String(), e.Name, e.Slug, e.VenueCity, e.VenueName,
			e.EventDate.Format(time.RFC3339), string(e.Status), e.CreatedAt.Format(time.RFC3339),
		})
	}
}

// GetAdminUsers returns a list of all admin users
func (h *AdminHandlerExtended) GetAdminUsers(c *gin.Context) {
	ctx := c.Request.Context()

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 100
	}
	offset := (page - 1) * limit

	adminUsers, err := h.adminUserRepo.List(ctx, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch admin users: " + err.Error()})
		return
	}

	// Build safe response (omit password hash)
	type AdminUserResponse struct {
		ID                 interface{} `json:"id"`
		Email              string      `json:"email"`
		FirstName          string      `json:"first_name"`
		LastName           string      `json:"last_name"`
		Role               string      `json:"role"`
		IsActive           bool        `json:"is_active"`
		TwoFactorEnabled   bool        `json:"two_factor_enabled"`
		MustChangePassword bool        `json:"must_change_password"`
		CreatedAt          interface{} `json:"created_at"`
		UpdatedAt          interface{} `json:"updated_at"`
	}

	result := make([]AdminUserResponse, 0, len(adminUsers))
	for _, u := range adminUsers {
		result = append(result, AdminUserResponse{
			ID:                 u.ID,
			Email:              u.Email,
			FirstName:          u.FirstName,
			LastName:           u.LastName,
			Role:               string(u.Role),
			IsActive:           u.IsActive,
			TwoFactorEnabled:   u.TwoFactorEnabled,
			MustChangePassword: u.MustChangePassword,
			CreatedAt:          u.CreatedAt,
			UpdatedAt:          u.UpdatedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"adminUsers": result,
			"total":      len(result),
		},
	})
}

// GetOrganizers returns a list of all organizers
func (h *AdminHandlerExtended) GetOrganizers(c *gin.Context) {
	filter := repositories.OrganizerFilter{
		Page:  1,
		Limit: 100,
	}
	organizers, _, err := h.organizerRepo.List(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch organizers"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    organizers,
	})
}

// GetProfile handles GET /admin/auth/me - returns the current admin's profile
func (h *AdminHandlerExtended) GetProfile(c *gin.Context) {
	adminIDRaw, exists := c.Get("adminID")
	if !exists {
		adminIDRaw, exists = c.Get("admin_id")
	}
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Admin authentication required"})
		return
	}

	var adminID uuid.UUID
	switch v := adminIDRaw.(type) {
	case uuid.UUID:
		adminID = v
	case string:
		var parseErr error
		adminID, parseErr = uuid.Parse(v)
		if parseErr != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Invalid admin ID"})
			return
		}
	default:
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized", "message": "Invalid admin ID type"})
		return
	}

	response, err := h.adminAuthService.GetAdmin(c.Request.Context(), adminID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get profile", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": response})
}

// Logout handles POST /admin/auth/logout - JWT is stateless, just return success
func (h *AdminHandlerExtended) Logout(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Logged out successfully"})
}

// ─── Ticket Tier Management ───────────────────────────────────────────────────

// CreateTicketTier handles POST /v1/admin/events/:id/ticket-tiers
// Adds a new ticket tier to an existing event.
func (h *AdminHandlerExtended) CreateTicketTier(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	// Verify event exists
	ctx := c.Request.Context()
	_, err = h.eventRepo.GetByID(ctx, eventID)
	if err != nil {
		if entities.IsNotFoundError(err) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Event not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch event"})
		return
	}

	var req struct {
		Name        string     `json:"name" binding:"required"`
		Description *string    `json:"description,omitempty"`
		Price       float64    `json:"price" binding:"gte=0"`
		Quota       int        `json:"quota" binding:"required,gt=0"`
		MinPurchase int        `json:"min_per_order,omitempty"`
		MaxPurchase int        `json:"max_per_order,omitempty"`
		SaleStart   *time.Time `json:"sale_start,omitempty"`
		SaleEnd     *time.Time `json:"sale_end,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": err.Error()})
		return
	}

	// Apply sensible defaults for purchase limits
	minPurchase := req.MinPurchase
	if minPurchase <= 0 {
		minPurchase = 1
	}
	maxPurchase := req.MaxPurchase
	if maxPurchase <= 0 {
		maxPurchase = 10
	}

	tier := &entities.TicketTier{
		ID:          uuid.New(),
		EventID:     eventID,
		Name:        req.Name,
		Description: req.Description,
		Price:       req.Price,
		Quota:       req.Quota,
		Sold:        0,
		MinPurchase: minPurchase,
		MaxPurchase: maxPurchase,
		SaleStart:   req.SaleStart,
		SaleEnd:     req.SaleEnd,
		IsActive:    true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}

	if err := h.ticketTierRepo.Create(ctx, tier); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create ticket tier", "message": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"message": "Ticket tier created successfully",
		"data":    tier,
	})
}

// ListTicketTiers handles GET /v1/admin/events/:id/ticket-tiers
// Returns all ticket tiers for an event (including inactive ones for admin view).
func (h *AdminHandlerExtended) ListTicketTiers(c *gin.Context) {
	eventIDStr := c.Param("id")
	eventID, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	ctx := c.Request.Context()
	tiers, err := h.ticketTierRepo.GetByEvent(ctx, eventID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch ticket tiers", "message": err.Error()})
		return
	}

	if tiers == nil {
		tiers = []*entities.TicketTier{}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    tiers,
	})
}

// UpdateTicketTier handles PATCH /v1/admin/events/:id/ticket-tiers/:tier_id
// Updates an existing ticket tier.
func (h *AdminHandlerExtended) UpdateTicketTier(c *gin.Context) {
	tierIDStr := c.Param("tier_id")
	tierID, err := uuid.Parse(tierIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid tier ID"})
		return
	}

	ctx := c.Request.Context()
	tier, err := h.ticketTierRepo.GetByID(ctx, tierID)
	if err != nil {
		if entities.IsNotFoundError(err) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Ticket tier not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch ticket tier"})
		return
	}

	var req struct {
		Name        *string    `json:"name,omitempty"`
		Description *string    `json:"description,omitempty"`
		Price       *float64   `json:"price,omitempty"`
		Quota       *int       `json:"quota,omitempty"`
		MinPurchase *int       `json:"min_per_order,omitempty"`
		MaxPurchase *int       `json:"max_per_order,omitempty"`
		SaleStart   *time.Time `json:"sale_start,omitempty"`
		SaleEnd     *time.Time `json:"sale_end,omitempty"`
		IsActive    *bool      `json:"is_active,omitempty"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": err.Error()})
		return
	}

	if req.Name != nil {
		tier.Name = *req.Name
	}
	if req.Description != nil {
		tier.Description = req.Description
	}
	if req.Price != nil {
		if err := tier.UpdatePrice(*req.Price); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.Quota != nil {
		if err := tier.SetQuota(*req.Quota); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.MinPurchase != nil && req.MaxPurchase != nil {
		if err := tier.SetPurchaseLimits(*req.MinPurchase, *req.MaxPurchase); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.SaleStart != nil && req.SaleEnd != nil {
		if err := tier.SetSalePeriod(*req.SaleStart, *req.SaleEnd); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if req.IsActive != nil {
		if *req.IsActive {
			tier.Activate()
		} else {
			tier.Deactivate()
		}
	}
	tier.UpdatedAt = time.Now()

	if err := h.ticketTierRepo.Update(ctx, tier); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update ticket tier", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Ticket tier updated successfully",
		"data":    tier,
	})
}

// DeleteTicketTier handles DELETE /v1/admin/events/:id/ticket-tiers/:tier_id
// Deactivates a ticket tier (soft delete — cannot delete tiers with sold tickets).
func (h *AdminHandlerExtended) DeleteTicketTier(c *gin.Context) {
	tierIDStr := c.Param("tier_id")
	tierID, err := uuid.Parse(tierIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid tier ID"})
		return
	}

	ctx := c.Request.Context()
	tier, err := h.ticketTierRepo.GetByID(ctx, tierID)
	if err != nil {
		if entities.IsNotFoundError(err) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Ticket tier not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch ticket tier"})
		return
	}

	// Prevent deletion of tiers with sold tickets — deactivate instead
	if tier.Sold > 0 {
		tier.Deactivate()
		if err := h.ticketTierRepo.Update(ctx, tier); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to deactivate ticket tier"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "Ticket tier deactivated (has sold tickets — cannot be permanently deleted)",
		})
		return
	}

	if err := h.ticketTierRepo.Delete(ctx, tierID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete ticket tier", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Ticket tier deleted successfully",
	})
}

// derefStr safely dereferences a *string, returning "" for nil.
func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ─── Tour CRUD Handlers ────────────────────────────────────────────────────

// createTourRequest is the payload for POST /v1/admin/tours
type createTourRequest struct {
	OrganizerID  string  `json:"organizer_id" binding:"required"`
	Name         string  `json:"name"         binding:"required"`
	Slug         string  `json:"slug"         binding:"required"`
	ArtistName   string  `json:"artist_name"  binding:"required"`
	Description  *string `json:"description"`
	TourImageURL *string `json:"tour_image_url"`
	StartDate    *string `json:"start_date"` // "2026-05-01"
	EndDate      *string `json:"end_date"`
}

// updateTourRequest is the payload for PUT /v1/admin/tours/:id
type updateTourRequest struct {
	Name         *string `json:"name"`
	Slug         *string `json:"slug"`
	ArtistName   *string `json:"artist_name"`
	Description  *string `json:"description"`
	TourImageURL *string `json:"tour_image_url"`
	StartDate    *string `json:"start_date"`
	EndDate      *string `json:"end_date"`
	IsActive     *bool   `json:"is_active"`
}

// CreateTour handles POST /v1/admin/tours
func (h *AdminHandlerExtended) CreateTour(c *gin.Context) {
	var req createTourRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": err.Error()})
		return
	}

	orgID, err := uuid.Parse(req.OrganizerID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid organizer_id"})
		return
	}

	tour := entities.NewTour(orgID, req.Name, req.Slug, req.ArtistName)
	tour.Description = req.Description
	tour.TourImageURL = req.TourImageURL

	if req.StartDate != nil && req.EndDate != nil {
		sd, err1 := time.Parse("2006-01-02", *req.StartDate)
		ed, err2 := time.Parse("2006-01-02", *req.EndDate)
		if err1 != nil || err2 != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "start_date/end_date must be YYYY-MM-DD"})
			return
		}
		if err := tour.SetDates(sd, ed); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	} else if req.StartDate != nil {
		sd, err := time.Parse("2006-01-02", *req.StartDate)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "start_date must be YYYY-MM-DD"})
			return
		}
		tour.StartDate = &sd
	}

	if err := tour.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.tourRepo.Create(c.Request.Context(), tour); err != nil {
		if err == entities.ErrConflictError {
			c.JSON(http.StatusConflict, gin.H{"error": "A tour with this slug already exists for this organizer"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create tour", "message": err.Error()})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{"tour": tour}})
}

// ListTours handles GET /v1/admin/tours
func (h *AdminHandlerExtended) ListTours(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := repositories.TourFilter{}
	filter.Page = page
	filter.Limit = limit
	filter.Search = c.Query("search")

	if orgIDStr := c.Query("organizer_id"); orgIDStr != "" {
		if id, err := uuid.Parse(orgIDStr); err == nil {
			filter.OrganizerID = &id
		}
	}

	if activeStr := c.Query("is_active"); activeStr != "" {
		active := activeStr == "true"
		filter.IsActive = &active
	}

	tours, pagination, err := h.tourRepo.List(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list tours", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"tours":      tours,
			"pagination": pagination,
		},
	})
}

// GetTour handles GET /v1/admin/tours/:id
func (h *AdminHandlerExtended) GetTour(c *gin.Context) {
	tourID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid tour ID"})
		return
	}

	tour, err := h.tourRepo.GetByID(c.Request.Context(), tourID)
	if err != nil {
		if err == entities.ErrNotFoundError {
			c.JSON(http.StatusNotFound, gin.H{"error": "Tour not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get tour", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"tour": tour}})
}

// UpdateTour handles PUT /v1/admin/tours/:id
func (h *AdminHandlerExtended) UpdateTour(c *gin.Context) {
	tourID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid tour ID"})
		return
	}

	var req updateTourRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": err.Error()})
		return
	}

	tour, err := h.tourRepo.GetByID(c.Request.Context(), tourID)
	if err != nil {
		if err == entities.ErrNotFoundError {
			c.JSON(http.StatusNotFound, gin.H{"error": "Tour not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get tour", "message": err.Error()})
		return
	}

	if req.Name != nil {
		tour.Name = *req.Name
	}
	if req.Slug != nil {
		tour.Slug = *req.Slug
	}
	if req.ArtistName != nil {
		tour.ArtistName = *req.ArtistName
	}
	if req.Description != nil {
		tour.Description = req.Description
	}
	if req.TourImageURL != nil {
		tour.TourImageURL = req.TourImageURL
	}
	if req.IsActive != nil {
		if *req.IsActive {
			tour.Activate()
		} else {
			tour.Deactivate()
		}
	}

	if req.StartDate != nil || req.EndDate != nil {
		startStr := ""
		endStr := ""
		if req.StartDate != nil {
			startStr = *req.StartDate
		}
		if req.EndDate != nil {
			endStr = *req.EndDate
		}

		if startStr != "" {
			sd, err := time.Parse("2006-01-02", startStr)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "start_date must be YYYY-MM-DD"})
				return
			}
			tour.StartDate = &sd
		}
		if endStr != "" {
			ed, err := time.Parse("2006-01-02", endStr)
			if err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "end_date must be YYYY-MM-DD"})
				return
			}
			tour.EndDate = &ed
		}
	}

	if err := tour.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.tourRepo.Update(c.Request.Context(), tour); err != nil {
		if err == entities.ErrConflictError {
			c.JSON(http.StatusConflict, gin.H{"error": "A tour with this slug already exists"})
			return
		}
		if err == entities.ErrNotFoundError {
			c.JSON(http.StatusNotFound, gin.H{"error": "Tour not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update tour", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"tour": tour}})
}

// DeleteTour handles DELETE /v1/admin/tours/:id
func (h *AdminHandlerExtended) DeleteTour(c *gin.Context) {
	tourID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid tour ID"})
		return
	}

	if err := h.tourRepo.Delete(c.Request.Context(), tourID); err != nil {
		if err == entities.ErrNotFoundError {
			c.JSON(http.StatusNotFound, gin.H{"error": "Tour not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete tour", "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Tour deleted successfully"})
}

// VerifyUserEmail handles POST /v1/admin/users/:id/verify-email
// Admin action to manually mark a user's email as verified (useful for UAT / support).
func (h *AdminHandlerExtended) VerifyUserEmail(c *gin.Context) {
	userID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid user ID"})
		return
	}
	if err := h.userRepo.VerifyEmail(c.Request.Context(), userID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify email", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Email verified successfully"})
}
