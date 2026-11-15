package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// ScannerOfflineAuthorityRepository owns persistence for signed Scanner offline
// authority. Use cases never issue SQL directly.
type ScannerOfflineAuthorityRepository interface {
	// ListEventManifestTickets returns an ordered snapshot, capped by maxRows.
	// Callers intentionally request max+1 so oversized manifests fail closed.
	ListEventManifestTickets(ctx context.Context, eventID uuid.UUID, maxRows int) ([]entities.ScannerOfflineManifestTicket, error)
	CreateLeaseWithManifest(ctx context.Context, lease *entities.ScannerOfflineLease, tickets []entities.ScannerOfflineManifestTicket) error
	GetLease(ctx context.Context, leaseID uuid.UUID) (*entities.ScannerOfflineLease, error)
	GetManifestPage(ctx context.Context, leaseID uuid.UUID, offset, limit int) ([]entities.ScannerOfflineManifestTicket, error)
	ManifestContainsActiveTicket(ctx context.Context, leaseID, ticketID uuid.UUID) (bool, error)

	// ClaimReconciliation inserts immutable request identity as PENDING.
	// If the ID already exists it returns the existing record with claimed=false.
	ClaimReconciliation(ctx context.Context, reconciliation *entities.ScannerOfflineReconciliation) (existing *entities.ScannerOfflineReconciliation, claimed bool, err error)
	FinalizeReconciliation(ctx context.Context, clientValidationID string, result entities.ScannerOfflineReconciliationResult, reason string, ticketID *uuid.UUID) (*entities.ScannerOfflineReconciliation, error)

	ActiveAssignmentExists(ctx context.Context, scannerID, eventID uuid.UUID) (bool, error)
	HistoricalSessionExists(ctx context.Context, scannerID, sessionID, eventID uuid.UUID) (bool, error)

	RegisterDevice(ctx context.Context, device *entities.ScannerDevice) (*entities.ScannerDevice, error)
	ListDevices(ctx context.Context, scannerID uuid.UUID) ([]*entities.ScannerDevice, error)
	GetDevice(ctx context.Context, scannerID, deviceID uuid.UUID) (*entities.ScannerDevice, error)
	SetDeviceStatus(ctx context.Context, scannerID, deviceID, adminID uuid.UUID, status entities.ScannerDeviceStatus) (*entities.ScannerDevice, error)
	ClaimDeviceNonce(ctx context.Context, deviceID uuid.UUID, nonce string, expiresAt time.Time) error

	DatabaseNow(ctx context.Context) (time.Time, error)
	BumpAuthorityEpoch(ctx context.Context, scannerID uuid.UUID) error
}
