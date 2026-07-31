// Package organizer implements the organizer self-service portal's use cases:
// authentication for organizer_users, and event/ticket-tier/order operations scoped
// to the caller's own organizer (never another organizer's data).
package organizer

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	pkgjwt "github.com/uduxpass/backend/pkg/jwt"
)

const (
	maxLoginAttempts = 5
	lockoutDuration  = 15 * time.Minute
)

// AuthResponse mirrors the shape returned by the other three login flows
// (email/phone AuthResponse, scanner ScannerLoginResponse) so the frontend's
// token-handling code is identical across portals.
type AuthResponse struct {
	AccessToken  string                  `json:"access_token"`
	RefreshToken string                  `json:"refresh_token,omitempty"`
	ExpiresIn    int64                   `json:"expires_in"`
	Organizer    *entities.OrganizerUser `json:"organizer"`
}

// AuthService handles organizer-portal login, token refresh, and password change.
type AuthService struct {
	organizerUserRepo repositories.OrganizerUserRepository
	jwtService        pkgjwt.Service // must be constructed with audience=uduxpass:organizer
}

// NewAuthService creates the organizer auth service.
func NewAuthService(organizerUserRepo repositories.OrganizerUserRepository, jwtService pkgjwt.Service) *AuthService {
	return &AuthService{organizerUserRepo: organizerUserRepo, jwtService: jwtService}
}

func (s *AuthService) registerFailedLogin(ctx context.Context, ou *entities.OrganizerUser) {
	attempts := ou.LoginAttempts + 1
	var lockedUntil *time.Time
	if attempts >= maxLoginAttempts {
		t := time.Now().Add(lockoutDuration)
		lockedUntil = &t
		attempts = 0 // the lock window now governs access
	}
	_ = s.organizerUserRepo.UpdateLoginState(ctx, ou.ID, attempts, lockedUntil)
}

func (s *AuthService) resetFailedLogins(ctx context.Context, ou *entities.OrganizerUser) {
	if ou.LoginAttempts == 0 && ou.LockedUntil == nil {
		return
	}
	_ = s.organizerUserRepo.UpdateLoginState(ctx, ou.ID, 0, nil)
}

// Login authenticates an organizer-portal login by email + password.
func (s *AuthService) Login(ctx context.Context, email, password string) (*AuthResponse, error) {
	ou, err := s.organizerUserRepo.GetByEmail(ctx, email)
	if err != nil {
		return nil, entities.NewValidationError("credentials", "invalid email or password")
	}

	if ou.IsLocked() {
		return nil, entities.NewValidationError("account", "account is temporarily locked due to multiple failed login attempts")
	}
	if ou.Status != entities.OrganizerUserStatusActive {
		return nil, entities.NewValidationError("account", "account is not active")
	}

	if err := bcrypt.CompareHashAndPassword([]byte(ou.PasswordHash), []byte(password)); err != nil {
		s.registerFailedLogin(ctx, ou)
		return nil, entities.NewValidationError("credentials", "invalid email or password")
	}

	s.resetFailedLogins(ctx, ou)
	_ = s.organizerUserRepo.UpdateLastLogin(ctx, ou.ID)

	return s.issueTokens(ou)
}

// RefreshToken exchanges a refresh token for a new access token.
func (s *AuthService) RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	claims, err := s.jwtService.ValidateRefreshToken(refreshToken)
	if err != nil {
		return nil, entities.NewValidationError("token", "invalid or expired refresh token")
	}
	id, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, entities.NewValidationError("token", "invalid token subject")
	}
	ou, err := s.organizerUserRepo.GetByID(ctx, id)
	if err != nil {
		return nil, entities.NewValidationError("token", "organizer account not found")
	}
	if ou.Status != entities.OrganizerUserStatusActive || ou.IsLocked() {
		return nil, entities.NewValidationError("account", "account is not active")
	}
	return s.issueTokens(ou)
}

// ChangePassword sets a new password and clears the forced-change flag.
func (s *AuthService) ChangePassword(ctx context.Context, organizerUserID uuid.UUID, currentPassword, newPassword string) error {
	ou, err := s.organizerUserRepo.GetByID(ctx, organizerUserID)
	if err != nil {
		return entities.NewValidationError("account", "organizer account not found")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(ou.PasswordHash), []byte(currentPassword)); err != nil {
		return entities.NewValidationError("current_password", "current password is incorrect")
	}
	if len(newPassword) < 8 {
		return entities.NewValidationError("new_password", "password must be at least 8 characters")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), 12)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}
	ou.PasswordHash = string(hash)
	ou.MustChangePassword = false
	return s.organizerUserRepo.Update(ctx, ou)
}

func (s *AuthService) issueTokens(ou *entities.OrganizerUser) (*AuthResponse, error) {
	accessToken, err := s.jwtService.GenerateAccessToken(ou.ID, "organizer")
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}
	refreshToken, err := s.jwtService.GenerateRefreshToken(ou.ID, "organizer")
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}
	return &AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()),
		Organizer:    ou,
	}, nil
}
