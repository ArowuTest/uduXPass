package jwt

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestGeneratedTokensHaveUniqueIDs(t *testing.T) {
	t.Parallel()
	service := NewJWTServiceWithAudience("test-secret-long-enough-for-tests", time.Minute, time.Hour, "test", AudienceUser)
	userID := uuid.New()

	firstRefresh, err := service.GenerateRefreshToken(userID, "user")
	if err != nil {
		t.Fatal(err)
	}
	secondRefresh, err := service.GenerateRefreshToken(userID, "user")
	if err != nil {
		t.Fatal(err)
	}
	if firstRefresh == secondRefresh {
		t.Fatal("refresh tokens generated in the same second must still be unique")
	}

	claims, err := service.ValidateRefreshToken(firstRefresh)
	if err != nil {
		t.Fatal(err)
	}
	if claims.ID == "" {
		t.Fatal("refresh token must include a jti")
	}
}
