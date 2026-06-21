package jwt

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestAudienceSeparation guards the contract that each principal's tokens are
// only accepted by the validator configured for that principal's audience.
// A prior change issued admin/scanner tokens with distinct audiences but kept
// validating them with the user-audience service, which 401'd every admin and
// scanner request. This test fails if that regression is reintroduced.
func TestAudienceSeparation(t *testing.T) {
	secret := "shared-secret"
	ttlA, ttlR := 15*time.Minute, time.Hour
	userSvc := NewJWTServiceWithAudience(secret, ttlA, ttlR, "uduxpass", AudienceUser)
	adminSvc := NewJWTServiceWithAudience(secret, ttlA, ttlR, "uduxpass", AudienceAdmin)
	scannerSvc := NewJWTServiceWithAudience(secret, ttlA, ttlR, "uduxpass", AudienceScanner)

	uid := uuid.New()
	userTok, _ := userSvc.GenerateAccessToken(uid, "user")
	adminTok, _ := adminSvc.GenerateAccessToken(uid, "super_admin")
	scannerTok, _ := scannerSvc.GenerateAccessToken(uid, "scanner_operator")

	// Each validator must accept its own audience.
	if _, err := userSvc.ValidateAccessToken(userTok); err != nil {
		t.Fatalf("user svc rejected user token: %v", err)
	}
	if _, err := adminSvc.ValidateAccessToken(adminTok); err != nil {
		t.Fatalf("admin svc rejected admin token: %v", err)
	}
	if _, err := scannerSvc.ValidateAccessToken(scannerTok); err != nil {
		t.Fatalf("scanner svc rejected scanner token: %v", err)
	}

	// Cross-audience tokens must be rejected.
	if _, err := userSvc.ValidateAccessToken(adminTok); err == nil {
		t.Fatal("user svc accepted an admin token (audience not enforced)")
	}
	if _, err := userSvc.ValidateAccessToken(scannerTok); err == nil {
		t.Fatal("user svc accepted a scanner token (audience not enforced)")
	}
	if _, err := adminSvc.ValidateAccessToken(userTok); err == nil {
		t.Fatal("admin svc accepted a user token (audience not enforced)")
	}
}
