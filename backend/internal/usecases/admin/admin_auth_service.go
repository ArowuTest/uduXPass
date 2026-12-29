package admin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/pkg/jwt"
	"github.com/uduxpass/backend/pkg/security"
	"github.com/uduxpass/backend/pkg/totp"
)

// AdminAuthService handles admin authentication operations
type AdminAuthService struct {
	adminRepo   repositories.AdminUserRepository
	jwtService  jwt.Service
	passwordSvc security.PasswordService
	totpService *totp.Service
	cfg         *config.Service // admin-managed lockout thresholds
}

// NewAdminAuthService creates a new admin authentication service
func NewAdminAuthService(
	adminRepo repositories.AdminUserRepository,
	jwtService jwt.Service,
	passwordSvc security.PasswordService,
	totpIssuer string,
	cfg *config.Service,
) *AdminAuthService {
	return &AdminAuthService{
		adminRepo:   adminRepo,
		jwtService:  jwtService,
		passwordSvc: passwordSvc,
		totpService: totp.New(totpIssuer),
		cfg:         cfg,
	}
}

// maxLoginAttemptsFor returns the admin-configured max failed logins (fallback 5).
func (s *AdminAuthService) maxLoginAttemptsFor(ctx context.Context) int {
	if s.cfg != nil {
		return s.cfg.GetInt(ctx, "admin_max_login_attempts")
	}
	return 5
}

// lockoutDurationFor returns the admin-configured lockout window (fallback 30m).
func (s *AdminAuthService) lockoutDurationFor(ctx context.Context) time.Duration {
	if s.cfg != nil {
		return s.cfg.GetDuration(ctx, "admin_lockout_minutes")
	}
	return 30 * time.Minute
}

// AdminLoginRequest represents an admin login request
type AdminLoginRequest struct {
	Email     string `json:"email" validate:"omitempty,email,max=254"`
	Username  string `json:"username" validate:"omitempty,max=254"` // Alias for email
	Password  string `json:"password" validate:"required,max=128"`
	TOTPCode  string `json:"totp_code" validate:"omitempty,len=6,numeric"` // Required when two_factor_enabled = true
	IPAddress string `json:"-"`
	UserAgent string `json:"-"`
}

// GetEmail returns email from either field
func (r *AdminLoginRequest) GetEmail() string {
	if r.Email != "" && r.Username != "" && !strings.EqualFold(strings.TrimSpace(r.Email), strings.TrimSpace(r.Username)) {
		return ""
	}
	if r.Email != "" {
		return strings.ToLower(strings.TrimSpace(r.Email))
	}
	return strings.ToLower(strings.TrimSpace(r.Username))
}

// AdminLoginResponse represents an admin login response
type AdminLoginResponse struct {
	AccessToken  string              `json:"access_token"`
	RefreshToken string              `json:"refresh_token,omitempty"`
	Admin        *entities.AdminUser `json:"admin"`
	ExpiresIn    int64               `json:"expires_in"`
	Permissions  []string            `json:"permissions"`
}

// CreateAdminRequest represents a create admin request
type CreateAdminRequest struct {
	Email       string                     `json:"email" validate:"required,email,max=254"`
	Password    string                     `json:"password" validate:"required,min=8,max=128"`
	FirstName   string                     `json:"first_name" validate:"required,min=1,max=100"`
	LastName    string                     `json:"last_name" validate:"required,min=1,max=100"`
	Role        entities.AdminRole         `json:"role" validate:"required"`
	Permissions []entities.AdminPermission `json:"permissions,omitempty" validate:"max=64,dive,required"`
}

// CreateAdminResponse represents a create admin response
type CreateAdminResponse struct {
	Admin   *entities.AdminUser `json:"admin"`
	Message string              `json:"message"`
}

// ChangePasswordRequest represents a change password request
type ChangePasswordRequest struct {
	AdminID         uuid.UUID `json:"-"`
	CurrentPassword string    `json:"current_password" validate:"required,max=128"`
	NewPassword     string    `json:"new_password" validate:"required,min=8,max=128"`
}

// RefreshTokenRequest represents a refresh token request
type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token" validate:"required,min=32,max=8192"`
}

// Login authenticates an admin user
func (s *AdminAuthService) Login(ctx context.Context, req *AdminLoginRequest) (*AdminLoginResponse, error) {
	// Get email from either email or username field
	email := req.GetEmail()
	if email == "" {
		return nil, entities.ErrInvalidCredentials
	}

	// Get admin by email
	admin, err := s.adminRepo.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, entities.ErrAdminNotFound) || entities.IsNotFoundError(err) {
			return nil, entities.ErrInvalidCredentials
		}
		return nil, fmt.Errorf("failed to get admin: %w", err)
	}

	// Check account status
	if !admin.IsActive {
		return nil, entities.ErrAccountDeactivated
	}

	// Check if account is locked
	if admin.LockedUntil != nil && time.Now().Before(*admin.LockedUntil) {
		return nil, entities.ErrAccountLocked
	}

	// Unlock account if lockout period has expired
	if admin.LockedUntil != nil && time.Now().After(*admin.LockedUntil) {
		admin.LockedUntil = nil
		admin.LoginAttempts = 0
		_ = s.adminRepo.Update(ctx, admin)
	}

	// Verify password
	valid, err := s.passwordSvc.VerifyPassword(req.Password, admin.PasswordHash)
	if err != nil {
		return nil, entities.ErrInvalidCredentials
	}

	if !valid {
		admin.LoginAttempts++
		if admin.LoginAttempts >= s.maxLoginAttemptsFor(ctx) {
			lockoutUntil := time.Now().Add(s.lockoutDurationFor(ctx))
			admin.LockedUntil = &lockoutUntil
		}
		_ = s.adminRepo.Update(ctx, admin)
		return nil, entities.ErrInvalidCredentials
	}

	// Verify TOTP code if 2FA is enabled for this admin
	if admin.TwoFactorEnabled {
		if req.TOTPCode == "" {
			// Signal to the frontend that TOTP is required (not an error — just a second step)
			return nil, entities.ErrTOTPRequired
		}
		if admin.TwoFactorSecret == nil || *admin.TwoFactorSecret == "" {
			// 2FA enabled but no secret stored — data integrity issue
			return nil, fmt.Errorf("2FA is enabled but no secret is configured for this admin")
		}
		if !s.totpService.Verify(*admin.TwoFactorSecret, req.TOTPCode) {
			// Increment attempts for failed TOTP just like failed password
			admin.LoginAttempts++
			_ = s.adminRepo.Update(ctx, admin)
			return nil, entities.ErrInvalidTOTP
		}
	}

	// Reset login attempts on successful login
	admin.LoginAttempts = 0
	now := time.Now()
	admin.LastLogin = &now
	admin.LockedUntil = nil
	if err := s.adminRepo.Update(ctx, admin); err != nil {
		return nil, fmt.Errorf("record admin login: %w", err)
	}

	// Generate tokens
	accessToken, refreshToken, err := s.issuePair(admin)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &AdminLoginResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		Admin:        admin,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()), // actual JWT TTL
		Permissions:  admin.GetPermissionStrings(),
	}, nil
}

func isCreatableAdminRole(role entities.AdminRole) bool {
	switch role {
	case entities.AdminRoleSuperAdmin,
		entities.AdminRoleAdmin,
		entities.AdminRoleEventManager,
		entities.AdminRoleSupport,
		entities.AdminRoleAnalyst:
		return true
	default:
		return false
	}
}

// CreateAdmin creates a new admin user
func (s *AdminAuthService) CreateAdmin(ctx context.Context, req *CreateAdminRequest) (*CreateAdminResponse, error) {
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	req.FirstName = strings.TrimSpace(req.FirstName)
	req.LastName = strings.TrimSpace(req.LastName)
	if req.FirstName == "" || req.LastName == "" {
		return nil, entities.NewValidationError("name", "first and last name are required")
	}
	if !isCreatableAdminRole(req.Role) {
		return nil, entities.NewValidationError("role", "invalid administrative role")
	}
	for _, permission := range req.Permissions {
		if !entities.IsValidAdminPermission(permission) {
			return nil, entities.NewValidationError("permissions", "invalid administrative permission")
		}
	}

	// Check if admin already exists
	existingAdmin, err := s.adminRepo.GetByEmail(ctx, req.Email)
	if err != nil && !errors.Is(err, entities.ErrAdminNotFound) && !entities.IsNotFoundError(err) {
		return nil, fmt.Errorf("failed to check existing admin: %w", err)
	}

	if existingAdmin != nil {
		return nil, entities.ErrAdminAlreadyExists
	}

	// Validate password strength
	if err := s.passwordSvc.ValidatePasswordStrength(req.Password); err != nil {
		return nil, fmt.Errorf("password validation failed: %w", err)
	}

	// Hash password
	hashedPassword, err := s.passwordSvc.HashPassword(req.Password)
	if err != nil {
		return nil, fmt.Errorf("failed to hash password: %w", err)
	}

	// Create admin user
	admin := entities.NewAdminUser(req.Email, req.FirstName, req.LastName, req.Role, nil)

	// Set the hashed password
	admin.PasswordHash = hashedPassword

	// Set permissions if provided
	if req.Permissions != nil {
		admin.Permissions = req.Permissions
	}

	// Save admin
	if err := s.adminRepo.Create(ctx, admin); err != nil {
		return nil, fmt.Errorf("failed to create admin: %w", err)
	}

	return &CreateAdminResponse{
		Admin:   admin,
		Message: "Admin created successfully",
	}, nil
}

// ChangePassword changes an admin's password
func (s *AdminAuthService) ChangePassword(ctx context.Context, req *ChangePasswordRequest) error {
	if req == nil || req.AdminID == uuid.Nil {
		return entities.NewValidationError("admin_id", "authenticated admin is required")
	}
	// Get admin
	admin, err := s.adminRepo.GetByID(ctx, req.AdminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	// Verify current password
	valid, err := s.passwordSvc.VerifyPassword(req.CurrentPassword, admin.PasswordHash)
	if err != nil {
		return fmt.Errorf("failed to verify current password: %w", err)
	}

	if !valid {
		return entities.ErrInvalidCredentials
	}

	if req.NewPassword == req.CurrentPassword {
		return entities.NewValidationError("new_password", "Choose a different password")
	}
	// Validate new password strength
	if err := s.passwordSvc.ValidatePasswordStrength(req.NewPassword); err != nil {
		return entities.NewValidationError("new_password", "Choose a stronger password")
	}

	// Hash new password
	hashedPassword, err := s.passwordSvc.HashPassword(req.NewPassword)
	if err != nil {
		return fmt.Errorf("failed to hash new password: %w", err)
	}

	// Update password and clear the forced-change flag so the admin can resume
	// normal access. Seeded/default accounts are created with must_change_password=true.
	admin.PasswordHash = hashedPassword
	admin.MustChangePassword = false
	now := time.Now()
	admin.UpdatedAt = now

	return s.adminRepo.Update(ctx, admin)
}

// RefreshToken refreshes an admin's access token
func (s *AdminAuthService) RefreshToken(ctx context.Context, req *RefreshTokenRequest) (*AdminLoginResponse, error) {
	// Validate refresh token
	claims, err := s.jwtService.ValidateRefreshToken(req.RefreshToken)
	if err != nil {
		return nil, errors.New("invalid refresh token")
	}

	// Parse admin ID from claims
	adminID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, fmt.Errorf("invalid admin ID in token: %w", err)
	}

	// Get admin
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return nil, fmt.Errorf("failed to get admin: %w", err)
	}

	// Check admin status
	if !admin.IsActive {
		return nil, entities.ErrAccountDeactivated
	}

	if admin.IsLocked() {
		return nil, entities.ErrAccountLocked
	}
	// Refresh must not silently upgrade or downgrade a staff session.
	if claims.Role != string(admin.Role) || admin.SessionEpoch < 1 || claims.AdminEpoch != admin.SessionEpoch {
		return nil, errors.New("invalid refresh token")
	}

	// Generate new tokens
	accessToken, newRefreshToken, err := s.issuePair(admin)
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &AdminLoginResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		Admin:        admin,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()), // actual JWT TTL
		Permissions:  admin.GetPermissionStrings(),
	}, nil
}

// ValidateToken validates an admin JWT token
func (s *AdminAuthService) ValidateToken(tokenString string) (*jwt.Claims, error) {
	return s.jwtService.ValidateAccessToken(tokenString)
}

// GetAdminByToken gets an admin by JWT token
func (s *AdminAuthService) GetAdminByToken(ctx context.Context, tokenString string) (*entities.AdminUser, error) {
	claims, err := s.jwtService.ValidateAccessToken(tokenString)
	if err != nil {
		return nil, err
	}

	// Parse admin ID from claims
	adminID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, fmt.Errorf("invalid admin ID in token: %w", err)
	}

	return s.adminRepo.GetByID(ctx, adminID)
}

func (s *AdminAuthService) issuePair(admin *entities.AdminUser) (string, string, error) {
	issuer, ok := s.jwtService.(interface {
		GenerateAdminTokenPair(uuid.UUID, string, int64) (string, string, error)
	})
	if !ok {
		return "", "", errors.New("admin token issuer unavailable")
	}
	return issuer.GenerateAdminTokenPair(admin.ID, string(admin.Role), admin.SessionEpoch)
}

// ResetPassword resets an admin's password (admin-only operation)
func (s *AdminAuthService) ResetPassword(ctx context.Context, adminID uuid.UUID, newPassword string) error {
	// Validate password strength
	if err := s.passwordSvc.ValidatePasswordStrength(newPassword); err != nil {
		return fmt.Errorf("password validation failed: %w", err)
	}

	// Hash password
	hashedPassword, err := s.passwordSvc.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Get admin
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	// Update password
	admin.PasswordHash = hashedPassword
	admin.MustChangePassword = true
	now := time.Now()
	admin.UpdatedAt = now
	admin.LoginAttempts = 0
	admin.LockedUntil = nil

	return s.adminRepo.Update(ctx, admin)
}

// LockAdmin locks an admin account
func (s *AdminAuthService) LockAdmin(ctx context.Context, adminID uuid.UUID, duration time.Duration) error {
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	if duration > 0 {
		lockoutUntil := time.Now().Add(duration)
		admin.LockedUntil = &lockoutUntil
	} else {
		// Permanent lock - set far future date
		lockoutUntil := time.Now().Add(100 * 365 * 24 * time.Hour)
		admin.LockedUntil = &lockoutUntil
	}

	return s.adminRepo.Update(ctx, admin)
}

// UnlockAdmin unlocks an admin account
func (s *AdminAuthService) UnlockAdmin(ctx context.Context, adminID uuid.UUID) error {
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	admin.LockedUntil = nil
	admin.LoginAttempts = 0

	return s.adminRepo.Update(ctx, admin)
}

// DeactivateAdmin deactivates an admin account
func (s *AdminAuthService) DeactivateAdmin(ctx context.Context, adminID uuid.UUID) error {
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	admin.IsActive = false

	return s.adminRepo.Update(ctx, admin)
}

// ActivateAdmin activates an admin account
func (s *AdminAuthService) ActivateAdmin(ctx context.Context, adminID uuid.UUID) error {
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	admin.IsActive = true
	admin.LockedUntil = nil
	admin.LoginAttempts = 0

	return s.adminRepo.Update(ctx, admin)
}

// UpdateAdminRequest represents an update admin request
type UpdateAdminRequest struct {
	AdminID     uuid.UUID                  `json:"-"`
	FirstName   *string                    `json:"first_name,omitempty" validate:"omitempty,min=1,max=100"`
	LastName    *string                    `json:"last_name,omitempty" validate:"omitempty,min=1,max=100"`
	Email       *string                    `json:"email,omitempty" validate:"omitempty,email,max=254"`
	Role        *entities.AdminRole        `json:"role,omitempty" validate:"omitempty,oneof=super_admin admin event_manager support analyst"`
	Permissions []entities.AdminPermission `json:"permissions,omitempty" validate:"max=64,dive,required"`
	IsActive    *bool                      `json:"is_active,omitempty"`
}

// UpdateAdminResponse represents an update admin response
type UpdateAdminResponse struct {
	Admin   *entities.AdminUser `json:"admin"`
	Message string              `json:"message"`
}

// ListAdminsRequest represents a list admins request
type ListAdminsRequest struct {
	Page          int                   `json:"page,omitempty"`
	Limit         int                   `json:"limit,omitempty"`
	Role          *entities.AdminRole   `json:"role,omitempty"`
	Status        *entities.AdminStatus `json:"status,omitempty"`
	IsActive      *bool                 `json:"is_active,omitempty"`
	Email         *string               `json:"email,omitempty"`
	Search        string                `json:"search,omitempty"`
	SortBy        string                `json:"sort_by,omitempty"`
	SortDirection string                `json:"sort_direction,omitempty"`
}

// ListAdminsResponse represents a list admins response
type ListAdminsResponse struct {
	Admins     []*entities.AdminUser `json:"admins"`
	Total      int64                 `json:"total"`
	Page       int                   `json:"page"`
	Limit      int                   `json:"limit"`
	TotalPages int                   `json:"total_pages"`
}

// AdminStatsResponse represents admin statistics
type AdminStatsResponse struct {
	TotalAdmins    int64                        `json:"total_admins"`
	ActiveAdmins   int64                        `json:"active_admins"`
	InactiveAdmins int64                        `json:"inactive_admins"`
	AdminsByRole   map[entities.AdminRole]int64 `json:"admins_by_role"`
}

// GetAdmin retrieves an admin by ID
func (s *AdminAuthService) GetAdmin(ctx context.Context, adminID uuid.UUID) (*entities.AdminUser, error) {
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return nil, fmt.Errorf("failed to get admin: %w", err)
	}

	return admin, nil
}

// UpdateAdmin updates an admin user
func (s *AdminAuthService) UpdateAdmin(ctx context.Context, req *UpdateAdminRequest) (*UpdateAdminResponse, error) {
	if req == nil || req.AdminID == uuid.Nil {
		return nil, entities.NewValidationError("admin_id", "target admin is required")
	}
	if req.Role != nil && !isCreatableAdminRole(*req.Role) {
		return nil, entities.NewValidationError("role", "invalid administrative role")
	}
	// Get existing admin
	admin, err := s.adminRepo.GetByID(ctx, req.AdminID)
	if err != nil {
		return nil, fmt.Errorf("failed to get admin: %w", err)
	}

	// Update fields if provided
	if req.FirstName != nil {
		admin.FirstName = *req.FirstName
	}
	if req.LastName != nil {
		admin.LastName = *req.LastName
	}
	if req.Email != nil {
		admin.Email = *req.Email
	}
	if req.IsActive != nil {
		admin.IsActive = *req.IsActive
	}

	admin.UpdatedAt = time.Now()

	// Update in repository
	err = s.adminRepo.Update(ctx, admin)
	if err != nil {
		return nil, fmt.Errorf("failed to update admin: %w", err)
	}
	if req.Role != nil && *req.Role != admin.Role {
		if err := s.adminRepo.UpdateRole(ctx, admin.ID, *req.Role); err != nil {
			return nil, fmt.Errorf("failed to update admin role: %w", err)
		}
		admin.Role = *req.Role
		admin.Permissions = entities.GetRolePermissions(*req.Role)
	}
	if req.Permissions != nil {
		if err := s.adminRepo.UpdatePermissions(ctx, admin.ID, req.Permissions); err != nil {
			return nil, fmt.Errorf("failed to update admin permissions: %w", err)
		}
		admin.Permissions = req.Permissions
	}

	return &UpdateAdminResponse{
		Admin:   admin,
		Message: "Admin updated successfully",
	}, nil
}

// ListAdmins retrieves a paginated, filtered list of admins.
// All filter fields are forwarded to the repository — role, status, is_active,
// email partial match, free-text search, sort column/direction, and pagination.
func (s *AdminAuthService) ListAdmins(ctx context.Context, req *ListAdminsRequest) (*ListAdminsResponse, error) {
	// Defaults
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.Limit <= 0 {
		req.Limit = 20
	}

	offset := (req.Page - 1) * req.Limit

	filter := repositories.AdminUserFilter{
		Role:          req.Role,
		Status:        req.Status,
		IsActive:      req.IsActive,
		Email:         req.Email,
		Search:        req.Search,
		SortBy:        req.SortBy,
		SortDirection: req.SortDirection,
		Limit:         req.Limit,
		Offset:        offset,
	}

	admins, err := s.adminRepo.ListWithFilter(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to list admins: %w", err)
	}

	// Count with the same filters (no limit/offset applied inside CountWithFilter)
	countFilter := filter
	countFilter.Limit = 0
	countFilter.Offset = 0
	total, err := s.adminRepo.CountWithFilter(ctx, countFilter)
	if err != nil {
		return nil, fmt.Errorf("failed to count admins: %w", err)
	}

	totalPages := int((total + int64(req.Limit) - 1) / int64(req.Limit))

	return &ListAdminsResponse{
		Admins:     admins,
		Total:      total,
		Page:       req.Page,
		Limit:      req.Limit,
		TotalPages: totalPages,
	}, nil
}

// DeleteAdmin soft deletes an admin user
func (s *AdminAuthService) DeleteAdmin(ctx context.Context, adminID uuid.UUID) error {
	// Check if admin exists
	_, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	// Delete admin
	err = s.adminRepo.Delete(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to delete admin: %w", err)
	}

	return nil
}

// GetAdminStats retrieves admin statistics
func (s *AdminAuthService) GetAdminStats(ctx context.Context) (*AdminStatsResponse, error) {
	// Get total count
	total, err := s.adminRepo.Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get total admin count: %w", err)
	}

	// Get active count
	active, err := s.adminRepo.CountByStatus(ctx, entities.AdminStatusActive)
	if err != nil {
		return nil, fmt.Errorf("failed to get active admin count: %w", err)
	}

	// Get inactive count
	inactive := total - active

	// Get counts by role
	adminsByRole := make(map[entities.AdminRole]int64)
	roles := []entities.AdminRole{
		entities.AdminRoleSuperAdmin,
		entities.AdminRoleEventManager,
		entities.AdminRoleSupport,
		entities.AdminRoleAnalyst,
	}

	for _, role := range roles {
		count, err := s.adminRepo.CountByRole(ctx, role)
		if err != nil {
			return nil, fmt.Errorf("failed to get count for role %s: %w", role, err)
		}
		adminsByRole[role] = count
	}

	return &AdminStatsResponse{
		TotalAdmins:    total,
		ActiveAdmins:   active,
		InactiveAdmins: inactive,
		AdminsByRole:   adminsByRole,
	}, nil
}

// TOTPEnrollRequest starts the TOTP enrollment flow for an admin.
type TOTPEnrollRequest struct {
	AdminID uuid.UUID `json:"-"`
}

// TOTPEnrollResponse contains the QR code URL and secret for the authenticator app.
type TOTPEnrollResponse struct {
	QRCodeURL string `json:"qr_code_url"` // otpauth:// — render as QR code on frontend
	ManualKey string `json:"manual_key"`  // formatted secret for manual entry
	QRURL     string `json:"qr_url"`      // frontend compatibility alias
	Secret    string `json:"secret"`      // frontend compatibility alias
	// Secret is intentionally NOT returned here; it is saved to the DB directly.
}

// TOTPVerifyEnrollRequest confirms enrollment by verifying the first TOTP code.
type TOTPVerifyEnrollRequest struct {
	AdminID  uuid.UUID `json:"-"`
	TOTPCode string    `json:"totp_code" validate:"required,len=6,numeric"`
}

// EnrollTOTP generates a new TOTP secret for an admin and saves it to the DB.
// The admin must then call VerifyTOTPEnrollment with a valid code to activate 2FA.
func (s *AdminAuthService) EnrollTOTP(ctx context.Context, req *TOTPEnrollRequest) (*TOTPEnrollResponse, error) {
	if req == nil || req.AdminID == uuid.Nil {
		return nil, entities.NewValidationError("admin_id", "authenticated admin is required")
	}
	admin, err := s.adminRepo.GetByID(ctx, req.AdminID)
	if err != nil {
		return nil, fmt.Errorf("failed to get admin: %w", err)
	}

	if admin.TwoFactorEnabled {
		return nil, fmt.Errorf("2FA is already enabled for this admin; disable it first")
	}

	result, err := s.totpService.GenerateSecret(admin.Email)
	if err != nil {
		return nil, fmt.Errorf("failed to generate TOTP secret: %w", err)
	}

	// Store the secret (pending confirmation — not yet active)
	admin.TwoFactorSecret = &result.Secret
	// Do NOT set TwoFactorEnabled = true yet — only after first successful verify
	admin.UpdatedAt = time.Now()
	if err := s.adminRepo.Update(ctx, admin); err != nil {
		return nil, fmt.Errorf("failed to save TOTP secret: %w", err)
	}

	return &TOTPEnrollResponse{
		QRCodeURL: result.QRCodeURL,
		ManualKey: result.ManualKey,
		QRURL:     result.QRCodeURL,
		Secret:    result.ManualKey,
	}, nil
}

// VerifyTOTPEnrollment confirms a TOTP enrollment by verifying the first code.
// Only after this call is two_factor_enabled set to true.
func (s *AdminAuthService) VerifyTOTPEnrollment(ctx context.Context, req *TOTPVerifyEnrollRequest) error {
	if req == nil || req.AdminID == uuid.Nil {
		return entities.NewValidationError("admin_id", "authenticated admin is required")
	}
	admin, err := s.adminRepo.GetByID(ctx, req.AdminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	if admin.TwoFactorSecret == nil || *admin.TwoFactorSecret == "" {
		return fmt.Errorf("no TOTP secret found; call EnrollTOTP first")
	}

	if !s.totpService.Verify(*admin.TwoFactorSecret, req.TOTPCode) {
		return entities.ErrInvalidTOTP
	}

	// Activate 2FA
	admin.TwoFactorEnabled = true
	admin.UpdatedAt = time.Now()
	return s.adminRepo.Update(ctx, admin)
}

// DisableTOTP disables 2FA for an admin (requires current password + TOTP code).
func (s *AdminAuthService) DisableTOTP(ctx context.Context, adminID uuid.UUID, currentPassword, totpCode string) error {
	admin, err := s.adminRepo.GetByID(ctx, adminID)
	if err != nil {
		return fmt.Errorf("failed to get admin: %w", err)
	}

	// Require password confirmation
	valid, err := s.passwordSvc.VerifyPassword(currentPassword, admin.PasswordHash)
	if err != nil || !valid {
		return entities.ErrInvalidCredentials
	}

	// Require current TOTP code
	if admin.TwoFactorEnabled {
		if admin.TwoFactorSecret == nil || !s.totpService.Verify(*admin.TwoFactorSecret, totpCode) {
			return entities.ErrInvalidTOTP
		}
	}

	admin.TwoFactorEnabled = false
	admin.TwoFactorSecret = nil
	admin.UpdatedAt = time.Now()
	return s.adminRepo.Update(ctx, admin)
}
