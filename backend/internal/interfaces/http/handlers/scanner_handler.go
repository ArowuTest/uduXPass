package handlers

import (
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/usecases/scanner"
	"github.com/uduxpass/backend/internal/usecases/sessions"
)

// serialTicketCodePattern matches a human-typed ticket serial (TIX-xxxxxx-xxxxxx
// / UDUX-...), as opposed to a scanned signed-QR JWT. Redeeming by serial bypasses
// the QR signature, so it is treated as MANUAL ENTRY and gated on the
// manual_entry permission (see requireManualEntryForSerial).
var serialTicketCodePattern = regexp.MustCompile(`(?i)^(?:TIX|UDUX)-[A-Z0-9]{6}-[A-Z0-9]{6}$`)

// isSerialTicketCode reports whether a ticket code is a plain serial (not a signed
// QR JWT). Only serials trigger the unsigned serial-lookup path in the service.
func isSerialTicketCode(code string) bool {
	return serialTicketCodePattern.MatchString(strings.TrimSpace(code))
}

// scannerHasManualEntry reports whether the authenticated scanner holds the
// manual_entry permission (set in gin context by the auth middleware).
func scannerHasManualEntry(c *gin.Context) bool {
	raw, _ := c.Get("scanner_permissions")
	perms, _ := raw.([]string)
	for _, p := range perms {
		if p == string(entities.ScannerPermissionManualEntry) {
			return true
		}
	}
	return false
}

// ScannerHandler handles scanner-related HTTP requests
type ScannerHandler struct {
	scannerService  *scanner.ScannerAuthService
	repoManager     repositories.RepositoryManager
	refreshSessions *sessions.Store
}

// NewScannerHandler creates a new scanner handler
func NewScannerHandler(scannerService *scanner.ScannerAuthService, repoManager repositories.RepositoryManager, refreshSessions *sessions.Store) *ScannerHandler {
	return &ScannerHandler{scannerService: scannerService, repoManager: repoManager, refreshSessions: refreshSessions}
}

// Login handles scanner authentication
func (h *ScannerHandler) Login(c *gin.Context) {
	var req entities.ScannerLoginRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request format",
			"error":   "request body is invalid",
		})
		return
	}

	req.Username = strings.TrimSpace(req.Username)

	// Get client IP and user agent for audit logging
	clientIP := c.ClientIP()
	userAgent := c.GetHeader("User-Agent")

	// Attempt authentication
	response, err := h.scannerService.Login(c.Request.Context(), req.Username, req.Password, clientIP, userAgent)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Authentication failed",
			"error":   "invalid credentials",
		})
		return
	}

	if !response.Success {
		c.JSON(http.StatusUnauthorized, response)
		return
	}

	if err := h.refreshSessions.Issue(c.Request.Context(), sessions.PrincipalScanner, response.Scanner.ID, response.RefreshToken, clientIP, userAgent); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Could not create session"})
		return
	}
	c.JSON(http.StatusOK, response)
}

// RefreshToken handles token refresh
func (h *ScannerHandler) RefreshToken(c *gin.Context) {
	refreshToken := strings.TrimSpace(c.GetHeader("X-Refresh-Token"))
	if len(refreshToken) < 32 || len(refreshToken) > 8192 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Refresh token is required",
		})
		return
	}

	response, err := h.scannerService.RefreshToken(c.Request.Context(), refreshToken)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Token refresh failed",
			"error":   "invalid refresh token",
		})
		return
	}

	if !response.Success || response.Scanner == nil {
		c.JSON(http.StatusUnauthorized, response)
		return
	}
	if err := h.refreshSessions.Rotate(c.Request.Context(), sessions.PrincipalScanner, response.Scanner.ID, refreshToken, response.RefreshToken, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Invalid or reused refresh token"})
		return
	}
	c.JSON(http.StatusOK, response)
}

// Logout handles scanner logout
func (h *ScannerHandler) Logout(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	parsedScannerID := scannerID.(uuid.UUID)
	if err := h.refreshSessions.RevokePrincipal(c.Request.Context(), sessions.PrincipalScanner, parsedScannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Session revocation failed"})
		return
	}
	err := h.scannerService.Logout(c.Request.Context(), parsedScannerID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Logout failed",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Logged out successfully",
	})
}

// GetProfile returns the scanner's profile information
func (h *ScannerHandler) GetProfile(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	scanner, err := h.repoManager.ScannerUsers().GetByID(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to get scanner profile",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    scanner,
	})
}

// GetAssignedEvents returns events assigned to the scanner
func (h *ScannerHandler) GetAssignedEvents(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	events, err := h.repoManager.ScannerUsers().GetAssignedEvents(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to get assigned events",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"events": events,
		},
	})
}

// StartSession starts a new scanning session
func (h *ScannerHandler) StartSession(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	var req entities.ScannerSessionStartRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request format",
			"error":   "request body is invalid",
		})
		return
	}

	session, err := h.scannerService.StartSession(c.Request.Context(), scannerID.(uuid.UUID), req.EventID)
	if err != nil {
		// Business rule violations (not assigned, already active, etc.) return 403
		// rather than 500 to give the client actionable feedback.
		errMsg := err.Error()
		if strings.Contains(errMsg, "not assigned") || strings.Contains(errMsg, "already active") {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": errMsg,
			})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to start session",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusCreated, gin.H{
		"success": true,
		"data":    session,
		"message": "Session started successfully",
	})
}

// EndSession ends the current scanning session
func (h *ScannerHandler) EndSession(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	// Get active session
	session, err := h.repoManager.ScannerUsers().GetActiveSession(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"success": false,
			"message": "No active session found",
		})
		return
	}

	err = h.scannerService.EndSession(c.Request.Context(), session.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to end session",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Session ended successfully",
	})
}

// ValidateTicket validates a ticket and records the scan
func (h *ScannerHandler) ValidateTicket(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	var req entities.TicketValidationRequest
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request format",
			"error":   "request body is invalid",
		})
		return
	}

	// Get active session
	session, err := h.repoManager.ScannerUsers().GetActiveSession(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "No active scanning session. Please start a session first.",
		})
		return
	}

	// Parse event ID
	eventID, err := uuid.Parse(req.EventID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid event ID format",
		})
		return
	}

	// Redeeming by serial number bypasses the signed-QR check, so it is manual
	// entry: require the manual_entry permission. Scanning a signed QR is unaffected.
	if isSerialTicketCode(req.TicketCode) && !scannerHasManualEntry(c) {
		c.JSON(http.StatusForbidden, gin.H{
			"success":             false,
			"message":             "Manual serial-number entry requires the manual_entry permission. Scan the QR code instead.",
			"required_permission": string(entities.ScannerPermissionManualEntry),
		})
		return
	}

	response, err := h.scannerService.ValidateTicket(c.Request.Context(), scannerID.(uuid.UUID), session.ID, eventID, req.TicketCode, req.Notes)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Ticket validation failed",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusOK, response)
}

// GetStats returns scanner statistics
func (h *ScannerHandler) GetStats(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	// Optional event ID filter — malformed identifiers are client errors, not
	// a reason to silently return unfiltered statistics.
	eventID, eventIDErr := ParseOptionalUUIDQuery(c, "event_id")
	if eventIDErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": eventIDErr.Error()})
		return
	}

	stats, err := h.repoManager.ScannerUsers().GetScannerStats(c.Request.Context(), scannerID.(uuid.UUID), eventID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to get scanner statistics",
			"error":   "request could not be completed",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    stats,
	})
}

// GetValidationHistory returns ticket validation history
func (h *ScannerHandler) GetValidationHistory(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	// Parse pagination parameters
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 20, 100, 10_000)
	cursor, cursorErr := ParseCursorQuery(c, "scanner-validations")
	keyset := cursor != nil || c.Query("pagination") == "cursor"
	if paginationErr != nil || cursorErr != nil || (keyset && page != 1) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "page or limit is invalid"})
		return
	}

	scannerUUID := scannerID.(uuid.UUID)
	filter := &repositories.TicketValidationFilter{
		BaseFilter: repositories.BaseFilter{
			Page:   page,
			Limit:  limit,
			Cursor: cursor,
			Keyset: keyset,
		},
		ScannerID: &scannerUUID,
	}

	// Optional filters are strict: malformed identifiers, outcomes or dates
	// return 400 instead of broadening the result set silently.
	sessionID, sessionIDErr := ParseOptionalUUIDQuery(c, "session_id")
	if sessionIDErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": sessionIDErr.Error()})
		return
	}
	filter.SessionID = sessionID

	result, resultErr := ParseEnumQuery(c, "validation_result", 32,
		"valid", "not_found", "invalid_signature", "malformed_claims", "wrong_event",
		"already_redeemed", "voided", "invalid_status")
	if resultErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": resultErr.Error()})
		return
	}
	filter.ValidationResult = result

	dateFrom, dateFromErr := ParseDateOnlyQuery(c, "date_from")
	dateTo, dateToErr := ParseDateOnlyQuery(c, "date_to")
	if dateFromErr != nil || dateToErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "date filters must use YYYY-MM-DD"})
		return
	}
	if dateFrom != nil && dateTo != nil && *dateFrom > *dateTo {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "date_from cannot be after date_to"})
		return
	}
	filter.DateFrom = dateFrom
	filter.DateTo = dateTo

	validations, pagination, err := h.repoManager.ScannerUsers().GetValidationHistory(c.Request.Context(), scannerID.(uuid.UUID), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": "Failed to get validation history",
			"error":   "request could not be completed",
		})
		return
	}
	if pagination.HasMore && len(validations) > 0 {
		last := validations[len(validations)-1]
		pagination.NextCursor = EncodeCursor("scanner-validations", last.ValidationTimestamp, last.ID)
	}

	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"data":       validations,
		"pagination": pagination,
	})
}

// GetCurrentSession returns the current active session
func (h *ScannerHandler) GetCurrentSession(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{
			"success": false,
			"message": "Scanner not authenticated",
		})
		return
	}

	session, err := h.repoManager.ScannerUsers().GetActiveSession(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil {
		// No active session is a valid state - return 200 with null data
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data":    nil,
			"message": "No active session",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    session,
	})
}

// GetEventManifest returns one bounded page of an assigned event's offline
// validation manifest. The PWA stages pages in IndexedDB and activates the new
// snapshot only after every page is present, avoiding one unbounded response and
// preserving the previous complete cache if a download fails midway.
func (h *ScannerHandler) GetEventManifest(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
		return
	}

	eventID, err := uuid.Parse(c.Param("eventId"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid event ID format"})
		return
	}

	assigned, err := h.repoManager.ScannerUsers().GetAssignedEvents(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to check event assignment"})
		return
	}
	isAssigned := false
	for _, event := range assigned {
		if event.EventID == eventID {
			isAssigned = true
			break
		}
	}
	if !isAssigned {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "Scanner is not assigned to this event"})
		return
	}

	page, limit, paginationErr := ParsePaginationQuery(c, 1, 2000, 5000, 10_000)
	if paginationErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "page must be at least 1 and limit must be between 1 and 5000",
		})
		return
	}

	type manifestTicket struct {
		TicketID     string `json:"ticket_id"`
		SerialNumber string `json:"serial_number"`
		Status       string `json:"status"`
	}
	filter := repositories.TicketFilter{BaseFilter: repositories.BaseFilter{Page: page, Limit: limit}}
	list, pagination, err := h.repoManager.Tickets().GetByEvent(c.Request.Context(), eventID, filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to load tickets"})
		return
	}
	if pagination == nil {
		pagination = repositories.NewPaginationResult(page, limit, len(list))
	}
	tickets := make([]manifestTicket, 0, len(list))
	for _, ticket := range list {
		tickets = append(tickets, manifestTicket{
			TicketID:     ticket.ID.String(),
			SerialNumber: ticket.SerialNumber,
			Status:       string(ticket.Status),
		})
	}

	publicKey := h.scannerService.TicketPublicKeyPEM()
	if publicKey == "" {
		publicKey = os.Getenv("TICKET_JWT_PUBLIC_KEY_PEM")
	}
	if strings.TrimSpace(publicKey) == "" {
		c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "Offline ticket verification is not configured"})
		return
	}

	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"event_id":       eventID.String(),
			"public_key_pem": publicKey,
			"tickets":        tickets,
			"generated_at":   time.Now().UTC(),
			"page":           pagination.Page,
			"limit":          pagination.Limit,
			"total":          pagination.Total,
			"total_pages":    pagination.TotalPages,
			"has_next":       pagination.HasNext,
		},
	})
}

// ValidateBatch applies a set of offline-captured validations idempotently. Each item
// carries a device-generated client_validation_id (dedup key) and the original on-device
// timestamp. Results are returned per item so the client can clear its sync queue.
func (h *ScannerHandler) ValidateBatch(c *gin.Context) {
	scannerID, exists := c.Get("scanner_id")
	if !exists {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
		return
	}

	var req struct {
		Validations []struct {
			ClientValidationID string    `json:"client_validation_id" binding:"required"`
			TicketCode         string    `json:"ticket_code" binding:"required"`
			EventID            string    `json:"event_id" binding:"required"`
			ValidatedAt        time.Time `json:"validated_at"`
			Notes              *string   `json:"notes"`
		} `json:"validations" binding:"required"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request format", "error": "request body is invalid"})
		return
	}
	if len(req.Validations) == 0 || len(req.Validations) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "validations must contain between 1 and 200 items"})
		return
	}

	// Offline validations attach to the scanner's current session for the audit FK.
	session, err := h.repoManager.ScannerUsers().GetActiveSession(c.Request.Context(), scannerID.(uuid.UUID))
	if err != nil || session == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "No active scanning session. Start a session before syncing offline scans."})
		return
	}

	type itemResult struct {
		ClientValidationID string `json:"client_validation_id"`
		Valid              bool   `json:"valid"`
		AlreadyValidated   bool   `json:"already_validated"`
		Message            string `json:"message"`
	}
	allowSerial := scannerHasManualEntry(c)
	results := make([]itemResult, 0, len(req.Validations))
	for _, item := range req.Validations {
		// client_validation_id cap matches the DB column (varchar(64)); a 65-128 char
		// id would otherwise pass here and then fail at INSERT, so the item could
		// never sync and the offline scan would be lost.
		if len(item.ClientValidationID) > 64 || len(item.TicketCode) > 8192 || (item.Notes != nil && len(*item.Notes) > 500) {
			results = append(results, itemResult{item.ClientValidationID, false, false, "validation item exceeds permitted size"})
			continue
		}
		// A queued serial-code scan is manual entry; reject it on sync unless the
		// scanner holds manual_entry (mirrors the online single-scan gate).
		if isSerialTicketCode(item.TicketCode) && !allowSerial {
			results = append(results, itemResult{item.ClientValidationID, false, false, "manual serial entry not permitted for this scanner"})
			continue
		}
		eventID, perr := uuid.Parse(item.EventID)
		if perr != nil {
			results = append(results, itemResult{item.ClientValidationID, false, false, "invalid event id"})
			continue
		}
		occurredAt := item.ValidatedAt
		if occurredAt.IsZero() {
			occurredAt = time.Now()
		}
		cid := item.ClientValidationID
		resp, verr := h.scannerService.ValidateTicketWithMeta(
			c.Request.Context(), scannerID.(uuid.UUID), session.ID, eventID,
			item.TicketCode, item.Notes, occurredAt, true, &cid,
		)
		if verr != nil {
			results = append(results, itemResult{item.ClientValidationID, false, false, "server error"})
			continue
		}
		results = append(results, itemResult{
			ClientValidationID: item.ClientValidationID,
			Valid:              resp.Valid,
			AlreadyValidated:   resp.AlreadyValidated,
			Message:            resp.Message,
		})
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"results": results}})
}
