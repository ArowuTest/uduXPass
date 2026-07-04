package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// OrganizerUserRepository defines persistence operations for organizer portal logins.
type OrganizerUserRepository interface {
	// Authentication
	GetByID(ctx context.Context, id uuid.UUID) (*entities.OrganizerUser, error)
	GetByEmail(ctx context.Context, email string) (*entities.OrganizerUser, error)

	// CRUD operations
	Create(ctx context.Context, ou *entities.OrganizerUser) error
	Update(ctx context.Context, ou *entities.OrganizerUser) error
	// UpdateLoginState persists brute-force lockout bookkeeping without touching the
	// rest of the record (mirrors ScannerUserRepository.UpdateLoginState).
	UpdateLoginState(ctx context.Context, id uuid.UUID, attempts int, lockedUntil *time.Time) error
	UpdateLastLogin(ctx context.Context, id uuid.UUID) error
	Delete(ctx context.Context, id uuid.UUID) error

	// List returns organizer logins for a given organizer (or all, if organizerID is nil).
	List(ctx context.Context, organizerID *uuid.UUID) ([]*entities.OrganizerUser, error)
}
