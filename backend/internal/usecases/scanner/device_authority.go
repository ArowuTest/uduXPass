package scanner

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

const (
	scannerDeviceProofMaxSkew = 2 * time.Minute
	scannerDeviceNonceTTL     = 10 * time.Minute
)

var scannerDeviceNoncePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

type ScannerDeviceProof struct {
	DeviceID  string
	Timestamp string
	Nonce     string
	Signature string
}

type DeviceAuthorityService struct {
	repos repositories.RepositoryManager
}

func NewDeviceAuthorityService(repos repositories.RepositoryManager) (*DeviceAuthorityService, error) {
	if repos == nil || repos.ScannerOfflineAuthority() == nil || repos.UnitOfWork() == nil {
		return nil, ErrOfflineAuthorityUnavailable
	}
	return &DeviceAuthorityService{repos: repos}, nil
}

func (s *DeviceAuthorityService) Register(ctx context.Context, scannerID uuid.UUID, publicKeyBase64, label string) (*entities.ScannerDevice, error) {
	if s == nil || s.repos == nil || scannerID == uuid.Nil {
		return nil, ErrOfflineAuthorityUnavailable
	}
	publicKeyBase64 = strings.TrimSpace(publicKeyBase64)
	key, err := base64.StdEncoding.DecodeString(publicKeyBase64)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: scanner device public key must be a 32-byte Ed25519 key", ErrOfflineAuthorityDenied)
	}
	label = strings.TrimSpace(label)
	if len(label) > 80 {
		return nil, entities.NewValidationError("label", "device label must be 80 characters or less")
	}
	fingerprint := sha256.Sum256(key)
	device := &entities.ScannerDevice{
		ID:          uuid.New(),
		ScannerID:   scannerID,
		PublicKey:   append([]byte(nil), key...),
		Fingerprint: append([]byte(nil), fingerprint[:]...),
		Label:       label,
		Status:      entities.ScannerDevicePending,
	}
	tx, err := s.repos.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, uuid.Nil, uuid.Nil); err != nil {
		return nil, err
	}
	registered, err := tx.ScannerOfflineAuthority().RegisterDevice(tx.Context(), device)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return registered, nil
}

func (s *DeviceAuthorityService) List(ctx context.Context, scannerID uuid.UUID) ([]*entities.ScannerDevice, error) {
	if s == nil || s.repos == nil || scannerID == uuid.Nil {
		return nil, ErrOfflineAuthorityUnavailable
	}
	return s.repos.ScannerOfflineAuthority().ListDevices(ctx, scannerID)
}

func (s *DeviceAuthorityService) SetStatus(ctx context.Context, scannerID, deviceID, adminID uuid.UUID, status entities.ScannerDeviceStatus) (*entities.ScannerDevice, error) {
	if s == nil || s.repos == nil {
		return nil, ErrOfflineAuthorityUnavailable
	}
	if status != entities.ScannerDeviceActive && status != entities.ScannerDeviceRevoked {
		return nil, entities.ErrInvalidInput
	}
	return s.repos.ScannerOfflineAuthority().SetDeviceStatus(ctx, scannerID, deviceID, adminID, status)
}

func canonicalScannerDeviceProof(kind string, scannerID, deviceID uuid.UUID, subject, timestamp, nonce string) string {
	return strings.Join([]string{
		"UDUXPASS-DEVICE-V1",
		kind,
		scannerID.String(),
		deviceID.String(),
		subject,
		timestamp,
		nonce,
	}, "|")
}

func (s *DeviceAuthorityService) VerifyProof(ctx context.Context, scannerID uuid.UUID, kind, subject string, proof ScannerDeviceProof) (*entities.ScannerDevice, error) {
	if s == nil || s.repos == nil || scannerID == uuid.Nil {
		return nil, ErrOfflineAuthorityUnavailable
	}
	if kind != "MANIFEST" && kind != "RECONCILE" {
		return nil, ErrOfflineAuthorityDenied
	}
	deviceID, err := uuid.Parse(strings.TrimSpace(proof.DeviceID))
	if err != nil || deviceID == uuid.Nil || !scannerDeviceNoncePattern.MatchString(strings.TrimSpace(proof.Nonce)) {
		return nil, ErrOfflineAuthorityDenied
	}
	timestamp := strings.TrimSpace(proof.Timestamp)
	observed, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		return nil, ErrOfflineAuthorityDenied
	}
	signature, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(proof.Signature))
	if err != nil || len(signature) != ed25519.SignatureSize {
		return nil, ErrOfflineAuthorityDenied
	}

	tx, err := s.repos.UnitOfWork().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin scanner device proof transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = lockScannerAuthority(tx.Context(), tx.ScannerUsers(), scannerID, uuid.Nil, uuid.Nil); err != nil {
		return nil, err
	}
	now, err := tx.ScannerOfflineAuthority().DatabaseNow(tx.Context())
	if err != nil {
		return nil, err
	}
	delta := now.Sub(observed.UTC())
	if delta < -scannerDeviceProofMaxSkew || delta > scannerDeviceProofMaxSkew {
		return nil, ErrOfflineAuthorityDenied
	}
	device, err := tx.ScannerOfflineAuthority().GetDevice(tx.Context(), scannerID, deviceID)
	if err != nil {
		return nil, ErrOfflineAuthorityDenied
	}
	if device.Status != entities.ScannerDeviceActive || len(device.PublicKey) != ed25519.PublicKeySize || len(device.Fingerprint) != sha256.Size {
		return nil, ErrOfflineAuthorityDenied
	}

	material := canonicalScannerDeviceProof(kind, scannerID, deviceID, subject, timestamp, proof.Nonce)
	if !ed25519.Verify(ed25519.PublicKey(device.PublicKey), []byte(material), signature) {
		return nil, ErrOfflineAuthorityDenied
	}
	if err := tx.ScannerOfflineAuthority().ClaimDeviceNonce(
		tx.Context(), device.ID, proof.Nonce, now.Add(scannerDeviceNonceTTL),
	); err != nil {
		return nil, fmt.Errorf("%w: device proof replay rejected", ErrOfflineAuthorityDenied)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit scanner device proof: %w", err)
	}
	return device, nil
}
