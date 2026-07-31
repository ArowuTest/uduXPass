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
		name, origin, csrfHeader string
		cookies                  []*http.Cookie
		wantStatus               int
	}{
		{name: "trusted double submit", origin: "https://app.example.com", csrfHeader: "token", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}, {Name: "csrf_token", Value: "token"}}, wantStatus: http.StatusNoContent},
		{name: "hostile origin", origin: "https://evil.example", csrfHeader: "token", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}, {Name: "csrf_token", Value: "token"}}, wantStatus: http.StatusForbidden},
		{name: "missing csrf header", origin: "https://app.example.com", cookies: []*http.Cookie{{Name: "refresh_token", Value: "refresh"}, {Name: "csrf_token", Value: "token"}}, wantStatus: http.StatusForbidden},
		{name: "non browser body token", wantStatus: http.StatusNoContent},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			router := gin.New()
			router.POST("/refresh", guard, func(c *gin.Context) { c.Status(http.StatusNoContent) })
			request := httptest.NewRequest(http.MethodPost, "/refresh", nil)
			request.Header.Set("Origin", test.origin)
			request.Header.Set("X-CSRF-Token", test.csrfHeader)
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
