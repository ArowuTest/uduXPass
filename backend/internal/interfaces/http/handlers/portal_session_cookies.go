package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	adminRefreshCookieName     = "admin_refresh_token"
	adminRefreshCookiePath     = "/v1/admin/auth"
	organizerRefreshCookieName = "organizer_refresh_token"
	organizerRefreshCookiePath = "/v1/organizer/auth"
	portalRefreshMaxAge        = 7 * 24 * time.Hour
)

// SetAdminRefreshTokenCookie stores the admin refresh credential outside the
// JavaScript runtime. The access token remains short-lived and memory-only.
func SetAdminRefreshTokenCookie(c *gin.Context, token string) {
	setPortalRefreshTokenCookie(c, adminRefreshCookieName, adminRefreshCookiePath, token)
}

// ReadAdminRefreshToken reads the HttpOnly cookie used by browser clients.
func ReadAdminRefreshToken(c *gin.Context) string {
	return readPortalRefreshToken(c, adminRefreshCookieName)
}

// ClearAdminRefreshTokenCookie terminates the browser's admin session.
func ClearAdminRefreshTokenCookie(c *gin.Context) {
	clearPortalRefreshTokenCookie(c, adminRefreshCookieName, adminRefreshCookiePath)
}

// SetOrganizerRefreshTokenCookie stores the organizer refresh credential
// outside the JavaScript runtime.
func SetOrganizerRefreshTokenCookie(c *gin.Context, token string) {
	setPortalRefreshTokenCookie(c, organizerRefreshCookieName, organizerRefreshCookiePath, token)
}

// ReadOrganizerRefreshToken reads the organizer browser refresh credential.
func ReadOrganizerRefreshToken(c *gin.Context) string {
	return readPortalRefreshToken(c, organizerRefreshCookieName)
}

// ClearOrganizerRefreshTokenCookie terminates the browser's organizer session.
func ClearOrganizerRefreshTokenCookie(c *gin.Context) {
	clearPortalRefreshTokenCookie(c, organizerRefreshCookieName, organizerRefreshCookiePath)
}

func setPortalRefreshTokenCookie(c *gin.Context, name, path, token string) {
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	sameSite := http.SameSiteStrictMode
	if isHTTPS && isCrossOriginRequest(c) {
		sameSite = http.SameSiteNoneMode
	}

	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     path,
		MaxAge:   int(portalRefreshMaxAge.Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: sameSite,
	})
	setCSRFCookie(c, csrfCookieNameForRefreshCookie(name))
}

func clearPortalRefreshTokenCookie(c *gin.Context, name, path string) {
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	sameSite := http.SameSiteStrictMode
	if isHTTPS && isCrossOriginRequest(c) {
		sameSite = http.SameSiteNoneMode
	}

	http.SetCookie(c.Writer, &http.Cookie{
		Name:     name,
		Value:    "",
		Path:     path,
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: sameSite,
	})
	clearCSRFCookie(c, csrfCookieNameForRefreshCookie(name))
}

func csrfCookieNameForRefreshCookie(name string) string {
	if name == adminRefreshCookieName {
		return adminCSRFCookieName
	}
	return organizerCSRFCookieName
}

func readPortalRefreshToken(c *gin.Context, name string) string {
	value, err := c.Cookie(name)
	if err != nil {
		return ""
	}
	return value
}

// Browser requests include Origin. For those clients the refresh token is
// omitted from JSON after the HttpOnly cookie is set. CLI/mobile integrations
// without an Origin header retain the body token for compatibility.
func ShouldSuppressPortalRefreshTokenBody(c *gin.Context) bool {
	return c.GetHeader("Origin") != ""
}
