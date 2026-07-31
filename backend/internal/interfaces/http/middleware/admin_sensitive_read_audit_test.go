package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

func TestAdminSensitiveReadAuditFailsClosedWhenIntentCannotBeWritten(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executor := &auditTestExecutor{failCall: 1}
	reached := false
	router := gin.New()
	router.GET("/v1/admin/export/users",
		func(c *gin.Context) { c.Set("admin_id", uuid.New()); c.Next() },
		AdminSensitiveReadAudit(executor),
		func(c *gin.Context) { reached = true; c.Status(http.StatusOK) },
	)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/admin/export/users", nil))
	if response.Code != http.StatusServiceUnavailable || reached {
		t.Fatalf("status=%d reached=%v", response.Code, reached)
	}
}

func TestAdminSensitiveReadAuditWritesIntentAndOutcome(t *testing.T) {
	executor := &auditTestExecutor{}
	router := gin.New()
	router.GET("/v1/admin/export/tickets",
		func(c *gin.Context) { c.Set("admin_id", uuid.New()); c.Set("request_id", "request-1"); c.Next() },
		AdminSensitiveReadAudit(executor),
		func(c *gin.Context) { c.Status(http.StatusOK) },
	)

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/admin/export/tickets?event_id="+uuid.NewString(), nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	executor.mu.Lock()
	calls := executor.calls
	executor.mu.Unlock()
	if calls != 2 {
		t.Fatalf("audit writes=%d, want 2", calls)
	}
}
