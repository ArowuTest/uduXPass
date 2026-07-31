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
	csrfResponseHeader      = "X-CSRF-Token"
)

// setCSRFCookie issues the API-origin half of the double-submit CSRF token and
// exposes the same non-secret token in a response header. Browser applications
// hosted on a different trusted origin cannot read an API-origin cookie through
// document.cookie, so they mirror this header value into a first-party cookie and
// send it back through X-CSRF-Token on refresh/logout requests. The HttpOnly
// refresh credential remains inaccessible to JavaScript.
func setCSRFCookie(c *gin.Context, name string) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic("unable to generate CSRF token")
	}
	token := base64.RawURLEncoding.EncodeToString(buffer)
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	sameSite := http.SameSiteStrictMode
	if isHTTPS && isCrossOriginRequest(c) {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: token, Path: "/",
		MaxAge: int((7 * 24 * time.Hour).Seconds()), HttpOnly: false,
		Secure: isHTTPS, SameSite: sameSite,
	})
	c.Header(csrfResponseHeader, token)
	c.Header("Access-Control-Expose-Headers", csrfResponseHeader)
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
