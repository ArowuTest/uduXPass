package scanner

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	pkgjwt "github.com/uduxpass/backend/pkg/jwt"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

// ticketJWTClaims is an alias for the canonical claims type in pkg/ticketjwt.
// Using the shared type ensures field names stay consistent across the codebase.
type ticketJWTClaims = ticketjwt.Claims

// ScannerAuthService handles scanner authentication, session management, and ticket validation.
type ScannerAuthService struct {
	repoManager    repositories.RepositoryManager
	jwtService     pkgjwt.Service
	ticketVerifier *ticketjwt.Verifier // RSA public key only — cannot forge tickets
	cfg            *config.Service     // admin-managed lockout thresholds (nil-safe)
}

// NewScannerAuthService creates a new scanner authentication service.
// jwtService should be created with audience=uduxpass:scanner (Fix #6).
// ticketVerifier holds the RSA public key for verifying ticket QR code JWTs.
// The verifier cannot sign — it is safe to run in the scanner service.
func NewScannerAuthService(repoManager repositories.RepositoryManager, jwtService pkgjwt.Service, ticketVerifier *ticketjwt.Verifier, cfg *config.Service) *ScannerAuthService {
	return &ScannerAuthService{
		repoManager:    repoManager,
		jwtService:     jwtService,
		ticketVerifier: ticketVerifier,
		cfg:            cfg,
	}
}

// maxLoginAttempts returns the admin-configured scanner lockout threshold (fallback 5).
func (s *ScannerAuthService) maxLoginAttempts(ctx context.Context) int {
	if s.cfg != nil {
		if n := s.cfg.GetInt(ctx, "scanner_max_login_attempts"); n > 0 {
			return n
		}
	}
	return 5
}

// lockoutDuration returns the admin-configured scanner lockout window (fallback 15m).
func (s *ScannerAuthService) lockoutDuration(ctx context.Context) time.Duration {
	if s.cfg != nil {
		if d := s.cfg.GetDuration(ctx, "scanner_lockout_minutes"); d > 0 {
			return d
		}
	}
	return 15 * time.Minute
}

// registerFailedLogin increments the failed-attempt counter and locks the account once
// the configured threshold is reached. Best-effort — never blocks the auth response.
func (s *ScannerAuthService) registerFailedLogin(ctx context.Context, sc *entities.ScannerUser) {
	attempts := sc.LoginAttempts + 1
	var lockedUntil *time.Time
	if attempts >= s.maxLoginAttempts(ctx) {
		t := time.Now().Add(s.lockoutDuration(ctx))
		lockedUntil = &t
		attempts = 0 // reset the counter; the lock window now governs access
	}
	_ = s.repoManager.ScannerUsers().UpdateLoginState(ctx, sc.ID, attempts, lockedUntil)
}

// resetFailedLogins clears lockout bookkeeping after a successful login.
func (s *ScannerAuthService) resetFailedLogins(ctx context.Context, sc *entities.ScannerUser) {
	if sc.LoginAttempts == 0 && sc.LockedUntil == nil {
		return
	}
	_ = s.repoManager.ScannerUsers().UpdateLoginState(ctx, sc.ID, 0, nil)
}

// Login authenticates a scanner user and returns JWT tokens.
func (s *ScannerAuthService) Login(ctx context.Context, username, password, clientIP, userAgent string) (*entities.ScannerLoginResponse, error) {
	scanner, err := s.repoManager.ScannerUsers().GetByUsername(ctx, username)
	if err != nil {
		s.recordLoginAttempt(ctx, nil, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Invalid username or password",
		}, nil
	}

	// Check if account is locked
	if scanner.IsLocked() {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Account is temporarily locked due to multiple failed login attempts",
		}, nil
	}

	// Check if account is active
	if scanner.Status != entities.ScannerStatusActive {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Account is not active",
		}, nil
	}

	// Verify password
	if err := bcrypt.CompareHashAndPassword([]byte(scanner.PasswordHash), []byte(password)); err != nil {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		s.registerFailedLogin(ctx, scanner) // count toward lockout
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Invalid username or password",
		}, nil
	}

	// Successful password — clear any prior failed-attempt / lockout bookkeeping.
	s.resetFailedLogins(ctx, scanner)

	// Generate JWT tokens
	accessToken, refreshToken, expiresIn, err := s.generateTokens(scanner)
	if err != nil {
		return nil, fmt.Errorf("failed to generate tokens: %w", err)
	}

	s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, true)
	s.logActivity(ctx, scanner.ID, "login", nil, nil, nil, map[string]interface{}{
		"ip_address": clientIP,
		"user_agent": userAgent,
	})

	return &entities.ScannerLoginResponse{
		Success:      true,
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		Scanner:      scanner,
		ExpiresIn:    expiresIn,
		Message:      "Login successful",
	}, nil
}

// RefreshToken generates new tokens using a refresh token.
func (s *ScannerAuthService) RefreshToken(ctx context.Context, refreshToken string) (*entities.ScannerLoginResponse, error) {
	claims, err := s.jwtService.ValidateRefreshToken(refreshToken)
	if err != nil {
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Invalid refresh token",
		}, nil
	}

	scannerID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Invalid token format",
		}, nil
	}

	scanner, err := s.repoManager.ScannerUsers().GetByID(ctx, scannerID)
	if err != nil {
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Scanner not found",
		}, nil
	}

	if scanner.Status != entities.ScannerStatusActive {
		return &entities.ScannerLoginResponse{
			Success: false,
			Message: "Scanner account is not active",
		}, nil
	}

	accessToken, newRefreshToken, expiresIn, err := s.generateTokens(scanner)
	if err != nil {
		return nil, fmt.Errorf("failed to generate tokens: %w", err)
	}

	return &entities.ScannerLoginResponse{
		Success:      true,
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		Scanner:      scanner,
		ExpiresIn:    expiresIn,
		Message:      "Token refreshed successfully",
	}, nil
}

// Logout handles scanner logout and ends any active session.
func (s *ScannerAuthService) Logout(ctx context.Context, scannerID uuid.UUID) error {
	session, err := s.repoManager.ScannerUsers().GetActiveSession(ctx, scannerID)
	if err == nil && session != nil {
		_ = s.EndSession(ctx, session.ID)
	}
	s.logActivity(ctx, scannerID, "logout", nil, nil, nil, nil)
	return nil
}

// StartSession starts a new scanning session for an event.
// The scanner must be assigned to the event before a session can be started.
func (s *ScannerAuthService) StartSession(ctx context.Context, scannerID, eventID uuid.UUID) (*entities.ScannerSession, error) {
	assignedEvents, err := s.repoManager.ScannerUsers().GetAssignedEvents(ctx, scannerID)
	if err != nil {
		return nil, fmt.Errorf("failed to check event assignment: %w", err)
	}

	isAssigned := false
	for _, event := range assignedEvents {
		if event.EventID == eventID {
			isAssigned = true
			break
		}
	}

	if !isAssigned {
		return nil, errors.New("scanner is not assigned to this event")
	}

	// End any existing active session before starting a new one
	if activeSession, err := s.repoManager.ScannerUsers().GetActiveSession(ctx, scannerID); err == nil && activeSession != nil {
		_ = s.EndSession(ctx, activeSession.ID)
	}

	session := &entities.ScannerSession{
		ID:           uuid.New(),
		ScannerID:    scannerID,
		EventID:      eventID,
		StartTime:    time.Now(),
		ScansCount:   0,
		ValidScans:   0,
		InvalidScans: 0,
		TotalRevenue: 0,
		IsActive:     true,
	}

	if err := s.repoManager.ScannerUsers().CreateSession(ctx, session); err != nil {
		return nil, fmt.Errorf("failed to create session: %w", err)
	}

	resourceType := "scanner_session"
	s.logActivity(ctx, scannerID, "session_start", &session.ID, &resourceType, &session.ID, map[string]interface{}{
		"event_id": eventID,
	})

	return session, nil
}

// EndSession ends a scanning session.
func (s *ScannerAuthService) EndSession(ctx context.Context, sessionID uuid.UUID) error {
	if err := s.repoManager.ScannerUsers().EndSession(ctx, sessionID); err != nil {
		return fmt.Errorf("failed to end session: %w", err)
	}
	return nil
}

// ValidateTicket validates a ticket QR code and records the scan result.
//
// Validation flow (enterprise-grade, per SRS FR-3.2):
//  1. Verify the JWT signature of the QR code data — reject tampered codes immediately
//  2. Extract ticket_id and event_id from the JWT claims
//  3. Verify the event_id in the JWT matches the scanner's active session event
//  4. Look up the ticket in the DB by ID
//  5. Check ticket status: active → valid; redeemed → duplicate; voided/other → invalid
//  6. On valid scan: atomically mark the ticket as redeemed in the DB
//  7. Record the validation event in ticket_validations
//  8. Update session statistics
func (s *ScannerAuthService) ValidateTicket(ctx context.Context, scannerID, sessionID, eventID uuid.UUID, ticketCode string, notes *string) (*entities.TicketValidationResponse, error) {
	return s.ValidateTicketWithMeta(ctx, scannerID, sessionID, eventID, ticketCode, notes, time.Now(), false, nil)
}

// ValidateTicketWithMeta is the core validation routine. The online path calls it with
// occurredAt=now, isOffline=false and clientValidationID=nil. The offline-sync path passes
// the original on-device timestamp, isOffline=true, and a device-generated id that makes the
// operation idempotent: the audit insert is de-duplicated at the DB layer (ON CONFLICT on
// client_validation_id) and the redeem is itself idempotent (WHERE status='active'), so
// re-syncing the same queued scan never double-counts or double-redeems.
func (s *ScannerAuthService) ValidateTicketWithMeta(ctx context.Context, scannerID, sessionID, eventID uuid.UUID, ticketCode string, notes *string, occurredAt time.Time, isOffline bool, clientValidationID *string) (*entities.TicketValidationResponse, error) {
	response := &entities.TicketValidationResponse{
		ValidationTime: occurredAt,
	}

	// Local closures capture the validation metadata so every record call carries the
	// correct timestamp/provenance without threading three args through each call site.
	recInvalid := func(result string) {
		s.recordValidationEvent(ctx, uuid.Nil, scannerID, sessionID, result, notes, occurredAt, isOffline, clientValidationID)
	}
	recEvent := func(ticketID uuid.UUID, result string) {
		s.recordValidationEvent(ctx, ticketID, scannerID, sessionID, result, notes, occurredAt, isOffline, clientValidationID)
	}

	// --- Step 1: Verify JWT signature (or fall back to serial number lookup) ---
	claims, err := s.verifyTicketJWT(ticketCode)
	if err != nil {
		// Check if the code looks like a ticket serial (e.g. TIX-A1B2C3-D4E5F6).
		// Format: TIX-{6 chars}-{6 chars} — generated by generateTicketSerialNumber().
		// The legacy UDUX- prefix is still accepted so any tickets issued before the
		// rebrand continue to validate at the gate.
		serialPattern := regexp.MustCompile(`(?i)^(?:TIX|UDUX)-[A-Z0-9]{6}-[A-Z0-9]{6}$`)
		if serialPattern.MatchString(strings.TrimSpace(ticketCode)) {
			// Look up ticket by serial number — manual entry path
			ticketBySerial, serialErr := s.repoManager.Tickets().GetBySerialNumber(ctx, strings.ToUpper(strings.TrimSpace(ticketCode)))
			if serialErr != nil || ticketBySerial == nil {
				response.Success = true
				response.Valid = false
				response.Message = "Ticket not found: serial number does not match any ticket"
				recInvalid("not_found")
				_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
				return response, nil
			}
			// Build synthetic claims from the DB-verified ticket record
			claims = &ticketJWTClaims{
				TicketID:     ticketBySerial.ID.String(),
				EventID:      ticketBySerial.EventID.String(),
				SerialNumber: ticketBySerial.SerialNumber,
				OrderLineID:  ticketBySerial.OrderLineID.String(),
			}
			// DB-verified claims — proceed to next validation step
		} else {
			// JWT is invalid or tampered — record as invalid scan and return
			response.Success = true
			response.Valid = false
			response.Message = "Invalid ticket: QR code signature verification failed"
			response.AlreadyValidated = false
			recInvalid("invalid_signature")
			_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
			return response, nil
		}
	}

	// --- Step 2: Parse ticket ID and event ID from claims ---
	ticketID, err := uuid.Parse(claims.TicketID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: malformed ticket ID in QR code"
		recInvalid("malformed_claims")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	claimedEventID, err := uuid.Parse(claims.EventID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: malformed event ID in QR code"
		recInvalid("malformed_claims")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	// --- Step 3: Verify the ticket belongs to this event ---
	if claimedEventID != eventID {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: this ticket is for a different event"
		recEvent(ticketID, "wrong_event")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	// --- Step 4: Look up ticket in the database ---
	ticket, err := s.repoManager.Tickets().GetByID(ctx, ticketID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: ticket not found in system"
		recInvalid("not_found")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	// --- Step 5: Check ticket status ---
	switch ticket.Status {
	case entities.TicketStatusRedeemed:
		// Duplicate scan — ticket already used
		response.Success = true
		response.Valid = false
		response.AlreadyValidated = true
		response.Message = fmt.Sprintf("Ticket already redeemed at %s", ticket.RedeemedAt.Format("02 Jan 2006 15:04:05"))
		recEvent(ticketID, "already_redeemed")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil

	case entities.TicketStatusVoided:
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: this ticket has been voided"
		recEvent(ticketID, "voided")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil

	case entities.TicketStatusActive:
		// Valid ticket — proceed to redeem

	default:
		response.Success = true
		response.Valid = false
		response.Message = fmt.Sprintf("Invalid ticket: unexpected status '%s'", ticket.Status)
		recEvent(ticketID, "invalid_status")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	// --- Step 6: Atomically mark as redeemed ---
	// MarkRedeemed uses "WHERE id = $3 AND status = 'active'" so two concurrent
	// scanners can both reach this point but only ONE will get rowsAffected = 1.
	// The loser gets ErrTicketNotFound — we handle that as "already redeemed".
	redeemedBy := scannerID.String()
	if err := s.repoManager.Tickets().MarkRedeemed(ctx, ticketID, redeemedBy); err != nil {
		if errors.Is(err, entities.ErrTicketNotFound) {
			// Lost the race — ticket was redeemed by another scanner concurrently
			// (or, for an offline re-sync, redeemed online in the meantime).
			response.Success = true
			response.Valid = false
			response.AlreadyValidated = true
			response.Message = "Ticket was just redeemed by another scanner (concurrent scan)"
			recEvent(ticketID, "already_redeemed")
			_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
			return response, nil
		}
		return nil, fmt.Errorf("failed to persist ticket redemption for %s: %w", ticketID, err)
	}

	// --- Step 7: Record the validation event ---
	recEvent(ticketID, "valid")

	// --- Step 8: Update session statistics (incl. revenue from the ticket's price) ---
	var revenue float64
	if line, lerr := s.repoManager.OrderLines().GetByID(ctx, ticket.OrderLineID); lerr == nil && line != nil {
		revenue = line.UnitPrice
	}
	_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 1, 0, revenue)

	// Log audit trail
	ticketResourceType := "ticket"
	s.logActivity(ctx, scannerID, "ticket_validation", &sessionID, &ticketResourceType, &ticketID, map[string]interface{}{
		"validation_result": "valid",
		"serial_number":     claims.SerialNumber,
		"event_id":          eventID,
		"is_offline":        isOffline,
	})

	// Build success response
	response.Success = true
	response.Valid = true
	response.AlreadyValidated = false
	response.Message = "Ticket validated successfully"
	serialNumber := claims.SerialNumber
	response.SerialNumber = &serialNumber
	// Surface the seat label so the usher can direct the patron (assigned seating only).
	if ticket.SeatLabel != nil && *ticket.SeatLabel != "" {
		response.SeatLabel = ticket.SeatLabel
	}

	return response, nil
}

// TicketPublicKeyPEM returns the PEM-encoded RSA public key used to verify ticket QR
// JWTs, so scanner devices can verify signatures offline. Returns "" if unavailable.
// This is the key actually in use (derived from the configured signer), which is more
// reliable than reading TICKET_JWT_PUBLIC_KEY_PEM (often unset when the verifier is
// derived from the private key).
func (s *ScannerAuthService) TicketPublicKeyPEM() string {
	if s.ticketVerifier == nil {
		return ""
	}
	pem, err := s.ticketVerifier.PublicKeyPEM()
	if err != nil {
		return ""
	}
	return pem
}

// verifyTicketJWT parses and verifies the RS256 signature of a ticket QR code JWT.
// Uses only the RSA public key — the scanner cannot forge tickets.
func (s *ScannerAuthService) verifyTicketJWT(tokenString string) (*ticketJWTClaims, error) {
	if s.ticketVerifier == nil {
		return nil, fmt.Errorf("ticket JWT verifier not configured — set TICKET_JWT_PUBLIC_KEY_PEM")
	}
	return s.ticketVerifier.Verify(tokenString)
}

// recordValidationEvent records a ticket validation event in the ticket_validations table.
// ticketID may be uuid.Nil for scans with no resolvable ticket (bad signature, not found,
// malformed) — these are stored with a NULL ticket_id so the audit trail is complete.
// occurredAt is the time the scan actually happened (now for online, the device time for
// offline syncs); clientValidationID, when set, makes the insert idempotent.
func (s *ScannerAuthService) recordValidationEvent(ctx context.Context, ticketID uuid.UUID, scannerID, sessionID uuid.UUID, result string, notes *string, occurredAt time.Time, isOffline bool, clientValidationID *string) {
	var tid *uuid.UUID
	if ticketID != uuid.Nil {
		tid = &ticketID
	}
	validation := &entities.TicketValidation{
		ID:                  uuid.New(),
		TicketID:            tid,
		ScannerID:           scannerID,
		SessionID:           sessionID,
		ValidationResult:    result,
		ValidationTimestamp: occurredAt,
		Notes:               notes,
		IsOffline:           isOffline,
		ClientValidationID:  clientValidationID,
	}
	if err := s.repoManager.ScannerUsers().ValidateTicket(ctx, validation); err != nil {
		log.Printf("warn: failed to record validation event for ticket %v: %v\n", ticketID, err)
	}
}

// Helper methods

func (s *ScannerAuthService) generateTokens(scanner *entities.ScannerUser) (string, string, int64, error) {
	accessToken, err := s.jwtService.GenerateAccessToken(scanner.ID, string(scanner.Role))
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := s.jwtService.GenerateRefreshToken(scanner.ID, string(scanner.Role))
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return accessToken, refreshToken, 15 * 60, nil // 15 minutes in seconds
}

func (s *ScannerAuthService) recordLoginAttempt(ctx context.Context, scannerID *uuid.UUID, clientIP, userAgent string, success bool) {
	if scannerID == nil {
		return
	}

	loginHistory := &entities.ScannerLoginHistory{
		ID:        uuid.New(),
		ScannerID: *scannerID,
		IPAddress: &clientIP,
		UserAgent: &userAgent,
		Success:   success,
		LoginAt:   time.Now(),
	}

	_ = s.repoManager.ScannerUsers().RecordLogin(ctx, loginHistory)
}

func (s *ScannerAuthService) logActivity(ctx context.Context, scannerID uuid.UUID, action string, sessionID *uuid.UUID, resourceType *string, resourceID *uuid.UUID, details map[string]interface{}) {
	log := &entities.ScannerAuditLog{
		ID:           uuid.New(),
		ScannerID:    scannerID,
		SessionID:    sessionID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Details:      details,
		CreatedAt:    time.Now(),
	}

	_ = s.repoManager.ScannerUsers().LogActivity(ctx, log)
}
