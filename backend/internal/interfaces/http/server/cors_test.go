package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestCORSPreflightAllowsCSRFHeaderForCredentialedOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := &Server{
		config: &Config{
			Environment:        "test",
			CORSAllowedOrigins: "http://localhost:3000",
		},
		router: gin.New(),
	}
	server.setupMiddleware()
	server.router.POST("/v1/auth/refresh", func(c *gin.Context) { c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodOptions, "/v1/auth/refresh", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", http.MethodPost)
	req.Header.Set("Access-Control-Request-Headers", "content-type,x-csrf-token,x-queue-token,idempotency-key")
	recorder := httptest.NewRecorder()
	server.router.ServeHTTP(recorder, req)

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	if got := recorder.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
		t.Fatalf("allow origin = %q", got)
	}
	if got := recorder.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("allow credentials = %q", got)
	}
	allowedHeaders := strings.ToLower(recorder.Header().Get("Access-Control-Allow-Headers"))
	if !strings.Contains(allowedHeaders, "x-csrf-token") || !strings.Contains(allowedHeaders, "x-queue-token") || !strings.Contains(allowedHeaders, "idempotency-key") {
		t.Fatalf("CSRF header missing from CORS allowlist: %q", allowedHeaders)
	}
}
