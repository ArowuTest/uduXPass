package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
)

type scannerOfflineAuthorityRepository struct {
	db interface {
		ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
		GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
		SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
	}
}

func NewScannerOfflineAuthorityRepository(db *sqlx.DB) repositories.ScannerOfflineAuthorityRepository {
	return &scannerOfflineAuthorityRepository{db: db}
}

func NewScannerOfflineAuthorityRepositoryWithTx(tx *sqlx.Tx) repositories.ScannerOfflineAuthorityRepository {
	return &scannerOfflineAuthorityRepository{db: tx}
}

func (r *scannerOfflineAuthorityRepository) ListEventManifestTickets(ctx context.Context, eventID uuid.UUID, maxRows int) ([]entities.ScannerOfflineManifestTicket, error) {
	if eventID == uuid.Nil || maxRows < 1 {
		return nil, entities.ErrInvalidInput
	}
	var rows []entities.ScannerOfflineManifestTicket
	err := r.db.SelectContext(ctx, &rows, `
		SELECT
			(ROW_NUMBER() OVER (ORDER BY t.id) - 1)::integer AS ordinal,
			t.id AS ticket_id,
			t.serial_number,
			t.status
		FROM tickets t
		JOIN order_lines ol ON ol.id = t.order_line_id
		JOIN ticket_tiers tt ON tt.id = ol.ticket_tier_id
		WHERE tt.event_id = $1
		  AND t.status IN ('active', 'redeemed', 'voided')
		ORDER BY t.id
		LIMIT $2
	`, eventID, maxRows)
	if err != nil {
		return nil, fmt.Errorf("list offline manifest tickets: %w", err)
	}
	if rows == nil {
		rows = []entities.ScannerOfflineManifestTicket{}
	}
	return rows, nil
}

func (r *scannerOfflineAuthorityRepository) CreateLeaseWithManifest(ctx context.Context, lease *entities.ScannerOfflineLease, tickets []entities.ScannerOfflineManifestTicket) error {
	if lease == nil || lease.ID == uuid.Nil || lease.ScannerID == uuid.Nil || lease.SessionID == uuid.Nil ||
		lease.EventID == uuid.Nil || lease.ManifestID == uuid.Nil || lease.DeviceID == nil || *lease.DeviceID == uuid.Nil ||
		len(lease.DeviceKeyFingerprint) != 32 || lease.AuthorityEpoch < 1 ||
		lease.PageLimit < 1 || lease.TicketCount != len(tickets) {
		return entities.ErrInvalidInput
	}
	_, err := r.db.ExecContext(ctx, `
		INSERT INTO scanner_offline_leases(
			id, scanner_id, session_id, event_id, manifest_id, device_id, device_key_fingerprint, authority_epoch,
			policy_version, page_limit, ticket_count, manifest_digest, signature,
			issued_at, expires_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
	`, lease.ID, lease.ScannerID, lease.SessionID, lease.EventID, lease.ManifestID,
		*lease.DeviceID, lease.DeviceKeyFingerprint, lease.AuthorityEpoch, lease.PolicyVersion,
		lease.PageLimit, lease.TicketCount, lease.ManifestDigest, lease.Signature, lease.IssuedAt, lease.ExpiresAt)
	if err != nil {
		return fmt.Errorf("create scanner offline lease: %w", err)
	}
	if len(tickets) == 0 {
		return nil
	}

	ordinals := make([]int, len(tickets))
	ticketIDs := make([]string, len(tickets))
	serials := make([]string, len(tickets))
	statuses := make([]string, len(tickets))
	for i, ticket := range tickets {
		if ticket.TicketID == uuid.Nil || ticket.SerialNumber == "" {
			return entities.ErrInvalidInput
		}
		ordinals[i] = i
		ticketIDs[i] = ticket.TicketID.String()
		serials[i] = ticket.SerialNumber
		statuses[i] = string(ticket.Status)
	}
	_, err = r.db.ExecContext(ctx, `
		INSERT INTO scanner_offline_manifest_tickets(
			lease_id, ordinal, ticket_id, serial_number, status
		)
		SELECT $1, x.ordinal, x.ticket_id::uuid, x.serial_number, x.status
		FROM unnest(
			$2::integer[], $3::text[], $4::text[], $5::text[]
		) AS x(ordinal, ticket_id, serial_number, status)
	`, lease.ID, pq.Array(ordinals), pq.Array(ticketIDs), pq.Array(serials), pq.Array(statuses))
	if err != nil {
		return fmt.Errorf("create scanner offline manifest snapshot: %w", err)
	}
	return nil
}

func (r *scannerOfflineAuthorityRepository) GetLease(ctx context.Context, leaseID uuid.UUID) (*entities.ScannerOfflineLease, error) {
	if leaseID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	var lease entities.ScannerOfflineLease
	err := r.db.GetContext(ctx, &lease, `
		SELECT id, scanner_id, session_id, event_id, manifest_id, device_id, device_key_fingerprint, authority_epoch,
		       policy_version, page_limit, ticket_count, manifest_digest, signature,
		       issued_at, expires_at
		FROM scanner_offline_leases
		WHERE id = $1
	`, leaseID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entities.ErrNotFoundError
	}
	if err != nil {
		return nil, fmt.Errorf("load scanner offline lease: %w", err)
	}
	return &lease, nil
}

func (r *scannerOfflineAuthorityRepository) GetManifestPage(ctx context.Context, leaseID uuid.UUID, offset, limit int) ([]entities.ScannerOfflineManifestTicket, error) {
	if leaseID == uuid.Nil || offset < 0 || limit < 1 {
		return nil, entities.ErrInvalidInput
	}
	var rows []entities.ScannerOfflineManifestTicket
	err := r.db.SelectContext(ctx, &rows, `
		SELECT ordinal, ticket_id, serial_number, status
		FROM scanner_offline_manifest_tickets
		WHERE lease_id = $1
		  AND ordinal >= $2
		  AND ordinal < $3
		ORDER BY ordinal
	`, leaseID, offset, offset+limit)
	if err != nil {
		return nil, fmt.Errorf("read scanner offline manifest page: %w", err)
	}
	if rows == nil {
		rows = []entities.ScannerOfflineManifestTicket{}
	}
	return rows, nil
}

func (r *scannerOfflineAuthorityRepository) ManifestContainsActiveTicket(ctx context.Context, leaseID, ticketID uuid.UUID) (bool, error) {
	if leaseID == uuid.Nil || ticketID == uuid.Nil {
		return false, entities.ErrInvalidInput
	}
	var exists bool
	err := r.db.GetContext(ctx, &exists, `
		SELECT EXISTS(
			SELECT 1
			FROM scanner_offline_manifest_tickets
			WHERE lease_id = $1 AND ticket_id = $2 AND status = 'active'
		)
	`, leaseID, ticketID)
	if err != nil {
		return false, fmt.Errorf("check scanner offline manifest ticket: %w", err)
	}
	return exists, nil
}

func (r *scannerOfflineAuthorityRepository) ClaimReconciliation(ctx context.Context, rec *entities.ScannerOfflineReconciliation) (*entities.ScannerOfflineReconciliation, bool, error) {
	if rec == nil || rec.ClientValidationID == "" || rec.ScannerID == uuid.Nil || rec.SessionID == uuid.Nil ||
		rec.EventID == uuid.Nil || rec.LeaseID == uuid.Nil || rec.ManifestID == uuid.Nil || len(rec.SemanticHash) != 32 {
		return nil, false, entities.ErrInvalidInput
	}
	result, err := r.db.ExecContext(ctx, `
		INSERT INTO scanner_offline_reconciliations(
			client_validation_id, semantic_hash, scanner_id, session_id, event_id,
			lease_id, manifest_id, observed_at, result
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'PENDING')
		ON CONFLICT (client_validation_id) DO NOTHING
	`, rec.ClientValidationID, rec.SemanticHash, rec.ScannerID, rec.SessionID,
		rec.EventID, rec.LeaseID, rec.ManifestID, rec.ObservedAt)
	if err != nil {
		return nil, false, fmt.Errorf("claim scanner offline reconciliation: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("read scanner offline reconciliation claim result: %w", err)
	}
	if affected == 1 {
		return rec, true, nil
	}
	existing, err := r.getReconciliation(ctx, rec.ClientValidationID)
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

func (r *scannerOfflineAuthorityRepository) FinalizeReconciliation(ctx context.Context, clientValidationID string, result entities.ScannerOfflineReconciliationResult, reason string, ticketID *uuid.UUID) (*entities.ScannerOfflineReconciliation, error) {
	if clientValidationID == "" || result == entities.ScannerOfflinePending || reason == "" {
		return nil, entities.ErrInvalidInput
	}
	update, err := r.db.ExecContext(ctx, `
		UPDATE scanner_offline_reconciliations
		   SET result = $2, reason = $3, ticket_id = $4
		 WHERE client_validation_id = $1
		   AND result = 'PENDING'
	`, clientValidationID, result, reason, ticketID)
	if err != nil {
		return nil, fmt.Errorf("finalize scanner offline reconciliation: %w", err)
	}
	affected, err := update.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("read scanner offline reconciliation finalization: %w", err)
	}
	if affected != 1 {
		return nil, entities.ErrConflictError
	}
	return r.getReconciliation(ctx, clientValidationID)
}

func (r *scannerOfflineAuthorityRepository) getReconciliation(ctx context.Context, clientValidationID string) (*entities.ScannerOfflineReconciliation, error) {
	var rec entities.ScannerOfflineReconciliation
	err := r.db.GetContext(ctx, &rec, `
		SELECT client_validation_id, semantic_hash, scanner_id, session_id, event_id,
		       lease_id, manifest_id, ticket_id, observed_at, reconciled_at, result, reason
		FROM scanner_offline_reconciliations
		WHERE client_validation_id = $1
	`, clientValidationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entities.ErrNotFoundError
	}
	if err != nil {
		return nil, fmt.Errorf("load scanner offline reconciliation: %w", err)
	}
	return &rec, nil
}

func (r *scannerOfflineAuthorityRepository) ActiveAssignmentExists(ctx context.Context, scannerID, eventID uuid.UUID) (bool, error) {
	if scannerID == uuid.Nil || eventID == uuid.Nil {
		return false, entities.ErrInvalidInput
	}
	var exists bool
	err := r.db.GetContext(ctx, &exists, `
		SELECT EXISTS(
			SELECT 1
			FROM scanner_event_assignments
			WHERE scanner_id = $1 AND event_id = $2 AND is_active = true
		)
	`, scannerID, eventID)
	if err != nil {
		return false, fmt.Errorf("check active scanner assignment: %w", err)
	}
	return exists, nil
}

func (r *scannerOfflineAuthorityRepository) HistoricalSessionExists(ctx context.Context, scannerID, sessionID, eventID uuid.UUID) (bool, error) {
	if scannerID == uuid.Nil || sessionID == uuid.Nil || eventID == uuid.Nil {
		return false, entities.ErrInvalidInput
	}
	var exists bool
	err := r.db.GetContext(ctx, &exists, `
		SELECT EXISTS(
			SELECT 1 FROM scanner_sessions
			WHERE id = $1 AND scanner_id = $2 AND event_id = $3
		)
	`, sessionID, scannerID, eventID)
	if err != nil {
		return false, fmt.Errorf("check historical scanner session: %w", err)
	}
	return exists, nil
}

func (r *scannerOfflineAuthorityRepository) DatabaseNow(ctx context.Context) (time.Time, error) {
	var now time.Time
	if err := r.db.GetContext(ctx, &now, `SELECT clock_timestamp()`); err != nil {
		return time.Time{}, fmt.Errorf("read database time: %w", err)
	}
	return now.UTC().Truncate(time.Microsecond), nil
}

func (r *scannerOfflineAuthorityRepository) BumpAuthorityEpoch(ctx context.Context, scannerID uuid.UUID) error {
	if scannerID == uuid.Nil {
		return entities.ErrInvalidInput
	}
	result, err := r.db.ExecContext(ctx, `
		UPDATE scanner_users
		   SET offline_authority_epoch = offline_authority_epoch + 1
		 WHERE id = $1
	`, scannerID)
	if err != nil {
		return fmt.Errorf("revoke scanner offline authority: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("read scanner offline revocation result: %w", err)
	}
	if affected != 1 {
		return entities.ErrNotFoundError
	}
	return nil
}

func scannerDeviceSelectColumns() string {
	return "id, scanner_id, public_key, fingerprint, label, status, created_at, approved_by, approved_at, revoked_by, revoked_at"
}

func (r *scannerOfflineAuthorityRepository) RegisterDevice(ctx context.Context, device *entities.ScannerDevice) (*entities.ScannerDevice, error) {
	if device == nil || device.ID == uuid.Nil || device.ScannerID == uuid.Nil ||
		len(device.PublicKey) != 32 || len(device.Fingerprint) != 32 {
		return nil, entities.ErrInvalidInput
	}
	if len(device.Label) > 80 {
		return nil, entities.ErrInvalidInput
	}
	var out entities.ScannerDevice
	query := "INSERT INTO scanner_devices(id,scanner_id,public_key,fingerprint,label,status) " +
		"VALUES($1,$2,$3,$4,$5,'PENDING') " +
		"ON CONFLICT(scanner_id,fingerprint) DO UPDATE SET label=EXCLUDED.label " +
		"WHERE scanner_devices.status <> 'REVOKED' " +
		"RETURNING " + scannerDeviceSelectColumns()
	err := r.db.GetContext(ctx, &out, query,
		device.ID, device.ScannerID, device.PublicKey, device.Fingerprint, device.Label)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entities.ErrConflictError
	}
	if err != nil {
		return nil, fmt.Errorf("register scanner device: %w", err)
	}
	return &out, nil
}

func (r *scannerOfflineAuthorityRepository) ListDevices(ctx context.Context, scannerID uuid.UUID) ([]*entities.ScannerDevice, error) {
	if scannerID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	var devices []*entities.ScannerDevice
	query := "SELECT " + scannerDeviceSelectColumns() +
		" FROM scanner_devices WHERE scanner_id=$1 ORDER BY created_at DESC,id DESC"
	if err := r.db.SelectContext(ctx, &devices, query, scannerID); err != nil {
		return nil, fmt.Errorf("list scanner devices: %w", err)
	}
	if devices == nil {
		devices = []*entities.ScannerDevice{}
	}
	return devices, nil
}

func (r *scannerOfflineAuthorityRepository) GetDevice(ctx context.Context, scannerID, deviceID uuid.UUID) (*entities.ScannerDevice, error) {
	if scannerID == uuid.Nil || deviceID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	var device entities.ScannerDevice
	query := "SELECT " + scannerDeviceSelectColumns() +
		" FROM scanner_devices WHERE scanner_id=$1 AND id=$2"
	err := r.db.GetContext(ctx, &device, query, scannerID, deviceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, entities.ErrNotFoundError
	}
	if err != nil {
		return nil, fmt.Errorf("load scanner device: %w", err)
	}
	return &device, nil
}

func (r *scannerOfflineAuthorityRepository) SetDeviceStatus(ctx context.Context, scannerID, deviceID, adminID uuid.UUID, status entities.ScannerDeviceStatus) (*entities.ScannerDevice, error) {
	if scannerID == uuid.Nil || deviceID == uuid.Nil || adminID == uuid.Nil {
		return nil, entities.ErrInvalidInput
	}
	var query string
	switch status {
	case entities.ScannerDeviceActive:
		query = "UPDATE scanner_devices SET status='ACTIVE',approved_by=$3,approved_at=clock_timestamp() " +
			"WHERE scanner_id=$1 AND id=$2 AND status='PENDING' RETURNING " + scannerDeviceSelectColumns()
	case entities.ScannerDeviceRevoked:
		query = "UPDATE scanner_devices SET status='REVOKED',revoked_by=$3,revoked_at=clock_timestamp() " +
			"WHERE scanner_id=$1 AND id=$2 AND status <> 'REVOKED' RETURNING " + scannerDeviceSelectColumns()
	default:
		return nil, entities.ErrInvalidInput
	}
	var out entities.ScannerDevice
	err := r.db.GetContext(ctx, &out, query, scannerID, deviceID, adminID)
	if errors.Is(err, sql.ErrNoRows) {
		existing, getErr := r.GetDevice(ctx, scannerID, deviceID)
		if getErr != nil {
			return nil, getErr
		}
		if existing.Status == status {
			return existing, nil
		}
		return nil, entities.ErrConflictError
	}
	if err != nil {
		return nil, fmt.Errorf("update scanner device status: %w", err)
	}
	return &out, nil
}

func (r *scannerOfflineAuthorityRepository) ClaimDeviceNonce(ctx context.Context, deviceID uuid.UUID, nonce string, expiresAt time.Time) error {
	if deviceID == uuid.Nil || nonce == "" || len(nonce) > 64 || expiresAt.IsZero() {
		return entities.ErrInvalidInput
	}
	if _, err := r.db.ExecContext(ctx,
		"DELETE FROM scanner_device_nonces WHERE device_id=$1 AND expires_at<=clock_timestamp()",
		deviceID); err != nil {
		return fmt.Errorf("expire scanner device nonces: %w", err)
	}
	_, err := r.db.ExecContext(ctx,
		"INSERT INTO scanner_device_nonces(device_id,nonce,expires_at) VALUES($1,$2,$3)",
		deviceID, nonce, expiresAt)
	if err != nil {
		if pqErr, ok := err.(*pq.Error); ok && pqErr.Code == "23505" {
			return entities.ErrConflictError
		}
		return fmt.Errorf("claim scanner device nonce: %w", err)
	}
	return nil
}
