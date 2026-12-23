package scanner

import (
	"context"
	"errors"
	"fmt"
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

var ErrScannerAuthorityDenied = repositories.ErrScannerAuthorityDenied

var errValidationAlreadyApplied = errors.New("scanner validation already applied")

const scannerAuthorityTimeout = 5 * time.Second

// EventManifest is a bounded snapshot issued under the same scanner authority
// lock as admission. The persisted session is its short-lived offline lease.
type EventManifest struct {
	SessionID  uuid.UUID
	IssuedAt   time.Time
	ExpiresAt  time.Time
	Tickets    []*entities.Ticket
	Pagination *repositories.PaginationResult
}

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

// CurrentAuthority treats the token as identity only. Every caller reads the
// current account and fails closed when its authority cannot be established.
func (s *ScannerAuthService) CurrentAuthority(ctx context.Context, scannerID uuid.UUID) (*entities.ScannerUser, error) {
	ctx, cancel := context.WithTimeout(ctx, scannerAuthorityTimeout)
	defer cancel()
	account, err := s.repoManager.ScannerUsers().GetByID(ctx, scannerID)
	if err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			return nil, fmt.Errorf("%w: scanner account does not exist", ErrScannerAuthorityDenied)
		}
		return nil, fmt.Errorf("load current scanner authority: %w", err)
	}
	if account == nil || account.ID != scannerID || account.Status != entities.ScannerStatusActive || account.IsLocked() {
		return nil, fmt.Errorf("%w: scanner account is not active or is locked", ErrScannerAuthorityDenied)
	}
	if _, err := account.EffectivePermissions(); err != nil {
		return nil, fmt.Errorf("%w: invalid scanner permissions", ErrScannerAuthorityDenied)
	}
	if err := repositories.CheckScannerBearer(ctx, account); err != nil {
		return nil, err
	}
	return account, nil
}

func requireScannerPermissions(account *entities.ScannerUser, required ...entities.ScannerPermission) error {
	permissions, err := account.EffectivePermissions()
	if err != nil {
		return fmt.Errorf("%w: invalid scanner permissions", ErrScannerAuthorityDenied)
	}
	for _, requiredPermission := range required {
		found := false
		for _, permission := range permissions {
			if permission == string(requiredPermission) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%w: %s permission is required", ErrScannerAuthorityDenied, requiredPermission)
		}
	}
	return nil
}

func (s *ScannerAuthService) offlineAuthorizationTTL(ctx context.Context) time.Duration {
	minutes := 5
	if s.cfg != nil {
		configured := s.cfg.GetInt(ctx, "scanner_offline_authorization_minutes")
		if configured < 1 {
			return 0
		}
		minutes = configured
	}
	if minutes > 15 {
		minutes = 15
	}
	return time.Duration(minutes) * time.Minute
}

func checkOfflineLease(session *entities.ScannerSession, manifestSessionID uuid.UUID, occurredAt, now time.Time) error {
	if session == nil || session.OfflineAuthorityExpiresAt == nil || manifestSessionID == uuid.Nil || manifestSessionID != session.ID || session.StartTime.IsZero() || occurredAt.IsZero() {
		return fmt.Errorf("%w: offline submission has no matching session lease", ErrScannerAuthorityDenied)
	}
	expiresAt := *session.OfflineAuthorityExpiresAt
	if !expiresAt.After(session.StartTime) || expiresAt.After(session.StartTime.Add(15*time.Minute)) || now.Before(session.StartTime) || !now.Before(expiresAt) || occurredAt.Before(session.StartTime) || occurredAt.After(now) || !occurredAt.Before(expiresAt) {
		return fmt.Errorf("%w: offline session lease is expired or the receipt timestamp is invalid", ErrScannerAuthorityDenied)
	}
	return nil
}

func lockScannerAuthority(ctx context.Context, repo repositories.ScannerUserRepository, scannerID, eventID, sessionID uuid.UUID, required ...entities.ScannerPermission) (*entities.ScannerUser, error) {
	authority, ok := repo.(repositories.ScannerAuthorityRepository)
	if !ok {
		return nil, errors.New("scanner repository does not provide transactional authority locking")
	}
	account, err := authority.LockAuthority(ctx, scannerID, eventID, sessionID, required...)
	if err != nil {
		return nil, err
	}
	if err = repositories.CheckScannerBearer(ctx, account); err != nil {
		return nil, err
	}
	return account, nil
}

func (s *ScannerAuthService) BuildManifest(ctx context.Context, scannerID, eventID uuid.UUID, filter repositories.TicketFilter) (*EventManifest, error) {
	ctx, cancel := context.WithTimeout(ctx, scannerAuthorityTimeout)
	defer cancel()
	if filter.Page < 1 || filter.Page > 10_000 || filter.Limit < 1 || filter.Limit > 5000 {
		return nil, errors.New("manifest pagination is outside permitted bounds")
	}
	tx, err := s.repoManager.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin manifest authority transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, eventID, uuid.Nil, entities.ScannerPermissionScanTickets, entities.ScannerPermissionBulkScan); err != nil {
		return nil, err
	}
	session, err := tx.ScannerUsers().GetActiveSession(tx.Context(), scannerID)
	if err != nil || session == nil || session.EventID != eventID || !session.IsActive || session.EndTime != nil {
		return nil, fmt.Errorf("%w: a matching active session is required for an offline manifest", ErrScannerAuthorityDenied)
	}
	if _, err = lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, eventID, session.ID, entities.ScannerPermissionScanTickets, entities.ScannerPermissionBulkScan); err != nil {
		return nil, err
	}
	now := time.Now()
	if err := checkOfflineLease(session, session.ID, now, now); err != nil {
		return nil, err
	}
	tickets, pagination, err := tx.Tickets().GetByEvent(tx.Context(), eventID, filter)
	if err != nil {
		return nil, fmt.Errorf("read offline manifest tickets: %w", err)
	}
	now = time.Now()
	if err := checkOfflineLease(session, session.ID, now, now); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit manifest authority transaction: %w", err)
	}
	return &EventManifest{SessionID: session.ID, IssuedAt: session.StartTime, ExpiresAt: *session.OfflineAuthorityExpiresAt, Tickets: tickets, Pagination: pagination}, nil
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
	if err != nil || scanner == nil {
		s.recordLoginAttempt(ctx, nil, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{Success: false, Message: "Invalid username or password"}, nil
	}
	if scanner.IsLocked() {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{Success: false, Message: "Account is temporarily locked due to multiple failed login attempts"}, nil
	}
	if scanner.Status != entities.ScannerStatusActive || scanner.IsLocked() {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		return &entities.ScannerLoginResponse{Success: false, Message: "Account is not active"}, nil
	}
	if _, err := scanner.EffectivePermissions(); err != nil {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner authority is invalid"}, nil
	}
	if err := bcrypt.CompareHashAndPassword([]byte(scanner.PasswordHash), []byte(password)); err != nil {
		s.recordLoginAttempt(ctx, &scanner.ID, clientIP, userAgent, false)
		s.registerFailedLogin(ctx, scanner)
		return &entities.ScannerLoginResponse{Success: false, Message: "Invalid username or password"}, nil
	}

	s.resetFailedLogins(ctx, scanner)
	// A successful credential login may clear an expired lock and advance the epoch.
	// Reload, but never issue using a credential that changed during verification.
	current, err := s.CurrentAuthority(ctx, scanner.ID)
	if err != nil || current.PasswordHash != scanner.PasswordHash {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner authority changed"}, nil
	}
	scanner = current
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
	if err != nil || scanner == nil || claims.ScannerEpoch < 1 || claims.ScannerEpoch != scanner.OfflineAuthorityEpoch {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner not found"}, nil
	}
	if scanner.Status != entities.ScannerStatusActive || scanner.IsLocked() {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner account is not active"}, nil
	}
	if _, err := scanner.EffectivePermissions(); err != nil {
		return &entities.ScannerLoginResponse{Success: false, Message: "Scanner authority is invalid"}, nil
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
	repo, ok := s.repoManager.ScannerUsers().(repositories.ScannerLogoutRepository)
	if !ok {
		return errors.New("scanner session revocation unavailable")
	}
	if err := repo.RevokeScannerSessions(ctx, scannerID); err != nil {
		return err
	}
	s.logActivity(ctx, scannerID, "logout", nil, nil, nil, nil)
	return nil
}

func (s *ScannerAuthService) StartSession(ctx context.Context, scannerID uuid.UUID, req entities.ScannerSessionStartRequest) (*entities.ScannerSession, error) {
	eventID := req.EventID
	ctx, cancel := context.WithTimeout(ctx, scannerAuthorityTimeout)
	defer cancel()
	// Configuration can use the pool. Resolve it before acquiring this session's
	// transaction, then persist one immutable lease instead of recomputing it later.
	ttl := s.offlineAuthorizationTTL(ctx)
	tx, err := s.repoManager.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scanner session transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, eventID, uuid.Nil, entities.ScannerPermissionScanTickets); err != nil {
		return nil, err
	}
	activeSession, err := tx.ScannerUsers().GetActiveSession(tx.Context(), scannerID)
	if err != nil && !errors.Is(err, entities.ErrNotFoundError) {
		return nil, fmt.Errorf("load scanner session: %w", err)
	}
	if activeSession != nil {
		if err := tx.ScannerUsers().EndSession(tx.Context(), activeSession.ID); err != nil {
			return nil, fmt.Errorf("end previous scanner session: %w", err)
		}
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
	// Gate labels are operator metadata. Only the locked assignment grants access.
	if location := strings.TrimSpace(req.Location); location != "" {
		session.Location = &location
	}
	if notes := strings.TrimSpace(req.Notes); notes != "" {
		session.Notes = &notes
	}
	if ttl > 0 {
		expiresAt := session.StartTime.Add(ttl)
		session.OfflineAuthorityExpiresAt = &expiresAt
	}
	if err := tx.ScannerUsers().CreateSession(tx.Context(), session); err != nil {
		return nil, fmt.Errorf("failed to create session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit scanner session transaction: %w", err)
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

// resolveTicketIDForBinding resolves which ticket a code refers to ÔÇö verifying the
// RSA signature for a JWT, or matching the serial against a real ticket ÔÇö so an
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
	if entities.IsSupportedTicketSerial(code) {
		if t, err := s.repoManager.Tickets().GetBySerialNumber(ctx, strings.ToUpper(code)); err == nil && t != nil {
			return t.ID, true
		}
	}
	return uuid.Nil, false
}

func (s *ScannerAuthService) ValidateTicketWithMeta(ctx context.Context, scannerID, sessionID, eventID uuid.UUID, ticketCode string, notes *string, occurredAt time.Time, isOffline bool, clientValidationID *string, manifestSessionID ...uuid.UUID) (*entities.TicketValidationResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, scannerAuthorityTimeout)
	defer cancel()
	response := &entities.TicketValidationResponse{ValidationTime: occurredAt}
	recInvalid := func(result string) error {
		return s.recordValidationEvent(ctx, uuid.Nil, scannerID, sessionID, result, notes, occurredAt, isOffline, clientValidationID)
	}
	recEvent := func(ticketID uuid.UUID, result string) error {
		return s.recordValidationEvent(ctx, ticketID, scannerID, sessionID, result, notes, occurredAt, isOffline, clientValidationID)
	}

	account, err := s.CurrentAuthority(ctx, scannerID)
	if err != nil {
		return nil, err
	}
	required := []entities.ScannerPermission{entities.ScannerPermissionScanTickets}
	if entities.IsSupportedTicketSerial(ticketCode) {
		required = append(required, entities.ScannerPermissionManualEntry)
	}
	if isOffline {
		required = append(required, entities.ScannerPermissionBulkScan)
	}
	if err := requireScannerPermissions(account, required...); err != nil {
		return nil, err
	}
	activeSession, sessErr := s.repoManager.ScannerUsers().GetActiveSession(ctx, scannerID)
	if sessErr != nil {
		return nil, fmt.Errorf("%w: no active scanning session", ErrScannerAuthorityDenied)
	}
	if activeSession == nil || activeSession.ID != sessionID || activeSession.ScannerID != scannerID || activeSession.EventID != eventID || !activeSession.IsActive || activeSession.EndTime != nil {
		return nil, fmt.Errorf("%w: no matching active scanning session", ErrScannerAuthorityDenied)
	}
	assignedEvents, err := s.repoManager.ScannerUsers().GetAssignedEvents(ctx, scannerID)
	if err != nil {
		return nil, fmt.Errorf("load scanner event assignment: %w", err)
	}
	assigned := false
	for _, assignment := range assignedEvents {
		if assignment.EventID == eventID {
			assigned = true
			break
		}
	}
	if !assigned {
		return nil, fmt.Errorf("%w: scanner is not assigned to this event", ErrScannerAuthorityDenied)
	}
	var leaseSessionID uuid.UUID
	if isOffline {
		if len(manifestSessionID) != 1 {
			return nil, fmt.Errorf("%w: offline manifest session is required", ErrScannerAuthorityDenied)
		}
		leaseSessionID = manifestSessionID[0]
		if err := checkOfflineLease(activeSession, leaseSessionID, occurredAt, time.Now()); err != nil {
			return nil, err
		}
	}

	// Idempotency: if this exact offline scan (device-generated client_validation_id)
	// was already applied, return its stored outcome WITHOUT re-redeeming or
	// re-counting stats. Without this, a re-synced item (client crashed before
	// clearing its queue, or a transient retry) would re-run redemption ÔÇö reported
	// as a false "already validated" conflict ÔÇö and inflate the invalid-scan
	// counter on every replay. Current authority, assignment, session and the
	// bounded offline lease must still pass before an old receipt is acknowledged.
	if clientValidationID != nil && strings.TrimSpace(*clientValidationID) != "" {
		prior, lookupErr := s.repoManager.ScannerUsers().GetValidationByClientID(ctx, *clientValidationID)
		if lookupErr != nil {
			return nil, fmt.Errorf("load prior scanner validation: %w", lookupErr)
		}
		if prior != nil {
			// The receipt belongs to exactly one scanner, session and ticket.
			// A mismatched key must never inherit another admission's result.
			curID, resolved := s.resolveTicketIDForBinding(ctx, ticketCode)
			if !resolved || prior.TicketID == nil || *prior.TicketID != curID || prior.ScannerID != scannerID || prior.SessionID != sessionID {
				return nil, fmt.Errorf("%w: validation receipt belongs to another ticket or session", ErrScannerAuthorityDenied)
			}
			prior, lookupErr = s.authorizedReplay(ctx, scannerID, sessionID, eventID, curID, *clientValidationID, occurredAt, isOffline, leaseSessionID, required)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if prior != nil {
				return validationReceiptResponse(prior, occurredAt), nil
			}
		}
	}

	claims, err := s.verifyTicketJWT(ticketCode)
	if err != nil {
		if entities.IsSupportedTicketSerial(ticketCode) {
			ticketBySerial, serialErr := s.repoManager.Tickets().GetBySerialNumber(ctx, strings.ToUpper(strings.TrimSpace(ticketCode)))
			if serialErr != nil || ticketBySerial == nil {
				response.Success = true
				response.Valid = false
				response.Message = "Ticket not found: serial number does not match any ticket"
				if auditErr := recInvalid("not_found"); auditErr != nil {
					return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
				}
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
			if auditErr := recInvalid("invalid_signature"); auditErr != nil {
				return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
			}
			_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
			return response, nil
		}
	}

	ticketID, err := uuid.Parse(claims.TicketID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: malformed ticket ID in QR code"
		if auditErr := recInvalid("malformed_claims"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}
	claimedEventID, err := uuid.Parse(claims.EventID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: malformed event ID in QR code"
		if auditErr := recInvalid("malformed_claims"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}
	if claimedEventID != eventID {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: this ticket is for a different event"
		if auditErr := recEvent(ticketID, "wrong_event"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	ticket, err := s.repoManager.Tickets().GetByID(ctx, ticketID)
	if err != nil {
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: ticket not found in system"
		if auditErr := recInvalid("not_found"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	switch ticket.Status {
	case entities.TicketStatusRedeemed:
		// Another identical request may have committed after our first receipt
		// lookup. Wait on the same authority lock and acknowledge its stored result.
		if clientValidationID != nil && strings.TrimSpace(*clientValidationID) != "" {
			prior, err := s.authorizedReplay(ctx, scannerID, sessionID, eventID, ticketID, *clientValidationID, occurredAt, isOffline, leaseSessionID, required)
			if err != nil {
				return nil, err
			}
			if prior != nil {
				return validationReceiptResponse(prior, occurredAt), nil
			}
		}
		response.Success = true
		response.Valid = false
		response.AlreadyValidated = true
		if ticket.RedeemedAt != nil {
			response.Message = fmt.Sprintf("Ticket already redeemed at %s", ticket.RedeemedAt.Format("02 Jan 2006 15:04:05"))
		} else {
			response.Message = "Ticket already redeemed"
		}
		if auditErr := recEvent(ticketID, "already_redeemed"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	case entities.TicketStatusVoided:
		response.Success = true
		response.Valid = false
		response.Message = "Invalid ticket: this ticket has been voided"
		if auditErr := recEvent(ticketID, "voided"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	case entities.TicketStatusActive:
		// Continue to the transactional commit below.
	default:
		response.Success = true
		response.Valid = false
		response.Message = fmt.Sprintf("Invalid ticket: unexpected status '%s'", ticket.Status)
		if auditErr := recEvent(ticketID, "invalid_status"); auditErr != nil {
			return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
		}
		_ = s.repoManager.ScannerUsers().UpdateSessionStats(ctx, sessionID, 1, 0, 1, 0)
		return response, nil
	}

	// Redemption, ticket_validations audit, and session statistics now share a
	// single transaction. A failure in any one operation rolls all three back.
	if _, err := s.commitSuccessfulValidation(ctx, ticket, scannerID, sessionID, notes, occurredAt, isOffline, clientValidationID, required, leaseSessionID); err != nil {
		if errors.Is(err, errValidationAlreadyApplied) {
			response.Success = true
			response.Valid = true
			response.Message = "Ticket already validated (synced)"
			return response, nil
		}
		if errors.Is(err, entities.ErrTicketNotFound) {
			response.Success = true
			response.Valid = false
			response.AlreadyValidated = true
			response.Message = "Ticket was just redeemed by another scanner (concurrent scan)"
			if auditErr := recEvent(ticketID, "already_redeemed"); auditErr != nil {
				return nil, fmt.Errorf("cannot durably audit rejected scan: %w", auditErr)
			}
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

// A receipt acknowledgement is also an authority decision. Re-read it inside
// the authority transaction so a downgrade or revocation cannot race its reuse.
func (s *ScannerAuthService) authorizedReplay(ctx context.Context, scannerID, sessionID, eventID, ticketID uuid.UUID, clientID string, occurredAt time.Time, isOffline bool, leaseSessionID uuid.UUID, required []entities.ScannerPermission) (*entities.TicketValidation, error) {
	tx, err := s.repoManager.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scanner receipt transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, eventID, sessionID, required...); err != nil {
		return nil, err
	}
	var offlineSession *entities.ScannerSession
	if isOffline {
		session, err := tx.ScannerUsers().GetActiveSession(tx.Context(), scannerID)
		if err != nil {
			return nil, fmt.Errorf("load receipt session lease: %w", err)
		}
		offlineSession = session
		if err := checkOfflineLease(session, leaseSessionID, occurredAt, time.Now()); err != nil {
			return nil, err
		}
	}
	prior, err := tx.ScannerUsers().GetValidationByClientID(tx.Context(), clientID)
	if err != nil {
		return nil, fmt.Errorf("load scanner receipt: %w", err)
	}
	if prior != nil && (prior.ScannerID != scannerID || prior.SessionID != sessionID || prior.TicketID == nil || *prior.TicketID != ticketID) {
		return nil, fmt.Errorf("%w: validation receipt belongs to another ticket or session", ErrScannerAuthorityDenied)
	}
	if isOffline {
		if err := checkOfflineLease(offlineSession, leaseSessionID, occurredAt, time.Now()); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit scanner receipt transaction: %w", err)
	}
	return prior, nil
}

func validationReceiptResponse(prior *entities.TicketValidation, fallbackTime time.Time) *entities.TicketValidationResponse {
	when := prior.ValidationTimestamp
	if when.IsZero() {
		when = fallbackTime
	}
	response := &entities.TicketValidationResponse{Success: true, ValidationTime: when}
	switch prior.ValidationResult {
	case "valid":
		response.Valid = true
		response.Message = "Ticket already validated (synced)"
	case "already_redeemed":
		response.AlreadyValidated = true
		response.Message = "Ticket already redeemed"
	default:
		response.Message = "Validation already recorded"
	}
	return response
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
		return nil, fmt.Errorf("ticket JWT verifier not configured ÔÇö set TICKET_JWT_PUBLIC_KEY_PEM")
	}
	return s.ticketVerifier.Verify(tokenString)
}

func (s *ScannerAuthService) recordValidationEvent(ctx context.Context, ticketID uuid.UUID, scannerID, sessionID uuid.UUID, result string, notes *string, occurredAt time.Time, isOffline bool, clientValidationID *string) error {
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
		return fmt.Errorf("persist rejected scanner validation audit: %w", err)
	}
	return nil
}

func (s *ScannerAuthService) generateTokens(scanner *entities.ScannerUser) (string, string, int64, error) {
	issuer, ok := s.jwtService.(interface {
		GenerateScannerTokenPair(uuid.UUID, string, int64) (string, string, error)
	})
	if !ok || scanner.OfflineAuthorityEpoch < 1 {
		return "", "", 0, errors.New("scanner token issuer unavailable")
	}
	access, refresh, err := issuer.GenerateScannerTokenPair(scanner.ID, string(scanner.Role), scanner.OfflineAuthorityEpoch)
	if err != nil {
		return "", "", 0, err
	}
	return access, refresh, 15 * 60, nil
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
