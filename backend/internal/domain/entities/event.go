package entities

import (
	"time"

	"github.com/google/uuid"
)

// EventStatus represents the status of an event
type EventStatus string

const (
	EventStatusDraft     EventStatus = "draft"
	EventStatusPublished EventStatus = "published"
	EventStatusOnSale    EventStatus = "on_sale"
	EventStatusSoldOut   EventStatus = "sold_out"
	EventStatusCancelled EventStatus = "cancelled"
	EventStatusCompleted EventStatus = "completed"
)

// Event represents an individual ticketed occasion
type Event struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	OrganizerID *uuid.UUID `json:"organizer_id,omitempty" db:"organizer_id"`
	CategoryID  *uuid.UUID `json:"category_id,omitempty" db:"category_id"`
	Name        string     `json:"name" db:"name"`
	Slug        string     `json:"slug" db:"slug"`
	Description *string    `json:"description,omitempty" db:"description"`
	EventDate   time.Time  `json:"event_date" db:"event_date"`
	// EventEndDate is optional — set explicitly for multi-day events (e.g. a 3-day
	// festival) so past-event/archival logic doesn't mistake day 1 ending for the
	// whole event being over. When nil, EffectiveEndDate() falls back to EventDate.
	EventEndDate  *time.Time  `json:"event_end_date,omitempty" db:"event_end_date"`
	DoorsOpen     *time.Time  `json:"doors_open,omitempty" db:"doors_open"`
	VenueName     string      `json:"venue_name" db:"venue_name"`
	VenueAddress  string      `json:"venue_address" db:"venue_address"`
	VenueCity     string      `json:"venue_city" db:"venue_city"`
	VenueState    *string     `json:"venue_state,omitempty" db:"venue_state"`
	VenueCountry  *string     `json:"venue_country,omitempty" db:"venue_country"`
	VenueCapacity *int        `json:"venue_capacity,omitempty" db:"venue_capacity"`
	EventImageURL *string     `json:"event_image_url,omitempty" db:"event_image_url"`
	ThumbnailURL  *string     `json:"thumbnail_url,omitempty" db:"thumbnail_url"`
	PromoVideoURL *string     `json:"promo_video_url,omitempty" db:"promo_video_url"`
	GalleryImages JSONBArray  `json:"gallery_images,omitempty" db:"gallery_images"`
	Status        EventStatus `json:"status" db:"status"`
	// CreatedByRole records whether this event was created via the admin console or the
	// organizer self-service portal ("admin" | "organizer"). Plain string column (not an
	// enum) — see migration 045. Drives the "Organizer submission" badge/filter in admin.
	CreatedByRole string `json:"created_by_role" db:"created_by_role"`
	// SubmittedForReviewAt is set when an organizer explicitly submits this event for
	// admin review (nil until then). Admin's own events never set this — it's part of
	// the organizer-portal two-stage submit flow, not a general workflow gate.
	SubmittedForReviewAt *time.Time `json:"submitted_for_review_at,omitempty" db:"submitted_for_review_at"`
	SaleStart            *time.Time `json:"sale_start,omitempty" db:"sale_start"`
	SaleEnd              *time.Time `json:"sale_end,omitempty" db:"sale_end"`
	Settings             JSONB      `json:"settings" db:"settings"`
	EnableMomo           bool       `json:"enable_momo" db:"enable_momo"`
	EnablePaystack       bool       `json:"enable_paystack" db:"enable_paystack"`
	HasLivestream        bool       `json:"has_livestream" db:"has_livestream"`
	LivestreamURL        *string    `json:"livestream_url,omitempty" db:"livestream_url"`
	SeatingChartURL      *string    `json:"seating_chart_url,omitempty" db:"seating_chart_url"`
	// MoMoDiscountEnabled/MoMoDiscountPercent let an admin offer a percentage
	// discount for buyers who pay via MTN MoMo (contingent on their MSISDN
	// having an active MoMo wallet — see PaymentService.CheckMomoEligibility).
	MoMoDiscountEnabled bool      `json:"momo_discount_enabled" db:"momo_discount_enabled"`
	MoMoDiscountPercent float64   `json:"momo_discount_percent" db:"momo_discount_percent"`
	CreatedAt           time.Time `json:"created_at" db:"created_at"`
	UpdatedAt           time.Time `json:"updated_at" db:"updated_at"`
	IsActive            bool      `json:"is_active" db:"is_active"`
	MinPrice            *float64  `json:"min_price,omitempty" db:"min_price"`
	MaxPrice            *float64  `json:"max_price,omitempty" db:"max_price"`

	// Relations
	Organizer   *Organizer   `json:"organizer,omitempty"`
	Tour        *Tour        `json:"tour,omitempty"`
	TicketTiers []TicketTier `json:"ticket_tiers,omitempty"`
	Orders      []Order      `json:"orders,omitempty"`
	Tickets     []Ticket     `json:"tickets,omitempty"`
}

// NewEvent creates a new event with default values
func NewEvent(organizerID uuid.UUID, name, slug string, eventDate time.Time, venueName, venueAddress, venueCity, venueCountry string) *Event {
	orgID := organizerID
	vcountry := venueCountry
	return &Event{
		ID:             uuid.New(),
		OrganizerID:    &orgID,
		Name:           name,
		Slug:           slug,
		EventDate:      eventDate,
		VenueName:      venueName,
		VenueAddress:   venueAddress,
		VenueCity:      venueCity,
		VenueCountry:   &vcountry,
		Status:         EventStatusDraft,
		CreatedByRole:  "admin",
		Settings:       make(map[string]interface{}),
		EnableMomo:     true,  // Enable MoMo by default
		EnablePaystack: true,  // Enable Paystack by default
		HasLivestream:  false, // No livestream by default
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
		IsActive:       true,
	}
}

// VisibleToPublic applies equally to links opened by slug and by ID.
func (e *Event) VisibleToPublic(now time.Time, archiveDays int) bool {
	if e == nil || !e.IsActive || now.After(e.EffectiveEndDate().AddDate(0, 0, archiveDays)) {
		return false
	}
	switch e.Status {
	case EventStatusPublished, EventStatusOnSale, EventStatusSoldOut, EventStatusCompleted:
		return true
	default:
		return false
	}
}

// CheckReservationWindow uses the same clock for all event boundaries.
func (e *Event) CheckReservationWindow(now time.Time) error {
	if !e.IsActive || (e.Status != EventStatusPublished && e.Status != EventStatusOnSale) {
		return ErrEventNotActive
	}
	if (e.SaleEnd != nil && !now.Before(*e.SaleEnd)) || !now.Before(e.EffectiveEndDate()) {
		return ErrEventExpired
	}
	if e.SaleStart != nil && now.Before(*e.SaleStart) {
		return ErrEventSalePending
	}
	return nil
}

// IsOnSale checks the event window independently of individual tier inventory.
func (e *Event) IsOnSale() bool {
	return e.CheckReservationWindow(time.Now().UTC()) == nil
}

// CanBeEdited checks if the event can be edited. Organizer-submitted events lock as
// soon as they're submitted for review — not just once admin publishes — so admin
// isn't reviewing a moving target; admin's own edits never go through this check.
func (e *Event) CanBeEdited() bool {
	return e.Status == EventStatusDraft && e.SubmittedForReviewAt == nil
}

// IsSubmittedForReview reports whether an organizer has submitted this event for
// admin review (as opposed to still being worked on in draft).
func (e *Event) IsSubmittedForReview() bool {
	return e.SubmittedForReviewAt != nil
}

// SubmitForReview marks a draft event as ready for admin review. Only the organizer
// portal calls this — admin-created events are already visible to admin by definition.
func (e *Event) SubmitForReview() error {
	if e.Status != EventStatusDraft {
		return NewBusinessRuleError("business_rule", "only draft events can be submitted for review", nil)
	}
	if e.SubmittedForReviewAt != nil {
		return NewBusinessRuleError("business_rule", "event has already been submitted for review", nil)
	}
	now := time.Now()
	e.SubmittedForReviewAt = &now
	e.UpdatedAt = now
	return nil
}

// Publish changes the event status to published
func (e *Event) Publish() error {
	if e.Status != EventStatusDraft {
		return NewBusinessRuleError("business_rule", "only draft events can be published", nil)
	}
	e.Status = EventStatusPublished
	e.UpdatedAt = time.Now()
	return nil
}

// Cancel cancels the event
func (e *Event) Cancel() error {
	if e.Status == EventStatusCompleted {
		return NewBusinessRuleError("business_rule", "completed events cannot be cancelled", nil)
	}
	e.Status = EventStatusCancelled
	e.UpdatedAt = time.Now()
	return nil
}

// Complete marks the event as completed
func (e *Event) Complete() error {
	if e.Status == EventStatusCancelled {
		return NewBusinessRuleError("business_rule", "cancelled events cannot be completed", nil)
	}
	e.Status = EventStatusCompleted
	e.UpdatedAt = time.Now()
	return nil
}

// SetSoldOut marks the event as sold out
func (e *Event) SetSoldOut() error {
	if !e.IsOnSale() {
		return NewBusinessRuleError("business_rule", "only events on sale can be marked as sold out", nil)
	}
	e.Status = EventStatusSoldOut
	e.UpdatedAt = time.Now()
	return nil
}

// SetOnSale marks the event as on sale
func (e *Event) SetOnSale() error {
	if e.Status != EventStatusPublished {
		return NewBusinessRuleError("business_rule", "only published events can be put on sale", nil)
	}
	e.Status = EventStatusOnSale
	e.UpdatedAt = time.Now()
	return nil
}

// Validate validates the event
func (e *Event) Validate() error {
	if e.Name == "" {
		return NewValidationError("name", "event name is required")
	}

	if e.Slug == "" {
		return NewValidationError("slug", "event slug is required")
	}

	if e.VenueName == "" {
		return NewValidationError("venue_name", "venue name is required")
	}

	if e.VenueAddress == "" {
		return NewValidationError("venue_address", "venue address is required")
	}

	if e.VenueCity == "" {
		return NewValidationError("venue_city", "venue city is required")
	}

	if e.VenueCountry == nil || *e.VenueCountry == "" {
		return NewValidationError("venue_country", "venue country is required")
	}

	if e.EventDate.IsZero() {
		return NewValidationError("event_date", "event date is required")
	}

	if e.EventDate.Before(time.Now()) {
		return NewValidationError("event_date", "event date cannot be in the past")
	}

	if e.EventEndDate != nil && e.EventEndDate.Before(e.EventDate) {
		return NewValidationError("event_end_date", "event end date cannot be before the event start date")
	}

	return nil
}

// EffectiveEndDate returns EventEndDate when explicitly set (multi-day events), else
// EventDate — the single-point occasion this event already behaves as today. Every
// past-event/archival comparison should go through this method, never raw EventDate,
// so a still-running multi-day event is never mistaken for one that's already over.
func (e *Event) EffectiveEndDate() time.Time {
	if e.EventEndDate != nil {
		return *e.EventEndDate
	}
	return e.EventDate
}

// GetAvailableTickets returns the total number of available tickets
func (e *Event) GetAvailableTickets() int {
	total, committed := 0, 0
	for _, tier := range e.TicketTiers {
		// Disabled tiers can still have valid tickets or outstanding holds.
		committed += tier.Sold + tier.HeldCount
		if tier.IsActive {
			total += tier.GetAvailableQuantity()
		}
	}
	if e.VenueCapacity != nil {
		total = min(total, *e.VenueCapacity-committed)
	}
	return max(0, total)
}

// GetTotalCapacity returns the total capacity of all ticket tiers
func (e *Event) GetTotalCapacity() int {
	total := 0
	for _, tier := range e.TicketTiers {
		if tier.IsActive {
			total += tier.Quota
		}
	}
	return total
}

// GetSoldTickets sums committed inventory across all loaded tiers, including
// soft-disabled tiers that still own valid sold/redeemed Tickets. The Event
// aggregate is only authoritative when its TicketTiers relation was loaded;
// database reporting must use the canonical EventStats repository.
func (e *Event) GetSoldTickets() int {
	total := 0
	for _, tier := range e.TicketTiers {
		if tier.Sold > 0 {
			total += tier.Sold
		}
	}
	return total
}

// GetRevenue returns the total revenue from ticket sales
func (e *Event) GetRevenue() float64 {
	total := 0.0
	for _, order := range e.Orders {
		if order.Status == OrderStatusPaid {
			total += order.TotalAmount
		}
	}
	return total
}

// SetTour sets the tour ID for the event (deprecated - tour_id not in schema)
// func (e *Event) SetTour(tourID uuid.UUID) {
// 	e.TourID = &tourID
// 	e.UpdatedAt = time.Now()
// }

// SetVenueLocation sets the venue coordinates (deprecated - coordinates not in schema)
// func (e *Event) SetVenueLocation(latitude, longitude float64) {
// 	e.VenueLatitude = &latitude
// 	e.VenueLongitude = &longitude
// 	e.UpdatedAt = time.Now()
// }

// SetImage sets the event hero image URL
func (e *Event) SetImage(imageURL string) {
	e.EventImageURL = &imageURL
	e.UpdatedAt = time.Now()
}

// SetThumbnail sets the event thumbnail URL
func (e *Event) SetThumbnail(thumbnailURL string) {
	e.ThumbnailURL = &thumbnailURL
	e.UpdatedAt = time.Now()
}

// SetPromoVideo sets the promotional video URL
func (e *Event) SetPromoVideo(videoURL string) {
	e.PromoVideoURL = &videoURL
	e.UpdatedAt = time.Now()
}

// SetGallery sets the gallery images JSON array
func (e *Event) SetGallery(images []string) {
	gallery := make(JSONBArray, len(images))
	for i, img := range images {
		gallery[i] = img
	}
	e.GalleryImages = gallery
	e.UpdatedAt = time.Now()
}

// SetSalePeriod sets the sale start and end times
func (e *Event) SetSalePeriod(saleStart, saleEnd time.Time) error {
	if saleEnd.Before(saleStart) {
		return NewValidationError("sale_period", "sale end time must be after sale start time")
	}

	e.SaleStart = &saleStart
	e.SaleEnd = &saleEnd
	e.UpdatedAt = time.Now()

	return nil
}

// StartSale starts ticket sales for the event
func (e *Event) StartSale() error {
	if e.Status != EventStatusPublished && e.Status != EventStatusSoldOut {
		return NewBusinessRuleError("event_lifecycle_permission",
			"only a published or sold-out Event can start or resume sales", nil)
	}

	e.Status = EventStatusOnSale
	e.UpdatedAt = time.Now()

	return nil
}
