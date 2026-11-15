package entities

import (
	"time"

	"github.com/google/uuid"
)

// ScannerOfflineLease is immutable server-issued authority for one frozen
// offline ticket manifest. Ticket authenticity remains independently protected
// by the RS256 ticket JWT; this lease proves that a particular Scanner/session/
// event snapshot was authorized for a bounded interval.
type ScannerOfflineLease struct {
	ID             uuid.UUID `json:"lease_id" db:"id"`
	ScannerID      uuid.UUID `json:"scanner_id" db:"scanner_id"`
	SessionID      uuid.UUID `json:"manifest_session_id" db:"session_id"`
	EventID        uuid.UUID `json:"event_id" db:"event_id"`
	ManifestID     uuid.UUID `json:"manifest_id" db:"manifest_id"`
	AuthorityEpoch int64     `json:"authority_epoch" db:"authority_epoch"`
	PolicyVersion  int       `json:"policy_version" db:"policy_version"`
	PageLimit      int       `json:"limit" db:"page_limit"`
	TicketCount    int       `json:"total" db:"ticket_count"`
	ManifestDigest []byte    `json:"-" db:"manifest_digest"`
	Signature      []byte    `json:"-" db:"signature"`
	IssuedAt       time.Time `json:"issued_at" db:"issued_at"`
	ExpiresAt      time.Time `json:"expires_at" db:"expires_at"`
}

// ScannerOfflineManifestTicket is the immutable ticket fact frozen into a
// specific ScannerOfflineLease.
type ScannerOfflineManifestTicket struct {
	Ordinal      int          `json:"-" db:"ordinal"`
	TicketID     uuid.UUID    `json:"ticket_id" db:"ticket_id"`
	SerialNumber string       `json:"serial_number" db:"serial_number"`
	Status       TicketStatus `json:"status" db:"status"`
}

type ScannerOfflineReconciliationResult string

const (
	ScannerOfflinePending         ScannerOfflineReconciliationResult = "PENDING"
	ScannerOfflineAccepted        ScannerOfflineReconciliationResult = "ACCEPTED"
	ScannerOfflineAlreadyAdmitted ScannerOfflineReconciliationResult = "ALREADY_ADMITTED"
	ScannerOfflineExpiredLease    ScannerOfflineReconciliationResult = "EXPIRED_LEASE"
	ScannerOfflineRevokedScanner  ScannerOfflineReconciliationResult = "REVOKED_SCANNER"
	ScannerOfflineStaleEpoch      ScannerOfflineReconciliationResult = "STALE_EPOCH"
	ScannerOfflineEventUnassigned ScannerOfflineReconciliationResult = "EVENT_UNASSIGNED"
	ScannerOfflineInvalidManifest ScannerOfflineReconciliationResult = "INVALID_MANIFEST"
	ScannerOfflineInvalidTicket   ScannerOfflineReconciliationResult = "INVALID_TICKET"
	ScannerOfflineUnavailable     ScannerOfflineReconciliationResult = "UNAVAILABLE"
)

// ScannerOfflineReconciliation is immutable request identity plus the single
// final server verdict for an offline observation.
type ScannerOfflineReconciliation struct {
	ClientValidationID string                             `json:"client_validation_id" db:"client_validation_id"`
	SemanticHash       []byte                             `json:"-" db:"semantic_hash"`
	ScannerID          uuid.UUID                          `json:"scanner_id" db:"scanner_id"`
	SessionID          uuid.UUID                          `json:"session_id" db:"session_id"`
	EventID            uuid.UUID                          `json:"event_id" db:"event_id"`
	LeaseID            uuid.UUID                          `json:"lease_id" db:"lease_id"`
	ManifestID         uuid.UUID                          `json:"manifest_id" db:"manifest_id"`
	TicketID           *uuid.UUID                         `json:"ticket_id,omitempty" db:"ticket_id"`
	ObservedAt         *time.Time                         `json:"observed_at,omitempty" db:"observed_at"`
	ReconciledAt       time.Time                          `json:"reconciled_at" db:"reconciled_at"`
	Result             ScannerOfflineReconciliationResult `json:"result" db:"result"`
	Reason             string                             `json:"message" db:"reason"`
}
