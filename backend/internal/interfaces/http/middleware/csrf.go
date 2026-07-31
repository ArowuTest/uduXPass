package middleware

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// BrowserCSRFCookieGuard applies origin validation and a double-submit token to
// endpoints that authenticate through a refresh-token cookie. Non-browser API
// clients that do not send the cookie remain compatible with JSON/header tokens.
func BrowserCSRFCookieGuard(allowedOrigins, environment, refreshCookie, csrfCookie string) gin.HandlerFunc {
	allowed := parseAllowedOrigins(allowedOrigins, environment)
	return func(c *gin.Context) {
		_, cookieErr := c.Cookie(refreshCookie)
		hasRefreshCookie := cookieErr == nil
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if !hasRefreshCookie && origin == "" {
			c.Next()
			return
		}
		if origin == "" || !allowed[origin] {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "untrusted browser origin"})
			return
		}
		cookieToken, err := c.Cookie(csrfCookie)
		headerToken := c.GetHeader("X-CSRF-Token")
		if err != nil || cookieToken == "" || headerToken == "" ||
			subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "invalid CSRF token"})
			return
		}
		c.Header("Vary", "Origin")
		c.Next()
	}
}

func parseAllowedOrigins(configured, environment string) map[string]bool {
	out := map[string]bool{}
	for _, raw := range strings.Split(configured, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "*" {
			continue
		}
		if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			out[parsed.Scheme+"://"+parsed.Host] = true
		}
	}
	if len(out) == 0 && (environment == "development" || environment == "test" || environment == "sandbox") {
		for _, origin := range []string{"http://localhost:3000", "http://127.0.0.1:3000", "http://localhost:5173"} {
			out[origin] = true
		}
	}
	return out
}
