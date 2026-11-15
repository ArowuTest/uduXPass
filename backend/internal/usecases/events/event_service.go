package events

import (
	"context"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/domain/services"
)

// generateSlug creates a URL-safe slug from a name string.
// Non-alphanumeric characters are replaced with hyphens, and
// consecutive hyphens are collapsed. The result is lowercased.
var nonAlphanumeric = regexp.MustCompile(`[^a-z0-9]+`)

func generateSlug(name string) string {
	s := strings.ToLower(name)
	s = nonAlphanumeric.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	return s
}

// EventService handles event management use cases
type EventService struct {
	eventRepo      repositories.EventRepository
	tourRepo       repositories.TourRepository
	organizerRepo  repositories.OrganizerRepository
	ticketTierRepo repositories.TicketTierRepository
	unitOfWork     repositories.UnitOfWork
	emailService   services.EmailService
}

// NewEventService creates a new event service
func NewEventService(
	eventRepo repositories.EventRepository,
	tourRepo repositories.TourRepository,
	organizerRepo repositories.OrganizerRepository,
	ticketTierRepo repositories.TicketTierRepository,
	unitOfWork repositories.UnitOfWork,
	emailService services.EmailService,
) *EventService {
	return &EventService{
		eventRepo:      eventRepo,
		tourRepo:       tourRepo,
		organizerRepo:  organizerRepo,
		ticketTierRepo: ticketTierRepo,
		unitOfWork:     unitOfWork,
		emailService:   emailService,
	}
}

// TicketTierRequest represents a ticket tier to be created with an event
type TicketTierRequest struct {
	Name        string     `json:"name" validate:"required"`
	Description *string    `json:"description,omitempty"`
	Price       float64    `json:"price" validate:"required,gte=0"`
	Quota       int        `json:"quota" validate:"required,gt=0"`
	MinPurchase int        `json:"min_per_order,omitempty"`
	MaxPurchase int        `json:"max_per_order,omitempty"`
	SaleStart   *time.Time `json:"sale_start,omitempty"`
	SaleEnd     *time.Time `json:"sale_end,omitempty"`
	// Assigned seating (optional). When SeatingType == "assigned" and SeatLayout is set,
	// a seat pool is generated and the tier quota is derived from the seat count.
	SeatingType string             `json:"seating_type,omitempty"`
	SeatLayout  *SeatLayoutRequest `json:"seat_layout,omitempty"`
}

// SeatLayoutRequest describes how to generate a seat pool for an assigned tier.
// Either provide Rows/RowCount + SeatsPerRow (rowed layout) OR FlatCount (a single
// block of sequentially numbered seats).
type SeatLayoutRequest struct {
	SectionLabel string   `json:"section_label,omitempty"` // defaults to the tier name
	Rows         []string `json:"rows,omitempty"`          // explicit row labels, e.g. ["A","B"]
	RowCount     int      `json:"row_count,omitempty"`     // or auto-generate A,B,C… this many rows
	SeatsPerRow  int      `json:"seats_per_row,omitempty"`
	FlatCount    int      `json:"flat_count,omitempty"` // alternative: N seats, no rows
}

// CreateEventRequest represents the request to create an event
type CreateEventRequest struct {
	OrganizerID uuid.UUID            `json:"organizer_id" validate:"required"`
	TourID      *uuid.UUID           `json:"tour_id,omitempty"`
	Name        string               `json:"name" validate:"required"`
	Slug        string               `json:"slug"`             // Auto-generated from Name if omitted
	Status      entities.EventStatus `json:"status,omitempty"` // e.g. "published", "on_sale"; defaults to "draft"
	// CreatedByRole is set server-side only (never bound from client JSON) — the admin
	// handler leaves it empty (defaults to "admin" in NewEvent), the organizer handler
	// sets it to "organizer".
	CreatedByRole       string              `json:"-"`
	Description         *string             `json:"description,omitempty"`
	EventDate           time.Time           `json:"event_date" validate:"required"`
	EventEndDate        *time.Time          `json:"event_end_date,omitempty"`
	DoorsOpen           *time.Time          `json:"doors_open,omitempty"`
	VenueName           string              `json:"venue_name" validate:"required"`
	VenueAddress        string              `json:"venue_address" validate:"required"`
	VenueCity           string              `json:"venue_city" validate:"required"`
	VenueState          *string             `json:"venue_state,omitempty"`
	VenueCountry        string              `json:"venue_country" validate:"required"`
	VenueCapacity       *int                `json:"venue_capacity,omitempty"`
	VenueLatitude       *float64            `json:"venue_latitude,omitempty"`
	VenueLongitude      *float64            `json:"venue_longitude,omitempty"`
	EventImageURL       *string             `json:"event_image_url,omitempty"`
	ThumbnailURL        *string             `json:"thumbnail_url,omitempty"`
	PromoVideoURL       *string             `json:"promo_video_url,omitempty"`
	GalleryImages       []string            `json:"gallery_images,omitempty"`
	SaleStart           *time.Time          `json:"sale_start,omitempty"`
	SaleEnd             *time.Time          `json:"sale_end,omitempty"`
	TicketTiers         []TicketTierRequest `json:"ticket_tiers,omitempty"`
	EnableMomo          *bool               `json:"enable_momo,omitempty"`
	EnablePaystack      *bool               `json:"enable_paystack,omitempty"`
	HasLivestream       *bool               `json:"has_livestream,omitempty"`
	LivestreamURL       *string             `json:"livestream_url,omitempty"`
	SeatingChartURL     *string             `json:"seating_chart_url,omitempty"`
	MoMoDiscountEnabled *bool               `json:"momo_discount_enabled,omitempty"`
	MoMoDiscountPercent *float64            `json:"momo_discount_percent,omitempty"`
}

// CreateEventResponse represents the response from event creation
type CreateEventResponse struct {
	Event *EventInfo `json:"event"`
}

// CreateEvent creates a new event
func (s *EventService) CreateEvent(ctx context.Context, req *CreateEventRequest) (*CreateEventResponse, error) {
	if req == nil {
		return nil, entities.NewValidationError("event", "event creation request is required")
	}
	// The create/edit permission never authorizes publication, regardless of
	// which HTTP principal supplied the request. Dedicated Admin Event publish
	// enforces current eligibility inside a single PostgreSQL UnitOfWork.
	if req.Status != "" && req.Status != entities.EventStatusDraft {
		return nil, entities.NewBusinessRuleError("event_publish_required",
			"new Events must be created in draft; use the authorised publish workflow", nil)
	}
	// Auto-generate slug from name if not provided
	if req.Slug == "" && req.Name != "" {
		req.Slug = generateSlug(req.Name)
	}

	// Verify organizer exists
	exists, err := s.organizerRepo.Exists(ctx, req.OrganizerID)
	if err != nil {
		return nil, fmt.Errorf("failed to check organizer existence: %w", err)
	}
	if !exists {
		return nil, entities.NewNotFoundError("organizer", "organizer not found")
	}

	// Verify tour exists if provided
	if req.TourID != nil {
		exists, err := s.tourRepo.Exists(ctx, *req.TourID)
		if err != nil {
			return nil, fmt.Errorf("failed to check tour existence: %w", err)
		}
		if !exists {
			return nil, entities.NewNotFoundError("tour", "tour not found")
		}
	}

	// Check if event slug already exists for this organizer
	exists, err = s.eventRepo.ExistsBySlug(ctx, req.OrganizerID, req.Slug)
	if err != nil {
		return nil, fmt.Errorf("failed to check event slug existence: %w", err)
	}
	if exists {
		return nil, entities.NewConflictError("event", "event with this slug already exists for this organizer", nil)
	}

	// Create event entity
	event := entities.NewEvent(
		req.OrganizerID,
		req.Name,
		req.Slug,
		req.EventDate,
		req.VenueName,
		req.VenueAddress,
		req.VenueCity,
		req.VenueCountry,
	)
	if req.CreatedByRole != "" {
		event.CreatedByRole = req.CreatedByRole
	}

	// Set optional fields
	// TourID removed from schema
	// if req.TourID != nil {
	// 	event.SetTour(*req.TourID)
	// }
	if req.Description != nil {
		event.Description = req.Description
	}
	if req.EventEndDate != nil {
		event.EventEndDate = req.EventEndDate
	}
	if req.DoorsOpen != nil {
		event.DoorsOpen = req.DoorsOpen
	}
	if req.VenueState != nil {
		event.VenueState = req.VenueState
	}
	if req.VenueCapacity != nil {
		event.VenueCapacity = req.VenueCapacity
	}
	// Venue coordinates removed from schema
	// if req.VenueLatitude != nil && req.VenueLongitude != nil {
	// 	event.SetVenueLocation(*req.VenueLatitude, *req.VenueLongitude)
	// }
	if req.EventImageURL != nil {
		event.SetImage(*req.EventImageURL)
	}
	if req.ThumbnailURL != nil {
		event.SetThumbnail(*req.ThumbnailURL)
	}
	if req.PromoVideoURL != nil {
		event.SetPromoVideo(*req.PromoVideoURL)
	}
	if len(req.GalleryImages) > 0 {
		event.SetGallery(req.GalleryImages)
	}
	if req.SaleStart != nil && req.SaleEnd != nil {
		if err := event.SetSalePeriod(*req.SaleStart, *req.SaleEnd); err != nil {
			return nil, err
		}
	}
	// Set payment method toggles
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
	if req.SeatingChartURL != nil {
		event.SeatingChartURL = req.SeatingChartURL
	}
	if req.MoMoDiscountEnabled != nil {
		event.MoMoDiscountEnabled = *req.MoMoDiscountEnabled
	}
	if req.MoMoDiscountPercent != nil {
		event.MoMoDiscountPercent = *req.MoMoDiscountPercent
	}

	// Validate event
	if err := event.Validate(); err != nil {
		return nil, err
	}

	// Begin transaction for atomic event creation
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	// A rejected tier layout or validation error may use an inner, shadowed
	// err variable. Always roll back an unfinished UnitOfWork; Rollback is a
	// safe no-op after a successful Commit and prevents abandoned DB locks.
	defer func() { _ = tx.Rollback() }()

	// Create event within transaction
	if err = tx.Events().Create(tx.Context(), event); err != nil {
		return nil, fmt.Errorf("failed to create event: %w", err)
	}

	// Create ticket tiers if provided (strategic implementation)
	if len(req.TicketTiers) > 0 {
		for _, tierReq := range req.TicketTiers {
			// Create ticket tier entity
			tier := entities.NewTicketTier(event.ID, tierReq.Name, tierReq.Price)

			// Assigned seating: generate the seat pool up front so the tier quota is
			// DERIVED from the seat count (single source of truth). GA tiers skip all of
			// this entirely and behave exactly as before.
			var generatedSeats []*entities.Seat
			isAssigned := tierReq.SeatingType == entities.SeatingTypeAssigned && tierReq.SeatLayout != nil
			if isAssigned {
				tier.SeatingType = entities.SeatingTypeAssigned
				seats, serr := buildSeats(event.ID, tier.ID, tierReq.Name, tierReq.SeatLayout)
				if serr != nil {
					return nil, fmt.Errorf("invalid seat layout for tier '%s': %w", tierReq.Name, serr)
				}
				generatedSeats = seats
			}

			// Set optional fields
			if tierReq.Description != nil {
				tier.Description = tierReq.Description
			}
			if isAssigned {
				// Quota = number of generated seats (overrides any quota the admin typed).
				if err := tier.SetQuota(len(generatedSeats)); err != nil {
					return nil, fmt.Errorf("invalid seat count for tier '%s': %w", tierReq.Name, err)
				}
			} else if tierReq.Quota > 0 {
				if err := tier.SetQuota(tierReq.Quota); err != nil {
					return nil, fmt.Errorf("invalid tier quota: %w", err)
				}
			}
			if tierReq.MinPurchase > 0 && tierReq.MaxPurchase > 0 {
				if err := tier.SetPurchaseLimits(tierReq.MinPurchase, tierReq.MaxPurchase); err != nil {
					return nil, fmt.Errorf("invalid purchase limits: %w", err)
				}
			} else if tierReq.MinPurchase > 0 {
				tier.MinPurchase = tierReq.MinPurchase
			} else if tierReq.MaxPurchase > 0 {
				tier.MaxPurchase = tierReq.MaxPurchase
			}
			if tierReq.SaleStart != nil && tierReq.SaleEnd != nil {
				if err := tier.SetSalePeriod(*tierReq.SaleStart, *tierReq.SaleEnd); err != nil {
					return nil, fmt.Errorf("invalid sale period: %w", err)
				}
			}

			// Validate tier
			if err := tier.Validate(); err != nil {
				return nil, fmt.Errorf("invalid ticket tier '%s': %w", tierReq.Name, err)
			}

			// Create tier within transaction
			if err = tx.TicketTiers().Create(tx.Context(), tier); err != nil {
				return nil, fmt.Errorf("failed to create ticket tier '%s': %w", tierReq.Name, err)
			}

			// Persist the generated seat pool for assigned tiers (same tx as the tier).
			if isAssigned && len(generatedSeats) > 0 {
				if err = tx.Seats().CreateBatch(tx.Context(), generatedSeats); err != nil {
					return nil, fmt.Errorf("failed to create seats for tier '%s': %w", tierReq.Name, err)
				}
			}
		}
	}

	// Commit transaction (atomic: event + tiers)
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit transaction: %w", err)
	}

	return &CreateEventResponse{
		Event: mapEventToEventInfo(event),
	}, nil
}

// GetPublicEventsRequest represents the request to get public events
type GetPublicEventsRequest struct {
	City          string                       `json:"city,omitempty"`
	Country       string                       `json:"country,omitempty"`
	TourID        *uuid.UUID                   `json:"tour_id,omitempty"`
	Search        string                       `json:"search,omitempty"`
	EventDateFrom *time.Time                   `json:"event_date_from,omitempty"`
	EventDateTo   *time.Time                   `json:"event_date_to,omitempty"`
	Page          int                          `json:"page"`
	Limit         int                          `json:"limit"`
	SortBy        string                       `json:"sort_by"`
	SortOrder     string                       `json:"sort_order"`
	Cursor        *repositories.CursorPosition `json:"-"`
	Keyset        bool                         `json:"-"`
	// When selects the date-window: "" (default)=live, "completed"=ended but not
	// yet archived. CompletedWindowStart is required alongside "completed" — the
	// handler computes it from the event_archive_after_days config value (the
	// service layer doesn't read config itself).
	When                 string     `json:"-"`
	CompletedWindowStart *time.Time `json:"-"`
}

// GetPublicEventsResponse represents the response from getting public events
type GetPublicEventsResponse struct {
	Events     []*PublicEventInfo             `json:"events"`
	Pagination *repositories.PaginationResult `json:"pagination"`
}

// GetPublicEvents retrieves public events with filtering and pagination
func (s *EventService) GetPublicEvents(ctx context.Context, req *GetPublicEventsRequest) (*GetPublicEventsResponse, error) {
	filter := repositories.PublicEventFilter{
		BaseFilter: repositories.BaseFilter{
			Page:      req.Page,
			Limit:     req.Limit,
			SortBy:    req.SortBy,
			SortOrder: repositories.SortOrder(req.SortOrder),
			Cursor:    req.Cursor,
			Keyset:    req.Keyset,
		},
		City:                 req.City,
		Country:              req.Country,
		TourID:               req.TourID,
		Search:               req.Search,
		EventDateFrom:        req.EventDateFrom,
		EventDateTo:          req.EventDateTo,
		When:                 req.When,
		CompletedWindowStart: req.CompletedWindowStart,
		IncludeTour:          true,
		IncludeTicketTiers:   true,
		IncludeMinMaxPrice:   true,
	}

	// Validate filter
	if err := filter.Validate(); err != nil {
		return nil, err
	}

	events, pagination, err := s.eventRepo.ListPublic(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to get public events: %w", err)
	}

	publicEvents := make([]*PublicEventInfo, len(events))
	for i, event := range events {
		publicEvents[i] = mapEventToPublicEventInfo(event)
	}

	return &GetPublicEventsResponse{
		Events:     publicEvents,
		Pagination: pagination,
	}, nil
}

// GetEventDetailsRequest represents the request to get event details
type GetEventDetailsRequest struct {
	EventID uuid.UUID `json:"event_id" validate:"required"`
}

// GetEventDetailsResponse represents the response from getting event details
type GetEventDetailsResponse struct {
	Event       *EventInfo                    `json:"event"`
	TicketTiers []*TicketTierAvailabilityInfo `json:"ticket_tiers"`
	Stats       *repositories.EventStats      `json:"stats,omitempty"`
}

// GetEventDetails retrieves detailed information about an event
func (s *EventService) GetEventDetails(ctx context.Context, req *GetEventDetailsRequest) (*GetEventDetailsResponse, error) {
	// Get event
	event, err := s.eventRepo.GetByID(ctx, req.EventID)
	if err != nil {
		return nil, entities.NewNotFoundError("event", "event not found")
	}

	// Get ticket tier availability
	availability, err := s.ticketTierRepo.GetAvailability(ctx, req.EventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get ticket tier availability: %w", err)
	}

	// Get event stats
	stats, err := s.eventRepo.GetEventStats(ctx, req.EventID)
	if err != nil {
		return nil, fmt.Errorf("failed to get event stats: %w", err)
	}

	ticketTiers := make([]*TicketTierAvailabilityInfo, len(availability))
	for i, tier := range availability {
		ticketTiers[i] = mapTicketTierAvailabilityToInfo(tier)
	}

	return &GetEventDetailsResponse{
		Event:       mapEventToEventInfo(event),
		TicketTiers: ticketTiers,
		Stats:       stats,
	}, nil
}

// PublishEventRequest represents the request to publish an event
type PublishEventRequest struct {
	EventID uuid.UUID `json:"event_id" validate:"required"`
}

// PublishEventResponse represents the response from publishing an event
type PublishEventResponse struct {
	Event   *EventInfo `json:"event"`
	Message string     `json:"message"`
}

// PublishEvent publishes an event to make it visible to the public
func (s *EventService) PublishEvent(ctx context.Context, req *PublishEventRequest) (*PublishEventResponse, error) {
	if req == nil || req.EventID == uuid.Nil {
		return nil, entities.NewValidationError("event_id", "valid Event ID required for publication")
	}
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin Event publication transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	event, err := tx.Events().GetByIDForUpdate(tx.Context(), req.EventID)
	if err != nil {
		return nil, fmt.Errorf("lock Event publication authority: %w", err)
	}
	if event.Status != entities.EventStatusDraft {
		return nil, entities.NewBusinessRuleError("event_not_draft", "Event must be a draft for publication", nil)
	}
	if event.CreatedByRole == "organizer" && event.SubmittedForReviewAt == nil {
		return nil, entities.NewBusinessRuleError("event_not_submitted",
			"Organizer Event must be submitted for review before Admin publication", nil)
	}
	// Lock the source tier in the same UoW. Concurrent tier edits must not
	// invalidate the eligibility snapshot before the conditional publication.
	eligible, err := tx.Events().LockEligibleTierForPublication(tx.Context(), event.ID)
	if err != nil {
		return nil, fmt.Errorf("lock current Event tier: %w", err)
	}
	if !eligible {
		return nil, entities.NewBusinessRuleError("no_publishable_tier",
			"at least one active tier with capacity is required to publish", nil)
	}
	if err := event.Publish(); err != nil {
		return nil, err
	}
	updated, err := tx.Events().PublishIfEligible(tx.Context(), event.ID)
	if err != nil {
		return nil, fmt.Errorf("conditionally publish current Event: %w", err)
	}
	if !updated {
		return nil, entities.NewBusinessRuleError("event_publication_conflict", "Event or tiers became ineligible for publication", nil)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit Event publication: %w", err)
	}

	// External notification only after commit; never hold DB locks during email.
	if s.emailService != nil && event.CreatedByRole == "organizer" && event.OrganizerID != nil {
		if org, orgErr := s.organizerRepo.GetByID(ctx, *event.OrganizerID); orgErr == nil && org.Email != "" {
			eventURL := fmt.Sprintf("%s/events/%s", strings.TrimRight(os.Getenv("FRONTEND_URL"), "/"), event.Slug)
			if mailErr := s.emailService.SendEventPublishedEmail(ctx, org.Email, org.Name, event.Name, eventURL); mailErr != nil {
				log.Printf("failed to send event-published email for Event %s: %v", event.ID, mailErr)
			}
		}
	}
	return &PublishEventResponse{Event: mapEventToEventInfo(event), Message: "Event published successfully"}, nil
}

// StartSaleRequest represents the request to start ticket sales
type StartSaleRequest struct {
	EventID uuid.UUID `json:"event_id" validate:"required"`
}

// StartSaleResponse represents the response from starting ticket sales
type StartSaleResponse struct {
	Event   *EventInfo `json:"event"`
	Message string     `json:"message"`
}

// StartSale is an independently permission-gated lifecycle action. It is
// intentionally separate from generic event-edit and locks the current Event,
// eligible tier and conditional status transition in one existing UnitOfWork.
func (s *EventService) StartSale(ctx context.Context, req *StartSaleRequest) (*StartSaleResponse, error) {
	if req == nil || req.EventID == uuid.Nil {
		return nil, entities.NewValidationError("event_id", "valid Event ID required")
	}
	tx, err := s.unitOfWork.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("start sale transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	event, err := tx.Events().GetByIDForUpdate(tx.Context(), req.EventID)
	if err != nil {
		return nil, fmt.Errorf("lock current Event for sale activation: %w", err)
	}
	if err := event.StartSale(); err != nil {
		return nil, err
	}
	eligible, err := tx.Events().LockEligibleTierForSale(tx.Context(), event.ID)
	if err != nil {
		return nil, fmt.Errorf("lock current ticket inventory for sale: %w", err)
	}
	if !eligible {
		return nil, entities.NewBusinessRuleError("no_sale_inventory",
			"Event must have available ticket capacity before sales can start", nil)
	}
	activated, err := tx.Events().ActivateSaleIfEligible(tx.Context(), event.ID)
	if err != nil {
		return nil, fmt.Errorf("conditional Event sale activation: %w", err)
	}
	if !activated {
		return nil, entities.NewBusinessRuleError("event_sale_conflict",
			"Event or capacity became ineligible for sales", nil)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit Event sale activation: %w", err)
	}
	return &StartSaleResponse{
		Event:   mapEventToEventInfo(event),
		Message: "Ticket sales started successfully",
	}, nil
}

// Response types
type EventInfo struct {
	ID             uuid.UUID            `json:"id"`
	OrganizerID    *uuid.UUID           `json:"organizer_id,omitempty"`
	CategoryID     *uuid.UUID           `json:"category_id,omitempty"`
	Name           string               `json:"name"`
	Slug           string               `json:"slug"`
	Description    *string              `json:"description,omitempty"`
	EventDate      time.Time            `json:"event_date"`
	DoorsOpen      *time.Time           `json:"doors_open,omitempty"`
	VenueName      string               `json:"venue_name"`
	VenueAddress   string               `json:"venue_address"`
	VenueCity      string               `json:"venue_city"`
	VenueState     *string              `json:"venue_state,omitempty"`
	VenueCountry   *string              `json:"venue_country,omitempty"`
	VenueCapacity  *int                 `json:"venue_capacity,omitempty"`
	EventImageURL  *string              `json:"event_image_url,omitempty"`
	ThumbnailURL   *string              `json:"thumbnail_url,omitempty"`
	PromoVideoURL  *string              `json:"promo_video_url,omitempty"`
	GalleryImages  entities.JSONBArray  `json:"gallery_images,omitempty"`
	Status         entities.EventStatus `json:"status"`
	SaleStart      *time.Time           `json:"sale_start,omitempty"`
	SaleEnd        *time.Time           `json:"sale_end,omitempty"`
	Currency       *string              `json:"currency,omitempty"`
	EnableMomo     bool                 `json:"enable_momo"`
	EnablePaystack bool                 `json:"enable_paystack"`
	HasLivestream  bool                 `json:"has_livestream"`
	LivestreamURL  *string              `json:"livestream_url,omitempty"`
	CreatedAt      time.Time            `json:"created_at"`
	UpdatedAt      time.Time            `json:"updated_at"`
	IsActive       bool                 `json:"is_active"`
}

type PublicEventInfo struct {
	ID            uuid.UUID            `json:"id"`
	CategoryID    *uuid.UUID           `json:"category_id,omitempty"`
	Name          string               `json:"name"`
	Slug          string               `json:"slug"`
	Description   *string              `json:"description,omitempty"`
	EventDate     time.Time            `json:"event_date"`
	DoorsOpen     *time.Time           `json:"doors_open,omitempty"`
	VenueName     string               `json:"venue_name"`
	VenueCity     string               `json:"venue_city"`
	VenueAddress  string               `json:"venue_address"`
	EventImageURL *string              `json:"event_image_url,omitempty"`
	ThumbnailURL  *string              `json:"thumbnail_url,omitempty"`
	PromoVideoURL *string              `json:"promo_video_url,omitempty"`
	GalleryImages entities.JSONBArray  `json:"gallery_images,omitempty"`
	Status        entities.EventStatus `json:"status"`
	MinPrice      *float64             `json:"min_price,omitempty"`
	MaxPrice      *float64             `json:"max_price,omitempty"`
	Currency      string               `json:"currency"`
	HasLivestream bool                 `json:"has_livestream"`
	LivestreamURL *string              `json:"livestream_url,omitempty"`
	TourInfo      *TourInfo            `json:"tour_info,omitempty"`
}

type TourInfo struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	ArtistName string    `json:"artist_name"`
}

type TicketTierAvailabilityInfo struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Price      float64   `json:"price"`
	Currency   string    `json:"currency"`
	Available  int       `json:"available"`
	IsOnSale   bool      `json:"is_on_sale"`
	SaleStatus string    `json:"sale_status"`
}

// Helper functions
func mapEventToEventInfo(event *entities.Event) *EventInfo {
	return &EventInfo{
		ID:             event.ID,
		OrganizerID:    event.OrganizerID,
		CategoryID:     event.CategoryID,
		Name:           event.Name,
		Slug:           event.Slug,
		Description:    event.Description,
		EventDate:      event.EventDate,
		DoorsOpen:      event.DoorsOpen,
		VenueName:      event.VenueName,
		VenueAddress:   event.VenueAddress,
		VenueCity:      event.VenueCity,
		VenueState:     event.VenueState,
		VenueCountry:   event.VenueCountry,
		VenueCapacity:  event.VenueCapacity,
		EventImageURL:  event.EventImageURL,
		ThumbnailURL:   event.ThumbnailURL,
		PromoVideoURL:  event.PromoVideoURL,
		GalleryImages:  event.GalleryImages,
		Status:         event.Status,
		SaleStart:      event.SaleStart,
		SaleEnd:        event.SaleEnd,
		Currency:       func() *string { s := "NGN"; return &s }(), // Hardcoded to NGN for now
		EnableMomo:     event.EnableMomo,
		EnablePaystack: event.EnablePaystack,
		HasLivestream:  event.HasLivestream,
		LivestreamURL:  event.LivestreamURL,
		CreatedAt:      event.CreatedAt,
		UpdatedAt:      event.UpdatedAt,
		IsActive:       event.IsActive,
	}
}

func mapEventToPublicEventInfo(event *entities.Event) *PublicEventInfo {
	return &PublicEventInfo{
		ID:            event.ID,
		CategoryID:    event.CategoryID,
		Name:          event.Name,
		Slug:          event.Slug,
		Description:   event.Description,
		EventDate:     event.EventDate,
		DoorsOpen:     event.DoorsOpen,
		VenueName:     event.VenueName,
		VenueCity:     event.VenueCity,
		VenueAddress:  event.VenueAddress,
		EventImageURL: event.EventImageURL,
		ThumbnailURL:  event.ThumbnailURL,
		PromoVideoURL: event.PromoVideoURL,
		GalleryImages: event.GalleryImages,
		Status:        event.Status,
		MinPrice:      event.MinPrice,
		MaxPrice:      event.MaxPrice,
		Currency:      "NGN",
		HasLivestream: event.HasLivestream,
		LivestreamURL: event.LivestreamURL,
	}
}

func mapTicketTierAvailabilityToInfo(tier *repositories.TicketTierAvailability) *TicketTierAvailabilityInfo {
	return &TicketTierAvailabilityInfo{
		ID:         tier.TicketTierID,
		Name:       tier.Name,
		Price:      tier.Price,
		Currency:   tier.Currency,
		Available:  tier.Available,
		IsOnSale:   tier.IsOnSale,
		SaleStatus: tier.SaleStatus,
	}
}

// maxSeatsPerTier guards against accidentally generating an enormous seat pool.
const maxSeatsPerTier = 100000

// buildSeats generates the seat pool for an assigned tier from a layout spec.
// Either FlatCount (one block of numbered seats) OR Rows/RowCount + SeatsPerRow.
func buildSeats(eventID, tierID uuid.UUID, tierName string, layout *SeatLayoutRequest) ([]*entities.Seat, error) {
	if layout == nil {
		return nil, fmt.Errorf("seat layout is required for assigned seating")
	}
	section := strings.TrimSpace(layout.SectionLabel)
	if section == "" {
		section = tierName
	}
	prefix := seatLabelPrefix(section)
	now := time.Now()

	newSeat := func(rowLabel string, seatNum int, label string) *entities.Seat {
		return &entities.Seat{
			ID:           uuid.New(),
			EventID:      eventID,
			TicketTierID: tierID,
			SectionLabel: section,
			RowLabel:     rowLabel,
			SeatNumber:   seatNum,
			Label:        label,
			Status:       entities.SeatStatusAvailable,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
	}

	var seats []*entities.Seat

	// Flat block (no rows).
	if layout.FlatCount > 0 {
		if layout.FlatCount > maxSeatsPerTier {
			return nil, fmt.Errorf("flat_count %d exceeds max %d", layout.FlatCount, maxSeatsPerTier)
		}
		for n := 1; n <= layout.FlatCount; n++ {
			seats = append(seats, newSeat("", n, fmt.Sprintf("%s-%d", prefix, n)))
		}
		return seats, nil
	}

	// Rowed layout.
	if layout.SeatsPerRow <= 0 {
		return nil, fmt.Errorf("seats_per_row must be > 0 (or use flat_count)")
	}
	rows := layout.Rows
	if len(rows) == 0 {
		if layout.RowCount <= 0 {
			return nil, fmt.Errorf("provide rows or row_count (or use flat_count)")
		}
		rows = generateRowLabels(layout.RowCount)
	}
	if len(rows)*layout.SeatsPerRow > maxSeatsPerTier {
		return nil, fmt.Errorf("layout would create more than %d seats", maxSeatsPerTier)
	}
	for _, r := range rows {
		r = strings.TrimSpace(r)
		for n := 1; n <= layout.SeatsPerRow; n++ {
			seats = append(seats, newSeat(r, n, fmt.Sprintf("%s-%s-%d", prefix, r, n)))
		}
	}
	if len(seats) == 0 {
		return nil, fmt.Errorf("seat layout produced no seats")
	}
	return seats, nil
}

// seatLabelPrefix builds a short uppercase alphanumeric prefix from a section name.
func seatLabelPrefix(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	p := b.String()
	if p == "" {
		p = "S"
	}
	if len(p) > 12 {
		p = p[:12]
	}
	return p
}

// generateRowLabels yields A, B, …, Z, AA, AB … for n rows.
func generateRowLabels(n int) []string {
	labels := make([]string, 0, n)
	for i := 0; i < n; i++ {
		labels = append(labels, excelColLabel(i))
	}
	return labels
}

func excelColLabel(i int) string {
	s := ""
	i++ // 1-based
	for i > 0 {
		i--
		s = string(rune('A'+(i%26))) + s
		i /= 26
	}
	return s
}
