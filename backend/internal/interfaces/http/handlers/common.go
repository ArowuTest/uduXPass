package handlers

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type cursorEnvelope struct {
	Version int       `json:"v"`
	Kind    string    `json:"k"`
	Time    time.Time `json:"t"`
	ID      uuid.UUID `json:"i"`
}

// ParseCursorQuery decodes an opaque, versioned cursor and binds it to an
// endpoint kind so cursors cannot accidentally be reused across list APIs.
func ParseCursorQuery(c *gin.Context, kind string) (*repositories.CursorPosition, error) {
	raw := c.Query("cursor")
	if raw == "" {
		return nil, nil
	}
	if len(raw) > 512 {
		return nil, fmt.Errorf("cursor is too long")
	}
	payload, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid cursor encoding")
	}
	var envelope cursorEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil || envelope.Version != 1 || envelope.Kind != kind || envelope.Time.IsZero() || envelope.ID == uuid.Nil {
		return nil, fmt.Errorf("invalid cursor")
	}
	return &repositories.CursorPosition{Time: envelope.Time.UTC(), ID: envelope.ID}, nil
}

func EncodeCursor(kind string, at time.Time, id uuid.UUID) string {
	payload, _ := json.Marshal(cursorEnvelope{Version: 1, Kind: kind, Time: at.UTC(), ID: id})
	return base64.RawURLEncoding.EncodeToString(payload)
}

var validate *validator.Validate

func init() {
	validate = validator.New()
}

// validateStruct validates a struct using the validator package
func validateStruct(s interface{}) error {
	return validate.Struct(s)
}

const (
	DefaultJSONBodyLimit int64 = 4 * 1024 * 1024
	WebhookBodyLimit     int64 = 1 * 1024 * 1024
	// Backwards-compatible name retained for existing tests.
	sensitiveJSONBodyLimit = DefaultJSONBodyLimit
)

func decodeSingleJSON(c *gin.Context, destination any, rejectUnknown bool) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, DefaultJSONBodyLimit)
	decoder := json.NewDecoder(c.Request.Body)
	if rejectUnknown {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("request body must contain exactly one JSON value")
		}
		return err
	}
	return nil
}

// bindStrictJSON is the authoritative binder for fixed-schema
// authentication, payment and privileged mutation requests.
func bindStrictJSON(c *gin.Context, destination any) error {
	if err := decodeSingleJSON(c, destination, true); err != nil {
		return err
	}
	if binding.Validator != nil {
		if err := binding.Validator.ValidateStruct(destination); err != nil {
			return err
		}
	}
	return validateStruct(destination)
}

func BindStrictJSON(c *gin.Context, destination any) error {
	return bindStrictJSON(c, destination)
}

// BindOptionalStrictJSON accepts an absent body, but applies the complete strict
// contract whenever a body is present. It is used only by compatibility endpoints
// whose credential may arrive in a cookie/header instead of JSON.
func BindOptionalStrictJSON(c *gin.Context, destination any) error {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return nil
	}
	return bindStrictJSON(c, destination)
}

// ReadBoundedBody is the only approved raw-body reader for signed webhooks and
// request peeking. It prevents allocation before a size decision is made.
func ReadBoundedBody(c *gin.Context, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("body limit must be positive")
	}
	limitedBody := http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	c.Request.Body = limitedBody
	return io.ReadAll(limitedBody)
}

// ParseBoundedIntQuery parses the entire query value and enforces inclusive
// bounds. Numeric prefixes such as "10junk" and silent defaulting are rejected.
func ParseBoundedIntQuery(c *gin.Context, name string, defaultValue, minimum, maximum int) (int, error) {
	raw, exists := c.GetQuery(name)
	if !exists {
		return defaultValue, nil
	}
	raw = strings.TrimSpace(raw)
	value, err := strconv.Atoi(raw)
	if err != nil || value < minimum || (maximum > 0 && value > maximum) {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", name, minimum, maximum)
	}
	return value, nil
}

// ParsePaginationQuery validates page and limit together so an individually valid
// pair cannot produce an abusive SQL OFFSET. The maximum offset is expressed in
// rows, which keeps the protection stable when an endpoint changes its page size.
func ParsePaginationQuery(c *gin.Context, defaultPage, defaultLimit, maximumLimit, maximumOffset int) (int, int, error) {
	limit, err := ParseBoundedIntQuery(c, "limit", defaultLimit, 1, maximumLimit)
	if err != nil {
		return 0, 0, err
	}
	if maximumOffset < 0 {
		return 0, 0, fmt.Errorf("maximum pagination offset must not be negative")
	}
	maximumPage := maximumOffset/limit + 1
	page, err := ParseBoundedIntQuery(c, "page", defaultPage, 1, maximumPage)
	if err != nil {
		return 0, 0, err
	}
	return page, limit, nil
}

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

// ParseOptionalDateQuery returns an optional validated date at UTC midnight.
func ParseOptionalDateQuery(c *gin.Context, name string) (*time.Time, error) {
	value, err := ParseDateOnlyQuery(c, name)
	if err != nil || value == nil {
		return nil, err
	}
	parsed, err := time.Parse("2006-01-02", *value)
	if err != nil {
		return nil, fmt.Errorf("%s must use YYYY-MM-DD", name)
	}
	return &parsed, nil
}

// ParseDateRangeQuery validates an optional date range and applies defaults for
// omitted bounds. The range is inclusive and must not run backwards.
func ParseDateRangeQuery(c *gin.Context, startName, endName string, defaultStart, defaultEnd time.Time) (time.Time, time.Time, error) {
	start, err := ParseOptionalDateQuery(c, startName)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end, err := ParseOptionalDateQuery(c, endName)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if start != nil {
		defaultStart = *start
	}
	if end != nil {
		defaultEnd = *end
	}
	if defaultStart.After(defaultEnd) {
		return time.Time{}, time.Time{}, fmt.Errorf("%s cannot be after %s", startName, endName)
	}
	return defaultStart, defaultEnd, nil
}

// ParseOptionalBoolQuery accepts only the canonical true/false spellings.
func ParseOptionalBoolQuery(c *gin.Context, name string) (*bool, error) {
	value, err := ParseBoundedStringQuery(c, name, 5)
	if err != nil || value == "" {
		return nil, err
	}
	var parsed bool
	switch value {
	case "true":
		parsed = true
	case "false":
		parsed = false
	default:
		return nil, fmt.Errorf("%s must be true or false", name)
	}
	return &parsed, nil
}

// ParseOptionalEmailQuery validates and bounds an optional email filter.
func ParseOptionalEmailQuery(c *gin.Context, name string) (*string, error) {
	value, err := ParseBoundedStringQuery(c, name, 254)
	if err != nil || value == "" {
		return nil, err
	}
	if err := validate.Var(value, "email,max=254"); err != nil {
		return nil, fmt.Errorf("%s must be a valid email address", name)
	}
	return &value, nil
}

// ParseRequiredUUIDQuery validates a required UUID query parameter.
func ParseRequiredUUIDQuery(c *gin.Context, name string) (uuid.UUID, error) {
	value, err := ParseOptionalUUIDQuery(c, name)
	if err != nil {
		return uuid.Nil, err
	}
	if value == nil {
		return uuid.Nil, fmt.Errorf("%s is required", name)
	}
	return *value, nil
}

// DecodeSingleJSONBytes applies the one-value JSON contract to an already
// bounded byte slice. Webhook maps permit dynamic keys; fixed schemas may reject
// unknown fields.
func DecodeSingleJSONBytes(body []byte, destination any, rejectUnknown bool) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if rejectUnknown {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("request body must contain exactly one JSON value")
		}
		return err
	}
	return nil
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

// ValidateTrustedHTTPURL requires an absolute HTTP(S) URL on the same origin as
// the configured application base. It prevents payment callback open redirects.
func ValidateTrustedHTTPURL(value, trustedBase string) error {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(trustedBase) == "" {
		return fmt.Errorf("URL and trusted base are required")
	}
	candidate, err := url.ParseRequestURI(strings.TrimSpace(value))
	if err != nil || candidate.Host == "" || candidate.User != nil || (candidate.Scheme != "http" && candidate.Scheme != "https") {
		return fmt.Errorf("URL must be an absolute HTTP or HTTPS URL without credentials")
	}
	trusted, err := url.ParseRequestURI(strings.TrimSpace(trustedBase))
	if err != nil || trusted.Host == "" || trusted.User != nil || (trusted.Scheme != "http" && trusted.Scheme != "https") {
		return fmt.Errorf("trusted base URL is invalid")
	}
	if !strings.EqualFold(candidate.Scheme, trusted.Scheme) || !strings.EqualFold(candidate.Host, trusted.Host) {
		return fmt.Errorf("URL must use the trusted application origin")
	}
	return nil
}

// ValidatePaymentCustomerFields bounds browser-supplied identity fields. Empty
// fields are allowed because the authenticated order is the authoritative source.
func ValidatePaymentCustomerFields(email, phone, firstName, lastName string) error {
	if len(email) > 254 || len(phone) > 32 || len(firstName) > 100 || len(lastName) > 100 {
		return fmt.Errorf("customer information exceeds allowed length")
	}
	if email != "" && validate.Var(email, "email,max=254") != nil {
		return fmt.Errorf("customer email is invalid")
	}
	return nil
}

// ValidateProviderReference bounds an opaque payment-provider reference and
// permits only the conservative characters used by supported providers.
func ValidateProviderReference(value string) error {
	value = strings.TrimSpace(value)
	if len(value) == 0 || len(value) > 128 {
		return fmt.Errorf("payment reference must contain between 1 and 128 characters")
	}
	for _, char := range value {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return fmt.Errorf("payment reference contains unsupported characters")
	}
	return nil
}

// BindStringMapJSON preserves the intentionally dynamic admin-settings
// contract while retaining body limits, one-value decoding and strict
// string values. The settings registry validates every submitted key.
func BindStringMapJSON(c *gin.Context, destination *map[string]string) error {
	if destination == nil {
		return fmt.Errorf("destination is required")
	}
	// A null decoded into a Go string silently becomes "". Only an explicit
	// empty string may clear an optional setting such as the queue list.
	var raw map[string]*string
	if err := decodeSingleJSON(c, &raw, false); err != nil {
		return err
	}
	if raw == nil {
		return fmt.Errorf("settings object is required")
	}
	values := make(map[string]string, len(raw))
	for key, value := range raw {
		if value == nil {
			return fmt.Errorf("settings values must be strings")
		}
		values[key] = *value
	}
	*destination = values
	return nil
}

// handleError handles different types of errors and returns appropriate HTTP responses
func handleError(c *gin.Context, err error) {
	switch e := err.(type) {
	case *entities.ValidationError:
		c.JSON(http.StatusBadRequest, gin.H{
			"error":   "Validation error",
			"field":   e.Field,
			"message": e.Message,
		})
	case *entities.NotFoundError:
		c.JSON(http.StatusNotFound, gin.H{
			"error":    "Resource not found",
			"resource": e.Resource,
		})
	case *entities.ConflictError:
		c.JSON(http.StatusConflict, gin.H{
			"error":   "Conflict",
			"message": e.Message,
		})
	case *entities.BusinessRuleError:
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"error":   "Business rule violation",
			"message": e.Message,
		})
	default:
		// Check for specific error types
		if errors.Is(err, entities.ErrInsufficientInventory) || errors.Is(err, entities.ErrInsufficientTickets) {
			c.JSON(http.StatusConflict, gin.H{
				"error":   "Insufficient inventory",
				"message": "Not enough tickets are available for this request",
			})
			return
		}
		if errors.Is(err, entities.ErrEventCapacityExceeded) {
			c.JSON(http.StatusConflict, gin.H{
				"error":   "Event capacity exceeded",
				"message": "The event's physical venue capacity cannot accommodate this request",
			})
			return
		}
		if errors.Is(err, entities.ErrTicketTierCapacityCommitted) {
			c.JSON(http.StatusConflict, gin.H{
				"error":   "Ticket tier capacity conflict",
				"message": "The tier quota cannot be reduced below already sold or reserved inventory",
			})
			return
		}

		// Bug #5 fix: ErrInvalidCredentials must return 401, not 500
		if errors.Is(err, entities.ErrInvalidCredentials) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Unauthorized",
				"message": "invalid credentials",
			})
			return
		}

		if errors.Is(err, entities.ErrTOTPRequired) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "TOTP required",
				"message": "Enter the 6-digit code from your authenticator app",
				"code":    "TOTP_REQUIRED",
			})
			return
		}

		if errors.Is(err, entities.ErrInvalidTOTP) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error":   "Invalid TOTP",
				"message": "The authenticator code is incorrect",
				"code":    "INVALID_TOTP",
			})
			return
		}

		// Sentinel not-found errors — return 404 instead of 500
		notFoundSentinels := []error{
			entities.ErrNotFoundError,
			entities.ErrUserNotFound,
			entities.ErrAdminNotFound,
			entities.ErrEventNotFound,
			entities.ErrTicketNotFound,
			entities.ErrOrderNotFound,
			entities.ErrPaymentNotFound,
			entities.ErrOrganizerNotFound,
			entities.ErrTourNotFound,
			entities.ErrTicketTierNotFound,
			entities.ErrOTPNotFound,
			entities.ErrOTPTokenNotFound,
			entities.ErrScannerNotFound,
			entities.ErrInventoryHoldNotFound,
		}
		for _, sentinel := range notFoundSentinels {
			if errors.Is(err, sentinel) {
				c.JSON(http.StatusNotFound, gin.H{
					"error":   "Resource not found",
					"message": err.Error(),
				})
				return
			}
		}

		// Only expose the known event state, never wrapped database errors.
		for _, state := range []error{entities.ErrEventNotActive, entities.ErrEventSalePending, entities.ErrEventExpired} {
			if errors.Is(err, state) {
				c.JSON(http.StatusUnprocessableEntity, gin.H{
					"error":   "Tickets are not currently on sale for this event.",
					"message": state.Error(),
				})
				return
			}
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error":   "Internal server error",
			"message": "The request could not be completed",
		})
	}
}

// ErrorResponse represents an error response
type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

// SuccessResponse represents a success response
type SuccessResponse struct {
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}
