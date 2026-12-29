package handlers

import (
	"encoding/csv"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/domain/services"
	"github.com/uduxpass/backend/internal/usecases/admin"
	"github.com/uduxpass/backend/internal/usecases/events"
	"github.com/uduxpass/backend/internal/usecases/sessions"
	"github.com/uduxpass/backend/pkg/ttlcache"
	"golang.org/x/crypto/bcrypt"
)

// adminManagedAccountBcryptCost — OWASP 2023 recommends a bcrypt cost of at least 12.
// This mirrors the cost already configured for the buyer/admin passwordService in
// server.go; scanner and organizer accounts created here were previously hashed at
// bcrypt.DefaultCost (10), a weaker standard than the rest of the system.
const adminManagedAccountBcryptCost = 12

// AdminHandlerExtended handles all admin-related HTTP requests.
// It depends only on repository interfaces and usecase services — no direct DB access.
type AdminHandlerExtended struct {
	adminAuthService  *admin.AdminAuthService
	eventService      *events.EventService
	eventCreation     *events.CreationCoordinator
	userRepo          repositories.UserRepository
	orderRepo         repositories.OrderRepository
	ticketRepo        repositories.TicketRepository
	scannerUserRepo   repositories.ScannerUserRepository
	organizerRepo     repositories.OrganizerRepository
	organizerUserRepo repositories.OrganizerUserRepository
	eventRepo         repositories.EventRepository
	adminUserRepo     repositories.AdminUserRepository
	ticketTierRepo    repositories.TicketTierRepository
	tourRepo          repositories.TourRepository
	analyticsRepo     repositories.AnalyticsRepository
	settingsRepo      repositories.SystemSettingsRepository
	emailService      services.EmailService
	// dashboardCache holds the last assembled dashboard payload for up to 15 seconds.
	// This eliminates 3 DB round-trips on repeated admin dashboard loads.
	dashboardCache  *ttlcache.Cache
	refreshSessions *sessions.Store
}

// NewAdminHandlerExtended creates a new extended admin handler.
func NewAdminHandlerExtended(
	adminAuthService *admin.AdminAuthService,
	eventService *events.EventService,
	userRepo repositories.UserRepository,
	orderRepo repositories.OrderRepository,
	ticketRepo repositories.TicketRepository,
	scannerUserRepo repositories.ScannerUserRepository,
	organizerRepo repositories.OrganizerRepository,
	organizerUserRepo repositories.OrganizerUserRepository,
	eventRepo repositories.EventRepository,
	adminUserRepo repositories.AdminUserRepository,
	ticketTierRepo repositories.TicketTierRepository,
	tourRepo repositories.TourRepository,
	analyticsRepo repositories.AnalyticsRepository,
	settingsRepo repositories.SystemSettingsRepository,
	emailService services.EmailService,
	refreshSessions *sessions.Store,
) *AdminHandlerExtended {
	return &AdminHandlerExtended{
		adminAuthService:  adminAuthService,
		eventService:      eventService,
		userRepo:          userRepo,
		orderRepo:         orderRepo,
		ticketRepo:        ticketRepo,
		scannerUserRepo:   scannerUserRepo,
		organizerRepo:     organizerRepo,
		organizerUserRepo: organizerUserRepo,
		eventRepo:         eventRepo,
		adminUserRepo:     adminUserRepo,
		ticketTierRepo:    ticketTierRepo,
		tourRepo:          tourRepo,
		analyticsRepo:     analyticsRepo,
		settingsRepo:      settingsRepo,
		emailService:      emailService,
		dashboardCache:    ttlcache.New(15 * time.Second),
		refreshSessions:   refreshSessions,
	}
}

// Login handles admin login requests
func (h *AdminHandlerExtended) Login(c *gin.Context) {
	var req admin.AdminLoginRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request",
			"message": "internal server error",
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

	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalAdmin, response.Admin.ID, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	SetAdminRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    response,
	})
}

// RefreshToken handles admin token refresh requests. Browser clients use the
// HttpOnly admin_refresh_token cookie; non-browser integrations may send JSON.
func (h *AdminHandlerExtended) RefreshToken(c *gin.Context) {
	refreshToken := ReadAdminRefreshToken(c)
	if refreshToken == "" {
		var req struct {
			RefreshToken string `json:"refresh_token"`
		}
		if err := BindOptionalStrictJSON(c, &req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid refresh request"})
			return
		}
		refreshToken = req.RefreshToken
	}
	if refreshToken == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required"})
		return
	}

	response, err := h.adminAuthService.RefreshToken(c.Request.Context(), &admin.RefreshTokenRequest{RefreshToken: refreshToken})
	if err != nil {
		ClearAdminRefreshTokenCookie(c)
		c.JSON(http.StatusUnauthorized, gin.H{
			"error":   "Token refresh failed",
			"message": "invalid or expired refresh token",
		})
		return
	}
	if err := h.refreshSessions.Rotate(c.Request.Context(), sessions.PrincipalAdmin, response.Admin.ID, refreshToken, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		ClearAdminRefreshTokenCookie(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or reused refresh token"})
		return
	}
	SetAdminRefreshTokenCookie(c, response.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		response.RefreshToken = ""
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": response})
}

// Event Management Methods

func (h *AdminHandlerExtended) GetEvents(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 1_000, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "admin-events")
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if paginationErr != nil || cursorErr != nil || (keyset && page != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}
	if page < 1 {
		page = 1
	}
	// Cap raised to 1000 (was 100) — the admin Events page fetches the full filtered set
	// once and paginates client-side via usePagination, matching Users/Orders/Organizers.
	if limit < 1 || limit > 1000 {
		limit = 20
	}

	// Fetch events list from the event repository (all statuses for admin)
	filter := repositories.EventFilter{
		BaseFilter: repositories.BaseFilter{
			Page: page, Limit: limit, SortBy: "created_at", SortOrder: repositories.SortOrderDesc,
			Cursor: cursor, Keyset: keyset,
		},
	}
	// Server-side filters are strict so malformed UUIDs, dates or enums never
	// silently broaden a privileged result set.
	search, searchErr := ParseBoundedStringQuery(c, "search", 200)
	statusStr, statusErr := ParseEnumQuery(c, "status", 32,
		"draft", "published", "on_sale", "sold_out", "cancelled", "completed")
	organizerID, organizerIDErr := ParseOptionalUUIDQuery(c, "organizer_id")
	createdByRole, createdByRoleErr := ParseEnumQuery(c, "created_by_role", 16, "admin", "organizer")
	view, viewErr := ParseEnumQuery(c, "view", 32, "all", "live", "draft", "organizer_drafts", "past")
	submitted, submittedErr := ParseOptionalBoolQuery(c, "submitted_for_review")
	dateFrom, dateFromErr := ParseOptionalDateQuery(c, "event_date_from")
	dateTo, dateToErr := ParseOptionalDateQuery(c, "event_date_to")
	if searchErr != nil || statusErr != nil || organizerIDErr != nil || createdByRoleErr != nil || viewErr != nil ||
		submittedErr != nil || dateFromErr != nil || dateToErr != nil ||
		(dateFrom != nil && dateTo != nil && dateFrom.After(*dateTo)) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event filters"})
		return
	}
	filter.Search = search
	if statusStr != "" {
		status := entities.EventStatus(statusStr)
		filter.Status = &status
	}
	filter.OrganizerID = organizerID
	filter.CreatedByRole = createdByRole
	filter.SubmittedForReview = submitted
	filter.EventDateFrom = dateFrom
	filter.EventDateTo = dateTo
	switch view {
	case "live":
		filter.Statuses = []entities.EventStatus{entities.EventStatusPublished, entities.EventStatusOnSale}
	case "draft":
		status := entities.EventStatusDraft
		filter.Status = &status
	case "organizer_drafts":
		status := entities.EventStatusDraft
		filter.Status = &status
		filter.CreatedByRole = "organizer"
		submitted := true
		filter.SubmittedForReview = &submitted
	case "past":
		now := time.Now().UTC()
		filter.EffectiveEndBefore = &now
	}
	eventList, pagination, err := h.eventRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}
	if pagination.HasMore && len(eventList) > 0 {
		last := eventList[len(eventList)-1]
		pagination.NextCursor = EncodeCursor("admin-events", last.CreatedAt, last.ID)
	}
	// Enrich each event with per-event stats via a single bulk query through the analytics repository.
	statsRows, _ := h.analyticsRepo.GetBulkEventStats(ctx) // ignore error — stats are optional
	statsMap := map[string]repositories.EventStatsRow{}
	for _, row := range statsRows {
		statsMap[row.EventID] = row
	}

	// Build enriched event list
	type adminEventItem struct {
		ID                   interface{} `json:"id"`
		OrganizerID          interface{} `json:"organizer_id,omitempty"`
		Name                 string      `json:"name"`
		Slug                 string      `json:"slug"`
		Description          interface{} `json:"description,omitempty"`
		EventDate            interface{} `json:"event_date"`
		EventEndDate         interface{} `json:"event_end_date,omitempty"`
		VenueName            string      `json:"venue_name"`
		VenueCity            string      `json:"venue_city"`
		VenueState           interface{} `json:"venue_state,omitempty"`
		VenueCountry         interface{} `json:"venue_country,omitempty"`
		VenueCapacity        interface{} `json:"venue_capacity,omitempty"`
		EventImageURL        interface{} `json:"event_image_url,omitempty"`
		Status               interface{} `json:"status"`
		CreatedByRole        string      `json:"created_by_role"`
		SubmittedForReviewAt interface{} `json:"submitted_for_review_at,omitempty"`
		SaleStart            interface{} `json:"sale_start,omitempty"`
		SaleEnd              interface{} `json:"sale_end,omitempty"`
		CreatedAt            interface{} `json:"created_at"`
		UpdatedAt            interface{} `json:"updated_at"`
		TicketsSold          int         `json:"ticketsSold"`
		Revenue              float64     `json:"revenue"`
		Capacity             int         `json:"capacity"`
	}

	enrichedEvents := make([]adminEventItem, 0, len(eventList))
	for _, ev := range eventList {
		row := statsMap[ev.ID.String()]
		cap := 0
		if ev.VenueCapacity != nil {
			cap = *ev.VenueCapacity
		}
		enrichedEvents = append(enrichedEvents, adminEventItem{
			ID:                   ev.ID,
			OrganizerID:          ev.OrganizerID,
			Name:                 ev.Name,
			Slug:                 ev.Slug,
			Description:          ev.Description,
			EventDate:            ev.EventDate,
			EventEndDate:         ev.EventEndDate,
			VenueName:            ev.VenueName,
			VenueCity:            ev.VenueCity,
			VenueState:           ev.VenueState,
			VenueCountry:         ev.VenueCountry,
			VenueCapacity:        ev.VenueCapacity,
			EventImageURL:        ev.EventImageURL,
			Status:               ev.Status,
			CreatedByRole:        ev.CreatedByRole,
			SubmittedForReviewAt: ev.SubmittedForReviewAt,
			SaleStart:            ev.SaleStart,
			SaleEnd:              ev.SaleEnd,
			CreatedAt:            ev.CreatedAt,
			UpdatedAt:            ev.UpdatedAt,
			TicketsSold:          row.TicketsSold,
			Revenue:              row.Revenue,
			Capacity:             cap,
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

// SetCreationCoordinator wires durable assigned-seat operation custody
// without introducing a second Event service or changing legacy constructors.
func (h *AdminHandlerExtended) SetCreationCoordinator(c *events.CreationCoordinator) {
	h.eventCreation = c
}

func (h *AdminHandlerExtended) CreateEvent(c *gin.Context) {
	var req events.CreateEventRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Invalid request",
			"message": "internal server error",
		})
		return
	}

	if events.HasAssignedSeats(&req) {
		if h.eventCreation == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "durable assigned-seat creation is unavailable"})
			return
		}
		var adminID uuid.UUID
		switch value, _ := c.Get("admin_id"); v := value.(type) {
		case uuid.UUID:
			adminID = v
		case string:
			adminID, _ = uuid.Parse(v)
		}
		if adminID == uuid.Nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "current Admin principal required"})
			return
		}
		op, created, err := h.eventCreation.QueueAssigned(c.Request.Context(), adminID,
			strings.TrimSpace(c.GetHeader("Idempotency-Key")), &req)
		if err != nil {
			var validation *entities.ValidationError
			var business *entities.BusinessRuleError
			switch {
			case errors.As(err, &validation):
				c.JSON(http.StatusBadRequest, gin.H{"error": validation.Message})
			case errors.As(err, &business):
				status := http.StatusConflict
				if business.Rule == "creation_queue_full" {
					status = http.StatusServiceUnavailable
				}
				c.JSON(status, gin.H{"error": business.Rule, "message": business.Message})
			case errors.Is(err, entities.ErrConflictError):
				c.JSON(http.StatusConflict, gin.H{"error": "idempotency_key_payload_conflict"})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "could not enqueue durable Event creation"})
			}
			return
		}
		statusPath := "/v1/admin/events/creation-operations/" + op.ID.String()
		c.Header("Location", statusPath)
		c.Header("Retry-After", "3")
		c.Header("Cache-Control", "private, no-store")
		c.JSON(http.StatusAccepted, gin.H{"success": true, "data": gin.H{
			"operation": op, "status_url": statusPath, "idempotent_replay": !created,
		}})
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

// GetEventCreationStatus returns only the authenticated requesting Admin's
// persisted status; it never trusts a caller-supplied Event/actor ID.
func (h *AdminHandlerExtended) GetEventCreationStatus(c *gin.Context) {
	if h.eventCreation == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Event creation status unavailable"})
		return
	}
	id, err := uuid.Parse(c.Param("operationId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid creation operation"})
		return
	}
	var adminID uuid.UUID
	switch raw, _ := c.Get("admin_id"); v := raw.(type) {
	case uuid.UUID:
		adminID = v
	case string:
		adminID, _ = uuid.Parse(v)
	}
	if adminID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "current Admin required"})
		return
	}
	op, err := h.eventCreation.GetForActor(c.Request.Context(), id, adminID)
	if err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			c.JSON(http.StatusNotFound, gin.H{"error": "creation operation not found"})
			return
		}
		var business *entities.BusinessRuleError
		if errors.As(err, &business) {
			c.JSON(http.StatusForbidden, gin.H{"error": business.Rule})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "creation status unavailable"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": op})
}

// GetEventCreationStatusByKey recovers the same durable Event operation
// when an HTTP202 response was lost before the client learned its UUID.
func (h *AdminHandlerExtended) GetEventCreationStatusByKey(c *gin.Context) {
	if h.eventCreation == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Event creation unavailable"})
		return
	}
	var actor uuid.UUID
	switch raw, _ := c.Get("admin_id"); v := raw.(type) {
	case uuid.UUID:
		actor = v
	case string:
		actor, _ = uuid.Parse(v)
	}
	if actor == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin required"})
		return
	}
	op, err := h.eventCreation.GetByActorKey(c.Request.Context(), actor, c.Param("key"))
	if err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			c.JSON(http.StatusNotFound, gin.H{"error": "no operation for this Admin and key"})
			return
		}
		var v *entities.ValidationError
		if errors.As(err, &v) {
			c.JSON(http.StatusBadRequest, gin.H{"error": v.Message})
			return
		}
		var b *entities.BusinessRuleError
		if errors.As(err, &b) {
			c.JSON(http.StatusForbidden, gin.H{"error": b.Rule})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "creation recovery unavailable"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": op})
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
		Name                *string    `json:"name,omitempty"`
		Description         *string    `json:"description,omitempty"`
		VenueName           *string    `json:"venue_name,omitempty"`
		VenueAddress        *string    `json:"venue_address,omitempty"`
		VenueCity           *string    `json:"venue_city,omitempty"`
		VenueState          *string    `json:"venue_state,omitempty"`
		VenueCountry        *string    `json:"venue_country,omitempty"`
		VenueCapacity       *int       `json:"venue_capacity,omitempty"`
		EventImageURL       *string    `json:"event_image_url,omitempty"`
		PromoVideoURL       *string    `json:"promo_video_url,omitempty"`
		CategoryID          *string    `json:"category_id,omitempty"`
		Status              *string    `json:"status,omitempty"`
		EnableMomo          *bool      `json:"enable_momo,omitempty"`
		EnablePaystack      *bool      `json:"enable_paystack,omitempty"`
		HasLivestream       *bool      `json:"has_livestream,omitempty"`
		LivestreamURL       *string    `json:"livestream_url,omitempty"`
		MoMoDiscountEnabled *bool      `json:"momo_discount_enabled,omitempty"`
		MoMoDiscountPercent *float64   `json:"momo_discount_percent,omitempty"`
		EventDate           *time.Time `json:"event_date,omitempty"`
		EventEndDate        *time.Time `json:"event_end_date,omitempty"`
		DoorsOpen           *time.Time `json:"doors_open,omitempty"`
		SaleStart           *time.Time `json:"sale_start,omitempty"`
		SaleEnd             *time.Time `json:"sale_end,omitempty"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	// Generic Event-edit authorization never implies event_publish. Deny
	// every status transition even when the caller submitted a valid enum;
	// dedicated lifecycle endpoints enforce current source and permission.
	if err := validateGenericEventStatusMutation(event.Status, req.Status); err != nil {
		c.JSON(http.StatusConflict, gin.H{
			"error":   "event_lifecycle_permission",
			"message": err.Error(),
		})
		return
	}
	if req.EventDate != nil {
		event.EventDate = *req.EventDate
	}
	if req.EventEndDate != nil {
		event.EventEndDate = req.EventEndDate
	}
	if req.DoorsOpen != nil {
		event.DoorsOpen = req.DoorsOpen
	}
	if req.SaleStart != nil {
		event.SaleStart = req.SaleStart
	}
	if req.SaleEnd != nil {
		event.SaleEnd = req.SaleEnd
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
	if req.PromoVideoURL != nil {
		event.PromoVideoURL = req.PromoVideoURL
	}
	if req.CategoryID != nil {
		if cid, err := uuid.Parse(*req.CategoryID); err == nil {
			event.CategoryID = &cid
		}
	}
	// Event status is intentionally NOT modified here. The dedicated
	// atomic publication workflow is the sole public-status authority.
	if req.EnableMomo != nil {
		event.EnableMomo = *req.EnableMomo
	}
	if req.EnablePaystack != nil {
		event.EnablePaystack = *req.EnablePaystack
	}
	if req.HasLivestream != nil {
		event.HasLivestream = *req.HasLivestream
	}
	if req.LivestreamURL != nil {
		event.LivestreamURL = req.LivestreamURL
	}
	if req.MoMoDiscountEnabled != nil {
		event.MoMoDiscountEnabled = *req.MoMoDiscountEnabled
	}
	if req.MoMoDiscountPercent != nil {
		event.MoMoDiscountPercent = *req.MoMoDiscountPercent
	}
	event.UpdatedAt = time.Now()
	if err := h.eventRepo.Update(ctx, event); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update event"})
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
		paidOrderCount, err := h.analyticsRepo.GetPaidOrderCountForEvent(ctx, eventID)
		if err == nil && paidOrderCount > 0 {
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

// StartEventSale requires the dedicated event_publish permission on its
// route. Re-opening a sold-out Event is not an implicit consequence of
// generic ticket-tier editing; it must re-check current venue inventory.
func (h *AdminHandlerExtended) StartEventSale(c *gin.Context) {
	eventID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid event ID"})
		return
	}
	result, err := h.eventService.StartSale(c.Request.Context(), &events.StartSaleRequest{EventID: eventID})
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": result})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to get event analytics"})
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
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 1_000, 10_000)
	if paginationErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}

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
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 1_000, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "admin-orders")
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if paginationErr != nil || cursorErr != nil || (keyset && page != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := repositories.OrderFilter{
		BaseFilter: repositories.BaseFilter{
			Page: page, Limit: limit, SortOrder: repositories.SortOrderDesc,
			Cursor: cursor, Keyset: keyset,
		},
	}
	filter.Search = strings.TrimSpace(c.Query("search"))
	if len(filter.Search) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "search is too long"})
		return
	}
	if rawStatus := strings.TrimSpace(c.Query("status")); rawStatus != "" {
		allowed := map[entities.OrderStatus]bool{
			entities.OrderStatusPending: true, entities.OrderStatusConfirmed: true,
			entities.OrderStatusPaid:    true,
			entities.OrderStatusExpired: true, entities.OrderStatusCancelled: true,
			entities.OrderStatusRefunded: true,
		}
		status := entities.OrderStatus(rawStatus)
		if !allowed[status] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "status is invalid"})
			return
		}
		filter.Status = &status
	}

	orders, pagination, err := h.orderRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}
	if pagination.HasMore && len(orders) > 0 {
		last := orders[len(orders)-1]
		pagination.NextCursor = EncodeCursor("admin-orders", last.CreatedAt, last.ID)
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	// Financial / fulfilment transitions have money and inventory side effects
	// (provider refund, ticket void/mint, capacity return) that this generic
	// status writer does NOT perform. Allowing them here is a bypass around the
	// super-admin-gated confirm-payment / refund / cancel flows: e.g. a support
	// admin could flip an order to "refunded" while its tickets stay valid and no
	// money is returned, or to "paid" with no tickets minted. Reject them and
	// direct the caller to the dedicated action. Only the benign "pending" status
	// (no side effects) may be set through this endpoint.
	switch req.Status {
	case "paid", "completed", "confirmed":
		c.JSON(http.StatusConflict, gin.H{"error": "Use the Confirm Payment action to mark an order paid (it mints tickets and claims inventory)."})
		return
	case "refunded":
		c.JSON(http.StatusConflict, gin.H{"error": "Use the Refund action to refund an order (it moves money, voids tickets and returns inventory)."})
		return
	case "cancelled":
		c.JSON(http.StatusConflict, gin.H{"error": "Use the Cancel action to cancel an order (it releases held inventory)."})
		return
	}
	// Map remaining (side-effect-free) status values.
	statusMap := map[string]entities.OrderStatus{
		"pending": entities.OrderStatusPending,
	}
	backendStatus, ok := statusMap[req.Status]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid or non-editable status value: " + req.Status})
		return
	}
	ctx := c.Request.Context()
	if err := h.orderRepo.UpdateStatus(ctx, orderID, backendStatus); err != nil {
		if err == entities.ErrOrderNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update order"})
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
	ctx := c.Request.Context()
	// Guard: a paid/refunded order (money changed hands, tickets were issued) must
	// not be deletable — soft-deleting it would hide it from every admin view while
	// its tickets stay valid and no refund is recorded, an audit/integrity hole.
	// Cancel or refund it instead; only unpaid (pending/expired/cancelled) orders
	// may be removed.
	existing, getErr := h.orderRepo.GetByID(ctx, orderID)
	if getErr != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Order not found"})
		return
	}
	switch existing.Status {
	case entities.OrderStatusPaid, entities.OrderStatusRefunded, entities.OrderStatusConfirmed:
		c.JSON(http.StatusConflict, gin.H{"error": "A paid or refunded order cannot be deleted. Refund or cancel it instead."})
		return
	}
	if err := h.orderRepo.Delete(ctx, orderID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete order"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Order deleted"})
}

// Ticket Management Methods

func (h *AdminHandlerExtended) GetTickets(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 1_000, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "admin-tickets")
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if paginationErr != nil || cursorErr != nil || (keyset && page != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}

	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	filter := repositories.TicketFilter{
		BaseFilter: repositories.BaseFilter{
			Page: page, Limit: limit, Cursor: cursor,
			Keyset: keyset,
		},
	}

	statusStr, statusErr := ParseEnumQuery(c, "status", 16, "active", "redeemed", "voided")
	eventID, eventIDErr := ParseOptionalUUIDQuery(c, "event_id")
	tierID, tierIDErr := ParseOptionalUUIDQuery(c, "ticket_tier_id")
	userID, userIDErr := ParseOptionalUUIDQuery(c, "user_id")
	orderID, orderIDErr := ParseOptionalUUIDQuery(c, "order_id")
	search, searchErr := ParseBoundedStringQuery(c, "search", 200)
	sortBy, sortByErr := ParseEnumQuery(c, "sort_by", 32,
		"created_at", "updated_at", "serial_number", "status", "event_date", "event_name", "tier_name")
	sortOrder, sortOrderErr := ParseEnumQuery(c, "sort_order", 4, "asc", "desc")
	if statusErr != nil || eventIDErr != nil || tierIDErr != nil || userIDErr != nil ||
		orderIDErr != nil || searchErr != nil || sortByErr != nil || sortOrderErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid ticket filters"})
		return
	}
	if statusStr != "" {
		status := entities.TicketStatus(statusStr)
		filter.Status = &status
	}
	filter.EventID = eventID
	filter.TicketTierID = tierID
	filter.UserID = userID
	filter.OrderID = orderID
	filter.Search = search
	filter.SortBy = sortBy
	if sortOrder != "" {
		filter.SortOrder = repositories.SortOrder(sortOrder)
	}
	if keyset && ((sortBy != "" && sortBy != "created_at") || (sortOrder != "" && sortOrder != "desc")) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cursor pagination requires created_at descending order"})
		return
	}
	if keyset {
		filter.SortBy = "created_at"
		filter.SortOrder = repositories.SortOrderDesc
	}

	tickets, pagination, err := h.ticketRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}
	if pagination.HasMore && len(tickets) > 0 {
		last := tickets[len(tickets)-1]
		pagination.NextCursor = EncodeCursor("admin-tickets", last.CreatedAt, last.ID)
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

	const cacheKey = "admin:dashboard"

	// Serve from cache if available (TTL = 15 seconds).
	// The cache is invalidated on any write that changes dashboard metrics
	// (e.g., new event, new order). For now we rely on TTL expiry; explicit
	// invalidation can be added later if near-real-time accuracy is required.
	if cached, ok := h.dashboardCache.Get(cacheKey); ok {
		c.JSON(http.StatusOK, cached)
		return
	}

	// Cache miss — fetch all dashboard metrics in 3 DB round-trips.
	stats, err := h.analyticsRepo.GetDashboardStats(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch dashboard stats"})
		return
	}
	topEvents, err := h.analyticsRepo.GetTopEvents(ctx, 5)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch top events"})
		return
	}
	recentOrders, err := h.analyticsRepo.GetRecentOrders(ctx, 5)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch recent orders"})
		return
	}

	payload := gin.H{
		"success": true,
		"data": gin.H{
			"total_events":          stats.TotalEvents,
			"active_events":         stats.ActiveEvents,
			"total_orders":          stats.TotalOrders,
			"paid_orders":           stats.PaidOrders,
			"total_revenue":         stats.TotalRevenue,
			"total_tickets_sold":    stats.TotalTicketsSold,
			"total_tickets_scanned": stats.TotalTicketsScanned,
			"revenue_this_month":    stats.RevenueThisMonth,
			"orders_this_month":     stats.OrdersThisMonth,
			"top_events":            topEvents,
			"recent_orders":         recentOrders,
		},
	}
	h.dashboardCache.Set(cacheKey, payload)
	c.JSON(http.StatusOK, payload)
}

func (h *AdminHandlerExtended) GetSalesAnalytics(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse optional date range filters
	startDate, endDate, dateErr := ParseDateRangeQuery(c, "start_date", "end_date",
		time.Now().AddDate(0, -1, 0), time.Now())
	if dateErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid analytics date range"})
		return
	}

	salesResult, err := h.analyticsRepo.GetSalesAnalytics(ctx, startDate, endDate)
	if err != nil {
		log.Printf("error: GetSalesAnalytics err=%v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch sales analytics"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"period": gin.H{
				"start_date": startDate.Format("2006-01-02"),
				"end_date":   endDate.Format("2006-01-02"),
			},
			"summary": gin.H{
				"total_orders":  salesResult.Summary.TotalOrders,
				"total_revenue": salesResult.Summary.TotalRevenue,
			},
			"daily_sales": salesResult.DailySales,
		},
	})
}

func (h *AdminHandlerExtended) GetUserAnalytics(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse optional date range (default: last 30 days)
	startDate, endDate, dateErr := ParseDateRangeQuery(c, "start_date", "end_date",
		time.Now().AddDate(0, -1, 0), time.Now())
	if dateErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid analytics date range"})
		return
	}

	userResult, err := h.analyticsRepo.GetUserAnalytics(ctx, startDate, endDate)
	if err != nil {
		log.Printf("error: GetUserAnalytics err=%v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch user analytics"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"period": gin.H{
				"start_date": startDate.Format("2006-01-02"),
				"end_date":   endDate.Format("2006-01-02"),
			},
			"summary": gin.H{
				"total_users":         userResult.Summary.TotalUsers,
				"active_users":        userResult.Summary.ActiveUsers,
				"new_users_in_period": userResult.Summary.NewUsers,
				"email_verified":      userResult.Summary.EmailVerified,
				"phone_verified":      userResult.Summary.PhoneVerified,
				"buyers":              userResult.Summary.BuyerCount,
			},
			"auth_provider_breakdown": userResult.ProviderBreakdown,
			"daily_registrations":     userResult.DailyRegistrations,
		},
	})
}

// Scanner User Management Methods

func (h *AdminHandlerExtended) GetScannerUsers(c *gin.Context) {
	ctx := c.Request.Context()

	// Parse pagination parameters
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 1_000, 10_000)
	if paginationErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}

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

	if value := c.Query("status"); value != "" {
		status := entities.ScannerStatus(value)
		switch status {
		case entities.ScannerStatusActive, entities.ScannerStatusLocked, entities.ScannerStatusSuspended, entities.ScannerStatusInactive:
			filter.Status = &status
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid scanner status"})
			return
		}
	}
	scannerUsers, pagination, err := h.scannerUserRepo.List(ctx, filter)
	if err != nil {
		handleError(c, err)
		return
	}

	type scannerRow struct {
		*entities.ScannerUser
		EffectivePermissions []string `json:"effective_permissions"`
	}
	rows := make([]scannerRow, 0, len(scannerUsers))
	for _, account := range scannerUsers {
		grants, err := account.EffectivePermissions()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid scanner permissions"})
			return
		}
		rows = append(rows, scannerRow{account, grants})
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"scannerUsers": rows,
			"pagination":   pagination,
		},
	})
}

func (h *AdminHandlerExtended) CreateScannerUser(c *gin.Context) {
	var req entities.ScannerCreateRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}

	role := req.Role
	if role == "" {
		role = entities.ScannerRoleOperator
	}
	// Use the same role ceiling as the repository before hashing or persisting.
	// A non-nil empty slice must survive creation and subsequent profile edits.
	account := entities.ScannerUser{Role: role}
	if req.Permissions != nil {
		account.Permissions = make([]string, len(req.Permissions))
		for i, permission := range req.Permissions {
			account.Permissions[i] = string(permission)
		}
	}
	permStrs, err := account.EffectivePermissions()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid permissions for scanner role"})
		return
	}

	// Hash password
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.Password), adminManagedAccountBcryptCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}

	// Get admin user ID from context (set by admin auth middleware)
	var createdBy *uuid.UUID
	if adminIDVal, exists := c.Get("admin_id"); exists {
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

	assignedBy := uuid.Nil
	if createdBy != nil {
		assignedBy = *createdBy
	}
	if len(req.EventIDs) > 0 && assignedBy == uuid.Nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "authenticated admin identity required for event assignment"})
		return
	}
	if err := h.scannerUserRepo.CreateWithAssignments(c.Request.Context(), scanner, req.EventIDs, assignedBy); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create scanner user and assignments"})
		return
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
	scannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}
	var req struct {
		Name   *string                 `json:"name,omitempty"`
		Email  *string                 `json:"email,omitempty"`
		Role   *entities.ScannerRole   `json:"role,omitempty"`
		Status *entities.ScannerStatus `json:"status,omitempty"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	if req.Role != nil {
		switch *req.Role {
		case entities.ScannerRoleOperator, entities.ScannerRoleLead, entities.ScannerRoleSupervisor:
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid scanner role"})
			return
		}
	}
	if req.Status != nil {
		switch *req.Status {
		case entities.ScannerStatusActive, entities.ScannerStatusInactive, entities.ScannerStatusLocked, entities.ScannerStatusSuspended:
		default:
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid scanner status"})
			return
		}
	}

	updated, err := h.scannerUserRepo.UpdateAdminFields(c.Request.Context(), scannerID, req.Name, req.Email, req.Role, req.Status)
	if err != nil {
		switch {
		case errors.Is(err, entities.ErrConflictError):
			c.JSON(http.StatusConflict, gin.H{"error": "scanner role conflicts with stored permissions", "code": "SCANNER_ROLE_PERMISSIONS_CONFLICT"})
		case errors.Is(err, entities.ErrNotFoundError):
			c.JSON(http.StatusNotFound, gin.H{"error": "Scanner user not found"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update scanner user"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": updated})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch assigned events"})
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

// GetScannerUserValidations exposes a scanner's ticket-validation audit trail to admins,
// so the scan records captured at the gate (including invalid/duplicate attempts) are
// visible from the admin portal — not just the aggregate counts on the dashboard.
func (h *AdminHandlerExtended) GetScannerUserValidations(c *gin.Context) {
	scannerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid scanner user ID"})
		return
	}

	page, limit, paginationErr := ParsePaginationQuery(c, 1, 100, 500, 10_000)
	result, resultErr := ParseEnumQuery(c, "validation_result", 32,
		"valid", "not_found", "invalid_signature", "malformed_claims", "wrong_event",
		"already_redeemed", "voided", "invalid_status", "scanner_inactive",
		"no_active_session", "event_not_assigned")
	sessionID, sessionIDErr := ParseOptionalUUIDQuery(c, "session_id")
	if paginationErr != nil || resultErr != nil || sessionIDErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid validation-history filters"})
		return
	}
	filter := &repositories.TicketValidationFilter{ValidationResult: result, SessionID: sessionID}
	filter.Page = page
	filter.Limit = limit

	validations, pagination, err := h.scannerUserRepo.GetValidationHistory(c.Request.Context(), scannerID, filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch validations"})
		return
	}
	if validations == nil {
		validations = []*entities.TicketValidation{}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"data":       validations,
		"pagination": pagination,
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to assign event"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to unassign event"})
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
	if err := h.refreshSessions.RevokePrincipal(c.Request.Context(), sessions.PrincipalScanner, scannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to revoke scanner sessions"})
		return
	}
	if err := h.scannerUserRepo.Delete(c.Request.Context(), scannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete scanner user"})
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "new_password is required"})
		return
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), adminManagedAccountBcryptCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}
	ctx := c.Request.Context()
	if err := h.scannerUserRepo.UpdateAdminPasswordHash(ctx, scannerID, string(hashedPassword)); err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Scanner user not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to reset password"})
		return
	}
	if err := h.refreshSessions.RevokePrincipal(ctx, sessions.PrincipalScanner, scannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "password reset but sessions could not be revoked"})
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	ctx := c.Request.Context()
	switch req.Status {
	case entities.ScannerStatusActive, entities.ScannerStatusInactive, entities.ScannerStatusLocked, entities.ScannerStatusSuspended:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid scanner status"})
		return
	}
	scanner, err := h.scannerUserRepo.UpdateAdminFields(ctx, scannerID, nil, nil, nil, &req.Status)
	if err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			c.JSON(http.StatusNotFound, gin.H{"error": "Scanner user not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update scanner status"})
		return
	}
	if err := h.refreshSessions.RevokePrincipal(ctx, sessions.PrincipalScanner, scannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "status updated but sessions could not be revoked"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": scanner})
}

// Settings Methods

func (h *AdminHandlerExtended) GetSettings(c *gin.Context) {
	ctx := c.Request.Context()

	settingsMap, err := h.settingsRepo.GetAll(ctx)
	if err != nil {
		log.Printf("error: GetSettings err=%v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch settings"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    settingsMap,
	})
}

func (h *AdminHandlerExtended) UpdateSettings(c *gin.Context) {
	ctx := c.Request.Context()

	var rawPayload map[string]interface{}
	if err := bindStrictJSON(c, &rawPayload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request body"})
		return
	}
	// Convert all values to strings — settings are stored as plain strings
	payload := make(map[string]string, len(rawPayload))
	for k, v := range rawPayload {
		switch sv := v.(type) {
		case string:
			payload[k] = sv
		default:
			payload[k] = fmt.Sprintf("%v", v)
		}
	}
	if err := h.settingsRepo.SetBulk(ctx, payload); err != nil {
		log.Printf("error: UpdateSettings err=%v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to save settings"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Settings saved successfully",
	})
}

// Export Methods — SRS FR-4.5: export sales and attendee data to CSV

// ExportOrders streams a CSV of all orders with optional event_id filtering.
func (h *AdminHandlerExtended) ExportOrders(c *gin.Context) {
	ctx := c.Request.Context()

	eventIDPtr, eventIDErr := ParseOptionalUUIDQuery(c, "event_id")
	if eventIDErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_id"})
		return
	}

	orderRows, err := h.analyticsRepo.ExportOrders(ctx, eventIDPtr)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch orders", "message": "internal server error"})
		return
	}

	c.Header("Content-Type", "text/csv")
	c.Header("Content-Disposition", "attachment; filename=orders.csv")

	w := csv.NewWriter(c.Writer)
	defer w.Flush()

	_ = w.Write([]string{
		"order_id", "order_code", "event_id", "user_id",
		"customer_email", "customer_phone", "total_amount", "currency",
		"status", "payment_method", "created_at", "expires_at",
	})

	for _, row := range orderRows {
		_ = w.Write([]string{
			row.ID, row.Code, row.EventID, row.UserID, row.CustomerEmail, row.CustomerPhone,
			fmt.Sprintf("%.2f", row.TotalAmount), row.Currency, row.Status, row.PaymentMethod,
			row.CreatedAt.Format(time.RFC3339), row.ExpiresAt.Format(time.RFC3339),
		})
	}
}

// ExportTickets streams the complete historical attendee list using bounded
// UUID-keyset pages from the canonical Ticket repository. Unlike Customer
// discovery, audit exports retain issued Tickets from inactive Event/Tier/
// Order records. The Admin reports_export permission is enforced by routing.
func (h *AdminHandlerExtended) ExportTickets(c *gin.Context) {
	ctx := c.Request.Context()
	eventID, err := ParseRequiredUUIDQuery(c, "event_id")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "valid event_id query parameter required"})
		return
	}
	// Fetch the first bounded page before committing any CSV response bytes.
	// A transient database error must return a real HTTP500, not a successful
	// empty or silently truncated attendee file.
	first, err := h.ticketRepo.ListEventAuditAfter(ctx, eventID, uuid.Nil, ticketAuditExportBatch)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "attendee export unavailable"})
		return
	}

	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=attendees_%s.csv", eventID.String()[:8]))
	c.Header("Cache-Control", "private, no-store")
	// A late streaming error cannot change an already-sent HTTP status. The
	// explicit trailer distinguishes a complete CSV from interrupted output.
	c.Header("Trailer", "X-Export-Status")
	rows, streamErr := streamEventTicketAuditCSV(ctx, c.Writer, h.ticketRepo, eventID, first)
	if streamErr != nil {
		c.Header("X-Export-Status", "incomplete")
		log.Printf("[ticket-export] interrupted event=%s rows=%d: %v", eventID, rows, streamErr)
		c.Abort()
		return
	}
	c.Header("X-Export-Status", "complete")
} // ExportUsers streams a CSV of all registered users.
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

	page, limit, paginationErr := ParsePaginationQuery(c, 1, 100, 1_000, 10_000)
	if paginationErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 100
	}
	offset := (page - 1) * limit

	adminUsers, err := h.adminUserRepo.List(ctx, limit, offset)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch admin users"})
		return
	}

	total, err := h.adminUserRepo.Count(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to count admin users"})
		return
	}
	// Build safe response (omit password hash)
	type AdminUserResponse struct {
		LastLogin            *time.Time  `json:"last_login"`
		EffectivePermissions []string    `json:"effective_permissions"`
		PermissionsExplicit  bool        `json:"permissions_explicit"`
		ID                   interface{} `json:"id"`
		Email                string      `json:"email"`
		FirstName            string      `json:"first_name"`
		LastName             string      `json:"last_name"`
		Role                 string      `json:"role"`
		IsActive             bool        `json:"is_active"`
		TwoFactorEnabled     bool        `json:"two_factor_enabled"`
		MustChangePassword   bool        `json:"must_change_password"`
		CreatedAt            interface{} `json:"created_at"`
		UpdatedAt            interface{} `json:"updated_at"`
	}

	result := make([]AdminUserResponse, 0, len(adminUsers))
	for _, u := range adminUsers {
		explicit := u.PermissionsExplicit || len(u.Permissions) > 0
		account := *u
		if !explicit {
			account.Permissions = entities.GetRolePermissions(account.Role)
		}
		result = append(result, AdminUserResponse{
			LastLogin:            u.LastLogin,
			EffectivePermissions: account.GetPermissionStrings(),
			PermissionsExplicit:  explicit,
			ID:                   u.ID,
			Email:                u.Email,
			FirstName:            u.FirstName,
			LastName:             u.LastName,
			Role:                 string(u.Role),
			IsActive:             u.IsActive,
			TwoFactorEnabled:     u.TwoFactorEnabled,
			MustChangePassword:   u.MustChangePassword,
			CreatedAt:            u.CreatedAt,
			UpdatedAt:            u.UpdatedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"adminUsers": result,
			"total":      total,
			"pagination": repositories.NewPaginationResult(page, limit, int(total)),
		},
	})
}

// CreateAdminUser creates a new privileged portal account. The route is restricted
// to a super-admin and the account is forced through the normal password-strength
// validation and first-login password-change controls.
func (h *AdminHandlerExtended) CreateAdminUser(c *gin.Context) {
	var req admin.CreateAdminRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid admin account request"})
		return
	}
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "validation failed", "details": err.Error()})
		return
	}

	response, err := h.adminAuthService.CreateAdmin(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": response})
}

// adminActorIDFromCtx resolves the acting admin's ID from context. The auth
// middleware stores admin_id as the token's string subject, so parse it (also
// tolerates an already-parsed uuid.UUID).
func adminActorIDFromCtx(c *gin.Context) uuid.UUID {
	if v, ok := c.Get("admin_id"); ok {
		switch id := v.(type) {
		case uuid.UUID:
			return id
		case string:
			if parsed, err := uuid.Parse(id); err == nil {
				return parsed
			}
		}
	}
	return uuid.Nil
}

// GetAdminUser returns a single admin account.
func (h *AdminHandlerExtended) GetAdminUser(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid admin ID"})
		return
	}
	admin, err := h.adminUserRepo.GetByID(c.Request.Context(), id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Admin user not found"})
		return
	}
	admin.PasswordHash = "" // never expose
	c.JSON(http.StatusOK, gin.H{"success": true, "data": admin})
}

// UpdateAdminUser edits an admin's name/role. Changing a role resets the account's
// permissions to that role's defaults (handled by the service). An admin cannot
// change their own role (prevents self-escalation / self-lockout).
func (h *AdminHandlerExtended) UpdateAdminUser(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid admin ID"})
		return
	}
	var body struct {
		FirstName *string             `json:"first_name"`
		LastName  *string             `json:"last_name"`
		Role      *entities.AdminRole `json:"role"`
	}
	if err := bindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid update request"})
		return
	}
	if body.Role != nil && adminActorIDFromCtx(c) == id {
		c.JSON(http.StatusForbidden, gin.H{"error": "You cannot change your own role"})
		return
	}
	resp, err := h.adminAuthService.UpdateAdmin(c.Request.Context(), &admin.UpdateAdminRequest{
		AdminID:   id,
		FirstName: body.FirstName,
		LastName:  body.LastName,
		Role:      body.Role,
	})
	if err != nil {
		handleError(c, err)
		return
	}
	if resp.Admin != nil {
		resp.Admin.PasswordHash = ""
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp.Admin})
}

// SetAdminUserStatus activates or deactivates an admin account. An admin cannot
// deactivate themselves (prevents self-lockout).
func (h *AdminHandlerExtended) SetAdminUserStatus(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid admin ID"})
		return
	}
	var body struct {
		IsActive *bool `json:"is_active"`
	}
	if err := bindStrictJSON(c, &body); err != nil || body.IsActive == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "is_active is required"})
		return
	}
	if !*body.IsActive && adminActorIDFromCtx(c) == id {
		c.JSON(http.StatusForbidden, gin.H{"error": "You cannot deactivate your own account"})
		return
	}
	ctx := c.Request.Context()
	if *body.IsActive {
		err = h.adminAuthService.ActivateAdmin(ctx, id)
	} else {
		err = h.adminAuthService.DeactivateAdmin(ctx, id)
	}
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// ResetAdminUserPassword sets a new temporary password for an admin and forces a
// change at next login.
func (h *AdminHandlerExtended) ResetAdminUserPassword(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid admin ID"})
		return
	}
	var body struct {
		Password string `json:"password" binding:"required,min=8"`
	}
	if err := bindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password (min 8 chars) is required"})
		return
	}
	ctx := c.Request.Context()
	if err := h.adminAuthService.ResetPassword(ctx, id, body.Password); err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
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

// CreateOrganizer handles POST /admin/organizers. Creates the Organizer (tenant/brand)
// record AND its first organizer-portal login account in one call, mirroring the
// existing "create scanner" UX: the admin sets an initial password directly and the
// account is forced to change it on first login.
func (h *AdminHandlerExtended) CreateOrganizer(c *gin.Context) {
	var req struct {
		Name        string  `json:"name" binding:"required"`
		Slug        string  `json:"slug" binding:"required"`
		Email       string  `json:"email" binding:"required"`
		Password    string  `json:"password" binding:"required,min=8"`
		ContactName string  `json:"contact_name"`
		Phone       *string `json:"phone,omitempty"`
		Website     *string `json:"website,omitempty"`
		Description *string `json:"description,omitempty"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name, slug, email and password (min 8 chars) are required"})
		return
	}

	ctx := c.Request.Context()
	if exists, _ := h.organizerRepo.ExistsBySlug(ctx, req.Slug); exists {
		c.JSON(http.StatusConflict, gin.H{"error": "An organizer with this slug already exists"})
		return
	}
	if exists, _ := h.organizerRepo.ExistsByEmail(ctx, req.Email); exists {
		c.JSON(http.StatusConflict, gin.H{"error": "An organizer with this email already exists"})
		return
	}

	org := entities.NewOrganizer(req.Name, req.Slug, req.Email)
	org.Phone = req.Phone
	org.Website = req.Website
	org.Description = req.Description
	if err := org.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.organizerRepo.Create(ctx, org); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create organizer"})
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), adminManagedAccountBcryptCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}
	contactName := req.ContactName
	if contactName == "" {
		contactName = req.Name
	}
	var createdBy uuid.UUID
	if v, ok := c.Get("admin_id"); ok {
		switch id := v.(type) {
		case uuid.UUID:
			createdBy = id
		case string:
			if parsed, perr := uuid.Parse(id); perr == nil {
				createdBy = parsed
			}
		}
	}
	ou := entities.NewOrganizerUser(org.ID, req.Email, string(hash), contactName, createdBy)
	if err := h.organizerUserRepo.Create(ctx, ou); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Organizer created, but failed to create its login account"})
		return
	}

	if h.emailService != nil {
		loginURL := fmt.Sprintf("%s/organizer/login", strings.TrimRight(os.Getenv("FRONTEND_URL"), "/"))
		if err := h.emailService.SendOrganizerWelcomeEmail(ctx, ou.Email, contactName, org.Name, loginURL); err != nil {
			log.Printf("failed to send organizer welcome email to %s: %v", ou.Email, err)
		}
	}

	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{"organizer": org, "login": gin.H{"email": ou.Email}}})
}

// UpdateOrganizer handles PATCH /admin/organizers/:id — edits the brand record only
// (not its login credentials; see ResetOrganizerPassword for that).
func (h *AdminHandlerExtended) UpdateOrganizer(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid organizer ID"})
		return
	}
	ctx := c.Request.Context()
	org, err := h.organizerRepo.GetByID(ctx, orgID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Organizer not found"})
		return
	}
	var req struct {
		Name        *string `json:"name,omitempty"`
		Email       *string `json:"email,omitempty"`
		Phone       *string `json:"phone,omitempty"`
		Website     *string `json:"website,omitempty"`
		Description *string `json:"description,omitempty"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	if req.Name != nil {
		org.Name = *req.Name
	}
	if req.Email != nil {
		org.Email = *req.Email
	}
	if req.Phone != nil {
		org.Phone = req.Phone
	}
	if req.Website != nil {
		org.Website = req.Website
	}
	if req.Description != nil {
		org.Description = req.Description
	}
	if err := h.organizerRepo.Update(ctx, org); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update organizer"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": org})
}

// UpdateOrganizerStatus handles PATCH /admin/organizers/:id/status — enable/disable the
// brand record (mirrors the existing is_active toggle used elsewhere in admin).
func (h *AdminHandlerExtended) UpdateOrganizerStatus(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid organizer ID"})
		return
	}
	var req struct {
		IsActive bool `json:"is_active"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	ctx := c.Request.Context()
	org, err := h.organizerRepo.GetByID(ctx, orgID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Organizer not found"})
		return
	}
	org.IsActive = req.IsActive
	if err := h.organizerRepo.Update(ctx, org); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update organizer status"})
		return
	}
	logins, listErr := h.organizerUserRepo.List(ctx, &orgID)
	if listErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "status updated but organizer sessions could not be resolved"})
		return
	}
	for _, login := range logins {
		if err := h.refreshSessions.RevokePrincipal(ctx, sessions.PrincipalOrganizer, login.ID); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "status updated but sessions could not be revoked"})
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": org})
}

// ResetOrganizerPassword handles POST /admin/organizers/:id/reset-password. Resets the
// password on the organizer's first/primary login account and forces a change on next
// sign-in — mirrors the scanner reset-password flow.
func (h *AdminHandlerExtended) ResetOrganizerPassword(c *gin.Context) {
	orgID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid organizer ID"})
		return
	}
	var req struct {
		Password string `json:"password" binding:"required,min=8"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "password (min 8 chars) is required"})
		return
	}
	ctx := c.Request.Context()
	logins, err := h.organizerUserRepo.List(ctx, &orgID)
	if err != nil || len(logins) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "No login account found for this organizer"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), adminManagedAccountBcryptCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}
	ou := logins[0]
	ou.PasswordHash = string(hash)
	ou.MustChangePassword = true
	if err := h.organizerUserRepo.Update(ctx, ou); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to reset password"})
		return
	}
	if err := h.refreshSessions.RevokePrincipal(ctx, sessions.PrincipalOrganizer, ou.ID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "password reset but sessions could not be revoked"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Password reset successfully"})
}

// GetProfile handles GET /admin/auth/me - returns the current admin's profile
func (h *AdminHandlerExtended) GetProfile(c *gin.Context) {
	// Return the same snapshot used by the route policy, including legacy
	// defaults only when the account has no explicit grants.
	raw, _ := c.Get("admin")
	admin, ok := raw.(*entities.AdminUser)
	grants, _ := c.Get("admin_permissions")
	permissions, valid := grants.(entities.AdminPermissionArray)
	if !ok || admin == nil || !valid {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Admin session unavailable"})
		return
	}
	profile := *admin
	profile.Permissions = permissions
	c.Header("Cache-Control", "private, no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": profile})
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": "bad request"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create ticket tier", "message": "internal server error"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch ticket tiers", "message": "internal server error"})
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": "bad request"})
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
			c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
			return
		}
	}
	if req.Quota != nil {
		if err := tier.SetQuota(*req.Quota); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
			return
		}
	}
	if req.MinPurchase != nil && req.MaxPurchase != nil {
		if err := tier.SetPurchaseLimits(*req.MinPurchase, *req.MaxPurchase); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
			return
		}
	}
	if req.SaleStart != nil && req.SaleEnd != nil {
		if err := tier.SetSalePeriod(*req.SaleStart, *req.SaleEnd); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update ticket tier", "message": "internal server error"})
		return
	}

	// Capacity changes never implicitly reopen a SOLD_OUT Event from the
	// generic event_edit route. Reopening sales requires event_publish
	// permission and a current capacity-checked atomic lifecycle transition.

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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete ticket tier", "message": "internal server error"})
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": "bad request"})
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
			c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}

	if err := h.tourRepo.Create(c.Request.Context(), tour); err != nil {
		if err == entities.ErrConflictError {
			c.JSON(http.StatusConflict, gin.H{"error": "A tour with this slug already exists for this organizer"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create tour", "message": "internal server error"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{"tour": tour}})
}

// ListTours handles GET /v1/admin/tours
func (h *AdminHandlerExtended) ListTours(c *gin.Context) {
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 1_000, 10_000)
	if paginationErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}

	search, searchErr := ParseBoundedStringQuery(c, "search", 200)
	organizerID, organizerIDErr := ParseOptionalUUIDQuery(c, "organizer_id")
	active, activeErr := ParseOptionalBoolQuery(c, "is_active")
	if searchErr != nil || organizerIDErr != nil || activeErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid tour filters"})
		return
	}
	filter := repositories.TourFilter{}
	filter.Page = page
	filter.Limit = limit
	filter.Search = search
	filter.OrganizerID = organizerID
	filter.IsActive = active

	tours, pagination, err := h.tourRepo.List(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to list tours", "message": "internal server error"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get tour", "message": "internal server error"})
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
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request", "message": "bad request"})
		return
	}

	tour, err := h.tourRepo.GetByID(c.Request.Context(), tourID)
	if err != nil {
		if err == entities.ErrNotFoundError {
			c.JSON(http.StatusNotFound, gin.H{"error": "Tour not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to get tour", "message": "internal server error"})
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
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to update tour", "message": "internal server error"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete tour", "message": "internal server error"})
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
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to verify email", "message": "internal server error"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Email verified successfully"})
}
