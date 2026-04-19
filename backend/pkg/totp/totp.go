package totp

import (
	"crypto/rand"
	"encoding/base32"
	"fmt"
	"math"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

const (
	// TOTPIssuer is the name shown in authenticator apps.
	// Override by setting TOTP_ISSUER env var.
	DefaultIssuer = "uduXPass"

	// TOTPDigits is the number of digits in the OTP code.
	TOTPDigits = 6

	// TOTPPeriod is the time step in seconds (standard is 30).
	TOTPPeriod = 30

	// TOTPSkew allows N periods of clock drift (1 = ±30s tolerance).
	TOTPSkew = 1
)

// Service provides TOTP operations for admin 2FA.
type Service struct {
	issuer string
}

// EnrollmentResult contains everything needed to set up 2FA on the client side.
type EnrollmentResult struct {
	Secret     string `json:"secret"`       // base32-encoded secret (store encrypted in DB)
	QRCodeURL  string `json:"qr_code_url"`  // otpauth:// URL for QR code generation
	ManualKey  string `json:"manual_key"`   // formatted secret for manual entry
}

// New creates a new TOTP service with the given issuer name.
func New(issuer string) *Service {
	if issuer == "" {
		issuer = DefaultIssuer
	}
	return &Service{issuer: issuer}
}

// GenerateSecret generates a new TOTP secret and enrollment data for an admin.
// Call this when an admin enables 2FA for the first time.
// Store result.Secret (encrypted) in admin_users.two_factor_secret.
func (s *Service) GenerateSecret(adminEmail string) (*EnrollmentResult, error) {
	key, err := totp.Generate(totp.GenerateOpts{
		Issuer:      s.issuer,
		AccountName: adminEmail,
		Period:      TOTPPeriod,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1,
		SecretSize:  20,
		Rand:        rand.Reader,
	})
	if err != nil {
		return nil, fmt.Errorf("totp: failed to generate secret: %w", err)
	}

	secret := key.Secret() // base32-encoded

	// Format the manual key in groups of 4 for readability: XXXX XXXX XXXX ...
	manual := formatManualKey(secret)

	return &EnrollmentResult{
		Secret:    secret,
		QRCodeURL: key.URL(),
		ManualKey: manual,
	}, nil
}

// Verify validates a TOTP code against the stored secret.
// Returns true if the code is valid within the allowed clock skew window.
func (s *Service) Verify(secret, code string) bool {
	if secret == "" || code == "" {
		return false
	}

	valid, err := totp.ValidateCustom(code, secret, time.Now().UTC(), totp.ValidateOpts{
		Period:    TOTPPeriod,
		Skew:      TOTPSkew,
		Digits:    otp.DigitsSix,
		Algorithm: otp.AlgorithmSHA1,
	})
	if err != nil {
		return false
	}

	return valid
}

// GenerateCode generates a current TOTP code for a secret.
// Used only in tests — never expose this in production API responses.
func (s *Service) GenerateCode(secret string) (string, error) {
	code, err := totp.GenerateCode(secret, time.Now().UTC())
	if err != nil {
		return "", fmt.Errorf("totp: failed to generate code: %w", err)
	}
	return code, nil
}

// ValidateSecretFormat validates that a TOTP secret is a valid base32 string.
func ValidateSecretFormat(secret string) error {
	if secret == "" {
		return fmt.Errorf("totp secret cannot be empty")
	}
	_, err := base32.StdEncoding.DecodeString(secret)
	if err != nil {
		return fmt.Errorf("totp secret is not valid base32: %w", err)
	}
	return nil
}

// formatManualKey formats a base32 secret into groups of 4 for user readability.
// e.g. "JBSWY3DPEHPK3PXP" → "JBSW Y3DP EHPK 3PXP"
func formatManualKey(secret string) string {
	grouped := ""
	for i, ch := range secret {
		if i > 0 && i%4 == 0 {
			grouped += " "
		}
		grouped += string(ch)
	}
	return grouped
}

// BackupCodeCount is the number of backup codes generated per admin.
const BackupCodeCount = 8

// GenerateBackupCodes generates one-time-use backup codes.
// Store hashed versions in the database.
func GenerateBackupCodes() ([]string, error) {
	codes := make([]string, BackupCodeCount)
	for i := range codes {
		b := make([]byte, 4)
		if _, err := rand.Read(b); err != nil {
			return nil, fmt.Errorf("totp: failed to generate backup code: %w", err)
		}
		// Format as XXXX-XXXX (8 hex chars)
		n := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
		code := fmt.Sprintf("%04d-%04d", n/uint32(math.Pow10(4))%uint32(math.Pow10(4)), n%uint32(math.Pow10(4)))
		codes[i] = code
	}
	return codes, nil
}
