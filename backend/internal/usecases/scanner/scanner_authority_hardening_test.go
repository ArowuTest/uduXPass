package scanner

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	pkgjwt "github.com/uduxpass/backend/pkg/jwt"
	"github.com/uduxpass/backend/pkg/ticketjwt"
	"golang.org/x/crypto/bcrypt"
)

// These fixtures exercise the production service and signed-ticket verifier,
// rather than a copy of its decision tree.
type scannerAuthorityScannerRepo struct {
	repositories.ScannerUserRepository
	account         *entities.ScannerUser
	session         *entities.ScannerSession
	assigned        bool
	assignedEventID uuid.UUID
	validations     []*entities.TicketValidation
	prior           *entities.TicketValidation
	stats           int
	locks           int
	priorErr        error
	assignmentErr   error
	sessionErr      error
	endErr          error
	validationErr   error
	statsErr        error
}

func (r *scannerAuthorityScannerRepo) GetByID(context.Context, uuid.UUID) (*entities.ScannerUser, error) {
	return r.account, nil
}
func (r *scannerAuthorityScannerRepo) GetByUsername(context.Context, string) (*entities.ScannerUser, error) {
	return r.account, nil
}
func (*scannerAuthorityScannerRepo) RecordLogin(context.Context, *entities.ScannerLoginHistory) error {
	return nil
}
func (r *scannerAuthorityScannerRepo) GetAssignedEvents(context.Context, uuid.UUID) ([]*entities.ScannerAssignedEvent, error) {
	if r.assignmentErr != nil {
		return nil, r.assignmentErr
	}
	if !r.assigned {
		return nil, nil
	}
	return []*entities.ScannerAssignedEvent{{ScannerID: r.account.ID, EventID: r.assignedEventID}}, nil
}
func (r *scannerAuthorityScannerRepo) GetActiveSession(context.Context, uuid.UUID) (*entities.ScannerSession, error) {
	return r.session, r.sessionErr
}
func (r *scannerAuthorityScannerRepo) ValidateTicket(_ context.Context, v *entities.TicketValidation) error {
	if r.validationErr != nil {
		return r.validationErr
	}
	r.validations = append(r.validations, v)
	return nil
}
func (r *scannerAuthorityScannerRepo) GetValidationByClientID(context.Context, string) (*entities.TicketValidation, error) {
	return r.prior, r.priorErr
}
func (r *scannerAuthorityScannerRepo) UpdateSessionStats(_ context.Context, _ uuid.UUID, scans, _, _ int, _ float64) error {
	if r.statsErr != nil {
		return r.statsErr
	}
	r.stats += scans
	return nil
}
func (r *scannerAuthorityScannerRepo) LogActivity(context.Context, *entities.ScannerAuditLog) error {
	return nil
}
func (r *scannerAuthorityScannerRepo) LockAuthority(_ context.Context, scannerID, eventID, sessionID uuid.UUID, required ...entities.ScannerPermission) (*entities.ScannerUser, error) {
	r.locks++
	if r.account == nil || r.account.ID != scannerID || r.account.Status != entities.ScannerStatusActive || r.account.IsLocked() {
		return nil, ErrScannerAuthorityDenied
	}
	if err := requireScannerPermissions(r.account, required...); err != nil {
		return nil, err
	}
	if eventID != uuid.Nil && (!r.assigned || eventID != r.assignedEventID) {
		return nil, ErrScannerAuthorityDenied
	}
	if sessionID != uuid.Nil && (r.session == nil || r.session.ID != sessionID || !r.session.IsActive || r.session.EndTime != nil) {
		return nil, ErrScannerAuthorityDenied
	}
	return r.account, nil
}
func (r *scannerAuthorityScannerRepo) RevokeScannerSessions(ctx context.Context, id uuid.UUID) error {
	if r.sessionErr != nil {
		return r.sessionErr
	}
	if r.endErr != nil {
		return r.endErr
	}
	if r.session != nil && r.session.IsActive {
		if err := r.EndSession(ctx, r.session.ID); err != nil {
			return err
		}
	}
	r.account.OfflineAuthorityEpoch++
	return nil
}
func (r *scannerAuthorityScannerRepo) EndSession(_ context.Context, id uuid.UUID) error {
	if r.endErr != nil {
		return r.endErr
	}
	if r.session == nil || r.session.ID != id {
		return entities.ErrNotFoundError
	}
	now := time.Now()
	r.session.EndTime = &now
	r.session.IsActive = false
	return nil
}
func (r *scannerAuthorityScannerRepo) CreateSession(_ context.Context, session *entities.ScannerSession) error {
	r.session = session
	return nil
}

type scannerAuthorityTicketRepo struct {
	repositories.TicketRepository
	ticket                *entities.Ticket
	redeemed              int
	beforeGet             func()
	manifestReads         int
	getSnapshotBeforeHook bool
}

func (r *scannerAuthorityTicketRepo) GetByID(context.Context, uuid.UUID) (*entities.Ticket, error) {
	cp := *r.ticket
	if r.beforeGet != nil {
		r.beforeGet()
	}
	if !r.getSnapshotBeforeHook {
		cp = *r.ticket
	}
	return &cp, nil
}
func (r *scannerAuthorityTicketRepo) GetBySerialNumber(context.Context, string) (*entities.Ticket, error) {
	cp := *r.ticket
	return &cp, nil
}
func (r *scannerAuthorityTicketRepo) GetByEvent(_ context.Context, _ uuid.UUID, filter repositories.TicketFilter) ([]*entities.Ticket, *repositories.PaginationResult, error) {
	r.manifestReads++
	return []*entities.Ticket{r.ticket}, repositories.NewPaginationResult(filter.Page, filter.Limit, 1), nil
}
func (r *scannerAuthorityTicketRepo) MarkRedeemed(context.Context, uuid.UUID, string) error {
	if r.ticket.Status != entities.TicketStatusActive {
		return entities.ErrTicketNotFound
	}
	r.redeemed++
	r.ticket.Status = entities.TicketStatusRedeemed
	return nil
}

type scannerAuthorityOrderLines struct {
	repositories.OrderLineRepository
}

func (*scannerAuthorityOrderLines) GetByID(context.Context, uuid.UUID) (*entities.OrderLine, error) {
	return &entities.OrderLine{UnitPrice: 10}, nil
}

type scannerAuthorityManager struct {
	repositories.RepositoryManager
	scanners *scannerAuthorityScannerRepo
	tickets  *scannerAuthorityTicketRepo
}

func (m *scannerAuthorityManager) ScannerUsers() repositories.ScannerUserRepository {
	return m.scanners
}
func (m *scannerAuthorityManager) Tickets() repositories.TicketRepository { return m.tickets }
func (m *scannerAuthorityManager) UnitOfWork() repositories.UnitOfWork {
	return &scannerAuthorityUOW{manager: m}
}

type scannerAuthorityUOW struct{ manager *scannerAuthorityManager }

func (u *scannerAuthorityUOW) Begin(ctx context.Context) (repositories.Transaction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &scannerAuthorityTx{manager: u.manager, ctx: ctx}, nil
}

type scannerAuthorityTx struct {
	repositories.Transaction
	manager *scannerAuthorityManager
	ctx     context.Context
}

func (t *scannerAuthorityTx) Context() context.Context { return t.ctx }
func (*scannerAuthorityTx) Commit() error              { return nil }
func (*scannerAuthorityTx) Rollback() error            { return nil }
func (t *scannerAuthorityTx) ScannerUsers() repositories.ScannerUserRepository {
	return t.manager.scanners
}
func (t *scannerAuthorityTx) Tickets() repositories.TicketRepository { return t.manager.tickets }
func (*scannerAuthorityTx) OrderLines() repositories.OrderLineRepository {
	return &scannerAuthorityOrderLines{}
}

func scannerAuthorityFixture(t *testing.T) (*ScannerAuthService, *scannerAuthorityManager, string) {
	t.Helper()
	privatePEM, _, err := ticketjwt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ticketjwt.NewSignerFromPEM(privatePEM)
	if err != nil {
		t.Fatal(err)
	}
	return scannerAuthorityFixtureWithSigner(t, signer)
}

func scannerAuthorityFixtureWithSigner(t *testing.T, signer *ticketjwt.Signer) (*ScannerAuthService, *scannerAuthorityManager, string) {
	t.Helper()
	account := &entities.ScannerUser{ID: uuid.New(), OfflineAuthorityEpoch: 1, Role: entities.ScannerRoleOperator, Status: entities.ScannerStatusActive, Permissions: []string{"scan_tickets", "manual_entry"}}
	session := &entities.ScannerSession{ID: uuid.New(), ScannerID: account.ID, EventID: uuid.New(), StartTime: time.Now().Add(-time.Minute), IsActive: true}
	expiresAt := session.StartTime.Add(5 * time.Minute)
	session.OfflineAuthorityExpiresAt = &expiresAt
	ticket := &entities.Ticket{ID: uuid.New(), EventID: session.EventID, OrderLineID: uuid.New(), Status: entities.TicketStatusActive, SerialNumber: "TIX-ABC123-123ABC"}
	m := &scannerAuthorityManager{scanners: &scannerAuthorityScannerRepo{account: account, session: session, assigned: true, assignedEventID: session.EventID}, tickets: &scannerAuthorityTicketRepo{ticket: ticket}}
	code, err := signer.Sign(ticket.ID, ticket.EventID, ticket.SerialNumber, ticket.OrderLineID)
	if err != nil {
		t.Fatal(err)
	}
	return NewScannerAuthService(m, nil, ticketjwt.NewVerifierFromSigner(signer), nil), m, code
}
func scannerAuthorityValidate(s *ScannerAuthService, m *scannerAuthorityManager, code string) (*entities.TicketValidationResponse, error) {
	return s.ValidateTicket(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil)
}
func scannerAuthorityRequireDeniedWithoutRedemption(t *testing.T, m *scannerAuthorityManager, resp *entities.TicketValidationResponse, err error) {
	t.Helper()
	if err == nil && resp != nil && resp.Valid {
		t.Fatalf("revoked authority admitted ticket: %+v", resp)
	}
	if m.tickets.redeemed != 0 {
		t.Fatalf("unauthorized ticket mutation: redeemed=%d", m.tickets.redeemed)
	}
}

func TestScannerAuthorityServiceSignedTicketPositiveControl(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	resp, err := scannerAuthorityValidate(s, m, code)
	if err != nil || resp == nil || !resp.Valid || m.tickets.redeemed != 1 {
		t.Fatalf("positive control failed: response=%+v err=%v redeemed=%d", resp, err, m.tickets.redeemed)
	}
}
func TestScannerAuthorityServiceRevokedAssignmentDeniesActiveSession(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	m.scanners.assigned = false // Session remains active, exactly as the current unassign path leaves it.
	resp, err := scannerAuthorityValidate(s, m, code)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}
func TestScannerAuthorityServiceExplicitScanOnlyDeniesManualEntry(t *testing.T) {
	s, m, _ := scannerAuthorityFixture(t)
	m.scanners.account.Permissions = []string{"scan_tickets"}
	resp, err := scannerAuthorityValidate(s, m, m.tickets.ticket.SerialNumber)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}
func TestScannerAuthorityServiceLockedAccountDeniesAdmission(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	locked := time.Now().Add(time.Hour)
	m.scanners.account.LockedUntil = &locked
	resp, err := scannerAuthorityValidate(s, m, code)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}
func TestScannerAuthorityServiceForeignReceiptCannotBypassSession(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	ticketID := m.tickets.ticket.ID
	m.scanners.prior = &entities.TicketValidation{ID: uuid.New(), TicketID: &ticketID, ScannerID: uuid.New(), SessionID: uuid.New(), ValidationResult: "valid"}
	m.scanners.assigned = false
	cid := "foreign-receipt"
	resp, err := s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, uuid.New(), uuid.New(), code, nil, time.Now(), true, &cid)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}

func TestScannerAuthorityServiceReceiptBindingRejectsForeignOwnerOrSession(t *testing.T) {
	for _, foreign := range []string{"scanner", "session", "ticket"} {
		t.Run(foreign, func(t *testing.T) {
			s, m, code := scannerAuthorityFixture(t)
			ticketID := m.tickets.ticket.ID
			prior := &entities.TicketValidation{ID: uuid.New(), TicketID: &ticketID, ScannerID: m.scanners.account.ID, SessionID: m.scanners.session.ID, ValidationResult: "valid"}
			switch foreign {
			case "scanner":
				prior.ScannerID = uuid.New()
			case "session":
				prior.SessionID = uuid.New()
			case "ticket":
				other := uuid.New()
				prior.TicketID = &other
			}
			m.scanners.prior = prior
			cid := "foreign-" + foreign
			resp, err := s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil, time.Now(), false, &cid)
			scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
		})
	}
}

func TestScannerAuthorityServiceRevocationBetweenPreflightAndCommit(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	m.tickets.beforeGet = func() { m.scanners.assigned = false }
	resp, err := scannerAuthorityValidate(s, m, code)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}
func TestScannerAuthorityServiceManualPermissionRemovedBeforeCommit(t *testing.T) {
	s, m, _ := scannerAuthorityFixture(t)
	m.tickets.beforeGet = func() { m.scanners.account.Permissions = []string{"scan_tickets"} }
	resp, err := scannerAuthorityValidate(s, m, m.tickets.ticket.SerialNumber)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}
func scannerAuthorityAllowOffline(m *scannerAuthorityManager) {
	m.scanners.account.Role = entities.ScannerRoleLead
	m.scanners.account.Permissions = []string{"scan_tickets", "manual_entry", "bulk_scan"}
}
func TestScannerAuthorityServiceOfflineLease(t *testing.T) {
	for _, scenario := range []string{"missing", "old_session", "expired", "zero_timestamp", "future_timestamp", "before_session"} {
		t.Run(scenario, func(t *testing.T) {
			s, m, code := scannerAuthorityFixture(t)
			scannerAuthorityAllowOffline(m)
			occurredAt := time.Now().Add(-time.Second)
			lease := []uuid.UUID{m.scanners.session.ID}
			switch scenario {
			case "missing":
				lease = nil
			case "old_session":
				lease = []uuid.UUID{uuid.New()}
			case "expired":
				m.scanners.session.StartTime = time.Now().Add(-16 * time.Minute)
			case "zero_timestamp":
				occurredAt = time.Time{}
			case "future_timestamp":
				occurredAt = time.Now().Add(time.Minute)
			case "before_session":
				occurredAt = m.scanners.session.StartTime.Add(-time.Second)
			}
			cid := fmt.Sprintf("lease-%s", scenario)
			resp, err := s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil, occurredAt, true, &cid, lease...)
			scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
		})
	}
}
func TestScannerAuthorityServiceOfflineReceiptReplayPreservesHistory(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	scannerAuthorityAllowOffline(m)
	cid := "same-scanner-offline-receipt"
	when := time.Now().Add(-time.Second)
	validate := func() (*entities.TicketValidationResponse, error) {
		return s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil, when, true, &cid, m.scanners.session.ID)
	}
	first, err := validate()
	if err != nil || first == nil || !first.Valid {
		t.Fatalf("offline positive control: response=%+v err=%v", first, err)
	}
	m.scanners.prior = m.scanners.validations[0]
	replay, err := validate()
	if err != nil || replay == nil || !replay.Valid || m.tickets.redeemed != 1 || len(m.scanners.validations) != 1 || m.scanners.stats != 1 {
		t.Fatalf("receipt replay mutated prior admission: response=%+v err=%v redemptions=%d audit=%d stats=%d", replay, err, m.tickets.redeemed, len(m.scanners.validations), m.scanners.stats)
	}
	m.scanners.assigned = false
	revoked, err := validate()
	if err == nil && revoked != nil && revoked.Valid {
		t.Fatalf("revoked assignment reused historical receipt: %+v", revoked)
	}
	if m.tickets.redeemed != 1 || len(m.scanners.validations) != 1 || m.scanners.stats != 1 {
		t.Fatal("revocation erased or rewrote historical admission")
	}
}
func TestScannerAuthorityServiceManifestUsesCurrentBoundedAuthority(t *testing.T) {
	s, m, _ := scannerAuthorityFixture(t)
	scannerAuthorityAllowOffline(m)
	filter := repositories.TicketFilter{BaseFilter: repositories.BaseFilter{Page: 1, Limit: 10}}
	manifest, err := s.BuildManifest(context.Background(), m.scanners.account.ID, m.scanners.session.EventID, filter)
	if err != nil || manifest == nil || manifest.SessionID != m.scanners.session.ID || !manifest.ExpiresAt.Equal(m.scanners.session.StartTime.Add(5*time.Minute)) || m.scanners.locks == 0 {
		t.Fatalf("manifest positive control failed: manifest=%+v err=%v", manifest, err)
	}
	m.scanners.assigned = false
	reads := m.tickets.manifestReads
	if _, err := s.BuildManifest(context.Background(), m.scanners.account.ID, m.scanners.session.EventID, filter); err == nil {
		t.Fatal("revoked scanner received a new manifest")
	}
	if m.tickets.manifestReads != reads {
		t.Fatal("revoked manifest request read tickets")
	}
	m.scanners.assigned = true
	m.scanners.session.StartTime = time.Now().Add(-16 * time.Minute)
	if _, err := s.BuildManifest(context.Background(), m.scanners.account.ID, m.scanners.session.EventID, filter); err == nil {
		t.Fatal("expired session received a new manifest")
	}
}

func TestScannerAuthorityServiceCancellationBeforeAdmissionTransaction(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.tickets.beforeGet = cancel
	resp, err := s.ValidateTicket(ctx, m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got response=%+v err=%v", resp, err)
	}
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
}

func TestScannerAuthorityServiceDatabaseErrorsFailClosed(t *testing.T) {
	for _, boundary := range []string{"assignment", "receipt"} {
		t.Run(boundary, func(t *testing.T) {
			s, m, code := scannerAuthorityFixture(t)
			dbErr := errors.New("database temporarily unavailable")
			if boundary == "assignment" {
				m.scanners.assignmentErr = dbErr
			} else {
				m.scanners.priorErr = dbErr
			}
			cid := "db-error-receipt"
			resp, err := s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil, time.Now(), false, &cid)
			if !errors.Is(err, dbErr) {
				t.Fatalf("database failure lost: response=%+v err=%v", resp, err)
			}
			scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
		})
	}
}

func TestScannerAuthorityServiceSessionEventChangePreservesAuditAndRejectsOldSession(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	oldSession := m.scanners.session
	ticketID := m.tickets.ticket.ID
	prior := &entities.TicketValidation{ID: uuid.New(), TicketID: &ticketID, ScannerID: m.scanners.account.ID, SessionID: oldSession.ID, ValidationResult: "valid"}
	m.scanners.validations = []*entities.TicketValidation{prior}
	newEvent := uuid.New()
	m.scanners.assignedEventID = newEvent
	request := entities.ScannerSessionStartRequest{EventID: newEvent, Location: "  North Gate  ", Notes: "  Crew  "}
	newSession, err := s.StartSession(context.Background(), m.scanners.account.ID, request)
	if err != nil || newSession == nil || newSession.ID == oldSession.ID || newSession.EventID != newEvent {
		t.Fatalf("event change failed: session=%+v err=%v", newSession, err)
	}
	if newSession.Location == nil || *newSession.Location != "North Gate" || newSession.Notes == nil || *newSession.Notes != "Crew" {
		t.Fatal("session did not preserve normalized operator metadata")
	}
	if oldSession.EndTime == nil || oldSession.IsActive || len(m.scanners.validations) != 1 || m.scanners.validations[0] != prior {
		t.Fatal("event change failed to end old session or rewrote prior audit")
	}
	resp, err := s.ValidateTicket(context.Background(), m.scanners.account.ID, oldSession.ID, oldSession.EventID, code, nil)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
	m.scanners.assigned = false
	if _, err := s.StartSession(context.Background(), m.scanners.account.ID, request); !errors.Is(err, ErrScannerAuthorityDenied) {
		t.Fatalf("revoked assignment started session: %v", err)
	}
}

// This is service-level scheduling evidence; the separate PostgreSQL gate must
// prove the repository's actual row-lock behavior across independent handles.
func TestScannerAuthorityService128ConcurrentRevocationsAfterPreflight(t *testing.T) {
	privatePEM, _, err := ticketjwt.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ticketjwt.NewSignerFromPEM(privatePEM)
	if err != nil {
		t.Fatal(err)
	}
	type admission struct {
		service          *ScannerAuthService
		manager          *scannerAuthorityManager
		code             string
		entered, revoked chan struct{}
	}
	items := make([]admission, 128)
	for i := range items {
		s, m, code := scannerAuthorityFixtureWithSigner(t, signer)
		items[i] = admission{s, m, code, make(chan struct{}), make(chan struct{})}
	}
	var scans, revokes sync.WaitGroup
	start := make(chan struct{})
	for i := range items {
		item := &items[i]
		item.manager.tickets.beforeGet = func() { close(item.entered); <-item.revoked }
		revokes.Add(1)
		go func() {
			defer revokes.Done()
			<-item.entered
			item.manager.scanners.assigned = false
			close(item.revoked)
		}()
		scans.Add(1)
		go func() {
			defer scans.Done()
			<-start
			resp, err := scannerAuthorityValidate(item.service, item.manager, item.code)
			if err == nil && resp != nil && resp.Valid {
				t.Errorf("revocation admitted ticket %s", item.manager.tickets.ticket.ID)
			}
			if item.manager.tickets.redeemed != 0 || len(item.manager.scanners.validations) != 0 || item.manager.scanners.stats != 0 {
				t.Errorf("revoked admission mutated ticket/audit/stats for %s", item.manager.tickets.ticket.ID)
			}
		}()
	}
	close(start)
	scans.Wait()
	revokes.Wait()
}

func TestScannerAuthorityServiceConcurrentReceiptAppliedDuringTicketLookup(t *testing.T) {
	for _, snapshot := range []bool{false, true} {
		t.Run(fmt.Sprintf("stale_ticket_snapshot_%v", snapshot), func(t *testing.T) {
			s, m, code := scannerAuthorityFixture(t)
			scannerAuthorityAllowOffline(m)
			cid := "concurrent-identical-receipt"
			when := time.Now().Add(-time.Second)
			m.tickets.getSnapshotBeforeHook = snapshot
			m.tickets.beforeGet = func() {
				ticketID := m.tickets.ticket.ID
				prior := &entities.TicketValidation{ID: uuid.New(), TicketID: &ticketID, ScannerID: m.scanners.account.ID, SessionID: m.scanners.session.ID, ValidationResult: "valid", ValidationTimestamp: when, IsOffline: true, ClientValidationID: &cid}
				m.scanners.prior = prior
				m.scanners.validations = []*entities.TicketValidation{prior}
				m.scanners.stats = 1
				m.tickets.ticket.Status = entities.TicketStatusRedeemed
				m.tickets.redeemed = 1
			}
			resp, err := s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil, when, true, &cid, m.scanners.session.ID)
			if err != nil || resp == nil || !resp.Valid || m.tickets.redeemed != 1 || len(m.scanners.validations) != 1 || m.scanners.stats != 1 {
				t.Fatalf("concurrent receipt retry changed admission: response=%+v err=%v redemptions=%d audit=%d stats=%d", resp, err, m.tickets.redeemed, len(m.scanners.validations), m.scanners.stats)
			}
		})
	}
}

type scannerAuthorityTokenIssuer struct {
	pkgjwt.Service
	identity  uuid.UUID
	generated int
	role      string
}

func (i *scannerAuthorityTokenIssuer) GenerateScannerTokenPair(_ uuid.UUID, role string, epoch int64) (string, string, error) {
	if epoch < 1 {
		return "", "", errors.New("invalid epoch")
	}
	i.generated += 2
	i.role = role
	return "access", "refresh", nil
}
func (i *scannerAuthorityTokenIssuer) GenerateAccessToken(_ uuid.UUID, role string) (string, error) {
	i.generated++
	i.role = role
	return "access", nil
}
func (i *scannerAuthorityTokenIssuer) GenerateRefreshToken(_ uuid.UUID, role string) (string, error) {
	i.generated++
	i.role = role
	return "refresh", nil
}
func (i *scannerAuthorityTokenIssuer) ValidateRefreshToken(string) (*pkgjwt.Claims, error) {
	return &pkgjwt.Claims{UserID: i.identity.String(), ScannerEpoch: 1, Role: string(entities.ScannerRoleSupervisor)}, nil
}

func TestScannerAuthorityServiceLoginAndRefreshDenyInvalidCurrentAuthorityBeforeTokenIssue(t *testing.T) {
	for _, boundary := range []string{"login", "refresh"} {
		for _, state := range []string{"unknown_role", "malformed_permissions", "locked", "inactive"} {
			t.Run(boundary+"_"+state, func(t *testing.T) {
				s, m, _ := scannerAuthorityFixture(t)
				i := &scannerAuthorityTokenIssuer{identity: m.scanners.account.ID}
				s.jwtService = i
				switch state {
				case "unknown_role":
					m.scanners.account.Role = "unrecognized_scanner_role"
				case "malformed_permissions":
					m.scanners.account.Permissions = []string{"manual_entry", "manual_entry"}
				case "locked":
					until := time.Now().Add(time.Minute)
					m.scanners.account.LockedUntil = &until
				case "inactive":
					m.scanners.account.Status = entities.ScannerStatusInactive
				}
				var response *entities.ScannerLoginResponse
				var err error
				if boundary == "login" {
					response, err = s.Login(context.Background(), "scanner", "correct-password", "127.0.0.1", "test")
				} else {
					response, err = s.RefreshToken(context.Background(), "old-valid-refresh")
				}
				if err != nil || response == nil || response.Success || i.generated != 0 {
					t.Fatalf("invalid current authority issued credentials: response=%+v err=%v tokens=%d", response, err, i.generated)
				}
			})
		}
	}
}

func TestScannerAuthorityServiceLoginAndRefreshUseCurrentRestrictedRole(t *testing.T) {
	s, m, _ := scannerAuthorityFixture(t)
	hash, err := bcrypt.GenerateFromPassword([]byte("correct-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	m.scanners.account.PasswordHash = string(hash)
	m.scanners.account.Permissions = []string{"scan_tickets"}
	i := &scannerAuthorityTokenIssuer{identity: m.scanners.account.ID}
	s.jwtService = i
	login, err := s.Login(context.Background(), "scanner", "correct-password", "127.0.0.1", "test")
	if err != nil || login == nil || !login.Success || i.role != string(entities.ScannerRoleOperator) {
		t.Fatalf("login current authority failed: response=%+v err=%v role=%s", login, err, i.role)
	}
	refreshed, err := s.RefreshToken(context.Background(), "previous-supervisor-refresh")
	if err != nil || refreshed == nil || !refreshed.Success || i.role != string(entities.ScannerRoleOperator) || len(refreshed.Scanner.Permissions) != 1 || refreshed.Scanner.Permissions[0] != "scan_tickets" {
		t.Fatalf("refresh retained old authority: response=%+v err=%v role=%s", refreshed, err, i.role)
	}
}

func TestScannerAuthorityServiceLogoutPropagatesSessionFailure(t *testing.T) {
	for _, boundary := range []string{"lookup", "end"} {
		t.Run(boundary, func(t *testing.T) {
			s, m, _ := scannerAuthorityFixture(t)
			dbErr := errors.New("session database temporarily unavailable")
			if boundary == "lookup" {
				m.scanners.sessionErr = dbErr
			} else {
				m.scanners.endErr = dbErr
			}
			err := s.Logout(context.Background(), m.scanners.account.ID)
			if !errors.Is(err, dbErr) {
				t.Fatalf("logout reported success while session remained active: err=%v", err)
			}
			if !m.scanners.session.IsActive || m.scanners.session.EndTime != nil {
				t.Fatal("failed logout rewrote the session")
			}
		})
	}
}

type scannerAuthoritySettings struct {
	repositories.SystemSettingsRepository
	values map[string]string
}

func (r *scannerAuthoritySettings) GetAll(context.Context) (map[string]string, error) {
	return r.values, nil
}

func TestScannerAuthorityServicePersistedOfflineLeaseCannotBeRevived(t *testing.T) {
	for _, state := range []string{"missing", "expired_before_config_increase"} {
		t.Run(state, func(t *testing.T) {
			s, m, code := scannerAuthorityFixture(t)
			scannerAuthorityAllowOffline(m)
			s.cfg = config.New(&scannerAuthoritySettings{values: map[string]string{"scanner_offline_authorization_minutes": "15"}}, time.Minute)
			if state == "missing" {
				m.scanners.session.OfflineAuthorityExpiresAt = nil
			} else {
				m.scanners.session.StartTime = time.Now().Add(-6 * time.Minute)
				expired := m.scanners.session.StartTime.Add(5 * time.Minute)
				m.scanners.session.OfflineAuthorityExpiresAt = &expired
			}
			cid := "immutable-lease-" + state
			resp, err := s.ValidateTicketWithMeta(context.Background(), m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil, time.Now().Add(-time.Second), true, &cid, m.scanners.session.ID)
			scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
		})
	}
}

func TestScannerRejectedValidationFailsClosedWhenAuditCannotPersist(t *testing.T) {
	s, m, _ := scannerAuthorityFixture(t)
	m.scanners.validationErr = errors.New("audit unavailable")

	resp, err := scannerAuthorityValidate(s, m, "not-a-signed-ticket")
	if err == nil {
		t.Fatalf("expected durable-audit failure, got response=%+v", resp)
	}
	if !strings.Contains(err.Error(), "cannot durably audit rejected scan") {
		t.Fatalf("unexpected error: %v", err)
	}
	if m.tickets.redeemed != 0 || m.scanners.stats != 0 || len(m.scanners.validations) != 0 {
		t.Fatalf("audit failure mutated gate state: redeemed=%d stats=%d audits=%d", m.tickets.redeemed, m.scanners.stats, len(m.scanners.validations))
	}
}

// The token epoch must be checked again after the middleware and preflight,
// under the same lock as the ticket write.
func TestScannerBearerEpochChangesBeforeAdmissionCommit(t *testing.T) {
	s, m, code := scannerAuthorityFixture(t)
	ctx := repositories.WithScannerBearer(context.Background(), m.scanners.account.ID, 1)
	m.tickets.beforeGet = func() { m.scanners.account.OfflineAuthorityEpoch++ }
	resp, err := s.ValidateTicket(ctx, m.scanners.account.ID, m.scanners.session.ID, m.scanners.session.EventID, code, nil)
	scannerAuthorityRequireDeniedWithoutRedemption(t, m, resp, err)
	if !errors.Is(err, ErrScannerAuthorityDenied) {
		t.Fatalf("expected authority denial, got %v", err)
	}
	if m.scanners.stats != 0 || len(m.scanners.validations) != 0 {
		t.Fatal("stale bearer wrote admission evidence")
	}
}

func TestScannerRefusalRequiresDurableCounters(t *testing.T) {
	s, m, _ := scannerAuthorityFixture(t)
	m.scanners.statsErr = errors.New("counter unavailable")
	resp, err := scannerAuthorityValidate(s, m, "not-a-signed-ticket")
	if !errors.Is(err, m.scanners.statsErr) || resp != nil {
		t.Fatalf("rejected scan lost counter error: %v response=%v", err, resp != nil)
	}
}
