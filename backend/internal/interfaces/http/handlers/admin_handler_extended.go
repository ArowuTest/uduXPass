package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/usecases/admin"
	"github.com/uduxpass/backend/internal/usecases/events"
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

	// Use GetPublicEvents for now - TODO: Add admin-specific list method
	req := &events.GetPublicEventsRequest{
		Page:  page,
		Limit: limit,
	}

	response, err := h.eventService.GetPublicEvents(ctx, req)
	if err != nil {
		handleError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"events":     response.Events,
			"pagination": response.Pagination,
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
	_, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	// TODO: Implement UpdateEvent method in event service
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Update event not implemented yet"})
}

func (h *AdminHandlerExtended) DeleteEvent(c *gin.Context) {
	eventIDStr := c.Param("id")
	_, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	// TODO: Implement DeleteEvent method in event service
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Delete event not implemented yet"})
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
	_, err := uuid.Parse(eventIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}

	// TODO: Implement GetEventAnalytics method in event service
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Event analytics not implemented yet"})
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
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) DeleteOrder(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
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
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) GetUserAnalytics(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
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
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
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
	if adminIDVal, exists := c.Get("adminID"); exists {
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
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) ResetScannerUserPassword(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) UpdateScannerUserStatus(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

// Settings Methods

func (h *AdminHandlerExtended) GetSettings(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) UpdateSettings(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

// Export Methods

func (h *AdminHandlerExtended) ExportUsers(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) ExportOrders(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) ExportEvents(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
}

func (h *AdminHandlerExtended) ExportTickets(c *gin.Context) {
	c.JSON(http.StatusNotImplemented, gin.H{"error": "Not implemented yet"})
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
