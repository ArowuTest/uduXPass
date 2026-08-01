package auth

import (
	"context"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/internal/domain/entities"
	"github.com/uduxpass/backend/internal/domain/repositories"
	"github.com/uduxpass/backend/internal/domain/services"
	"github.com/uduxpass/backend/pkg/jwt"
	"github.com/uduxpass/backend/pkg/security"
)

// SMSSender delivers a text message to a phone number. Implementations live in
// infrastructure and are selected at composition time. Authentication remains
// vendor-agnostic; a nil sender means phone OTP delivery is unavailable.
type SMSSender interface {
	Send(ctx context.Context, phone, message string) error
}

// AuthService handles user authentication
type AuthService struct {
	userRepo       repositories.UserRepository
	otpRepo        repositories.OTPTokenRepository
	jwtService     jwt.Service
	passwordSvc    security.PasswordService
	otpService     security.OTPService
	smsSender      SMSSender
	emailService   services.EmailService // verification codes + security alerts (may be nil)
	cfg            *config.Service       // admin-managed OTP params
	googleClientID string                // OAuth client id used to validate Google ID tokens (empty = disabled)
}

// NewAuthService creates a new auth service. Delivery services may be nil only in
// environments where their flows are intentionally unavailable. OTP codes are never
// written to application logs. cfg supplies admin-managed OTP parameters.
func NewAuthService(
	userRepo repositories.UserRepository,
	otpRepo repositories.OTPTokenRepository,
	jwtService jwt.Service,
	passwordSvc security.PasswordService,
	smsSender SMSSender,
	emailService services.EmailService,
	cfg *config.Service,
	googleClientID string,
) *AuthService {
	return &AuthService{
		userRepo:       userRepo,
		otpRepo:        otpRepo,
		jwtService:     jwtService,
		passwordSvc:    passwordSvc,
		otpService:     security.NewOTPService(),
		smsSender:      smsSender,
		emailService:   emailService,
		cfg:            cfg,
		googleClientID: googleClientID,
	}
}

// otpParams returns admin-configured OTP parameters with safe fallbacks.
func (s *AuthService) otpParams(ctx context.Context) (length int, expiry time.Duration, maxAttempts, reqPer10min int) {
	length, expiry, maxAttempts, reqPer10min = 6, 10*time.Minute, 5, 5
	if s.cfg != nil {
		length = s.cfg.GetInt(ctx, "otp_length")
		expiry = s.cfg.GetDuration(ctx, "otp_expiry_minutes")
		maxAttempts = s.cfg.GetInt(ctx, "otp_max_attempts")
		reqPer10min = s.cfg.GetInt(ctx, "otp_requests_per_10min")
	}
	return
}

// RegisterRequest represents a user registration request
type RegisterRequest struct {
	Email          string `json:"email" validate:"required,email,max=254"`
	Password       string `json:"password" validate:"required,min=8,max=128"`
	FirstName      string `json:"firstName" validate:"required,min=1,max=100"`   // Accept camelCase from frontend
	LastName       string `json:"lastName" validate:"required,min=1,max=100"`    // Accept camelCase from frontend
	FirstNameSnake string `json:"first_name" validate:"omitempty,min=1,max=100"` // Backwards-compatible alias
	LastNameSnake  string `json:"last_name" validate:"omitempty,min=1,max=100"`  // Backwards-compatible alias
	PhoneNumber    string `json:"phone_number" validate:"omitempty,max=32"`      // Optional
	Phone          string `json:"phone" validate:"omitempty,max=32"`             // Optional - Alias for phone_number
}

// ValidateAliases rejects ambiguous requests that provide conflicting canonical
// and compatibility fields.
func (r *RegisterRequest) ValidateAliases() error {
	if r.FirstName != "" && r.FirstNameSnake != "" && strings.TrimSpace(r.FirstName) != strings.TrimSpace(r.FirstNameSnake) {
		return entities.NewValidationError("first_name", "conflicting first-name aliases")
	}
	if r.LastName != "" && r.LastNameSnake != "" && strings.TrimSpace(r.LastName) != strings.TrimSpace(r.LastNameSnake) {
		return entities.NewValidationError("last_name", "conflicting last-name aliases")
	}
	if r.Phone != "" && r.PhoneNumber != "" && strings.TrimSpace(r.Phone) != strings.TrimSpace(r.PhoneNumber) {
		return entities.NewValidationError("phone", "conflicting phone aliases")
	}
	return nil
}

// NormalizeAliases accepts both current camelCase and legacy snake_case clients.
func (r *RegisterRequest) NormalizeAliases() {
	if r.FirstName == "" {
		r.FirstName = r.FirstNameSnake
	}
	if r.LastName == "" {
		r.LastName = r.LastNameSnake
	}
	r.Email = strings.ToLower(strings.TrimSpace(r.Email))
	r.FirstName = strings.TrimSpace(r.FirstName)
	r.LastName = strings.TrimSpace(r.LastName)
	r.Phone = strings.TrimSpace(r.Phone)
	r.PhoneNumber = strings.TrimSpace(r.PhoneNumber)
}

// GetPhone returns the phone number from either field
func (r *RegisterRequest) GetPhone() string {
	if r.PhoneNumber != "" {
		return r.PhoneNumber
	}
	return r.Phone
}

// LoginRequest represents a user login request
type LoginRequest struct {
	Email    string `json:"email" validate:"required,email,max=254"`
	Password string `json:"password" validate:"required,max=128"`
}

// AuthResponse represents an authentication response
type AuthResponse struct {
	AccessToken  string         `json:"access_token"`
	RefreshToken string         `json:"refresh_token"`
	ExpiresIn    int64          `json:"expires_in"`
	User         *entities.User `json:"user"`
}

// Register registers a new user
func (s *AuthService) Register(ctx context.Context, req *RegisterRequest) (*AuthResponse, error) {
	// Check if user already exists
	existingUser, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil && err != entities.ErrUserNotFound {
		return nil, fmt.Errorf("failed to check existing user: %w", err)
	}
	if existingUser != nil {
		return nil, entities.NewValidationError("email", "User with this email already exists")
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

	// Get phone number from either field (optional)
	phoneNumber := req.GetPhone()

	// Create user
	user := entities.NewEmailUserWithPassword(
		req.Email,
		hashedPassword,
		req.FirstName,
		req.LastName,
		phoneNumber,
	)

	if err := s.userRepo.Create(ctx, user); err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	// Generate tokens
	accessToken, err := s.jwtService.GenerateAccessToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := s.jwtService.GenerateRefreshToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()), // actual JWT TTL
		User:         user,
	}, nil
}

// Login authenticates a user
func (s *AuthService) Login(ctx context.Context, req *LoginRequest) (*AuthResponse, error) {
	// Get user by email
	user, err := s.userRepo.GetByEmail(ctx, req.Email)
	if err != nil {
		if err == entities.ErrUserNotFound {
			// Use ErrInvalidCredentials (401) not ValidationError (400) — avoids user enumeration
			return nil, entities.ErrInvalidCredentials
		}
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	// Check if user is active
	if !user.IsActive {
		return nil, entities.NewValidationError("account", "Account is deactivated")
	}

	// Verify password
	if user.PasswordHash == nil {
		return nil, entities.ErrInvalidCredentials
	}

	valid, err := s.passwordSvc.VerifyPassword(req.Password, *user.PasswordHash)
	if err != nil {
		// Treat any password verification error as invalid credentials (401)
		return nil, entities.ErrInvalidCredentials
	}

	if !valid {
		// Increment failed attempts
		_ = s.userRepo.IncrementFailedAttempts(ctx, user.ID)
		return nil, entities.ErrInvalidCredentials
	}

	// Reset failed attempts on successful login
	if err := s.userRepo.ResetFailedAttempts(ctx, user.ID); err != nil {
		// Log error but don't fail the login
		log.Printf("warn: reset failed attempts user=%s err=%v", user.ID, err)
	}

	// Update last login
	if err := s.userRepo.UpdateLastLogin(ctx, user.ID); err != nil {
		// Log error but don't fail the login
		log.Printf("warn: update last login user=%s err=%v", user.ID, err)
	}

	// Generate tokens
	accessToken, err := s.jwtService.GenerateAccessToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	refreshToken, err := s.jwtService.GenerateRefreshToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()), // actual JWT TTL
		User:         user,
	}, nil
}

// RefreshToken refreshes an access token
func (s *AuthService) RefreshToken(ctx context.Context, refreshToken string) (*AuthResponse, error) {
	// Validate refresh token
	claims, err := s.jwtService.ValidateRefreshToken(refreshToken)
	if err != nil {
		return nil, fmt.Errorf("invalid refresh token: %w", err)
	}

	// Parse user ID
	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return nil, fmt.Errorf("invalid user ID in token: %w", err)
	}

	// Get user
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	// Check if user is still active
	if !user.IsActive {
		return nil, entities.NewValidationError("account", "Account is deactivated")
	}

	// Generate new tokens
	accessToken, err := s.jwtService.GenerateAccessToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}

	newRefreshToken, err := s.jwtService.GenerateRefreshToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: newRefreshToken,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()), // actual JWT TTL
		User:         user,
	}, nil
}

// SendOTP sends an OTP to the user
func (s *AuthService) SendOTP(ctx context.Context, email string) error {
	// Get user
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		if err == entities.ErrUserNotFound {
			return entities.NewValidationError("email", "User not found")
		}
		return fmt.Errorf("failed to get user: %w", err)
	}

	if s.emailService == nil {
		return entities.NewValidationError("email", "password reset delivery is temporarily unavailable")
	}

	// Generate OTP using cryptographically secure random source (ISSUE-003 fix)
	otp, err := s.otpService.GenerateNumericOTP(6)
	if err != nil {
		return fmt.Errorf("failed to generate OTP: %w", err)
	}

	// Create OTP token
	phone := "unknown"
	if user.Phone != nil && *user.Phone != "" {
		phone = *user.Phone
	}

	otpToken := &entities.OTPToken{
		ID:           uuid.New(),
		Phone:        phone,
		Email:        user.Email,
		Code:         otp,
		Purpose:      entities.OTPPurposePasswordReset,
		Status:       entities.OTPStatusPending,
		ExpiresAt:    time.Now().Add(15 * time.Minute), // 15 minutes
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
		AttemptCount: 0,
		MaxAttempts:  3,
	}

	// Save OTP token
	if err := s.otpRepo.Create(ctx, otpToken); err != nil {
		return fmt.Errorf("failed to save OTP token: %w", err)
	}

	if sendErr := s.emailService.SendVerificationCode(ctx, email, otp, "password reset"); sendErr != nil {
		otpToken.Status = entities.OTPStatusExpired
		_ = s.otpRepo.Update(ctx, otpToken)
		return fmt.Errorf("password reset delivery failed: %w", sendErr)
	}

	return nil
}

// VerifyOTP verifies an OTP.
// ISSUE-004 fix: already-used check now runs BEFORE marking as used (was inverted).
func (s *AuthService) VerifyOTP(ctx context.Context, email, otp string) error {
	// Get OTP token by code
	otpToken, err := s.otpRepo.GetByCode(ctx, otp)
	if err != nil {
		return entities.NewValidationError("otp", "Invalid or expired OTP")
	}

	// Validate OTP token (checks expiry + status)
	if !otpToken.IsValid() {
		return entities.NewValidationError("otp", "Invalid or expired OTP")
	}

	// Guard: check already-used BEFORE marking (was inverted — BUG FIX)
	if otpToken.UsedAt != nil {
		return entities.NewValidationError("otp", "OTP has already been used")
	}

	// Check purpose
	if otpToken.Purpose != entities.OTPPurposePasswordReset {
		return entities.NewValidationError("otp", "Invalid OTP purpose")
	}

	// Check email match
	if otpToken.Email != nil && *otpToken.Email != email {
		return entities.NewValidationError("otp", "OTP does not match the provided email")
	}

	// Mark OTP as used exactly once and persist
	otpToken.MarkAsUsed()
	if err := s.otpRepo.Update(ctx, otpToken); err != nil {
		return fmt.Errorf("failed to mark OTP as used: %w", err)
	}

	return nil
}

// ResetPassword resets a user's password
func (s *AuthService) ResetPassword(ctx context.Context, email, otp, newPassword string) error {
	// Verify OTP first
	if err := s.VerifyOTP(ctx, email, otp); err != nil {
		return err
	}

	// Get user
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("failed to get user: %w", err)
	}

	// Validate new password
	if err := s.passwordSvc.ValidatePasswordStrength(newPassword); err != nil {
		return fmt.Errorf("password validation failed: %w", err)
	}

	// Hash new password
	hashedPassword, err := s.passwordSvc.HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("failed to hash password: %w", err)
	}

	// Update password
	if err := s.userRepo.UpdatePassword(ctx, user.ID, hashedPassword); err != nil {
		return fmt.Errorf("failed to update password: %w", err)
	}

	return nil
}

// ── Phone (MSISDN) + OTP authentication ─────────────────────────────────────
// A generic mobile-number identity, decoupled from MoMo payment. Signing up and
// logging in are the same flow: request a code, verify it; the user is created
// on first successful verification.

var phoneDigitsRe = regexp.MustCompile(`\D`)

// NormalizePhone canonicalises a Nigerian/intl MSISDN to E.164-ish digits.
// "08031234567" -> "2348031234567"; "+234 803 123 4567" -> "234..."; leaves
// other international numbers as their digit string.
func NormalizePhone(raw string) string {
	digits := phoneDigitsRe.ReplaceAllString(strings.TrimSpace(raw), "")
	switch {
	case strings.HasPrefix(digits, "0") && len(digits) == 11:
		return "234" + digits[1:]
	case strings.HasPrefix(digits, "234"):
		return digits
	default:
		return digits
	}
}

// InitiatePhoneAuth generates and delivers a login OTP for a mobile number.
// Same entry point for new and returning users.
func (s *AuthService) InitiatePhoneAuth(ctx context.Context, rawPhone string) error {
	phone := NormalizePhone(rawPhone)
	if len(phone) < 10 {
		return entities.NewValidationError("phone", "a valid mobile number is required")
	}
	if s.smsSender == nil {
		return entities.NewValidationError("phone", "SMS verification is temporarily unavailable")
	}

	otpLength, otpExpiry, otpMaxAttempts, reqPer10min := s.otpParams(ctx)

	// Abuse guard: cap OTP requests per number within a 10-minute window (admin-configured).
	since := time.Now().Add(-10 * time.Minute)
	if recent, err := s.otpRepo.CountTokensByPhoneAndTimeRange(ctx, phone, since, time.Now()); err == nil && recent >= reqPer10min {
		return entities.NewValidationError("phone", "too many code requests, please wait a few minutes and try again")
	}

	code, err := s.otpService.GenerateNumericOTP(otpLength)
	if err != nil {
		return fmt.Errorf("failed to generate OTP: %w", err)
	}

	otpToken := &entities.OTPToken{
		ID:           uuid.New(),
		Phone:        phone,
		Code:         code,
		Purpose:      entities.OTPPurposeLogin,
		Status:       entities.OTPStatusPending,
		ExpiresAt:    time.Now().Add(otpExpiry),
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
		AttemptCount: 0,
		MaxAttempts:  otpMaxAttempts,
	}
	if err := s.otpRepo.Create(ctx, otpToken); err != nil {
		return fmt.Errorf("failed to save OTP token: %w", err)
	}

	message := fmt.Sprintf("Your uduXPass verification code is %s. It expires in %d minutes.", code, int(otpExpiry.Minutes()))
	if sendErr := s.smsSender.Send(ctx, phone, message); sendErr != nil {
		otpToken.Status = entities.OTPStatusExpired
		_ = s.otpRepo.Update(ctx, otpToken)
		return fmt.Errorf("SMS verification delivery failed: %w", sendErr)
	}

	return nil
}

// VerifyPhoneAuth verifies a phone OTP and returns an authenticated session.
// Creates the user on first successful verification (find-or-create by MSISDN).
func (s *AuthService) VerifyPhoneAuth(ctx context.Context, rawPhone, code string) (*AuthResponse, error) {
	phone := NormalizePhone(rawPhone)
	code = strings.TrimSpace(code)
	if phone == "" || code == "" {
		return nil, entities.NewValidationError("otp", "phone and code are required")
	}

	// Look up the latest active login OTP for THIS phone (scoped — not a global
	// code lookup) so codes cannot be brute-forced across accounts.
	otpToken, err := s.otpRepo.GetActiveByPhoneAndPurpose(ctx, phone, entities.OTPPurposeLogin)
	if err != nil || otpToken == nil {
		return nil, entities.NewValidationError("otp", "invalid or expired code")
	}
	if !otpToken.IsValid() || otpToken.UsedAt != nil {
		return nil, entities.NewValidationError("otp", "invalid or expired code")
	}

	// Enforce per-token attempt limit (constant-ish comparison).
	if otpToken.Code != code {
		otpToken.IncrementAttempt()
		if otpToken.AttemptCount >= otpToken.MaxAttempts {
			otpToken.Status = entities.OTPStatusExpired
		}
		_ = s.otpRepo.Update(ctx, otpToken)
		return nil, entities.NewValidationError("otp", "invalid or expired code")
	}

	// Success — consume the OTP.
	otpToken.MarkAsUsed()
	if err := s.otpRepo.Update(ctx, otpToken); err != nil {
		return nil, fmt.Errorf("failed to consume OTP: %w", err)
	}

	// Find-or-create the user by MSISDN.
	user, err := s.userRepo.GetByPhone(ctx, phone)
	if err != nil || user == nil {
		user = entities.NewPhoneUser(phone)
		if createErr := s.userRepo.Create(ctx, user); createErr != nil {
			return nil, fmt.Errorf("failed to create user: %w", createErr)
		}
	} else {
		if !user.IsActive {
			return nil, entities.NewValidationError("account", "Account is deactivated")
		}
		if !user.PhoneVerified {
			user.PhoneVerified = true
			_ = s.userRepo.Update(ctx, user)
		}
		_ = s.userRepo.UpdateLastLogin(ctx, user.ID)
	}

	accessToken, err := s.jwtService.GenerateAccessToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate access token: %w", err)
	}
	refreshToken, err := s.jwtService.GenerateRefreshToken(user.ID, "user")
	if err != nil {
		return nil, fmt.Errorf("failed to generate refresh token: %w", err)
	}

	return &AuthResponse{
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
		ExpiresIn:    int64(s.jwtService.AccessTokenTTL().Seconds()),
		User:         user,
	}, nil
}

// profileEmailRegex is a pragmatic email shape check for profile email changes.
var profileEmailRegex = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

// RequestEmailChange starts a verified email add/change: it validates the address,
// enforces uniqueness (no other account may own it), then issues a one-time code to
// the NEW email. The change does not take effect until ConfirmEmailChange succeeds —
// this is what prevents a session from silently rebinding the account to an attacker's
// address. Delivery failure expires the code and returns an error; codes are never logged.
func (s *AuthService) RequestEmailChange(ctx context.Context, userID uuid.UUID, rawEmail string) error {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if email == "" || !profileEmailRegex.MatchString(email) {
		return entities.NewValidationError("email", "enter a valid email address")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil || user == nil {
		return entities.NewValidationError("user", "user not found")
	}
	if user.Email != nil && strings.EqualFold(*user.Email, email) && user.EmailVerified {
		return entities.NewValidationError("email", "this is already your verified email")
	}
	if existing, lookupErr := s.userRepo.GetByEmail(ctx, email); lookupErr == nil && existing != nil && existing.ID != userID {
		return entities.NewValidationError("email", "that email is already in use")
	}

	length, expiry, maxAttempts, _ := s.otpParams(ctx)
	code, err := s.otpService.GenerateNumericOTP(length)
	if err != nil {
		return fmt.Errorf("failed to generate code: %w", err)
	}
	phoneIdent := "email-change"
	if user.Phone != nil && *user.Phone != "" {
		phoneIdent = *user.Phone
	}
	token := &entities.OTPToken{
		ID:           uuid.New(),
		Phone:        phoneIdent,
		Email:        &email,
		Code:         code,
		Purpose:      entities.OTPPurposeEmailVerification,
		Status:       entities.OTPStatusPending,
		ExpiresAt:    time.Now().Add(expiry),
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
		AttemptCount: 0,
		MaxAttempts:  maxAttempts,
	}
	if err := s.otpRepo.Create(ctx, token); err != nil {
		return fmt.Errorf("failed to save code: %w", err)
	}
	if s.emailService == nil {
		token.Status = entities.OTPStatusExpired
		_ = s.otpRepo.Update(ctx, token)
		return entities.NewValidationError("email", "email verification is temporarily unavailable")
	}
	if sendErr := s.emailService.SendVerificationCode(ctx, email, code, "email change"); sendErr != nil {
		token.Status = entities.OTPStatusExpired
		_ = s.otpRepo.Update(ctx, token)
		return fmt.Errorf("email verification delivery failed: %w", sendErr)
	}
	return nil
}

// ConfirmEmailChange validates the code sent to the new email and, on success, sets
// it as the account email (verified). The old email — if any — is alerted so a real
// owner can react to an attempted takeover.
func (s *AuthService) ConfirmEmailChange(ctx context.Context, userID uuid.UUID, rawEmail, code string) error {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	code = strings.TrimSpace(code)
	if email == "" || code == "" {
		return entities.NewValidationError("otp", "email and code are required")
	}
	token, err := s.otpRepo.GetActiveByEmailAndPurpose(ctx, email, entities.OTPPurposeEmailVerification)
	if err != nil || token == nil || !token.IsValid() || token.UsedAt != nil {
		return entities.NewValidationError("otp", "invalid or expired code")
	}
	if !token.CanAttempt() {
		return entities.NewValidationError("otp", "too many attempts, request a new code")
	}
	if token.Code != code {
		_ = s.otpRepo.IncrementAttempt(ctx, token.ID)
		return entities.NewValidationError("otp", "incorrect code")
	}
	if existing, lookupErr := s.userRepo.GetByEmail(ctx, email); lookupErr == nil && existing != nil && existing.ID != userID {
		return entities.NewValidationError("email", "that email is already in use")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil || user == nil {
		return entities.NewValidationError("user", "user not found")
	}
	var oldEmail string
	if user.Email != nil {
		oldEmail = *user.Email
	}
	user.Email = &email
	user.MarkEmailVerified()
	if err := s.userRepo.Update(ctx, user); err != nil {
		return fmt.Errorf("failed to update profile: %w", err)
	}
	_ = s.otpRepo.MarkUsed(ctx, token.ID)
	if s.emailService != nil && oldEmail != "" && !strings.EqualFold(oldEmail, email) {
		_ = s.emailService.SendSecurityAlert(ctx, oldEmail, "Your uduXPass email was changed",
			fmt.Sprintf("The email address on your uduXPass account was just changed to %s.", email))
	}
	return nil
}

// RequestPhoneChange starts a verified phone change: normalises + enforces uniqueness,
// then sends a one-time code to the NEW number. The change applies only after
// ConfirmPhoneChange — closing the previous hole where PUT /user/profile overwrote the
// login phone with no verification. Delivery failures expire the code and return an error.
func (s *AuthService) RequestPhoneChange(ctx context.Context, userID uuid.UUID, rawPhone string) error {
	phone := NormalizePhone(rawPhone)
	if phone == "" {
		return entities.NewValidationError("phone", "enter a valid phone number")
	}
	if s.smsSender == nil {
		return entities.NewValidationError("phone", "SMS verification is temporarily unavailable")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil || user == nil {
		return entities.NewValidationError("user", "user not found")
	}
	if user.Phone != nil && *user.Phone == phone && user.PhoneVerified {
		return entities.NewValidationError("phone", "this is already your verified phone")
	}
	if existing, lookupErr := s.userRepo.GetByPhone(ctx, phone); lookupErr == nil && existing != nil && existing.ID != userID {
		return entities.NewValidationError("phone", "that phone number is already in use")
	}

	length, expiry, maxAttempts, _ := s.otpParams(ctx)
	code, err := s.otpService.GenerateNumericOTP(length)
	if err != nil {
		return fmt.Errorf("failed to generate code: %w", err)
	}
	token := &entities.OTPToken{
		ID:           uuid.New(),
		Phone:        phone,
		Code:         code,
		Purpose:      entities.OTPPurposePhoneVerification,
		Status:       entities.OTPStatusPending,
		ExpiresAt:    time.Now().Add(expiry),
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
		AttemptCount: 0,
		MaxAttempts:  maxAttempts,
	}
	if err := s.otpRepo.Create(ctx, token); err != nil {
		return fmt.Errorf("failed to save code: %w", err)
	}
	message := fmt.Sprintf("Your uduXPass phone-change code is %s. It expires in %d minutes.", code, int(expiry.Minutes()))
	if sendErr := s.smsSender.Send(ctx, phone, message); sendErr != nil {
		token.Status = entities.OTPStatusExpired
		_ = s.otpRepo.Update(ctx, token)
		return fmt.Errorf("phone verification delivery failed: %w", sendErr)
	}
	return nil
}

// ConfirmPhoneChange validates the code sent to the new number and, on success, sets
// it as the account phone (verified). The old phone is unaffected; a security alert is
// sent to the account email if one exists.
func (s *AuthService) ConfirmPhoneChange(ctx context.Context, userID uuid.UUID, rawPhone, code string) error {
	phone := NormalizePhone(rawPhone)
	code = strings.TrimSpace(code)
	if phone == "" || code == "" {
		return entities.NewValidationError("otp", "phone and code are required")
	}
	token, err := s.otpRepo.GetActiveByPhoneAndPurpose(ctx, phone, entities.OTPPurposePhoneVerification)
	if err != nil || token == nil || !token.IsValid() || token.UsedAt != nil {
		return entities.NewValidationError("otp", "invalid or expired code")
	}
	if !token.CanAttempt() {
		return entities.NewValidationError("otp", "too many attempts, request a new code")
	}
	if token.Code != code {
		_ = s.otpRepo.IncrementAttempt(ctx, token.ID)
		return entities.NewValidationError("otp", "incorrect code")
	}
	if existing, lookupErr := s.userRepo.GetByPhone(ctx, phone); lookupErr == nil && existing != nil && existing.ID != userID {
		return entities.NewValidationError("phone", "that phone number is already in use")
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil || user == nil {
		return entities.NewValidationError("user", "user not found")
	}
	user.Phone = &phone
	user.MarkPhoneVerified()
	if err := s.userRepo.Update(ctx, user); err != nil {
		return fmt.Errorf("failed to update profile: %w", err)
	}
	_ = s.otpRepo.MarkUsed(ctx, token.ID)
	if s.emailService != nil && user.Email != nil && *user.Email != "" {
		_ = s.emailService.SendSecurityAlert(ctx, *user.Email, "Your uduXPass phone number was changed",
			fmt.Sprintf("The phone number on your uduXPass account was just changed to %s.", phone))
	}
	return nil
}
