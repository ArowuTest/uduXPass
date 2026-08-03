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

type ticketJWTClaims = ticketjwt.Claims

// ScannerAuthService handles scanner authentication, session management, and ticket validation.
type ScannerAuthService struct {
	repoManager    repositories.RepositoryManager
	jwtService     pkgjwt.Service
	ticketVerifier *ticketjwt.Verifier
	cfg            *config.Service
}

func NewScannerAuthService(repoManager repositories.RepositoryManager, jwtService pkgjwt.Service, ticketVerifier *ticketjwt.Verifier, cfg *config.Service) *ScannerAuthService {
	return &ScannerAuthService{
		repoManager:    repoManager,
		jwtService:     jwtService,
		ticketVerifier: ticketVerifier,
		cfg:            cfg,
	}
}

func (s *ScannerAuthService) maxLoginAttempts(ctx context.Context) int {
	if s.cfg != nil {
		if n := s.cfg.GetInt(ctx, "scanner_max_login_attempts"); n > 0 {
			return n
		}
	}
	return 5
}

func (s *ScannerAuthService) lockoutDuration(ctx context.Context) time.Duration {
	if s.cfg != nil {
		if d := s.cfg.GetDuration(ctx, "scanner_lockout_minutes"); d > 0 {
			return d
		}
	}
	return 15 * time.Minute
}

func (s *ScannerAuthService) registerFailedLogin(ctx context.Context, sc *entities.ScannerUser) {
	attempts := sc.LoginAttempts + 1
	var lockedUntil *time.Time
	if attempts >= s.maxLoginAttempts(ctx) {
		t := time.Now().Add(s.lockoutDuration(ctx))
		lockedUntil = &t
		attempts = 0
	}
	_ = s.repoManager.ScannerUsers().UpdateLoginState(ctx, sc.ID, attempts, lockedUntil)
}

func (s *ScannerAuthService) resetFailedLogins(ctx context.Context, sc *entities.ScannerUser) {
	if sc.LoginAttempts == 0 && sc.LockedUntil == nil {
		return
	}
	_ = s.repoManager.ScannerUsers().UpdateLoginState(ctx, sc.ID, 0, nil)
}

func (s *ScannerAuthService) Login(ctx context.Context, username, password, clientIP, userAgent string) (*entities.ScannerLoginResponse, error) {
	scanner, err := s.repoManager.ScannerUsers().GetByUsername(ctx, username)
	if err != nil {
		s.recordLoginAttempt(ctx, nil, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{Success: false, Message: "Invalid username or password"}, nil
	}
	if scanner.IsLocked() {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{Success: false, Message: "Account is temporarily locked due to multiple failed login attempts"}, nil
	}
	if scanner.Status != entities.ScannerStatusActive {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{Success: false, Message: "Account is not active"}, nil
	}
	if err := bcrypt.CompareHashAndPassword([]byte(scanner.PasswordHash), []byte(password)); err != nil {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		s.registerFailedLogin(ctx, scanner)
		return &entities.ScannerLoginResponse{Success: false, Message: "Invalid username or password"}, nil
	}

	s.resetFailedLogins(ctx, scanner)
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

func (s *ScannerAuthService) RefreshToken(ctx context.Context, refreshToken string) (*entities.ScannerLoginResponse, error) {
	claims, err := s.jwtService.ValidateRefreshToken(refreshToken)
	if err != nil {
		return &entities.ScannerLoginResponse{Success: false, Message: "Invalid refresh token"}, nil
	}
	scannerID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return &entities.ScannerLoginResponse{Success: false, Message: "Invalid token format"}, nil
	}
	scanner, err := s.repoManager.ScannerUsers().GetByID(ctx, scannerID)
	if err != nil {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner not found"}, nil
	}
	if scanner.Status != entities.ScannerStatusActive {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner account is not active"}, nil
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

func (s *ScannerAuthService) Logout(ctx context.Context, scannerID uuid.UUID) error {
	session, err := s.repoManager.ScannerUsers().GetActiveSession(ctx, scannerID)
	if err == nil && session != nil {
		_ = s.EndSession(ctx, session.ID)
	}
	s.logActivity(ctx, scannerID, "logout", nil, nil, nil, nil)
	return nil
}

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
	s.logActivity(ctx, scannerID, "session_start", &session.ID, &resourceType, &session.ID, map[string]interface{}{"event_id": eventID})
	return session, nil
}

func (s *ScannerAuthService) EndSession(ctx context.Context, sessionID uuid.UUID) error {
	if err := s.repoManager.ScannerUsers().EndSession(ctx, sessionID); err != nil {
		return fmt.Errorf("failed to end session: %w", err)
	}
	return nil
}

func (s *ScannerAuthService) ValidateTicket(ctx context.Context, scannerID, sessionID, eventID uuid.UUID, ticketCode string, notes *string) (*entities.TicketValidationResponse, error) {
	return s.ValidateTicketWithMeta(ctx, scannerID, sessionID, eventID, ticketCode, notes, time.Now(), false, nil)
}

var scannerSerialPattern = regexp.MustCompile(`(?i)^(?:TIX|UDUX)-[A-Z0-9]{6}-[A-Z0-9]{6}$`)

// resolveTicketIDForBinding resolves which ticket a code refers to — verifying the
// RSA signature for a JWT, or matching the serial against a real ticket — so an
// idempotency replay can be bound to a specific ticket. Returns (id, true) only
// when the code resolves to a real ticket; never mutates state.
func (s *ScannerAuthService) resolveTicketIDForBinding(ctx context.Context, ticketCode string) (uuid.UUID, bool) {
	code := strings.TrimSpace(ticketCode)
	if claims, err := s.verifyTicketJWT(code); err == nil {
		if id, perr := uuid.Parse(claims.TicketID); perr == nil {
			return id, true
		}
		return uuid.Nil, false
	}
	if scannerSerialPattern.MatchString(code) {
		if t, err := s.repoManager.Tickets().GetBySerialNumber(ctx, strings.ToUpper(code)); err == nil && t != nil {
			return t.ID, true
		}
	}
	return uuid.Nil, false
}

func (s *ScannerAuthService) ValidateTicketWithMeta(ctx context.Context, scannerID, sessionID, eventID uuid.UUID, ticketCode string, notes *string, occurredAt time.Time, isOffline bool, clientValidationID *string) (*entities.TicketValidationResponse, error) {
	response := &entities.TicketValidationResponse{ValidationTime: occurredAt}
	recInvalid := func(result string) {
		s.recordValidationEvent(ctx, uuid.Nil, scannerID, sessionID, result, notes, occurredAt, isOffline, clientValidationID)
	}
	recEvent := func(ticketID uuid.UUID, result string) {
		s.recordValidationEvent(ctx, ticketID, scannerID, sessionID, result, notes, occurredAt, isOffline, clientValidationID)
	}

	// Fail closed on a disabled/locked/suspended/deleted scanner. The stateless
	// scanner JWT carries no live status, and the auth middleware does no per-request
	// DB check, so a scanner disabled mid-event would keep admitting until their
	// access token expired. Re-load the account here and refuse if it is not active.
	if sc, scErr := s.repoManager.ScannerUsers().GetByID(ctx, scannerID); scErr != nil || sc == nil || sc.Status != entities.ScannerStatusActive {
		response.Success = true
		response.Valid = false
		response.Message = "Scanner account is not active"
		recInvalid("scanner_inactive")
		return response, nil
	}

	// Idempotency: if this exact offline scan (device-generated client_validation_id)
	// was already applied, return its stored outcome WITHOUT re-redeeming or
	// re-counting stats. Without this, a re-synced item (client crashed before
	// clearing its queue, or a transient retry) would re-run redemption — reported
	// as a false "already validated" conflict — and inflate the invalid-scan
	// counter on every replay. This also lets a queued scan sync even after the
	// scanner's session/event has changed, since already-applied items short-circuit
	// here before the active-session/event check below.
	if clientValidationID != nil && strings.TrimSpace(*clientValidationID) != "" {
		if prior, lookupErr := s.repoManager.ScannerUsers().GetValidationByClientID(ctx, *clientValidationID); lookupErr == nil && prior != nil {
			// Bind the idempotent replay to the SAME ticket. A malicious or buggy
			// batch item can reuse a prior client_validation_id while pointing at a
			// DIFFERENT ticket_code; without this check it would inherit the prior
			// "valid" outcome and be reported admitted WITHOUT ever redeeming that
			// ticket (which then stays 'active' and can be used again). Only short-
			// circuit when the code resolves to the very ticket the prior record was
			// for; otherwise fall through to full signature/status/redeem validation.
			curID, resolved := s.resolveTicketIDForBinding(ctx, ticketCode)
			if resolved && prior.TicketID != nil && *prior.TicketID == curID {
				response.Success = true
				switch prior.ValidationResult {
				case "valid":
					response.Valid = true
					response.Message = "Ticket already validated (synced)"
				case "already_redeemed":
					response.Valid = false
					response.AlreadyValidated = true
					response.Message = "Ticket already redeemed"
				default:
					response.Valid = false
					response.Message = "Validation already recorded"
				}
				return response, nil
			}
		}
	}

	// A scanner may only validate tickets for the event its own active session
	// was started against (StartSession already checked GetAssignedEvents for
	// that event). Callers pass sessionID/eventID from client-supplied request
	// data, so without this check a scanner assigned to Event A could redeem or
	// invalidate tickets for any other Event B simply by naming it in the
	// request body. Re-deriving the session server-side (rather than trusting
	// the caller's sessionID/eventID directly) closes that gap for every caller
	// of this method, present and future.
	activeSession, sessErr := s.repoManager.ScannerUsers().GetActiveSession(ctx, scannerID)
	if sessErr != nil || activeSession == nil || activeSession.ID != sessionID {
		response.Success = true
		response.Valid = false
		response.Message = "No active scanning session for this scanner"
		recInvalid("no_active_session")
		return response, nil
	}
	if activeSession.EventID != eventID {
		response.Success = true
		response.Valid = false
		response.Message = "Scanner is not authorized to validate tickets for this event"
		recInvalid("event_not_assigned")
		return response, nil
	}

	claims, err := s.verifyTicketJWT(ticketCode)
	if err != nil {
		serialPattern := regexp.MustCompile(`(?i)^(?:TIX|UDUX)-[A-Z0-9]{6}-[A-Z0-9]{6}$`)
		if serialPattern.MatchString(strings.TrimSpace(ticketCode)) {
			ticketBySerial, serialErr := s.repoManager.Tickets().GetBySerialNumber(ctx, strings.ToUpper(strings.TrimSpace(ticketCode)))
			if serialErr != nil || ticketBySerial == nil {
				response.Success = true
				response.Valid = false
				response.Message = "Ticket not found: serial number does not match any ticket"
				recInvalid("not_found")
				_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
				return response, nil
			}
			claims = &ticketJWTClaims{
				TicketID:     ticketBySerial.ID.String(),
				EventID:      ticketBySerial.EventID.String(),
				SerialNumber: ticketBySerial.SerialNumber,
				OrderLineID:  ticketBySerial.OrderLineID.String(),
			}
		} else {
			response.Success = true
			response.Valid = false
			response.Message = "Invalid ticket: QR code signature verification failed"
			response.AlreadyValidated = false
			recInvalid("invalid_signature")
			_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
			return response, nil
		}
	}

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
	if claimedEventID != eventID {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: this ticket is for a different event"
		recEvent(ticketID, "wrong_event")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	ticket, err := s.repoManager.Tickets().GetByID(ctx, ticketID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: ticket not found in system"
		recInvalid("not_found")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	switch ticket.Status {
	case entities.TicketStatusRedeemed:
		response.Success = true
		response.Valid = false
		response.AlreadyValidated = true
		if ticket.RedeemedAt != nil {
			response.Message = fmt.Sprintf("Ticket already redeemed at %s", ticket.RedeemedAt.Format("02 Jan 2006 15:04:05"))
		} else {
			response.Message = "Ticket already redeemed"
		}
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
		// Continue to the transactional commit below.
	default:
		response.Success = true
		response.Valid = false
		response.Message = fmt.Sprintf("Invalid ticket: unexpected status '%s'", ticket.Status)
		recEvent(ticketID, "invalid_status")
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	// Redemption, ticket_validations audit, and session statistics now share a
	// single transaction. A failure in any one operation rolls all three back.
	if _, err := s.commitSuccessfulValidation(ctx, ticket, scannerID, sessionID, notes, occurredAt, isOffline, clientValidationID); err != nil {
		if errors.Is(err, entities.ErrTicketNotFound) {
			response.Success = true
			response.Valid = false
			response.AlreadyValidated = true
			response.Message = "Ticket was just redeemed by another scanner (concurrent scan)"
			recEvent(ticketID, "already_redeemed")
			_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
			return response, nil
		}
		return nil, fmt.Errorf("commit ticket validation for %s: %w", ticketID, err)
	}

	ticketResourceType := "ticket"
	s.logActivity(ctx, scannerID, "ticket_validation", &sessionID, &ticketResourceType, &ticketID, map[string]interface{}{
		"validation_result": "valid",
		"serial_number":     claims.SerialNumber,
		"event_id":          eventID,
		"is_offline":        isOffline,
	})

	response.Success = true
	response.Valid = true
	response.AlreadyValidated = false
	response.Message = "Ticket validated successfully"
	serialNumber := claims.SerialNumber
	response.SerialNumber = &serialNumber
	if ticket.SeatLabel != nil && *ticket.SeatLabel != "" {
		response.SeatLabel = ticket.SeatLabel
	}
	return response, nil
}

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

func (s *ScannerAuthService) verifyTicketJWT(tokenString string) (*ticketJWTClaims, error) {
	if s.ticketVerifier == nil {
		return nil, fmt.Errorf("ticket JWT verifier not configured — set TICKET_JWT_PUBLIC_KEY_PEM")
	}
	return s.ticketVerifier.Verify(tokenString)
}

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

func (s *ScannerAuthService) generateTokens(scanner *entities.ScannerUser) (string, string, int64, error) {
	accessToken, err := s.jwtService.GenerateAccessToken(scanner.ID, string(scanner.Role))
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to generate access token: %w", err)
	}
	refreshToken, err := s.jwtService.GenerateRefreshToken(scanner.ID, string(scanner.Role))
	if err != nil {
		return "", "", 0, fmt.Errorf("failed to generate refresh token: %w", err)
	}
	return accessToken, refreshToken, 15 * 60, nil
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
	auditLog := &entities.ScannerAuditLog{
		ID:           uuid.New(),
		ScannerID:    scannerID,
		SessionID:    sessionID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Details:      details,
		CreatedAt:    time.Now(),
	}
	_ = s.repoManager.ScannerUsers().LogActivity(ctx, auditLog)
}
