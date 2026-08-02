package middleware

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// BrowserCSRFCookieGuard applies origin validation and, for same-origin
// deployments, a double-submit token to endpoints that authenticate through
// a refresh-token cookie. Non-browser API clients that do not send the
// cookie remain compatible with JSON/header tokens.
//
// The double-submit check is skipped when the request is cross-origin (the
// refresh/CSRF cookies were set SameSite=None for exactly this case — see
// setPortalRefreshTokenCookie's isCrossOriginRequest check). This isn't a
// weaker fallback: it's a structural necessity, and the Origin-allowlist
// check above it remains the actual CSRF defense in that case. A cookie set
// by one origin (e.g. the Render-hosted API) is never readable via
// document.cookie by JavaScript running on a different origin (e.g. a
// Vercel-hosted frontend) — that's an absolute browser same-origin
// restriction, not a bug in this app's cookie flags. Requiring the frontend
// to echo a cookie it structurally cannot read made every refresh call
// 403 unconditionally in the deployed (frontend and API on different
// domains) topology — confirmed live 2026-08-02 (a Paystack-return session
// restore failing, traced to this). Cross-origin CSRF protection instead
// relies on the Origin header (SameSite=None cookies are still only
// attached by the browser to requests whose Origin the allowlist above
// already validated; a forged request from an unlisted origin never gets
// this far) plus the state-changing endpoints this guards already requiring
// the caller to know a valid session (the refresh token itself).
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
		if !isCrossOriginHost(origin, c.Request.Host) {
			cookieToken, err := c.Cookie(csrfCookie)
			headerToken := c.GetHeader("X-CSRF-Token")
			if err != nil || cookieToken == "" || headerToken == "" ||
				subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) != 1 {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "invalid CSRF token"})
				return
			}
		}
		c.Header("Vary", "Origin")
		c.Next()
	}
}

// isCrossOriginHost mirrors handlers.isCrossOriginRequest's host comparison
// (kept as a separate copy since that lives in a different package) — used
// here to decide whether the CSRF cookie set for this request would have
// been SameSite=None (cross-origin) and therefore structurally unreadable
// by the frontend's JavaScript.
func isCrossOriginHost(origin, requestHost string) bool {
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return !strings.EqualFold(parsed.Host, requestHost)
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
