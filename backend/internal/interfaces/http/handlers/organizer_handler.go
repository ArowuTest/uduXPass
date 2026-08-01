package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	appconfig "github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	organizerusecase "github.com/uduxpass/backend/internal/usecases/organizer"
	"github.com/uduxpass/backend/internal/usecases/sessions"
)

// OrganizerHandler serves the organizer self-service portal. Every handler either
// injects the caller's own organizer_id server-side (create) or 403s on any resource
// that doesn't belong to them (read/update/delete) — there is no permission matrix
// like admin has, because organizers only ever act on their own data.
type OrganizerHandler struct {
	authService       *organizerusecase.AuthService
	organizerRepo     repositories.OrganizerRepository
	organizerUserRepo repositories.OrganizerUserRepository
	eventRepo         repositories.EventRepository
	ticketTierRepo    repositories.TicketTierRepository
	orderRepo         repositories.OrderRepository
	analyticsRepo     repositories.AnalyticsRepository
	cfg               *appconfig.Service // admin-managed organizer_auto_publish (nil-safe)
	refreshSessions   *sessions.Store
}

// NewOrganizerHandler creates the organizer portal handler.
func NewOrganizerHandler(
	authService *organizerusecase.AuthService,
	organizerRepo repositories.OrganizerRepository,
	organizerUserRepo repositories.OrganizerUserRepository,
	eventRepo repositories.EventRepository,
	ticketTierRepo repositories.TicketTierRepository,
	orderRepo repositories.OrderRepository,
	analyticsRepo repositories.AnalyticsRepository,
	cfg *appconfig.Service,
	refreshSessions *sessions.Store,
) *OrganizerHandler {
	return &OrganizerHandler{
		authService:       authService,
		organizerRepo:     organizerRepo,
		organizerUserRepo: organizerUserRepo,
		eventRepo:         eventRepo,
		ticketTierRepo:    ticketTierRepo,
		orderRepo:         orderRepo,
		analyticsRepo:     analyticsRepo,
		cfg:               cfg,
		refreshSessions:   refreshSessions,
	}
}

// callerOrganizerID reads the tenant id the auth middleware placed in context.
func callerOrganizerID(c *gin.Context) (uuid.UUID, bool) {
	v, ok := c.Get("organizer_id")
	if !ok {
		return uuid.Nil, false
	}
	id, ok := v.(uuid.UUID)
	return id, ok
}

func callerOrganizerUserID(c *gin.Context) (uuid.UUID, bool) {
	v, ok := c.Get("organizer_user_id")
	if !ok {
		return uuid.Nil, false
	}
	id, ok := v.(uuid.UUID)
	return id, ok
}

func normalizeOptionalString(value *string, rejectBlank bool) error {
	if value == nil {
		return nil
	}
	*value = strings.TrimSpace(*value)
	if rejectBlank && *value == "" {
		return fmt.Errorf("value cannot be blank")
	}
	return nil
}

func validateOrganizerEventMutation(event *entities.Event) error {
	if event.SaleStart != nil && event.SaleEnd != nil && event.SaleEnd.Before(*event.SaleStart) {
		return fmt.Errorf("sale_end cannot be before sale_start")
	}
	return event.Validate()
}

// ── Auth ─────────────────────────────────────────────────────────────────────

func (h *OrganizerHandler) Login(c *gin.Context) {
	var req struct {
		Email    string `json:"email" binding:"required,email,max=254"`
		Password string `json:"password" binding:"required,min=8,max=128"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "email and password are required"})
		return
	}
	resp, err := h.authService.Login(c.Request.Context(), req.Email, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid email or password"})
		return
	}
	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalOrganizer, resp.Organizer.ID, resp.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "could not create session"})
		return
	}
	SetOrganizerRefreshTokenCookie(c, resp.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		resp.RefreshToken = ""
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

func (h *OrganizerHandler) RefreshToken(c *gin.Context) {
	refreshToken := ReadOrganizerRefreshToken(c)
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
	resp, err := h.authService.RefreshToken(c.Request.Context(), refreshToken)
	if err != nil {
		ClearOrganizerRefreshTokenCookie(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or expired refresh token"})
		return
	}
	if err := h.refreshSessions.Rotate(c.Request.Context(), sessions.PrincipalOrganizer, resp.Organizer.ID, refreshToken, resp.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		ClearOrganizerRefreshTokenCookie(c)
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid or reused refresh token"})
		return
	}
	SetOrganizerRefreshTokenCookie(c, resp.RefreshToken)
	if ShouldSuppressPortalRefreshTokenBody(c) {
		resp.RefreshToken = ""
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

func (h *OrganizerHandler) ChangePassword(c *gin.Context) {
	organizerUserID, ok := callerOrganizerUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	var req struct {
		CurrentPassword string `json:"current_password" binding:"required,max=128"`
		NewPassword     string `json:"new_password" binding:"required,min=8,max=128"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current_password and new_password are required"})
		return
	}
	if err := h.authService.ChangePassword(c.Request.Context(), organizerUserID, req.CurrentPassword, req.NewPassword); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.refreshSessions.RevokePrincipal(c.Request.Context(), sessions.PrincipalOrganizer, organizerUserID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "password changed but sessions could not be revoked"})
		return
	}
	ClearOrganizerRefreshTokenCookie(c)
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "password changed; please sign in again"})
}

// GetProfile returns the caller's organizer_user + parent Organizer (brand) record.
func (h *OrganizerHandler) GetProfile(c *gin.Context) {
	organizerUserID, ok := callerOrganizerUserID(c)
	organizerID, ok2 := callerOrganizerID(c)
	if !ok || !ok2 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	ctx := c.Request.Context()
	ou, err := h.organizerUserRepo.GetByID(ctx, organizerUserID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "account not found"})
		return
	}
	org, err := h.organizerRepo.GetByID(ctx, organizerID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "organizer not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"account": ou, "organizer": org}})
}

// ── Dashboard ────────────────────────────────────────────────────────────────

// GetDashboard returns aggregate stats scoped to the caller's own events, derived
// from the same bulk per-event stats query the admin dashboard already uses.
func (h *OrganizerHandler) GetDashboard(c *gin.Context) {
	organizerID, ok := callerOrganizerID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	ctx := c.Request.Context()

	events, _, err := h.eventRepo.List(ctx, repositories.EventFilter{
		OrganizerID: &organizerID,
		BaseFilter:  repositories.BaseFilter{Page: 1, Limit: 1000},
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load events"})
		return
	}
	ownEventIDs := map[string]bool{}
	activeEvents := 0
	for _, ev := range events {
		ownEventIDs[ev.ID.String()] = true
		if ev.Status == entities.EventStatusPublished || ev.Status == entities.EventStatusOnSale {
			activeEvents++
		}
	}

	statsRows, _ := h.analyticsRepo.GetBulkEventStats(ctx)
	var totalRevenue float64
	var totalOrders, totalTicketsSold int
	for _, row := range statsRows {
		if !ownEventIDs[row.EventID] {
			continue
		}
		totalRevenue += row.Revenue
		totalOrders += row.OrderCount
		totalTicketsSold += row.TicketsSold
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"total_events":       len(events),
			"active_events":      activeEvents,
			"total_orders":       totalOrders,
			"total_revenue":      totalRevenue,
			"total_tickets_sold": totalTicketsSold,
		},
	})
}

// ── Events ───────────────────────────────────────────────────────────────────

func (h *OrganizerHandler) ListEvents(c *gin.Context) {
	organizerID, ok := callerOrganizerID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	_, limit, paginationErr := ParsePaginationQuery(c, 1, 25, 100, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "organizer-events")
	if paginationErr != nil || cursorErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cursor or limit is invalid"})
		return
	}
	filter := repositories.EventFilter{
		// Always scoped to the caller's own organizer — a client-supplied organizer_id
		// (there isn't one in this DTO) could never override this.
		OrganizerID: &organizerID,
		BaseFilter: repositories.BaseFilter{
			Page: 1, Limit: limit, SortBy: "created_at", SortOrder: repositories.SortOrderDesc,
			Cursor: cursor, Keyset: true,
		},
	}
	search, searchErr := ParseBoundedStringQuery(c, "search", 200)
	statusStr, statusErr := ParseEnumQuery(c, "status", 32,
		"draft", "published", "on_sale", "sold_out", "cancelled", "completed")
	if searchErr != nil || statusErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid search or status filter"})
		return
	}
	filter.Search = search
	if statusStr != "" {
		status := entities.EventStatus(statusStr)
		filter.Status = &status
	}
	events, pagination, err := h.eventRepo.List(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list events"})
		return
	}
	if pagination.HasMore && len(events) > 0 {
		last := events[len(events)-1]
		pagination.NextCursor = EncodeCursor("organizer-events", last.CreatedAt, last.ID)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"events": events, "pagination": pagination}})
}

// loadOwnEvent fetches an event and 403s if it doesn't belong to the caller. Returns
// (nil, false) after writing the response — callers should just `return` on false.
func organizerOwnsEvent(event *entities.Event, organizerID uuid.UUID) bool {
	return event != nil && event.OrganizerID != nil && *event.OrganizerID == organizerID
}

func (h *OrganizerHandler) loadOwnEvent(c *gin.Context) (*entities.Event, bool) {
	organizerID, ok := callerOrganizerID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return nil, false
	}
	eventID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event id"})
		return nil, false
	}
	event, err := h.eventRepo.GetByID(c.Request.Context(), eventID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
		return nil, false
	}
	if !organizerOwnsEvent(event, organizerID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "you do not have access to this event"})
		return nil, false
	}
	return event, true
}

func (h *OrganizerHandler) GetEvent(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	tiers, _ := h.ticketTierRepo.GetByEvent(c.Request.Context(), event.ID)
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"event": event, "ticket_tiers": tiers}})
}

// CreateEvent creates a new event for the caller's own organizer. It always starts as
// a draft (never accepts a client-supplied status) and is tagged created_by_role =
// "organizer" so it surfaces in the admin review queue.
func (h *OrganizerHandler) CreateEvent(c *gin.Context) {
	organizerID, ok := callerOrganizerID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	var req struct {
		Name          string     `json:"name" binding:"required,min=1,max=200"`
		Description   *string    `json:"description,omitempty" binding:"omitempty,max=10000"`
		EventDate     time.Time  `json:"event_date" binding:"required"`
		EventEndDate  *time.Time `json:"event_end_date,omitempty"`
		DoorsOpen     *time.Time `json:"doors_open,omitempty"`
		VenueName     string     `json:"venue_name" binding:"required,min=1,max=200"`
		VenueAddress  string     `json:"venue_address" binding:"required,min=1,max=500"`
		VenueCity     string     `json:"venue_city" binding:"required,min=1,max=120"`
		VenueState    *string    `json:"venue_state,omitempty" binding:"omitempty,max=120"`
		VenueCountry  string     `json:"venue_country" binding:"required,min=2,max=120"`
		VenueCapacity *int       `json:"venue_capacity,omitempty" binding:"omitempty,gt=0,lte=1000000"`
		EventImageURL *string    `json:"event_image_url,omitempty" binding:"omitempty,max=2048"`
		PromoVideoURL *string    `json:"promo_video_url,omitempty" binding:"omitempty,max=2048"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	if err := ValidateOptionalHTTPURL(req.EventImageURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_image_url"})
		return
	}
	if err := ValidateOptionalHTTPURL(req.PromoVideoURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid promo_video_url"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.VenueName = strings.TrimSpace(req.VenueName)
	req.VenueAddress = strings.TrimSpace(req.VenueAddress)
	req.VenueCity = strings.TrimSpace(req.VenueCity)
	req.VenueCountry = strings.TrimSpace(req.VenueCountry)

	event := entities.NewEvent(organizerID, req.Name, "", req.EventDate, req.VenueName, req.VenueAddress, req.VenueCity, req.VenueCountry)
	event.CreatedByRole = "organizer" // never trust client input for provenance
	event.Description = req.Description
	event.EventEndDate = req.EventEndDate
	event.DoorsOpen = req.DoorsOpen
	event.VenueState = req.VenueState
	event.VenueCapacity = req.VenueCapacity
	event.EventImageURL = req.EventImageURL
	event.PromoVideoURL = req.PromoVideoURL
	// Slug auto-generation and uniqueness are handled by EventService.CreateEvent in the
	// admin path; the organizer path writes directly via the repo, so derive a simple
	// unique-enough slug here (event id suffix guarantees no collision).
	event.Slug = slugify(req.Name) + "-" + event.ID.String()[:8]

	if err := event.Validate(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	ctx := c.Request.Context()
	if err := h.eventRepo.Create(ctx, event); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create event"})
		return
	}
	// Owner-configurable escape hatch (default off): skip the admin review step and
	// publish immediately. event.Publish() enforces the same "must be draft" invariant
	// as the admin publish button — best-effort, the event still exists as a draft if
	// this fails, so it just falls back to the normal admin-review path.
	if h.cfg != nil && h.cfg.GetBool(ctx, "organizer_auto_publish") {
		if err := event.Publish(); err == nil {
			_ = h.eventRepo.Update(ctx, event)
		}
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": event})
}

// UpdateEvent applies allowed field changes to an event the caller owns. Status can
// never be set here — organizers cannot publish their own events (owner decision) —
// and once an event leaves "draft" (i.e. an admin has published it), no further
// organizer edits are accepted at all; they must ask an admin.
func (h *OrganizerHandler) UpdateEvent(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	if !event.CanBeEdited() {
		c.JSON(http.StatusForbidden, gin.H{"error": "This event is live — contact an admin to make changes."})
		return
	}

	var req struct {
		Name          *string    `json:"name,omitempty" binding:"omitempty,min=1,max=200"`
		Description   *string    `json:"description,omitempty" binding:"omitempty,max=10000"`
		EventDate     *time.Time `json:"event_date,omitempty"`
		EventEndDate  *time.Time `json:"event_end_date,omitempty"`
		DoorsOpen     *time.Time `json:"doors_open,omitempty"`
		VenueName     *string    `json:"venue_name,omitempty" binding:"omitempty,min=1,max=200"`
		VenueAddress  *string    `json:"venue_address,omitempty" binding:"omitempty,min=1,max=500"`
		VenueCity     *string    `json:"venue_city,omitempty" binding:"omitempty,min=1,max=120"`
		VenueState    *string    `json:"venue_state,omitempty" binding:"omitempty,max=120"`
		VenueCountry  *string    `json:"venue_country,omitempty" binding:"omitempty,min=2,max=120"`
		VenueCapacity *int       `json:"venue_capacity,omitempty" binding:"omitempty,gt=0,lte=1000000"`
		EventImageURL *string    `json:"event_image_url,omitempty" binding:"omitempty,max=2048"`
		PromoVideoURL *string    `json:"promo_video_url,omitempty" binding:"omitempty,max=2048"`
		SaleStart     *time.Time `json:"sale_start,omitempty"`
		SaleEnd       *time.Time `json:"sale_end,omitempty"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	if err := ValidateOptionalHTTPURL(req.EventImageURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_image_url"})
		return
	}
	if err := ValidateOptionalHTTPURL(req.PromoVideoURL); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid promo_video_url"})
		return
	}
	if req.Name == nil && req.Description == nil && req.EventDate == nil && req.EventEndDate == nil &&
		req.DoorsOpen == nil && req.VenueName == nil && req.VenueAddress == nil && req.VenueCity == nil &&
		req.VenueState == nil && req.VenueCountry == nil && req.VenueCapacity == nil &&
		req.EventImageURL == nil && req.PromoVideoURL == nil && req.SaleStart == nil && req.SaleEnd == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "at least one event field is required"})
		return
	}

	for _, value := range []*string{req.Name, req.VenueName, req.VenueAddress, req.VenueCity, req.VenueCountry} {
		if err := normalizeOptionalString(value, true); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "required event fields cannot be blank"})
			return
		}
	}
	for _, value := range []*string{req.Description, req.VenueState} {
		_ = normalizeOptionalString(value, false)
	}

	if req.Name != nil {
		event.Name = *req.Name
	}
	if req.Description != nil {
		event.Description = req.Description
	}
	if req.EventEndDate != nil {
		event.EventEndDate = req.EventEndDate
	}
	if req.EventDate != nil {
		event.EventDate = *req.EventDate
	}
	if req.DoorsOpen != nil {
		event.DoorsOpen = req.DoorsOpen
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
	if req.SaleStart != nil {
		event.SaleStart = req.SaleStart
	}
	if req.SaleEnd != nil {
		event.SaleEnd = req.SaleEnd
	}
	event.UpdatedAt = time.Now()

	if event.EventEndDate != nil && event.EventEndDate.Before(event.EventDate) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "event end date cannot be before the event start date"})
		return
	}
	if err := validateOrganizerEventMutation(event); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.eventRepo.Update(c.Request.Context(), event); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update event"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": event})
}

// SubmitEventForReview marks a draft event as ready for admin review. Before this call,
// the event is fully invisible to admin's "Organizer Drafts" queue (two-stage submit) —
// the organizer can keep editing freely. Requires at least one ticket tier, since a
// buyer-facing event with nothing to sell isn't actually ready.
func (h *OrganizerHandler) SubmitEventForReview(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	tiers, err := h.ticketTierRepo.GetByEvent(ctx, event.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check ticket tiers"})
		return
	}
	if len(tiers) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Add at least one ticket tier before submitting for review"})
		return
	}
	if err := event.SubmitForReview(); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := h.eventRepo.Update(ctx, event); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to submit event for review"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": event})
}

// ── Ticket tiers ─────────────────────────────────────────────────────────────

func (h *OrganizerHandler) ListTicketTiers(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	tiers, err := h.ticketTierRepo.GetByEvent(c.Request.Context(), event.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to fetch ticket tiers"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": tiers})
}

func (h *OrganizerHandler) CreateTicketTier(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	if !event.CanBeEdited() {
		c.JSON(http.StatusForbidden, gin.H{"error": "This event is live — contact an admin to make changes."})
		return
	}

	var req struct {
		Name        string     `json:"name" binding:"required,min=1,max=120"`
		Description *string    `json:"description,omitempty" binding:"omitempty,max=2000"`
		Price       float64    `json:"price" binding:"gte=0,lte=100000000"`
		Quota       int        `json:"quota" binding:"required,gt=0,lte=1000000"`
		MinPurchase int        `json:"min_per_order,omitempty" binding:"omitempty,gte=1,lte=1000"`
		MaxPurchase int        `json:"max_per_order,omitempty" binding:"omitempty,gte=1,lte=1000"`
		SaleStart   *time.Time `json:"sale_start,omitempty"`
		SaleEnd     *time.Time `json:"sale_end,omitempty"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
		return
	}
	minPurchase := req.MinPurchase
	if minPurchase <= 0 {
		minPurchase = 1
	}
	maxPurchase := req.MaxPurchase
	if maxPurchase <= 0 {
		maxPurchase = 10
	}
	if minPurchase > maxPurchase {
		c.JSON(http.StatusBadRequest, gin.H{"error": "min_per_order cannot exceed max_per_order"})
		return
	}
	if req.SaleStart != nil && req.SaleEnd != nil && req.SaleEnd.Before(*req.SaleStart) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "sale_end cannot be before sale_start"})
		return
	}
	tier := &entities.TicketTier{
		ID:          uuid.New(),
		EventID:     event.ID,
		Name:        req.Name,
		Description: req.Description,
		Price:       req.Price,
		Quota:       req.Quota,
		MinPurchase: minPurchase,
		MaxPurchase: maxPurchase,
		SaleStart:   req.SaleStart,
		SaleEnd:     req.SaleEnd,
		IsActive:    true,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	if err := h.ticketTierRepo.Create(c.Request.Context(), tier); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create ticket tier"})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": tier})
}

func (h *OrganizerHandler) UpdateTicketTier(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	if !event.CanBeEdited() {
		c.JSON(http.StatusForbidden, gin.H{"error": "This event is live — contact an admin to make changes."})
		return
	}
	tierID, err := uuid.Parse(c.Param("tier_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid tier id"})
		return
	}
	ctx := c.Request.Context()
	tier, err := h.ticketTierRepo.GetByID(ctx, tierID)
	if err != nil || tier.EventID != event.ID {
		c.JSON(http.StatusNotFound, gin.H{"error": "ticket tier not found"})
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
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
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
	tier.UpdatedAt = time.Now()
	if err := h.ticketTierRepo.Update(ctx, tier); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to update ticket tier"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": tier})
}

func (h *OrganizerHandler) DeleteTicketTier(c *gin.Context) {
	event, ok := h.loadOwnEvent(c)
	if !ok {
		return
	}
	if !event.CanBeEdited() {
		c.JSON(http.StatusForbidden, gin.H{"error": "This event is live — contact an admin to make changes."})
		return
	}
	tierID, err := uuid.Parse(c.Param("tier_id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid tier id"})
		return
	}
	ctx := c.Request.Context()
	tier, err := h.ticketTierRepo.GetByID(ctx, tierID)
	if err != nil || tier.EventID != event.ID {
		c.JSON(http.StatusNotFound, gin.H{"error": "ticket tier not found"})
		return
	}
	// Mirror the admin rule: tiers with sold tickets are deactivated, never hard-deleted.
	if tier.Sold > 0 {
		tier.Deactivate()
		if err := h.ticketTierRepo.Update(ctx, tier); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to deactivate ticket tier"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "Ticket tier deactivated (has sold tickets — cannot be permanently deleted)"})
		return
	}
	if err := h.ticketTierRepo.Delete(ctx, tierID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete ticket tier"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "Ticket tier deleted successfully"})
}

// ── Orders (read-only) ───────────────────────────────────────────────────────

func (h *OrganizerHandler) ListOrders(c *gin.Context) {
	organizerID, ok := callerOrganizerID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	_, limit, paginationErr := ParsePaginationQuery(c, 1, 25, 100, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "organizer-orders")
	if paginationErr != nil || cursorErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cursor or limit is invalid"})
		return
	}
	filter := repositories.OrderFilter{
		OrganizerID: &organizerID,
		BaseFilter: repositories.BaseFilter{
			Page: 1, Limit: limit, SortOrder: repositories.SortOrderDesc,
			Cursor: cursor, Keyset: true,
		},
	}
	search, searchErr := ParseBoundedStringQuery(c, "search", 200)
	statusValue, statusErr := ParseEnumQuery(c, "status", 32,
		"pending", "confirmed", "paid", "expired", "cancelled", "refunded")
	if searchErr != nil || statusErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "search or status is invalid"})
		return
	}
	filter.Search = search
	if statusValue != "" {
		status := entities.OrderStatus(statusValue)
		filter.Status = &status
	}
	orders, pagination, err := h.orderRepo.List(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list orders"})
		return
	}
	if pagination.HasMore && len(orders) > 0 {
		last := orders[len(orders)-1]
		pagination.NextCursor = EncodeCursor("organizer-orders", last.CreatedAt, last.ID)
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"orders": orders, "pagination": pagination}})
}

// slugify makes a simple, safe URL slug fragment. Uniqueness is guaranteed by the
// event-id suffix appended at the call site, not by this function.
func slugify(s string) string {
	out := make([]rune, 0, len(s))
	lastDash := false
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			out = append(out, r)
			lastDash = false
		case r >= 'A' && r <= 'Z':
			out = append(out, r-'A'+'a')
			lastDash = false
		default:
			if !lastDash && len(out) > 0 {
				out = append(out, '-')
				lastDash = true
			}
		}
	}
	for len(out) > 0 && out[len(out)-1] == '-' {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return "event"
	}
	if len(out) > 60 {
		out = out[:60]
	}
	return string(out)
}
