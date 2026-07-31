package handlers

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	userCSRFCookieName      = "user_csrf_token"
	adminCSRFCookieName     = "admin_csrf_token"
	organizerCSRFCookieName = "organizer_csrf_token"
)

func setCSRFCookie(c *gin.Context, name string) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic("unable to generate CSRF token")
	}
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	sameSite := http.SameSiteStrictMode
	if isHTTPS && isCrossOriginRequest(c) {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: base64.RawURLEncoding.EncodeToString(buffer), Path: "/",
		MaxAge: int((7 * 24 * time.Hour).Seconds()), HttpOnly: false,
		Secure: isHTTPS, SameSite: sameSite,
	})
}

func clearCSRFCookie(c *gin.Context, name string) {
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(1, 0),
		HttpOnly: false, Secure: isHTTPS, SameSite: http.SameSiteStrictMode,
	})
}

func UserCSRFCookieName() string      { return userCSRFCookieName }
func AdminCSRFCookieName() string     { return adminCSRFCookieName }
func OrganizerCSRFCookieName() string { return organizerCSRFCookieName }

func ClearUserCSRFCookie(c *gin.Context) { clearCSRFCookie(c, userCSRFCookieName) }
