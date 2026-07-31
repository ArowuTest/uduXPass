package jwt

import (
	"testing"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestKeyRotationAcceptsPreviousKeyAndIssuesCurrentKid(t *testing.T) {
	userID := uuid.New()
	old := NewJWTServiceWithAudienceAndRotation(
		"old-secret-at-least-thirty-two-characters", "2026-06", nil,
		15*time.Minute, time.Hour, "uduxpass", AudienceAdmin,
	)
	oldToken, err := old.GenerateAccessToken(userID, "admin")
	if err != nil {
		t.Fatal(err)
	}

	rotated := NewJWTServiceWithAudienceAndRotation(
		"new-secret-at-least-thirty-two-characters", "2026-07",
		map[string]string{"2026-06": "old-secret-at-least-thirty-two-characters"},
		15*time.Minute, time.Hour, "uduxpass", AudienceAdmin,
	)
	claims, err := rotated.ValidateAccessToken(oldToken)
	if err != nil || claims.UserID != userID.String() {
		t.Fatalf("previous-key token validation failed: claims=%v err=%v", claims, err)
	}

	newToken, err := rotated.GenerateAccessToken(userID, "admin")
	if err != nil {
		t.Fatal(err)
	}
	parsed, _, err := jwtlib.NewParser().ParseUnverified(newToken, &Claims{})
	if err != nil {
		t.Fatal(err)
	}
	if got := parsed.Header["kid"]; got != "2026-07" {
		t.Fatalf("kid=%v, want 2026-07", got)
	}
}

func TestKeyRotationRejectsUnknownKid(t *testing.T) {
	service := NewJWTServiceWithAudienceAndRotation(
		"current-secret-at-least-thirty-two-chars", "current", nil,
		15*time.Minute, time.Hour, "uduxpass", AudienceUser,
	)
	claims := &Claims{
		UserID: uuid.NewString(), Role: "user", Type: "access",
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  jwtlib.NewNumericDate(time.Now()),
			Audience:  jwtlib.ClaimStrings{AudienceUser},
		},
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS256, claims)
	token.Header["kid"] = "unknown"
	raw, err := token.SignedString([]byte("current-secret-at-least-thirty-two-chars"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ValidateAccessToken(raw); err == nil {
		t.Fatal("unknown kid unexpectedly accepted")
	}
}

func TestJWTRejectsOtherHMACAlgorithms(t *testing.T) {
	service := NewJWTServiceWithAudience(
		"current-secret-at-least-thirty-two-chars", 15*time.Minute, time.Hour, "uduxpass", AudienceUser,
	)
	claims := &Claims{
		UserID: uuid.NewString(), Role: "user", Type: "access",
		RegisteredClaims: jwtlib.RegisteredClaims{
			ExpiresAt: jwtlib.NewNumericDate(time.Now().Add(time.Hour)),
			IssuedAt:  jwtlib.NewNumericDate(time.Now()),
			Audience:  jwtlib.ClaimStrings{AudienceUser},
		},
	}
	token := jwtlib.NewWithClaims(jwtlib.SigningMethodHS512, claims)
	token.Header["kid"] = "current"
	raw, err := token.SignedString([]byte("current-secret-at-least-thirty-two-chars"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.ValidateAccessToken(raw); err == nil {
		t.Fatal("HS512 token unexpectedly accepted")
	}
}
