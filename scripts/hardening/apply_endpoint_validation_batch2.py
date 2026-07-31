#!/usr/bin/env python3
"""Apply scanner and organizer semantic endpoint validation."""

from __future__ import annotations

import pathlib

ROOT = pathlib.Path(__file__).resolve().parents[2]


def read(path: str) -> str:
    return (ROOT / path).read_text(encoding="utf-8")


def write(path: str, content: str) -> None:
    (ROOT / path).write_text(content, encoding="utf-8")


def replace(content: str, old: str, new: str, count: int, label: str) -> str:
    actual = content.count(old)
    if actual != count:
        raise RuntimeError(f"{label}: expected {count}, found {actual}")
    return content.replace(old, new)


def update_common() -> None:
    path = "backend/internal/interfaces/http/handlers/common.go"
    text = read(path)
    text = replace(text, '"net/http"\n', '"net/http"\n\t"net/url"\n', 1, "net/url import")
    text = replace(text, '"strings"\n', '"strings"\n\t"time"\n', 1, "time import")
    text = replace(
        text,
        '"github.com/go-playground/validator/v10"\n',
        '"github.com/go-playground/validator/v10"\n\t"github.com/google/uuid"\n',
        1,
        "uuid import",
    )
    marker = '''func ParseBoundedIntQuery(c *gin.Context, name string, defaultValue, minimum, maximum int) (int, error) {
\traw, exists := c.GetQuery(name)
\tif !exists {
\t\treturn defaultValue, nil
\t}
\traw = strings.TrimSpace(raw)
\tvalue, err := strconv.Atoi(raw)
\tif err != nil || value < minimum || (maximum > 0 && value > maximum) {
\t\treturn 0, fmt.Errorf("%s must be an integer between %d and %d", name, minimum, maximum)
\t}
\treturn value, nil
}
'''
    helpers = marker + r'''

// ParseBoundedStringQuery trims and bounds an optional query value.
func ParseBoundedStringQuery(c *gin.Context, name string, maximum int) (string, error) {
	raw, exists := c.GetQuery(name)
	if !exists {
		return "", nil
	}
	raw = strings.TrimSpace(raw)
	if len(raw) > maximum {
		return "", fmt.Errorf("%s exceeds %d characters", name, maximum)
	}
	return raw, nil
}

// ParseEnumQuery validates an optional query value against an explicit allowlist.
func ParseEnumQuery(c *gin.Context, name string, maximum int, allowed ...string) (string, error) {
	value, err := ParseBoundedStringQuery(c, name, maximum)
	if err != nil || value == "" {
		return value, err
	}
	for _, candidate := range allowed {
		if value == candidate {
			return value, nil
		}
	}
	return "", fmt.Errorf("%s has an unsupported value", name)
}

// ParseOptionalUUIDQuery validates an optional UUID query value.
func ParseOptionalUUIDQuery(c *gin.Context, name string) (*uuid.UUID, error) {
	value, err := ParseBoundedStringQuery(c, name, 36)
	if err != nil || value == "" {
		return nil, err
	}
	parsed, err := uuid.Parse(value)
	if err != nil {
		return nil, fmt.Errorf("%s must be a valid UUID", name)
	}
	return &parsed, nil
}

// ParseDateOnlyQuery accepts an optional ISO date and returns its canonical form.
func ParseDateOnlyQuery(c *gin.Context, name string) (*string, error) {
	value, err := ParseBoundedStringQuery(c, name, 10)
	if err != nil || value == "" {
		return nil, err
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, fmt.Errorf("%s must use YYYY-MM-DD", name)
	}
	canonical := parsed.Format("2006-01-02")
	return &canonical, nil
}

// ValidateOptionalHTTPURL permits only absolute HTTP(S) URLs without embedded
// credentials. It is shared by event media and other browser-facing links.
func ValidateOptionalHTTPURL(value *string) error {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	raw := strings.TrimSpace(*value)
	if len(raw) > 2048 {
		return fmt.Errorf("URL exceeds 2048 characters")
	}
	parsed, err := url.ParseRequestURI(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return fmt.Errorf("URL must be an absolute HTTP or HTTPS URL without credentials")
	}
	*value = raw
	return nil
}
'''
    text = replace(text, marker, helpers, 1, "common semantic helpers")
    write(path, text)


def update_scanner_entities() -> None:
    path = "backend/internal/domain/entities/scanner_user.go"
    text = read(path)
    replacements = {
        'Username string `json:"username" binding:"required"`': 'Username string `json:"username" binding:"required,min=3,max=64"`',
        'Password string `json:"password" binding:"required"`': 'Password string `json:"password" binding:"required,min=8,max=128"`',
        'Username    string              `json:"username" binding:"required"`': 'Username    string              `json:"username" binding:"required,min=3,max=64"`',
        'Password    string              `json:"password" binding:"required,min=8"`': 'Password    string              `json:"password" binding:"required,min=8,max=128"`',
        'Name        string              `json:"name" binding:"required"`': 'Name        string              `json:"name" binding:"required,min=1,max=120"`',
        'Email       string              `json:"email" binding:"required,email"`': 'Email       string              `json:"email" binding:"required,email,max=254"`',
        'Role        ScannerRole         `json:"role"`': 'Role        ScannerRole         `json:"role" binding:"omitempty,oneof=scanner_operator lead_scanner scanner_supervisor"`',
        'Permissions []ScannerPermission `json:"permissions"`': 'Permissions []ScannerPermission `json:"permissions" binding:"max=20,dive,oneof=scan_tickets manual_entry emergency_override bulk_scan view_reports manage_settings"`',
        'EventIDs    []uuid.UUID         `json:"event_ids"`': 'EventIDs    []uuid.UUID         `json:"event_ids" binding:"max=100,dive,required"`',
        'Name        string              `json:"name"`': 'Name        string              `json:"name" binding:"omitempty,max=120"`',
        'Email       string              `json:"email"`': 'Email       string              `json:"email" binding:"omitempty,email,max=254"`',
        'Status      *ScannerStatus      `json:"status"`': 'Status      *ScannerStatus      `json:"status" binding:"omitempty,oneof=active inactive locked suspended"`',
        'TicketCode string  `json:"ticket_code" binding:"required"`': 'TicketCode string  `json:"ticket_code" binding:"required,min=10,max=8192"`',
        'EventID    string  `json:"event_id" binding:"required"`': 'EventID    string  `json:"event_id" binding:"required,uuid"`',
        'Notes      *string `json:"notes,omitempty"`': 'Notes      *string `json:"notes,omitempty" binding:"omitempty,max=500"`',
    }
    for old, new in replacements.items():
        expected = 2 if old in {
            'Role        ScannerRole         `json:"role"`',
            'Permissions []ScannerPermission `json:"permissions"`',
            'EventIDs    []uuid.UUID         `json:"event_ids"`',
        } else 1
        text = replace(text, old, new, expected, f"scanner DTO {old}")
    write(path, text)


def update_scanner_handler() -> None:
    path = "backend/internal/interfaces/http/handlers/scanner_handler.go"
    text = read(path)
    text = replace(text, '\t"strconv"\n', '', 1, "remove scanner strconv")
    text = replace(
        text,
        '\t// Get client IP and user agent for audit logging\n',
        '\treq.Username = strings.TrimSpace(req.Username)\n\n\t// Get client IP and user agent for audit logging\n',
        1,
        "trim scanner username",
    )
    text = replace(
        text,
        '\trefreshToken := c.GetHeader("X-Refresh-Token")\n\tif refreshToken == "" {',
        '\trefreshToken := strings.TrimSpace(c.GetHeader("X-Refresh-Token"))\n\tif len(refreshToken) < 32 || len(refreshToken) > 8192 {',
        1,
        "scanner refresh length",
    )
    old_stats = '''\t// Optional event ID filter
\tvar eventID *uuid.UUID
\tif eventIDStr := c.Query("event_id"); eventIDStr != "" {
\t\tif parsed, err := uuid.Parse(eventIDStr); err == nil {
\t\t\teventID = &parsed
\t\t}
\t}
'''
    new_stats = '''\t// Optional event ID filter — malformed identifiers are client errors, not
\t// a reason to silently return unfiltered statistics.
\teventID, eventIDErr := ParseOptionalUUIDQuery(c, "event_id")
\tif eventIDErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": eventIDErr.Error()})
\t\treturn
\t}
'''
    text = replace(text, old_stats, new_stats, 1, "scanner stats event filter")
    text = replace(
        text,
        'limit, limitParseErr := ParseBoundedIntQuery(c, "limit", 20, 1, 1_000)',
        'limit, limitParseErr := ParseBoundedIntQuery(c, "limit", 20, 1, 100)',
        1,
        "scanner history limit",
    )
    old_filters = '''\t// Optional filters
\tif sessionIDStr := c.Query("session_id"); sessionIDStr != "" {
\t\tif sessionID, err := uuid.Parse(sessionIDStr); err == nil {
\t\t\tfilter.SessionID = &sessionID
\t\t}
\t}

\tif result := c.Query("validation_result"); result != "" {
\t\tfilter.ValidationResult = result
\t}

\tif dateFrom := c.Query("date_from"); dateFrom != "" {
\t\tfilter.DateFrom = &dateFrom
\t}

\tif dateTo := c.Query("date_to"); dateTo != "" {
\t\tfilter.DateTo = &dateTo
\t}
'''
    new_filters = '''\t// Optional filters are strict: malformed identifiers, outcomes or dates
\t// return 400 instead of broadening the result set silently.
\tsessionID, sessionIDErr := ParseOptionalUUIDQuery(c, "session_id")
\tif sessionIDErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": sessionIDErr.Error()})
\t\treturn
\t}
\tfilter.SessionID = sessionID

\tresult, resultErr := ParseEnumQuery(c, "validation_result", 32,
\t\t"valid", "not_found", "invalid_signature", "malformed_claims", "wrong_event",
\t\t"already_redeemed", "voided", "invalid_status")
\tif resultErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": resultErr.Error()})
\t\treturn
\t}
\tfilter.ValidationResult = result

\tdateFrom, dateFromErr := ParseDateOnlyQuery(c, "date_from")
\tdateTo, dateToErr := ParseDateOnlyQuery(c, "date_to")
\tif dateFromErr != nil || dateToErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "date filters must use YYYY-MM-DD"})
\t\treturn
\t}
\tif dateFrom != nil && dateTo != nil && *dateFrom > *dateTo {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "date_from cannot be after date_to"})
\t\treturn
\t}
\tfilter.DateFrom = dateFrom
\tfilter.DateTo = dateTo
'''
    text = replace(text, old_filters, new_filters, 1, "scanner history filters")
    old_manifest = '''\tpage, pageErr := strconv.Atoi(c.DefaultQuery("page", "1"))
\tlimit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "2000"))
\tif pageErr != nil || page < 1 || limitErr != nil || limit < 1 || limit > 5000 {
\t\tc.JSON(http.StatusBadRequest, gin.H{
\t\t\t"success": false,
\t\t\t"message": "page must be at least 1 and limit must be between 1 and 5000",
\t\t})
\t\treturn
\t}
'''
    new_manifest = '''\tpage, pageErr := ParseBoundedIntQuery(c, "page", 1, 1, 1_000_000)
\tlimit, limitErr := ParseBoundedIntQuery(c, "limit", 2000, 1, 5000)
\tif pageErr != nil || limitErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{
\t\t\t"success": false,
\t\t\t"message": "page must be at least 1 and limit must be between 1 and 5000",
\t\t})
\t\treturn
\t}
'''
    text = replace(text, old_manifest, new_manifest, 1, "scanner manifest pagination")
    write(path, text)


def update_organizer_handler() -> None:
    path = "backend/internal/interfaces/http/handlers/organizer_handler.go"
    text = read(path)
    text = replace(text, '"net/http"\n', '"net/http"\n\t"strings"\n', 1, "organizer strings import")
    text = replace(
        text,
        'Email    string `json:"email" binding:"required"`\n\t\tPassword string `json:"password" binding:"required"`',
        'Email    string `json:"email" binding:"required,email,max=254"`\n\t\tPassword string `json:"password" binding:"required,min=8,max=128"`',
        1,
        "organizer login tags",
    )
    text = replace(
        text,
        'CurrentPassword string `json:"current_password" binding:"required"`\n\t\tNewPassword     string `json:"new_password" binding:"required"`',
        'CurrentPassword string `json:"current_password" binding:"required,max=128"`\n\t\tNewPassword     string `json:"new_password" binding:"required,min=8,max=128"`',
        1,
        "organizer password tags",
    )
    old_list = '''\tif search := c.Query("search"); search != "" {
\t\tfilter.Search = search
\t}
\tif statusStr := c.Query("status"); statusStr != "" {
\t\tstatus := entities.EventStatus(statusStr)
\t\tfilter.Status = &status
\t}
'''
    new_list = '''\tsearch, searchErr := ParseBoundedStringQuery(c, "search", 200)
\tstatusStr, statusErr := ParseEnumQuery(c, "status", 32,
\t\t"draft", "published", "on_sale", "sold_out", "cancelled", "completed")
\tif searchErr != nil || statusErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid search or status filter"})
\t\treturn
\t}
\tfilter.Search = search
\tif statusStr != "" {
\t\tstatus := entities.EventStatus(statusStr)
\t\tfilter.Status = &status
\t}
'''
    text = replace(text, old_list, new_list, 1, "organizer list filters")

    create_fields = '''\t\tName          string     `json:"name" binding:"required"`
\t\tDescription   *string    `json:"description,omitempty"`
\t\tEventDate     time.Time  `json:"event_date" binding:"required"`
\t\tEventEndDate  *time.Time `json:"event_end_date,omitempty"`
\t\tDoorsOpen     *time.Time `json:"doors_open,omitempty"`
\t\tVenueName     string     `json:"venue_name" binding:"required"`
\t\tVenueAddress  string     `json:"venue_address" binding:"required"`
\t\tVenueCity     string     `json:"venue_city" binding:"required"`
\t\tVenueState    *string    `json:"venue_state,omitempty"`
\t\tVenueCountry  string     `json:"venue_country" binding:"required"`
\t\tVenueCapacity *int       `json:"venue_capacity,omitempty"`
\t\tEventImageURL *string    `json:"event_image_url,omitempty"`
\t\tPromoVideoURL *string    `json:"promo_video_url,omitempty"`
'''
    create_fields_new = '''\t\tName          string     `json:"name" binding:"required,min=1,max=200"`
\t\tDescription   *string    `json:"description,omitempty" binding:"omitempty,max=10000"`
\t\tEventDate     time.Time  `json:"event_date" binding:"required"`
\t\tEventEndDate  *time.Time `json:"event_end_date,omitempty"`
\t\tDoorsOpen     *time.Time `json:"doors_open,omitempty"`
\t\tVenueName     string     `json:"venue_name" binding:"required,min=1,max=200"`
\t\tVenueAddress  string     `json:"venue_address" binding:"required,min=1,max=500"`
\t\tVenueCity     string     `json:"venue_city" binding:"required,min=1,max=120"`
\t\tVenueState    *string    `json:"venue_state,omitempty" binding:"omitempty,max=120"`
\t\tVenueCountry  string     `json:"venue_country" binding:"required,min=2,max=120"`
\t\tVenueCapacity *int       `json:"venue_capacity,omitempty" binding:"omitempty,gt=0,lte=1000000"`
\t\tEventImageURL *string    `json:"event_image_url,omitempty" binding:"omitempty,max=2048"`
\t\tPromoVideoURL *string    `json:"promo_video_url,omitempty" binding:"omitempty,max=2048"`
'''
    text = replace(text, create_fields, create_fields_new, 1, "organizer create event fields")
    create_bind = '''\tif err := bindStrictJSON(c, &req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
\t\treturn
\t}

\tevent := entities.NewEvent'''
    create_bind_new = '''\tif err := bindStrictJSON(c, &req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
\t\treturn
\t}
\tif err := ValidateOptionalHTTPURL(req.EventImageURL); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_image_url"})
\t\treturn
\t}
\tif err := ValidateOptionalHTTPURL(req.PromoVideoURL); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid promo_video_url"})
\t\treturn
\t}
\treq.Name = strings.TrimSpace(req.Name)
\treq.VenueName = strings.TrimSpace(req.VenueName)
\treq.VenueAddress = strings.TrimSpace(req.VenueAddress)
\treq.VenueCity = strings.TrimSpace(req.VenueCity)
\treq.VenueCountry = strings.TrimSpace(req.VenueCountry)

\tevent := entities.NewEvent'''
    text = replace(text, create_bind, create_bind_new, 1, "organizer create event validation")

    update_fields = '''\t\tName          *string    `json:"name,omitempty"`
\t\tDescription   *string    `json:"description,omitempty"`
\t\tEventDate     *time.Time `json:"event_date,omitempty"`
\t\tEventEndDate  *time.Time `json:"event_end_date,omitempty"`
\t\tDoorsOpen     *time.Time `json:"doors_open,omitempty"`
\t\tVenueName     *string    `json:"venue_name,omitempty"`
\t\tVenueAddress  *string    `json:"venue_address,omitempty"`
\t\tVenueCity     *string    `json:"venue_city,omitempty"`
\t\tVenueState    *string    `json:"venue_state,omitempty"`
\t\tVenueCountry  *string    `json:"venue_country,omitempty"`
\t\tVenueCapacity *int       `json:"venue_capacity,omitempty"`
\t\tEventImageURL *string    `json:"event_image_url,omitempty"`
\t\tPromoVideoURL *string    `json:"promo_video_url,omitempty"`
\t\tSaleStart     *time.Time `json:"sale_start,omitempty"`
\t\tSaleEnd       *time.Time `json:"sale_end,omitempty"`
'''
    update_fields_new = '''\t\tName          *string    `json:"name,omitempty" binding:"omitempty,min=1,max=200"`
\t\tDescription   *string    `json:"description,omitempty" binding:"omitempty,max=10000"`
\t\tEventDate     *time.Time `json:"event_date,omitempty"`
\t\tEventEndDate  *time.Time `json:"event_end_date,omitempty"`
\t\tDoorsOpen     *time.Time `json:"doors_open,omitempty"`
\t\tVenueName     *string    `json:"venue_name,omitempty" binding:"omitempty,min=1,max=200"`
\t\tVenueAddress  *string    `json:"venue_address,omitempty" binding:"omitempty,min=1,max=500"`
\t\tVenueCity     *string    `json:"venue_city,omitempty" binding:"omitempty,min=1,max=120"`
\t\tVenueState    *string    `json:"venue_state,omitempty" binding:"omitempty,max=120"`
\t\tVenueCountry  *string    `json:"venue_country,omitempty" binding:"omitempty,min=2,max=120"`
\t\tVenueCapacity *int       `json:"venue_capacity,omitempty" binding:"omitempty,gt=0,lte=1000000"`
\t\tEventImageURL *string    `json:"event_image_url,omitempty" binding:"omitempty,max=2048"`
\t\tPromoVideoURL *string    `json:"promo_video_url,omitempty" binding:"omitempty,max=2048"`
\t\tSaleStart     *time.Time `json:"sale_start,omitempty"`
\t\tSaleEnd       *time.Time `json:"sale_end,omitempty"`
'''
    text = replace(text, update_fields, update_fields_new, 1, "organizer update event fields")
    update_bind = '''\tif err := bindStrictJSON(c, &req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
\t\treturn
\t}

\tif req.Name != nil {'''
    update_bind_new = '''\tif err := bindStrictJSON(c, &req); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "bad request"})
\t\treturn
\t}
\tif err := ValidateOptionalHTTPURL(req.EventImageURL); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_image_url"})
\t\treturn
\t}
\tif err := ValidateOptionalHTTPURL(req.PromoVideoURL); err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid promo_video_url"})
\t\treturn
\t}

\tif req.Name != nil {'''
    text = replace(text, update_bind, update_bind_new, 1, "organizer update event validation")

    tier_create = '''\t\tName        string     `json:"name" binding:"required"`
\t\tDescription *string    `json:"description,omitempty"`
\t\tPrice       float64    `json:"price" binding:"gte=0"`
\t\tQuota       int        `json:"quota" binding:"required,gt=0"`
\t\tMinPurchase int        `json:"min_per_order,omitempty"`
\t\tMaxPurchase int        `json:"max_per_order,omitempty"`
'''
    tier_create_new = '''\t\tName        string     `json:"name" binding:"required,min=1,max=120"`
\t\tDescription *string    `json:"description,omitempty" binding:"omitempty,max=2000"`
\t\tPrice       float64    `json:"price" binding:"gte=0,lte=100000000"`
\t\tQuota       int        `json:"quota" binding:"required,gt=0,lte=1000000"`
\t\tMinPurchase int        `json:"min_per_order,omitempty" binding:"omitempty,gte=1,lte=1000"`
\t\tMaxPurchase int        `json:"max_per_order,omitempty" binding:"omitempty,gte=1,lte=1000"`
'''
    text = replace(text, tier_create, tier_create_new, 1, "organizer tier create fields")
    tier_defaults = '''\tmaxPurchase := req.MaxPurchase
\tif maxPurchase <= 0 {
\t\tmaxPurchase = 10
\t}
\ttier := &entities.TicketTier{'''
    tier_defaults_new = '''\tmaxPurchase := req.MaxPurchase
\tif maxPurchase <= 0 {
\t\tmaxPurchase = 10
\t}
\tif minPurchase > maxPurchase {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "min_per_order cannot exceed max_per_order"})
\t\treturn
\t}
\tif req.SaleStart != nil && req.SaleEnd != nil && req.SaleEnd.Before(*req.SaleStart) {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "sale_end cannot be before sale_start"})
\t\treturn
\t}
\ttier := &entities.TicketTier{'''
    text = replace(text, tier_defaults, tier_defaults_new, 1, "organizer tier cross fields")
    write(path, text)


def main() -> None:
    update_common()
    update_scanner_entities()
    update_scanner_handler()
    update_organizer_handler()
    print("endpoint validation batch 2 applied")


if __name__ == "__main__":
    main()
