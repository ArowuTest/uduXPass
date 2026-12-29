package scanner

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type deviceAuthorityRepo struct {
	repositories.ScannerOfflineAuthorityRepository
	now    time.Time
	device *entities.ScannerDevice
	nonces map[string]bool
}

func (r *deviceAuthorityRepo) DatabaseNow(context.Context) (time.Time, error) {
	return r.now, nil
}
func (r *deviceAuthorityRepo) GetDevice(_ context.Context, scannerID, deviceID uuid.UUID) (*entities.ScannerDevice, error) {
	if r.device == nil || r.device.ScannerID != scannerID || r.device.ID != deviceID {
		return nil, entities.ErrNotFoundError
	}
	cp := *r.device
	cp.PublicKey = append([]byte(nil), r.device.PublicKey...)
	cp.Fingerprint = append([]byte(nil), r.device.Fingerprint...)
	return &cp, nil
}
func (r *deviceAuthorityRepo) ClaimDeviceNonce(_ context.Context, deviceID uuid.UUID, nonce string, _ time.Time) error {
	if r.device == nil || r.device.ID != deviceID {
		return entities.ErrNotFoundError
	}
	if r.nonces == nil {
		r.nonces = map[string]bool{}
	}
	if r.nonces[nonce] {
		return entities.ErrConflictError
	}
	r.nonces[nonce] = true
	return nil
}
func (r *deviceAuthorityRepo) RegisterDevice(_ context.Context, device *entities.ScannerDevice) (*entities.ScannerDevice, error) {
	cp := *device
	cp.Status = entities.ScannerDevicePending
	r.device = &cp
	return &cp, nil
}
func (r *deviceAuthorityRepo) ListDevices(_ context.Context, scannerID uuid.UUID) ([]*entities.ScannerDevice, error) {
	if r.device == nil || r.device.ScannerID != scannerID {
		return []*entities.ScannerDevice{}, nil
	}
	return []*entities.ScannerDevice{r.device}, nil
}
func (r *deviceAuthorityRepo) SetDeviceStatus(_ context.Context, scannerID, deviceID, _ uuid.UUID, status entities.ScannerDeviceStatus) (*entities.ScannerDevice, error) {
	if r.device == nil || r.device.ScannerID != scannerID || r.device.ID != deviceID {
		return nil, entities.ErrNotFoundError
	}
	r.device.Status = status
	return r.device, nil
}

type deviceAuthorityManager struct {
	repositories.RepositoryManager
	repo     *deviceAuthorityRepo
	scanners *scannerAuthorityScannerRepo
}

func (m *deviceAuthorityManager) ScannerOfflineAuthority() repositories.ScannerOfflineAuthorityRepository {
	return m.repo
}
func (m *deviceAuthorityManager) UnitOfWork() repositories.UnitOfWork {
	return &deviceAuthorityUOW{manager: m}
}

type deviceAuthorityUOW struct{ manager *deviceAuthorityManager }

func (u *deviceAuthorityUOW) Begin(ctx context.Context) (repositories.Transaction, error) {
	return &deviceAuthorityTx{ctx: ctx, manager: u.manager}, nil
}

type deviceAuthorityTx struct {
	repositories.Transaction
	ctx     context.Context
	manager *deviceAuthorityManager
}

func (t *deviceAuthorityTx) Context() context.Context { return t.ctx }
func (*deviceAuthorityTx) Commit() error              { return nil }
func (*deviceAuthorityTx) Rollback() error            { return nil }
func (t *deviceAuthorityTx) ScannerUsers() repositories.ScannerUserRepository {
	return t.manager.scanners
}
func (t *deviceAuthorityTx) ScannerOfflineAuthority() repositories.ScannerOfflineAuthorityRepository {
	return t.manager.repo
}

func deviceProofFixture(t *testing.T) (*DeviceAuthorityService, *deviceAuthorityManager, ed25519.PrivateKey) {
	t.Helper()
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	scannerID := uuid.New()
	fingerprint := sha256Bytes(publicKey)
	repo := &deviceAuthorityRepo{
		now: time.Date(2026, 11, 15, 14, 0, 0, 0, time.UTC),
		device: &entities.ScannerDevice{
			ID: uuid.New(), ScannerID: scannerID, PublicKey: publicKey,
			Fingerprint: fingerprint, Status: entities.ScannerDeviceActive,
		},
		nonces: map[string]bool{},
	}
	manager := &deviceAuthorityManager{repo: repo, scanners: &scannerAuthorityScannerRepo{account: &entities.ScannerUser{ID: scannerID, Status: entities.ScannerStatusActive, Role: entities.ScannerRoleOperator, OfflineAuthorityEpoch: 1}}}
	service, err := NewDeviceAuthorityService(manager)
	if err != nil {
		t.Fatal(err)
	}
	return service, manager, privateKey
}

func sha256Bytes(value []byte) []byte {
	sum := sha256.Sum256(value)
	return append([]byte(nil), sum[:]...)
}

func signDeviceProof(t *testing.T, privateKey ed25519.PrivateKey, scannerID, deviceID uuid.UUID, kind, subject string, at time.Time, nonce string) ScannerDeviceProof {
	t.Helper()
	timestamp := at.UTC().Format(time.RFC3339Nano)
	material := canonicalScannerDeviceProof(kind, scannerID, deviceID, subject, timestamp, nonce)
	sig := ed25519.Sign(privateKey, []byte(material))
	return ScannerDeviceProof{
		DeviceID: deviceID.String(), Timestamp: timestamp, Nonce: nonce,
		Signature: base64.RawURLEncoding.EncodeToString(sig),
	}
}

func TestDeviceAuthorityValidProofIsSingleUse(t *testing.T) {
	service, manager, privateKey := deviceProofFixture(t)
	subject := "event=" + uuid.New().String() + "&page=1&limit=2000&lease=-"
	proof := signDeviceProof(t, privateKey, manager.repo.device.ScannerID, manager.repo.device.ID,
		"MANIFEST", subject, manager.repo.now, "nonce_1234567890abcd")

	device, err := service.VerifyProof(context.Background(), manager.repo.device.ScannerID, "MANIFEST", subject, proof)
	if err != nil || device == nil || device.ID != manager.repo.device.ID {
		t.Fatalf("valid device proof failed: device=%+v err=%v", device, err)
	}
	if _, err := service.VerifyProof(context.Background(), manager.repo.device.ScannerID, "MANIFEST", subject, proof); err == nil {
		t.Fatal("device nonce replay was accepted")
	}
}

func TestDeviceAuthorityRejectsTamperStaleAndRevoked(t *testing.T) {
	for _, scenario := range []string{"subject", "timestamp", "revoked", "scanner"} {
		t.Run(scenario, func(t *testing.T) {
			service, manager, privateKey := deviceProofFixture(t)
			scannerID := manager.repo.device.ScannerID
			subject := "session=" + uuid.New().String()
			at := manager.repo.now
			proofScanner := scannerID
			switch scenario {
			case "timestamp":
				at = manager.repo.now.Add(-scannerDeviceProofMaxSkew - time.Second)
			case "revoked":
				manager.repo.device.Status = entities.ScannerDeviceRevoked
			case "scanner":
				proofScanner = uuid.New()
			}
			proof := signDeviceProof(t, privateKey, proofScanner, manager.repo.device.ID,
				"RECONCILE", subject, at, "nonce_abcdefghijklmnop")
			verifySubject := subject
			if scenario == "subject" {
				verifySubject += "-tampered"
			}
			_, err := service.VerifyProof(context.Background(), scannerID, "RECONCILE", verifySubject, proof)
			if err == nil {
				t.Fatal("invalid device authority was accepted")
			}
		})
	}
}

func TestDeviceAuthorityRegistrationRequiresEd25519Key(t *testing.T) {
	service, manager, _ := deviceProofFixture(t)
	manager.repo.device = nil
	if _, err := service.Register(context.Background(), uuid.New(), "not-base64", "Gate A"); err == nil {
		t.Fatal("invalid device key was accepted")
	}
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	scannerID := manager.scanners.account.ID
	device, err := service.Register(context.Background(), scannerID, base64.StdEncoding.EncodeToString(publicKey), "Gate A")
	if err != nil {
		t.Fatal(err)
	}
	if device.Status != entities.ScannerDevicePending || device.ScannerID != scannerID || len(device.Fingerprint) != 32 {
		t.Fatalf("unexpected registered device: %+v", device)
	}
}

func TestCurrentOfflineDeviceRejectsRevocationAndKeyMismatch(t *testing.T) {
	_, manager, _ := deviceProofFixture(t)
	expected := *manager.repo.device
	expected.PublicKey = append([]byte(nil), manager.repo.device.PublicKey...)
	expected.Fingerprint = append([]byte(nil), manager.repo.device.Fingerprint...)

	if err := currentOfflineDevice(context.Background(), manager.repo, expected.ScannerID, &expected); err != nil {
		t.Fatalf("current approved device rejected: %v", err)
	}
	manager.repo.device.Status = entities.ScannerDeviceRevoked
	if err := currentOfflineDevice(context.Background(), manager.repo, expected.ScannerID, &expected); !errors.Is(err, ErrOfflineAuthorityDenied) {
		t.Fatalf("revoked device was allowed: %v", err)
	}
	manager.repo.device.Status = entities.ScannerDeviceActive
	manager.repo.device.PublicKey[0] ^= 0x01
	if err := currentOfflineDevice(context.Background(), manager.repo, expected.ScannerID, &expected); !errors.Is(err, ErrOfflineAuthorityDenied) {
		t.Fatalf("device public-key substitution was allowed: %v", err)
	}
}
