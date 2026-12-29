package jwt

import (
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	AudienceUser      = "uduxpass:user"
	AudienceAdmin     = "uduxpass:admin"
	AudienceScanner   = "uduxpass:scanner"
	AudienceOrganizer = "uduxpass:organizer"
)

// Service interface defines JWT operations.
type Service interface {
	GenerateAccessToken(userID uuid.UUID, role string) (string, error)
	GenerateRefreshToken(userID uuid.UUID, role string) (string, error)
	ValidateAccessToken(tokenString string) (*Claims, error)
	ValidateRefreshToken(tokenString string) (*Claims, error)
	RefreshAccessToken(refreshToken string) (string, error)
	GetUserIDFromToken(tokenString string) (uuid.UUID, error)
	GetRoleFromToken(tokenString string) (string, error)
	AccessTokenTTL() time.Duration
}

// JWTService signs new tokens with the current key and can verify a bounded set
// of previous keys during a controlled rotation window. Tokens carry a key ID;
// raw secrets never appear in claims or logs.
type JWTService struct {
	secretKey        []byte
	keyID            string
	verificationKeys map[string][]byte
	accessTokenTTL   time.Duration
	refreshTokenTTL  time.Duration
	issuer           string
	audience         string
}

// Claims represents JWT claims with all required fields.
type Claims struct {
	UserID       string `json:"user_id"`
	Role         string `json:"role"`
	Type         string `json:"type"`
	Identifier   string `json:"identifier"`
	AdminEpoch   int64  `json:"admin_epoch,omitempty"`
	ScannerEpoch int64  `json:"scanner_epoch,omitempty"`
	jwt.RegisteredClaims
}

func NewJWTService(secretKey string, accessTTL, refreshTTL time.Duration, issuer string) Service {
	return NewJWTServiceWithAudienceAndRotation(secretKey, "current", nil, accessTTL, refreshTTL, issuer, AudienceUser)
}

func NewJWTServiceWithAudience(secretKey string, accessTTL, refreshTTL time.Duration, issuer, audience string) Service {
	return NewJWTServiceWithAudienceAndRotation(secretKey, "current", nil, accessTTL, refreshTTL, issuer, audience)
}

// NewJWTServiceWithAudienceAndRotation creates a service that signs with the
// current key and verifies tokens signed by current or explicitly configured
// previous keys. keyID must not collide with a previous key ID.
func NewJWTServiceWithAudienceAndRotation(
	secretKey, keyID string,
	previousKeys map[string]string,
	accessTTL, refreshTTL time.Duration,
	issuer, audience string,
) Service {
	if keyID == "" {
		keyID = "current"
	}
	verificationKeys := make(map[string][]byte, len(previousKeys)+1)
	verificationKeys[keyID] = []byte(secretKey)
	for previousID, previousSecret := range previousKeys {
		if previousID == "" || previousID == keyID || previousSecret == "" {
			continue
		}
		verificationKeys[previousID] = []byte(previousSecret)
	}
	return &JWTService{
		secretKey:        []byte(secretKey),
		keyID:            keyID,
		verificationKeys: verificationKeys,
		accessTokenTTL:   accessTTL,
		refreshTokenTTL:  refreshTTL,
		issuer:           issuer,
		audience:         audience,
	}
}

func (j *JWTService) GenerateAccessToken(userID uuid.UUID, role string) (string, error) {
	return j.generateToken(userID, role, "access", j.accessTokenTTL, 0)
}

func (j *JWTService) GenerateRefreshToken(userID uuid.UUID, role string) (string, error) {
	return j.generateToken(userID, role, "refresh", j.refreshTokenTTL, 0)
}

// GenerateAdminTokenPair binds both tokens to the same database authority.
func (j *JWTService) GenerateAdminTokenPair(id uuid.UUID, role string, epoch int64) (string, string, error) {
	if j.audience != AudienceAdmin || epoch < 1 || id == uuid.Nil {
		return "", "", errors.New("invalid admin token authority")
	}
	return j.generatePair(id, role, epoch)
}

// GenerateScannerTokenPair binds both tokens to the persisted scanner security epoch.
func (j *JWTService) GenerateScannerTokenPair(id uuid.UUID, role string, epoch int64) (string, string, error) {
	if j.audience != AudienceScanner || epoch < 1 || id == uuid.Nil {
		return "", "", errors.New("invalid scanner token authority")
	}
	return j.generatePair(id, role, epoch)
}

func (j *JWTService) generatePair(id uuid.UUID, role string, epoch int64) (string, string, error) {
	a, err := j.generateToken(id, role, "access", j.accessTokenTTL, epoch)
	if err != nil {
		return "", "", err
	}
	r, err := j.generateToken(id, role, "refresh", j.refreshTokenTTL, epoch)
	return a, r, err
}

func (j *JWTService) generateToken(userID uuid.UUID, role, tokenType string, ttl time.Duration, epoch int64) (string, error) {
	now := time.Now()
	claims := &Claims{
		UserID: userID.String(), Role: role, Type: tokenType, Identifier: userID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			ID: uuid.NewString(), ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
			IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now),
			Issuer: j.issuer, Subject: userID.String(), Audience: jwt.ClaimStrings{j.audience},
		},
	}
	switch j.audience {
	case AudienceScanner:
		claims.ScannerEpoch = epoch
	case AudienceAdmin:
		claims.AdminEpoch = epoch
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	token.Header["kid"] = j.keyID
	return token.SignedString(j.secretKey)
}

func (j *JWTService) ValidateAccessToken(tokenString string) (*Claims, error) {
	return j.validateToken(tokenString, "access")
}

func (j *JWTService) ValidateRefreshToken(tokenString string) (*Claims, error) {
	return j.validateToken(tokenString, "refresh")
}

func (j *JWTService) validateToken(tokenString, expectedType string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		// Accept exactly HS256. Merely checking the HMAC family would also accept
		// HS384/HS512 and weakens the configured algorithm contract.
		if token.Method != jwt.SigningMethodHS256 {
			return nil, errors.New("unexpected signing method")
		}
		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			// Backward-compatible transition for tokens issued before kid support:
			// only the current key may validate a token with no key identifier.
			return j.secretKey, nil
		}
		key, ok := j.verificationKeys[kid]
		if !ok {
			return nil, fmt.Errorf("unknown token key id")
		}
		return key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))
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

func (j *JWTService) RefreshAccessToken(refreshToken string) (string, error) {
	claims, err := j.ValidateRefreshToken(refreshToken)
	if err != nil {
		return "", err
	}
	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return "", err
	}
	if j.audience == AudienceScanner || j.audience == AudienceAdmin {
		return "", errors.New("staff refresh requires current database authority")
	}
	return j.GenerateAccessToken(userID, claims.Role)
}

func (j *JWTService) GetUserIDFromToken(tokenString string) (uuid.UUID, error) {
	claims, err := j.ValidateAccessToken(tokenString)
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(claims.UserID)
}

func (j *JWTService) GetRoleFromToken(tokenString string) (string, error) {
	claims, err := j.ValidateAccessToken(tokenString)
	if err != nil {
		return "", err
	}
	return claims.Role, nil
}

func (j *JWTService) AccessTokenTTL() time.Duration { return j.accessTokenTTL }
