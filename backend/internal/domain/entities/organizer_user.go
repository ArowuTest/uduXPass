package entities

import (
	"time"

	"github.com/google/uuid"
)

// OrganizerUserStatus represents organizer login account status.
// Plain string (not a Postgres ENUM) — see migration 045 for why.
type OrganizerUserStatus string

const (
	OrganizerUserStatusActive   OrganizerUserStatus = "active"
	OrganizerUserStatusInactive OrganizerUserStatus = "inactive"
	OrganizerUserStatusLocked   OrganizerUserStatus = "locked"
)

// OrganizerUser is a login account for the organizer self-service portal. It is
// distinct from Organizer (the tenant/brand record) — one Organizer can have one
// or more OrganizerUser logins, mirroring how ScannerUser relates to events.
type OrganizerUser struct {
	ID                 uuid.UUID           `json:"id" db:"id"`
	OrganizerID        uuid.UUID           `json:"organizer_id" db:"organizer_id"`
	Email              string              `json:"email" db:"email"`
	PasswordHash       string              `json:"-" db:"password_hash"`
	Name               string              `json:"name" db:"name"`
	Status             OrganizerUserStatus `json:"status" db:"status"`
	MustChangePassword bool                `json:"must_change_password" db:"must_change_password"`
	LoginAttempts      int                 `json:"-" db:"login_attempts"`
	LockedUntil        *time.Time          `json:"-" db:"locked_until"`
	LastLogin          *time.Time          `json:"last_login,omitempty" db:"last_login"`
	CreatedBy          *uuid.UUID          `json:"created_by,omitempty" db:"created_by"`
	CreatedAt          time.Time           `json:"created_at" db:"created_at"`
	UpdatedAt          time.Time           `json:"updated_at" db:"updated_at"`
}

// NewOrganizerUser creates a new organizer login. must_change_password defaults to
// true — the admin sets an initial password and the organizer is forced to change it
// on first login, mirroring the scanner-account onboarding pattern.
func NewOrganizerUser(organizerID uuid.UUID, email, passwordHash, name string, createdBy uuid.UUID) *OrganizerUser {
	now := time.Now()
	return &OrganizerUser{
		ID:                 uuid.New(),
		OrganizerID:        organizerID,
		Email:              email,
		PasswordHash:       passwordHash,
		Name:               name,
		Status:             OrganizerUserStatusActive,
		MustChangePassword: true,
		CreatedBy:          &createdBy,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
}

// IsLocked checks if the organizer account is currently locked out from failed logins.
func (ou *OrganizerUser) IsLocked() bool {
	if ou.LockedUntil == nil {
		return false
	}
	return time.Now().Before(*ou.LockedUntil)
}
