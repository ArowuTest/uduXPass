package scanner

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/pkg/ticketjwt"
)

const (
	offlinePolicyVersion      = 1
	offlineDefaultLease       = 5 * time.Minute
	offlineMaxLease           = 15 * time.Minute
	offlineMaxManifestTickets = 12000
	offlineMaxPageSize        = 2000
	offlineMaxBatchItems      = 200
)

var (
	ErrOfflineAuthorityDenied      = errors.New("scanner offline authority denied")
	ErrOfflineAuthorityUnavailable = errors.New("scanner offline authority unavailable")
	ErrOfflineInvalidLease         = errors.New("invalid scanner offline lease")
	ErrOfflineReplayConflict       = errors.New("immutable scanner offline validation conflict")

	offlineValidationIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

type OfflineAuthorityService struct {
	repos          repositories.RepositoryManager
	ticketVerifier *ticketjwt.Verifier
	signingKey     ed25519.PrivateKey
	leaseTTL       time.Duration
}

type OfflineManifestPage struct {
	EventID              string                                  `json:"event_id"`
	ScannerID            string                                  `json:"scanner_id"`
	ManifestSessionID    string                                  `json:"manifest_session_id"`
	LeaseID              string                                  `json:"lease_id"`
	LeaseToken           string                                  `json:"lease_token"`
	ManifestID           string                                  `json:"manifest_id"`
	DeviceID             string                                  `json:"device_id"`
	DeviceKeyFingerprint string                                  `json:"device_key_fingerprint"`
	ManifestDigest       string                                  `json:"manifest_digest"`
	LeasePublicKey       string                                  `json:"lease_public_key"`
	LeaseSignature       string                                  `json:"lease_signature"`
	PageDigest           string                                  `json:"page_digest"`
	PageSignature        string                                  `json:"page_signature"`
	AuthorityEpoch       int64                                   `json:"authority_epoch"`
	PolicyVersion        int                                     `json:"policy_version"`
	IssuedAt             time.Time                               `json:"issued_at"`
	ExpiresAt            time.Time                               `json:"expires_at"`
	GeneratedAt          time.Time                               `json:"generated_at"`
	PublicKeyPEM         string                                  `json:"public_key_pem"`
	Tickets              []entities.ScannerOfflineManifestTicket `json:"tickets"`
	Page                 int                                     `json:"page"`
	Limit                int                                     `json:"limit"`
	Total                int                                     `json:"total"`
	TotalPages           int                                     `json:"total_pages"`
	HasNext              bool                                    `json:"has_next"`
}

type OfflineBatchItem struct {
	ClientValidationID string    `json:"client_validation_id"`
	TicketCode         string    `json:"ticket_code"`
	EventID            string    `json:"event_id"`
	ValidatedAt        time.Time `json:"validated_at"`
	Notes              *string   `json:"notes,omitempty"`
}

type OfflineBatchResult struct {
	ClientValidationID string                                      `json:"client_validation_id"`
	Result             entities.ScannerOfflineReconciliationResult `json:"result"`
	Valid              bool                                        `json:"valid"`
	AlreadyValidated   bool                                        `json:"already_validated"`
	Message            string                                      `json:"message"`
	ReconciledAt       time.Time                                   `json:"reconciled_at"`
}

// NewOfflineAuthorityService never creates an ephemeral signing key. When the
// seed is absent the service remains available for durable epoch revocation but
// manifest issuance/reconciliation fails closed.
func NewOfflineAuthorityService(repos repositories.RepositoryManager, verifier *ticketjwt.Verifier) (*OfflineAuthorityService, error) {
	if repos == nil || verifier == nil {
		return nil, ErrOfflineAuthorityUnavailable
	}
	service := &OfflineAuthorityService{repos: repos, ticketVerifier: verifier, leaseTTL: offlineDefaultLease}

	rawSeed := strings.TrimSpace(os.Getenv("SCANNER_OFFLINE_ED25519_SEED_B64"))
	if rawSeed != "" {
		seed, err := base64.StdEncoding.DecodeString(rawSeed)
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, fmt.Errorf("%w: SCANNER_OFFLINE_ED25519_SEED_B64 must decode to exactly %d bytes", ErrOfflineAuthorityUnavailable, ed25519.SeedSize)
		}
		service.signingKey = ed25519.NewKeyFromSeed(seed)
	}

	if rawTTL := strings.TrimSpace(os.Getenv("SCANNER_OFFLINE_LEASE_SECONDS")); rawTTL != "" {
		seconds, err := strconv.Atoi(rawTTL)
		if err != nil || seconds < 30 || seconds > int(offlineMaxLease.Seconds()) {
			return nil, fmt.Errorf("%w: SCANNER_OFFLINE_LEASE_SECONDS must be between 30 and %d", ErrOfflineAuthorityUnavailable, int(offlineMaxLease.Seconds()))
		}
		service.leaseTTL = time.Duration(seconds) * time.Second
	}
	return service, nil
}

func newOfflineAuthorityServiceForTests(repos repositories.RepositoryManager, verifier *ticketjwt.Verifier, seed []byte, ttl time.Duration) (*OfflineAuthorityService, error) {
	if repos == nil || verifier == nil || len(seed) != ed25519.SeedSize || ttl < 30*time.Second || ttl > offlineMaxLease {
		return nil, ErrOfflineAuthorityUnavailable
	}
	return &OfflineAuthorityService{
		repos: repos, ticketVerifier: verifier,
		signingKey: ed25519.NewKeyFromSeed(seed), leaseTTL: ttl,
	}, nil
}

func (s *OfflineAuthorityService) signingAvailable() bool {
	return s != nil && len(s.signingKey) == ed25519.PrivateKeySize
}

func (s *OfflineAuthorityService) PublicKeyBase64() string {
	if !s.signingAvailable() {
		return ""
	}
	return base64.StdEncoding.EncodeToString(s.signingKey.Public().(ed25519.PublicKey))
}

func writeManifestTicket(h interface{ Write([]byte) (int, error) }, ordinal int, ticket entities.ScannerOfflineManifestTicket) {
	_, _ = fmt.Fprintf(h, "%08d:%s:%d:%s:%s\n", ordinal, ticket.TicketID, len(ticket.SerialNumber), ticket.SerialNumber, ticket.Status)
}

func canonicalOfflineLease(lease *entities.ScannerOfflineLease) []byte {
	deviceID := ""
	if lease != nil && lease.DeviceID != nil {
		deviceID = lease.DeviceID.String()
	}
	return []byte(fmt.Sprintf(
		"UDUXPASS-OFFLINE-V2|%s|%s|%s|%s|%s|%s|%s|%d|%d|%d|%d|%s|%s|%s",
		lease.ID, lease.ScannerID, lease.SessionID, lease.EventID, lease.ManifestID,
		deviceID, hex.EncodeToString(lease.DeviceKeyFingerprint),
		lease.AuthorityEpoch, lease.PolicyVersion, lease.PageLimit, lease.TicketCount,
		hex.EncodeToString(lease.ManifestDigest),
		lease.IssuedAt.UTC().Format(time.RFC3339Nano),
		lease.ExpiresAt.UTC().Format(time.RFC3339Nano),
	))
}

func (s *OfflineAuthorityService) leaseToken(lease *entities.ScannerOfflineLease) string {
	return lease.ID.String() + "." + base64.RawURLEncoding.EncodeToString(lease.Signature)
}

func (s *OfflineAuthorityService) verifyLease(lease *entities.ScannerOfflineLease, token string) bool {
	if !s.signingAvailable() || lease == nil || lease.DeviceID == nil || *lease.DeviceID == uuid.Nil ||
		len(lease.DeviceKeyFingerprint) != sha256.Size || len(lease.Signature) != ed25519.SignatureSize {
		return false
	}
	expected := s.leaseToken(lease)
	if subtle.ConstantTimeCompare([]byte(expected), []byte(token)) != 1 {
		return false
	}
	return ed25519.Verify(s.signingKey.Public().(ed25519.PublicKey), canonicalOfflineLease(lease), lease.Signature)
}

func requireOfflineScannerPermissions(account *entities.ScannerUser) error {
	if account == nil || account.Status != entities.ScannerStatusActive || account.MustChangePassword {
		return ErrOfflineAuthorityDenied
	}
	if !account.HasPermission(entities.ScannerPermissionScanTickets) || !account.HasPermission(entities.ScannerPermissionBulkScan) {
		return ErrOfflineAuthorityDenied
	}
	return nil
}

func accountLockedAt(account *entities.ScannerUser, now time.Time) bool {
	return account != nil && account.LockedUntil != nil && now.Before(*account.LockedUntil)
}

func validOfflineDevice(device *entities.ScannerDevice, scannerID uuid.UUID) bool {
	return device != nil &&
		device.ID != uuid.Nil &&
		device.ScannerID == scannerID &&
		device.Status == entities.ScannerDeviceActive &&
		len(device.PublicKey) == ed25519.PublicKeySize &&
		len(device.Fingerprint) == sha256.Size
}

// currentOfflineDevice validates approved-device authority *inside* the same
// PostgreSQL transaction that ultimately issues or accepts an admission. The
// detached proof-validation transaction is necessary to reject nonce reuse but
// is not itself an authorization snapshot for later admission.
func currentOfflineDevice(
	ctx context.Context,
	repo repositories.ScannerOfflineAuthorityRepository,
	scannerID uuid.UUID,
	expected *entities.ScannerDevice,
) error {
	if !validOfflineDevice(expected, scannerID) {
		return ErrOfflineAuthorityDenied
	}
	current, err := repo.GetDevice(ctx, scannerID, expected.ID)
	if err != nil {
		if errors.Is(err, entities.ErrNotFoundError) {
			return ErrOfflineAuthorityDenied
		}
		return fmt.Errorf("load current scanner device authority: %w", err)
	}
	if !validOfflineDevice(current, scannerID) ||
		!bytes.Equal(current.PublicKey, expected.PublicKey) ||
		!bytes.Equal(current.Fingerprint, expected.Fingerprint) {
		return ErrOfflineAuthorityDenied
	}
	return nil
}

func (s *OfflineAuthorityService) IssueManifestPage(ctx context.Context, scannerID, eventID uuid.UUID, device *entities.ScannerDevice, page, limit int, leaseToken, ticketPublicKey string) (*OfflineManifestPage, error) {
	if !s.signingAvailable() {
		return nil, ErrOfflineAuthorityUnavailable
	}
	if scannerID == uuid.Nil || eventID == uuid.Nil || !validOfflineDevice(device, scannerID) ||
		page < 1 || limit < 1 || limit > offlineMaxPageSize || strings.TrimSpace(ticketPublicKey) == "" {
		return nil, ErrOfflineAuthorityDenied
	}
	if page > 1 && strings.TrimSpace(leaseToken) == "" {
		return nil, ErrOfflineInvalidLease
	}

	tx, err := s.repos.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scanner offline authority transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var lease *entities.ScannerOfflineLease
	var pageTickets []entities.ScannerOfflineManifestTicket
	if strings.TrimSpace(leaseToken) == "" {
		account, err := lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, uuid.Nil, uuid.Nil)
		if err != nil {
			return nil, err
		}
		if err := currentOfflineDevice(tx.Context(), tx.ScannerOfflineAuthority(), scannerID, device); err != nil {
			return nil, err
		}
		now, err := tx.ScannerOfflineAuthority().DatabaseNow(tx.Context())
		if err != nil {
			return nil, err
		}
		if err := requireOfflineScannerPermissions(account); err != nil || accountLockedAt(account, now) || account.OfflineAuthorityEpoch < 1 {
			return nil, ErrOfflineAuthorityDenied
		}
		session, err := tx.ScannerUsers().GetActiveSession(tx.Context(), scannerID)
		if err != nil || session == nil || session.EventID != eventID || !session.IsActive || session.EndTime != nil {
			return nil, ErrOfflineAuthorityDenied
		}
		assigned, err := tx.ScannerOfflineAuthority().ActiveAssignmentExists(tx.Context(), scannerID, eventID)
		if err != nil {
			return nil, err
		}
		if !assigned {
			return nil, ErrOfflineAuthorityDenied
		}
		tickets, err := tx.ScannerOfflineAuthority().ListEventManifestTickets(tx.Context(), eventID, offlineMaxManifestTickets+1)
		if err != nil {
			return nil, err
		}
		if len(tickets) > offlineMaxManifestTickets {
			return nil, ErrOfflineAuthorityDenied
		}
		digest := sha256.New()
		for i := range tickets {
			tickets[i].Ordinal = i
			writeManifestTicket(digest, i, tickets[i])
		}
		deviceID := device.ID
		lease = &entities.ScannerOfflineLease{
			ID: uuid.New(), ScannerID: scannerID, SessionID: session.ID, EventID: eventID,
			ManifestID: uuid.New(), DeviceID: &deviceID,
			DeviceKeyFingerprint: append([]byte(nil), device.Fingerprint...),
			AuthorityEpoch:       account.OfflineAuthorityEpoch,
			PolicyVersion:        offlinePolicyVersion, PageLimit: limit, TicketCount: len(tickets),
			ManifestDigest: digest.Sum(nil), IssuedAt: now, ExpiresAt: now.Add(s.leaseTTL),
		}
		lease.Signature = ed25519.Sign(s.signingKey, canonicalOfflineLease(lease))
		if err := tx.ScannerOfflineAuthority().CreateLeaseWithManifest(tx.Context(), lease, tickets); err != nil {
			return nil, err
		}
		end := limit
		if end > len(tickets) {
			end = len(tickets)
		}
		pageTickets = append([]entities.ScannerOfflineManifestTicket(nil), tickets[:end]...)
	} else {
		leaseID, err := parseOfflineLeaseID(leaseToken)
		if err != nil {
			return nil, err
		}
		lease, err = tx.ScannerOfflineAuthority().GetLease(tx.Context(), leaseID)
		if err != nil || !s.verifyLease(lease, leaseToken) {
			return nil, ErrOfflineInvalidLease
		}
		if lease.ScannerID != scannerID || lease.EventID != eventID || lease.PageLimit != limit ||
			lease.DeviceID == nil || *lease.DeviceID != device.ID ||
			!bytes.Equal(lease.DeviceKeyFingerprint, device.Fingerprint) {
			return nil, ErrOfflineInvalidLease
		}
		now, err := tx.ScannerOfflineAuthority().DatabaseNow(tx.Context())
		if err != nil {
			return nil, err
		}
		if !now.Before(lease.ExpiresAt) {
			return nil, ErrOfflineAuthorityDenied
		}
		account, err := lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, eventID, lease.SessionID, entities.ScannerPermissionScanTickets, entities.ScannerPermissionBulkScan)
		if err != nil {
			return nil, err
		}
		if err := currentOfflineDevice(tx.Context(), tx.ScannerOfflineAuthority(), scannerID, device); err != nil {
			return nil, err
		}
		if account.OfflineAuthorityEpoch != lease.AuthorityEpoch || account.MustChangePassword || accountLockedAt(account, now) {
			return nil, ErrOfflineAuthorityDenied
		}
		offset := (page - 1) * limit
		if offset > 10000 || offset >= maxInt(lease.TicketCount, 1) {
			return nil, ErrOfflineInvalidLease
		}
		pageTickets, err = tx.ScannerOfflineAuthority().GetManifestPage(tx.Context(), lease.ID, offset, limit)
		if err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit scanner offline manifest authority: %w", err)
	}
	return s.buildManifestPage(lease, page, pageTickets, ticketPublicKey)
}

func (s *OfflineAuthorityService) buildManifestPage(lease *entities.ScannerOfflineLease, page int, tickets []entities.ScannerOfflineManifestTicket, ticketPublicKey string) (*OfflineManifestPage, error) {
	if lease == nil || !s.verifyLease(lease, s.leaseToken(lease)) {
		return nil, ErrOfflineInvalidLease
	}
	totalPages := (lease.TicketCount + lease.PageLimit - 1) / lease.PageLimit
	if totalPages == 0 {
		totalPages = 1
	}
	if page < 1 || page > totalPages {
		return nil, ErrOfflineInvalidLease
	}
	expected := lease.TicketCount - (page-1)*lease.PageLimit
	if expected > lease.PageLimit {
		expected = lease.PageLimit
	}
	if expected < 0 || len(tickets) != expected {
		return nil, ErrOfflineInvalidLease
	}
	pageHash := sha256.New()
	for i, ticket := range tickets {
		writeManifestTicket(pageHash, (page-1)*lease.PageLimit+i, ticket)
	}
	pageDigest := pageHash.Sum(nil)
	payload := append(append([]byte{}, canonicalOfflineLease(lease)...), []byte(fmt.Sprintf("|PAGE|%d|%s", page, hex.EncodeToString(pageDigest)))...)
	pageSignature := ed25519.Sign(s.signingKey, payload)

	if tickets == nil {
		tickets = []entities.ScannerOfflineManifestTicket{}
	}
	return &OfflineManifestPage{
		EventID: lease.EventID.String(), ScannerID: lease.ScannerID.String(),
		ManifestSessionID: lease.SessionID.String(), LeaseID: lease.ID.String(),
		LeaseToken: s.leaseToken(lease), ManifestID: lease.ManifestID.String(),
		DeviceID: lease.DeviceID.String(), DeviceKeyFingerprint: hex.EncodeToString(lease.DeviceKeyFingerprint),
		ManifestDigest: hex.EncodeToString(lease.ManifestDigest), LeasePublicKey: s.PublicKeyBase64(),
		LeaseSignature: base64.RawURLEncoding.EncodeToString(lease.Signature),
		PageDigest:     hex.EncodeToString(pageDigest), PageSignature: base64.RawURLEncoding.EncodeToString(pageSignature),
		AuthorityEpoch: lease.AuthorityEpoch, PolicyVersion: lease.PolicyVersion,
		IssuedAt: lease.IssuedAt, ExpiresAt: lease.ExpiresAt, GeneratedAt: lease.IssuedAt,
		PublicKeyPEM: ticketPublicKey, Tickets: tickets, Page: page, Limit: lease.PageLimit,
		Total: lease.TicketCount, TotalPages: totalPages, HasNext: page < totalPages,
	}, nil
}

func parseOfflineLeaseID(token string) (uuid.UUID, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return uuid.Nil, ErrOfflineInvalidLease
	}
	id, err := uuid.Parse(parts[0])
	if err != nil || id == uuid.Nil {
		return uuid.Nil, ErrOfflineInvalidLease
	}
	return id, nil
}

// classifyOfflineCaptureWindow validates when the physical scan was captured,
// not when the device happened to reconnect. A delayed reconnect after lease
// expiry is acceptable when the signed evidence proves capture occurred inside
// the original interval and current scanner/event/epoch authority still passes.
func classifyOfflineCaptureWindow(now, issuedAt, expiresAt, capturedAt time.Time) entities.ScannerOfflineReconciliationResult {
	if capturedAt.Before(issuedAt) || capturedAt.After(now) {
		return entities.ScannerOfflineInvalidManifest
	}
	if !capturedAt.Before(expiresAt) {
		return entities.ScannerOfflineExpiredLease
	}
	return ""
}

func offlineSemanticHash(scannerID, sessionID, eventID, leaseID, manifestID uuid.UUID, item OfflineBatchItem) [32]byte {
	note := ""
	if item.Notes != nil {
		note = *item.Notes
	}
	material := fmt.Sprintf(
		"UDUXPASS-OFFLINE-REPLAY-V1\n%s\n%s\n%s\n%s\n%s\n%s\n%d\n%d:%s\n%d:%s",
		scannerID, sessionID, eventID, leaseID, manifestID, item.ClientValidationID,
		item.ValidatedAt.UTC().UnixNano(), len(item.TicketCode), item.TicketCode, len(note), note,
	)
	return sha256.Sum256([]byte(material))
}

func (s *OfflineAuthorityService) ReconcileBatch(ctx context.Context, scannerID, originalSessionID, manifestID uuid.UUID, device *entities.ScannerDevice, leaseToken string, items []OfflineBatchItem) ([]OfflineBatchResult, error) {
	if !s.signingAvailable() {
		return nil, ErrOfflineAuthorityUnavailable
	}
	if scannerID == uuid.Nil || originalSessionID == uuid.Nil || manifestID == uuid.Nil ||
		!validOfflineDevice(device, scannerID) || len(items) == 0 || len(items) > offlineMaxBatchItems {
		return nil, ErrOfflineAuthorityDenied
	}
	leaseID, err := parseOfflineLeaseID(leaseToken)
	if err != nil {
		return nil, err
	}
	results := make([]OfflineBatchResult, 0, len(items))
	for _, item := range items {
		result, err := s.reconcileOne(ctx, scannerID, originalSessionID, manifestID, leaseID, device, leaseToken, item)
		if err != nil {
			return nil, err
		}
		results = append(results, *result)
	}
	return results, nil
}

func (s *OfflineAuthorityService) reconcileOne(ctx context.Context, scannerID, originalSessionID, manifestID, leaseID uuid.UUID, device *entities.ScannerDevice, leaseToken string, item OfflineBatchItem) (*OfflineBatchResult, error) {
	if !offlineValidationIDPattern.MatchString(item.ClientValidationID) || item.ValidatedAt.IsZero() ||
		len(item.TicketCode) < 32 || len(item.TicketCode) > 8192 || strings.Count(item.TicketCode, ".") != 2 ||
		(item.Notes != nil && len(*item.Notes) > 500) {
		return nil, ErrOfflineInvalidLease
	}
	eventID, err := uuid.Parse(item.EventID)
	if err != nil || eventID == uuid.Nil {
		return nil, ErrOfflineInvalidLease
	}

	tx, err := s.repos.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scanner offline reconciliation: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	lease, err := tx.ScannerOfflineAuthority().GetLease(tx.Context(), leaseID)
	if err != nil || !s.verifyLease(lease, leaseToken) {
		return nil, ErrOfflineInvalidLease
	}
	if lease.ScannerID != scannerID || lease.SessionID != originalSessionID ||
		lease.EventID != eventID || lease.ManifestID != manifestID ||
		lease.DeviceID == nil || *lease.DeviceID != device.ID ||
		!bytes.Equal(lease.DeviceKeyFingerprint, device.Fingerprint) {
		return nil, ErrOfflineInvalidLease
	}

	semantic := offlineSemanticHash(scannerID, originalSessionID, eventID, leaseID, manifestID, item)
	observed := item.ValidatedAt.UTC()
	rec := &entities.ScannerOfflineReconciliation{
		ClientValidationID: item.ClientValidationID, SemanticHash: semantic[:],
		ScannerID: scannerID, SessionID: originalSessionID, EventID: eventID,
		LeaseID: leaseID, ManifestID: manifestID, ObservedAt: &observed,
		Result: entities.ScannerOfflinePending,
	}
	existing, claimed, err := tx.ScannerOfflineAuthority().ClaimReconciliation(tx.Context(), rec)
	if err != nil {
		return nil, err
	}
	if !claimed {
		if existing == nil || existing.ScannerID != scannerID || existing.SessionID != originalSessionID ||
			existing.EventID != eventID || existing.LeaseID != leaseID || existing.ManifestID != manifestID ||
			len(existing.SemanticHash) != len(semantic) || !bytes.Equal(existing.SemanticHash, semantic[:]) {
			return nil, ErrOfflineReplayConflict
		}
		if existing.Result == entities.ScannerOfflinePending {
			return nil, ErrOfflineAuthorityUnavailable
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
		return offlineResult(existing), nil
	}

	now, err := tx.ScannerOfflineAuthority().DatabaseNow(tx.Context())
	if err != nil {
		return nil, err
	}

	state := entities.ScannerOfflineReconciliationResult("")
	reason := ""
	var ticketID *uuid.UUID

	account, authorityErr := lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, uuid.Nil, uuid.Nil, entities.ScannerPermissionScanTickets, entities.ScannerPermissionBulkScan)
	if authorityErr != nil {
		state, reason = entities.ScannerOfflineRevokedScanner, "Scanner account is no longer authorized for offline admission"
	} else if account.MustChangePassword || accountLockedAt(account, now) {
		state, reason = entities.ScannerOfflineRevokedScanner, "Scanner account is not eligible for offline admission"
	}
	if state == "" {
		if err := currentOfflineDevice(tx.Context(), tx.ScannerOfflineAuthority(), scannerID, device); err != nil {
			if !errors.Is(err, ErrOfflineAuthorityDenied) {
				return nil, err
			}
			state, reason = entities.ScannerOfflineRevokedScanner, "Approved Scanner device authority was revoked"
		}
	}

	if state == "" {
		assigned, err := tx.ScannerOfflineAuthority().ActiveAssignmentExists(tx.Context(), scannerID, eventID)
		if err != nil {
			return nil, err
		}
		if !assigned {
			state, reason = entities.ScannerOfflineEventUnassigned, "Event assignment was revoked"
		} else if account.OfflineAuthorityEpoch != lease.AuthorityEpoch {
			state, reason = entities.ScannerOfflineStaleEpoch, "Scanner authority changed after lease issuance"
		}
	}

	if state == "" {
		historical, err := tx.ScannerOfflineAuthority().HistoricalSessionExists(tx.Context(), scannerID, originalSessionID, eventID)
		if err != nil {
			return nil, err
		}
		if !historical {
			state, reason = entities.ScannerOfflineInvalidManifest, "Original Scanner session does not exist"
		} else {
			switch classifyOfflineCaptureWindow(now, lease.IssuedAt, lease.ExpiresAt, item.ValidatedAt) {
			case entities.ScannerOfflineExpiredLease:
				state, reason = entities.ScannerOfflineExpiredLease, "Capture occurred after the original server lease expired"
			case entities.ScannerOfflineInvalidManifest:
				state, reason = entities.ScannerOfflineInvalidManifest, "Capture timestamp is outside the original lease evidence interval"
			}
		}
	}

	if state == "" {
		claims, verifyErr := s.ticketVerifier.Verify(item.TicketCode)
		if verifyErr != nil {
			state, reason = entities.ScannerOfflineInvalidTicket, "Ticket cryptographic signature is invalid"
		} else {
			claimedEventID, eventErr := uuid.Parse(claims.EventID)
			claimedTicketID, ticketErr := uuid.Parse(claims.TicketID)
			if eventErr != nil || ticketErr != nil || claimedEventID != eventID || claimedTicketID == uuid.Nil {
				state, reason = entities.ScannerOfflineInvalidTicket, "Ticket identity does not match the signed manifest event"
			} else {
				included, err := tx.ScannerOfflineAuthority().ManifestContainsActiveTicket(tx.Context(), lease.ID, claimedTicketID)
				if err != nil {
					return nil, err
				}
				if !included {
					state, reason = entities.ScannerOfflineInvalidManifest, "Ticket was not active in the original signed manifest"
				} else {
					id := claimedTicketID
					ticketID = &id
				}
			}
		}
	}

	if state == "" && ticketID != nil {
		err := tx.Tickets().MarkRedeemed(tx.Context(), *ticketID, scannerID.String())
		if errors.Is(err, entities.ErrTicketNotFound) {
			ticket, getErr := tx.Tickets().GetByID(tx.Context(), *ticketID)
			if getErr != nil {
				state, reason = entities.ScannerOfflineInvalidTicket, "Ticket is not active for admission"
			} else if ticket.Status == entities.TicketStatusRedeemed {
				state, reason = entities.ScannerOfflineAlreadyAdmitted, "Ticket was already admitted by another scan"
			} else {
				state, reason = entities.ScannerOfflineInvalidTicket, "Ticket is not active for admission"
			}
		} else if err != nil {
			return nil, err
		} else {
			state, reason = entities.ScannerOfflineAccepted, "Ticket admitted by PostgreSQL authority"
			validation := &entities.TicketValidation{
				ID: uuid.New(), TicketID: ticketID, ScannerID: scannerID, SessionID: originalSessionID,
				ValidationResult: "valid", ValidationTimestamp: now, Notes: item.Notes,
				IsOffline: true, ClientValidationID: &item.ClientValidationID,
			}
			if err := tx.ScannerUsers().ValidateTicket(tx.Context(), validation); err != nil {
				return nil, fmt.Errorf("persist accepted offline validation audit: %w", err)
			}
			if err := tx.ScannerUsers().UpdateSessionStats(tx.Context(), originalSessionID, 1, 1, 0, 0); err != nil {
				return nil, fmt.Errorf("update original scanner session statistics: %w", err)
			}
		}
	}
	if state == "" {
		state, reason = entities.ScannerOfflineUnavailable, "Offline admission could not be decided"
	}

	final, err := tx.ScannerOfflineAuthority().FinalizeReconciliation(tx.Context(), item.ClientValidationID, state, reason, ticketID)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit scanner offline reconciliation: %w", err)
	}
	return offlineResult(final), nil
}

func offlineResult(rec *entities.ScannerOfflineReconciliation) *OfflineBatchResult {
	if rec == nil {
		return nil
	}
	return &OfflineBatchResult{
		ClientValidationID: rec.ClientValidationID,
		Result:             rec.Result,
		Valid:              rec.Result == entities.ScannerOfflineAccepted,
		AlreadyValidated:   rec.Result == entities.ScannerOfflineAlreadyAdmitted,
		Message:            rec.Reason,
		ReconciledAt:       rec.ReconciledAt,
	}
}

func (s *OfflineAuthorityService) Revoke(ctx context.Context, scannerID uuid.UUID) error {
	if s == nil || s.repos == nil || scannerID == uuid.Nil {
		return ErrOfflineAuthorityUnavailable
	}
	return s.repos.ScannerOfflineAuthority().BumpAuthorityEpoch(ctx, scannerID)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
