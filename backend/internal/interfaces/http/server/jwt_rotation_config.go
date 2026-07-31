package server

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/uduxpass/backend/pkg/jwt"
)

// principalJWTService builds one isolated signing domain. New tokens are signed
// with <PREFIX>_SECRET and <PREFIX>_KEY_ID. A JSON object in
// <PREFIX>_PREVIOUS_KEYS maps prior key IDs to secrets for a bounded rollover
// period, e.g. {"2026-06":"old-secret"}.
func principalJWTService(prefix, fallbackSecret, audience string) jwt.Service {
	secret := principalJWTSecret(prefix+"_SECRET", fallbackSecret)
	keyID := strings.TrimSpace(os.Getenv(prefix + "_KEY_ID"))
	if keyID == "" {
		keyID = "current"
	}
	previous, err := parsePreviousJWTKeys(os.Getenv(prefix + "_PREVIOUS_KEYS"))
	if err != nil {
		panic(fmt.Sprintf("invalid %s_PREVIOUS_KEYS: %v", prefix, err))
	}
	return jwt.NewJWTServiceWithAudienceAndRotation(
		secret, keyID, previous,
		envSecondsDuration("JWT_ACCESS_TTL", 15*time.Minute),
		envSecondsDuration("JWT_REFRESH_TTL", 7*24*time.Hour),
		"uduxpass", audience,
	)
}

func parsePreviousJWTKeys(raw string) (map[string]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return nil, err
	}
	for keyID, secret := range values {
		if strings.TrimSpace(keyID) == "" || strings.TrimSpace(secret) == "" {
			return nil, fmt.Errorf("key IDs and secrets must be non-empty")
		}
	}
	return values, nil
}
