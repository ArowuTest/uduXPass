package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/uduxpass/backend/internal/domain/entities"
)

// googleTokenInfo is the subset of Google's tokeninfo response we care about.
// Google validates the token's signature and expiry server-side, so a 200 means
// the token is authentic and unexpired; we still verify aud/iss/email ourselves.
type googleTokenInfo struct {
	Aud           string `json:"aud"`
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified string `json:"email_verified"` // tokeninfo returns "true"/"false" as strings
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Name          string `json:"name"`
	Iss           string `json:"iss"`
}

// GoogleEnabled reports whether Google Sign-In is configured (client id present).
func (s *AuthService) GoogleEnabled() bool { return s.googleClientID != "" }

// LoginWithGoogle verifies a Google ID token (the credential returned by Google
// Identity Services on the client), then finds-or-creates the matching user by the
// Google-verified email and issues our normal access + refresh tokens.
func (s *AuthService) LoginWithGoogle(ctx context.Context, idToken string) (*AuthResponse, error) {
	idToken = strings.TrimSpace(idToken)
	if idToken == "" {
		return nil, entities.NewValidationError("credential", "missing Google credential")
	}
	if s.googleClientID == "" {
		return nil, entities.NewValidationError("credential", "Google sign-in is not configured")
	}

	info, err := verifyGoogleIDToken(ctx, idToken)
	if err != nil {
		return nil, entities.NewValidationError("credential", "invalid Google credential")
	}
	// The token must be minted for OUR client and by Google, with a verified email.
	if info.Aud != s.googleClientID {
		return nil, entities.NewValidationError("credential", "Google token audience mismatch")
	}
	if info.Iss != "accounts.google.com" && info.Iss != "https://accounts.google.com" {
		return nil, entities.NewValidationError("credential", "invalid Google token issuer")
	}
	if info.EmailVerified != "true" || info.Email == "" {
		return nil, entities.NewValidationError("credential", "Google account email is not verified")
	}
	email := strings.ToLower(strings.TrimSpace(info.Email))

	// Find-or-create by email. An existing account (any provider) with this verified
	// email is reused — Google just becomes another way to sign into it.
	user, err := s.userRepo.GetByEmail(ctx, email)
	if err != nil || user == nil {
		user = entities.NewGoogleUser(email, info.GivenName, info.FamilyName)
		if createErr := s.userRepo.Create(ctx, user); createErr != nil {
			return nil, fmt.Errorf("failed to create user: %w", createErr)
		}
	} else {
		if !user.IsActive {
			return nil, entities.NewValidationError("account", "Account is deactivated")
		}
		if !user.EmailVerified {
			user.EmailVerified = true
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

// verifyGoogleIDToken validates the ID token against Google's tokeninfo endpoint.
// This avoids bundling a JWKS/verification dependency; Google performs the signature
// and expiry checks, and a non-200 means the token is invalid or expired.
func verifyGoogleIDToken(ctx context.Context, idToken string) (*googleTokenInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	endpoint := "https://oauth2.googleapis.com/tokeninfo?id_token=" + url.QueryEscape(idToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google tokeninfo returned status %d", resp.StatusCode)
	}

	var info googleTokenInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("decode tokeninfo: %w", err)
	}
	return &info, nil
}
