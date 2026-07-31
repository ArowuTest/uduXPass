package jwt

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Audience constants — each token type carries a distinct audience claim so that
// a user token cannot be replayed as an admin token even if the same secret is used.
// Fix #6: JWT audience separation.
const (
	AudienceUser      = "uduxpass:user"
	AudienceAdmin     = "uduxpass:admin"
	AudienceScanner   = "uduxpass:scanner"
	AudienceOrganizer = "uduxpass:organizer"
)

// Service interface defines JWT operations
type Service interface {
	GenerateAccessToken(userID uuid.UUID, role string) (string, error)
	GenerateRefreshToken(userID uuid.UUID, role string) (string, error)
	ValidateAccessToken(tokenString string) (*Claims, error)
	ValidateRefreshToken(tokenString string) (*Claims, error)
	RefreshAccessToken(refreshToken string) (string, error)
	GetUserIDFromToken(tokenString string) (uuid.UUID, error)
	GetRoleFromToken(tokenString string) (string, error)
	// AccessTokenTTL returns the configured access token lifetime.
	// Used by auth services to populate the expires_in response field accurately.
	AccessTokenTTL() time.Duration
}

// JWTService implements the Service interface
type JWTService struct {
	secretKey       []byte
	accessTokenTTL  time.Duration
	refreshTokenTTL time.Duration
	issuer          string
	audience        string // expected audience claim for this service instance
}

// Claims represents JWT claims with all required fields
type Claims struct {
	UserID     string `json:"user_id"` // Changed to string to match middleware expectations
	Role       string `json:"role"`
	Type       string `json:"type"`       // "access" or "refresh"
	Identifier string `json:"identifier"` // Added missing field
	jwt.RegisteredClaims
}

// NewJWTService creates a new JWT service
func NewJWTService(secretKey string, accessTTL, refreshTTL time.Duration, issuer string) Service {
	return &JWTService{
		secretKey:       []byte(secretKey),
		accessTokenTTL:  accessTTL,
		refreshTokenTTL: refreshTTL,
		issuer:          issuer,
		audience:        AudienceUser, // default; override via NewJWTServiceWithAudience
	}
}

// NewJWTServiceWithAudience creates a JWT service with an explicit audience claim.
// Use this to create distinct services for admin and scanner tokens so that
// tokens issued for one principal cannot be accepted by another validator.
func NewJWTServiceWithAudience(secretKey string, accessTTL, refreshTTL time.Duration, issuer, audience string) Service {
	return &JWTService{
		secretKey:       []byte(secretKey),
		accessTokenTTL:  accessTTL,
		refreshTokenTTL: refreshTTL,
		issuer:          issuer,
		audience:        audience,
	}
}

// GenerateAccessToken generates a new access token
func (j *JWTService) GenerateAccessToken(userID uuid.UUID, role string) (string, error) {
	claims := &Claims{
		UserID:     userID.String(),
		Role:       role,
		Type:       "access",
		Identifier: userID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        uuid.NewString(),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(j.accessTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    j.issuer,
			Subject:   userID.String(),
			Audience:  jwt.ClaimStrings{j.audience},
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.secretKey)
}

// GenerateRefreshToken generates a new refresh token
func (j *JWTService) GenerateRefreshToken(userID uuid.UUID, role string) (string, error) {
	claims := &Claims{
		UserID:     userID.String(),
		Role:       role,
		Type:       "refresh",
		Identifier: userID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        uuid.NewString(),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(j.refreshTokenTTL)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    j.issuer,
			Subject:   userID.String(),
			Audience:  jwt.ClaimStrings{j.audience},
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(j.secretKey)
}

// ValidateAccessToken validates an access token
func (j *JWTService) ValidateAccessToken(tokenString string) (*Claims, error) {
	return j.validateToken(tokenString, "access")
}

// ValidateRefreshToken validates a refresh token
func (j *JWTService) ValidateRefreshToken(tokenString string) (*Claims, error) {
	return j.validateToken(tokenString, "refresh")
}

// validateToken validates a token and checks its type and audience
func (j *JWTService) validateToken(tokenString, expectedType string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return j.secretKey, nil
	})

	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}

	if claims.Type != expectedType {
		return nil, errors.New("invalid token type")
	}

	// Enforce audience separation — reject tokens issued for a different principal.
	// Every token this service issues always sets Audience (see GenerateAccessToken/
	// GenerateRefreshToken below), so a token with no audience claim at all is never
	// legitimate — it must be rejected, not waved through.
	if j.audience != "" {
		hasAudience := false
		for _, aud := range claims.Audience {
			if aud == j.audience {
				hasAudience = true
				break
			}
		}
		if !hasAudience {
			return nil, errors.New("token audience mismatch")
		}
	}

	return claims, nil
}

// RefreshAccessToken generates a new access token from a refresh token
func (j *JWTService) RefreshAccessToken(refreshToken string) (string, error) {
	claims, err := j.ValidateRefreshToken(refreshToken)
	if err != nil {
		return "", err
	}

	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return "", err
	}

	return j.GenerateAccessToken(userID, claims.Role)
}

// GetUserIDFromToken extracts user ID from token
func (j *JWTService) GetUserIDFromToken(tokenString string) (uuid.UUID, error) {
	claims, err := j.ValidateAccessToken(tokenString)
	if err != nil {
		return uuid.Nil, err
	}

	return uuid.Parse(claims.UserID)
}

// GetRoleFromToken extracts role from token
func (j *JWTService) GetRoleFromToken(tokenString string) (string, error) {
	claims, err := j.ValidateAccessToken(tokenString)
	if err != nil {
		return "", err
	}

	return claims.Role, nil
}

// AccessTokenTTL returns the configured access token lifetime (Fix: expires_in accuracy).
func (j *JWTService) AccessTokenTTL() time.Duration {
	return j.accessTokenTTL
}
