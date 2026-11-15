package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/usecases/scanner"
	"github.com/uduxpass/backend/internal/usecases/sessions"
)

// Human-entered serials are recognized by the Ticket domain so the API and
// Scanner use exactly the same current/legacy compatibility rules.
// isSerialTicketCode reports whether a ticket code is a plain serial (not a signed
// QR JWT). Only serials trigger the unsigned serial-lookup path in the service.
func isSerialTicketCode(code string) bool {
	return entities.IsSupportedTicketSerial(code)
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
	scannerService   *scanner.ScannerAuthService
	offlineAuthority *scanner.OfflineAuthorityService
	deviceAuthority  *scanner.DeviceAuthorityService
	repoManager      repositories.RepositoryManager
	refreshSessions  *sessions.Store
}

// NewScannerHandler creates a new scanner handler
func NewScannerHandler(scannerService *scanner.ScannerAuthService, repoManager repositories.RepositoryManager, refreshSessions *sessions.Store) *ScannerHandler {
	return &ScannerHandler{scannerService: scannerService, repoManager: repoManager, refreshSessions: refreshSessions}
}

func (h *ScannerHandler) SetOfflineAuthorityService(service *scanner.OfflineAuthorityService) {
	h.offlineAuthority = service
}

func (h *ScannerHandler) SetDeviceAuthorityService(service *scanner.DeviceAuthorityService) {
	h.deviceAuthority = service
}

func (h *ScannerHandler) RevokeOfflineAuthority(ctx context.Context, scannerID uuid.UUID) error {
	if h.offlineAuthority == nil {
		return scanner.ErrOfflineAuthorityUnavailable
	}
	return h.offlineAuthority.Revoke(ctx, scannerID)
}

func scannerDeviceProofFromHeaders(c *gin.Context) scanner.ScannerDeviceProof {
	return scanner.ScannerDeviceProof{
		DeviceID:  strings.TrimSpace(c.GetHeader("X-Scanner-Device-Id")),
		Timestamp: strings.TrimSpace(c.GetHeader("X-Scanner-Device-Time")),
		Nonce:     strings.TrimSpace(c.GetHeader("X-Scanner-Device-Nonce")),
		Signature: strings.TrimSpace(c.GetHeader("X-Scanner-Device-Signature")),
	}
}

func scannerManifestDeviceSubject(eventID uuid.UUID, page, limit int, leaseToken string) string {
	lease := strings.TrimSpace(leaseToken)
	if lease == "" {
		lease = "-"
	}
	return fmt.Sprintf("event=%s&page=%d&limit=%d&lease=%s", eventID, page, limit, lease)
}

func scannerReconcileDeviceSubject(sessionID, manifestID uuid.UUID, leaseToken string) string {
	return fmt.Sprintf("session=%s&manifest=%s&lease=%s", sessionID, manifestID, strings.TrimSpace(leaseToken))
}

func scannerUUIDContext(c *gin.Context, key string) (uuid.UUID, bool) {
	raw, exists := c.Get(key)
	if !exists {
		return uuid.Nil, false
	}
	switch value := raw.(type) {
	case uuid.UUID:
		return value, value != uuid.Nil
	case string:
		id, err := uuid.Parse(strings.TrimSpace(value))
		return id, err == nil && id != uuid.Nil
	default:
		return uuid.Nil, false
	}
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
	if err := h.RevokeOfflineAuthority(c.Request.Context(), parsedScannerID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Offline Scanner revocation failed"})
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
func offlineAuthorityHTTPFailure(c *gin.Context, err error) {
	status := http.StatusServiceUnavailable
	switch {
	case errors.Is(err, scanner.ErrOfflineReplayConflict):
		status = http.StatusConflict
	case errors.Is(err, scanner.ErrOfflineAuthorityDenied), errors.Is(err, scanner.ErrOfflineInvalidLease), errors.Is(err, repositories.ErrScannerAuthorityDenied):
		status = http.StatusForbidden
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(status, gin.H{
		"success": false,
		"message": "Scanner offline authority was not confirmed",
		"error":   "offline authority denied or unavailable",
	})
}

// RegisterDevice registers the current Scanner browser/device Ed25519 public
// key. Registration is deliberately PENDING until an authorised Admin approves it.
func (h *ScannerHandler) RegisterDevice(c *gin.Context) {
	scannerID, ok := scannerUUIDContext(c, "scanner_id")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
		return
	}
	if h.deviceAuthority == nil {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	var req struct {
		PublicKey string `json:"public_key" binding:"required"`
		Label     string `json:"label"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "valid device public_key is required"})
		return
	}
	device, err := h.deviceAuthority.Register(c.Request.Context(), scannerID, req.PublicKey, req.Label)
	if err != nil {
		offlineAuthorityHTTPFailure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": gin.H{
		"id": device.ID, "scanner_id": device.ScannerID, "label": device.Label,
		"status": device.Status, "fingerprint": device.FingerprintHex(), "created_at": device.CreatedAt,
	}})
}

// scannerDevicePublicResponse returns only reviewable public device metadata. The
// Ed25519 private key never leaves the device, and the public key is not
// necessary for Admin approval. Fingerprint is essential for client-side
// verification that a signed manifest belongs to this approved key.
func scannerDevicePublicResponse(device *entities.ScannerDevice) gin.H {
	return gin.H{
		"id":          device.ID,
		"scanner_id":  device.ScannerID,
		"label":       device.Label,
		"status":      device.Status,
		"fingerprint": device.FingerprintHex(),
		"created_at":  device.CreatedAt,
		"approved_at": device.ApprovedAt,
		"revoked_at":  device.RevokedAt,
	}
}

func scannerDevicePublicList(devices []*entities.ScannerDevice) []gin.H {
	out := make([]gin.H, 0, len(devices))
	for _, device := range devices {
		if device != nil {
			out = append(out, scannerDevicePublicResponse(device))
		}
	}
	return out
}

func (h *ScannerHandler) ListDevices(c *gin.Context) {
	scannerID, ok := scannerUUIDContext(c, "scanner_id")
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
		return
	}
	if h.deviceAuthority == nil {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	devices, err := h.deviceAuthority.List(c.Request.Context(), scannerID)
	if err != nil {
		offlineAuthorityHTTPFailure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"devices": scannerDevicePublicList(devices)}})
}

func scannerAdminID(c *gin.Context) (uuid.UUID, bool) {
	if id, ok := scannerUUIDContext(c, "admin_id"); ok {
		return id, true
	}
	return scannerUUIDContext(c, "adminID")
}

func (h *ScannerHandler) ListScannerDevicesAdmin(c *gin.Context) {
	scannerID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil || scannerID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid scanner id"})
		return
	}
	if h.deviceAuthority == nil {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	devices, err := h.deviceAuthority.List(c.Request.Context(), scannerID)
	if err != nil {
		handleError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"devices": scannerDevicePublicList(devices)}})
}

func (h *ScannerHandler) setScannerDeviceStatusAdmin(c *gin.Context, status entities.ScannerDeviceStatus) {
	adminID, ok := scannerAdminID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Admin not authenticated"})
		return
	}
	scannerID, err := uuid.Parse(strings.TrimSpace(c.Param("id")))
	if err != nil || scannerID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid scanner id"})
		return
	}
	deviceID, err := uuid.Parse(strings.TrimSpace(c.Param("deviceId")))
	if err != nil || deviceID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid device id"})
		return
	}
	if h.deviceAuthority == nil {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	device, err := h.deviceAuthority.SetStatus(c.Request.Context(), scannerID, deviceID, adminID, status)
	if err != nil {
		handleError(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": scannerDevicePublicResponse(device)})
}

func (h *ScannerHandler) ApproveScannerDeviceAdmin(c *gin.Context) {
	h.setScannerDeviceStatusAdmin(c, entities.ScannerDeviceActive)
}

func (h *ScannerHandler) RevokeScannerDeviceAdmin(c *gin.Context) {
	h.setScannerDeviceStatusAdmin(c, entities.ScannerDeviceRevoked)
}

// GetEventManifest returns a cryptographically signed page from one immutable,
// short-lived offline authority lease. A later page must present the exact
// lease_token issued with page 1; the server never guesses the latest manifest.
func (h *ScannerHandler) GetEventManifest(c *gin.Context) {
	rawScannerID, exists := c.Get("scanner_id")
	scannerID, ok := rawScannerID.(uuid.UUID)
	if !exists || !ok || scannerID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
		return
	}
	if h.offlineAuthority == nil || h.deviceAuthority == nil {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	eventID, err := uuid.Parse(c.Param("eventId"))
	if err != nil || eventID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid event ID format"})
		return
	}
	page, limit, paginationErr := ParsePaginationQuery(c, 1, 2000, 2000, 10_000)
	if paginationErr != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "manifest pagination is outside permitted bounds"})
		return
	}
	publicKey := h.scannerService.TicketPublicKeyPEM()
	if strings.TrimSpace(publicKey) == "" {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	leaseToken := strings.TrimSpace(c.Query("lease_token"))
	device, err := h.deviceAuthority.VerifyProof(
		c.Request.Context(), scannerID, "MANIFEST",
		scannerManifestDeviceSubject(eventID, page, limit, leaseToken),
		scannerDeviceProofFromHeaders(c),
	)
	if err != nil {
		offlineAuthorityHTTPFailure(c, err)
		return
	}
	manifest, err := h.offlineAuthority.IssueManifestPage(
		c.Request.Context(), scannerID, eventID, device, page, limit, leaseToken, publicKey,
	)
	if err != nil {
		offlineAuthorityHTTPFailure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": manifest})
}

// ValidateBatch applies a set of offline-captured validations idempotently. Each item
// carries a device-generated client_validation_id (dedup key) and the original on-device
// timestamp. Results are returned per item so the client can clear its sync queue.
func (h *ScannerHandler) ValidateBatch(c *gin.Context) {
	rawScannerID, exists := c.Get("scanner_id")
	scannerID, ok := rawScannerID.(uuid.UUID)
	if !exists || !ok || scannerID == uuid.Nil {
		c.JSON(http.StatusUnauthorized, gin.H{"success": false, "message": "Scanner not authenticated"})
		return
	}
	if h.offlineAuthority == nil || h.deviceAuthority == nil {
		offlineAuthorityHTTPFailure(c, scanner.ErrOfflineAuthorityUnavailable)
		return
	}
	var req struct {
		ManifestSessionID string                     `json:"manifest_session_id" binding:"required"`
		ManifestID        string                     `json:"manifest_id" binding:"required"`
		LeaseToken        string                     `json:"lease_token" binding:"required"`
		Validations       []scanner.OfflineBatchItem `json:"validations" binding:"required"`
	}
	if err := bindStrictJSON(c, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "signed original Scanner lease and batch fields are required"})
		return
	}
	sessionID, err := uuid.Parse(req.ManifestSessionID)
	if err != nil || sessionID == uuid.Nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "original Scanner session is invalid"})
		return
	}
	manifestID, err := uuid.Parse(req.ManifestID)
	if err != nil || manifestID == uuid.Nil || strings.TrimSpace(req.LeaseToken) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "offline manifest authority is invalid"})
		return
	}
	if len(req.Validations) == 0 || len(req.Validations) > 200 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "validations must contain between 1 and 200 items"})
		return
	}
	for _, item := range req.Validations {
		// Unsigned manual serials are intentionally never offline admission
		// authority. They remain an online-only operator fallback.
		if isSerialTicketCode(item.TicketCode) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "manual ticket serial entry requires an online connection"})
			return
		}
	}
	device, err := h.deviceAuthority.VerifyProof(
		c.Request.Context(), scannerID, "RECONCILE",
		scannerReconcileDeviceSubject(sessionID, manifestID, req.LeaseToken),
		scannerDeviceProofFromHeaders(c),
	)
	if err != nil {
		offlineAuthorityHTTPFailure(c, err)
		return
	}
	results, err := h.offlineAuthority.ReconcileBatch(
		c.Request.Context(), scannerID, sessionID, manifestID, device,
		req.LeaseToken, req.Validations,
	)
	if err != nil {
		offlineAuthorityHTTPFailure(c, err)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"results": results}})
}
