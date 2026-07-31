package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestSetCSRFCookieExposesMatchingTokenForTrustedBrowserBridge(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.POST("/login", func(c *gin.Context) {
		setCSRFCookie(c, adminCSRFCookieName)
		c.Status(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodPost, "/login", nil)
	request.Header.Set("Origin", "https://app.example.com")
	request.Header.Set("X-Forwarded-Proto", "https")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}

	headerToken := response.Header().Get(csrfResponseHeader)
	if headerToken == "" {
		t.Fatal("expected X-CSRF-Token response header")
	}
	if response.Header().Get("Access-Control-Expose-Headers") != csrfResponseHeader {
		t.Fatalf("exposed headers=%q", response.Header().Get("Access-Control-Expose-Headers"))
	}

	var csrfCookie *http.Cookie
	for _, cookie := range response.Result().Cookies() {
		if cookie.Name == adminCSRFCookieName {
			csrfCookie = cookie
			break
		}
	}
	if csrfCookie == nil {
		t.Fatal("expected admin CSRF cookie")
	}
	if csrfCookie.Value != headerToken {
		t.Fatalf("cookie/header token mismatch cookie=%q header=%q", csrfCookie.Value, headerToken)
	}
	if csrfCookie.HttpOnly {
		t.Fatal("CSRF cookie must remain readable for double-submit clients")
	}
	if !csrfCookie.Secure || csrfCookie.SameSite != http.SameSiteNoneMode {
		t.Fatalf("cross-origin cookie flags secure=%v sameSite=%v", csrfCookie.Secure, csrfCookie.SameSite)
	}
	if !strings.Contains(response.Header().Get("Set-Cookie"), "SameSite=None") {
		t.Fatalf("Set-Cookie missing SameSite=None: %s", response.Header().Get("Set-Cookie"))
	}
}
