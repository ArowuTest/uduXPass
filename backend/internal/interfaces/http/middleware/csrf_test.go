package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestBrowserCSRFCookieGuard(t *testing.T) {
	gin.SetMode(gin.TestMode)
	guard := BrowserCSRFCookieGuard("https://app.example.com", "production", "refresh_token", "csrf_token")
	tests := []struct {
		name, origin, requestHost, csrfHeader string
		cookies                               []*http.Cookie
		wantStatus                            int
	}{
		// requestHost == origin's host: same-origin deployment, double-submit
		// CSRF token is required and enforced.
		{name: "trusted double submit", origin: "https://app.example.com", requestHost: "app.example.com", csrfHeader: "token", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}, {Name: "csrf_token", Value: "token"}}, wantStatus: http.StatusNoContent},
		{name: "same-origin missing csrf header", origin: "https://app.example.com", requestHost: "app.example.com", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}, {Name: "csrf_token", Value: "token"}}, wantStatus: http.StatusForbidden},
		{name: "hostile origin", origin: "https://evil.example", requestHost: "app.example.com", csrfHeader: "token", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}, {Name: "csrf_token", Value: "token"}}, wantStatus: http.StatusForbidden},
		// requestHost != origin's host: cross-origin deployment (e.g. Vercel
		// frontend + Render API) — the frontend structurally cannot read a
		// cookie set by a different origin, so no CSRF cookie/header is sent.
		// The Origin-allowlist check (already passed above) is the CSRF
		// defense here; the request must succeed without one.
		{name: "cross-origin allowed without csrf cookie", origin: "https://app.example.com", requestHost: "api.example.com", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}}, wantStatus: http.StatusNoContent},
		{name: "non browser body token", requestHost: "app.example.com", wantStatus: http.StatusNoContent},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/refresh", guard, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			request := httptest.NewRequest(http.MethodPost, "/refresh", nil)
			if test.origin != "" {
				request.Header.Set("Origin", test.origin)
			}
			if test.csrfHeader != "" {
				request.Header.Set("X-CSRF-Token", test.csrfHeader)
			}
			if test.requestHost != "" {
				request.Host = test.requestHost
			}
			for _, cookie := range test.cookies {
				request.AddCookie(cookie)
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != test.wantStatus {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
