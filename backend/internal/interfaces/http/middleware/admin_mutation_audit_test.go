package middleware

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type auditTestExecutor struct {
	mu              sync.Mutex
	calls, failCall int
}

func (e *auditTestExecutor) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.calls++
	if e.failCall == e.calls {
		return nil, errors.New("audit unavailable")
	}
	return auditTestResult(1), nil
}

type auditTestResult int64

func (r auditTestResult) LastInsertId() (int64, error) { return int64(r), nil }
func (r auditTestResult) RowsAffected() (int64, error) { return int64(r), nil }

func TestAdminMutationAuditFailsClosedWhenIntentCannotBeWritten(t *testing.T) {
	gin.SetMode(gin.TestMode)
	executor := &auditTestExecutor{failCall: 1}
	reached := false
	router := gin.New()
	router.POST("/v1/admin/settings", func(c *gin.Context) { c.Set("admin_id", uuid.New()); c.Next() }, AdminMutationAudit(executor), func(c *gin.Context) { reached = true; c.Status(http.StatusNoContent) })
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/admin/settings", nil))
	if response.Code != http.StatusServiceUnavailable || reached {
		t.Fatalf("status=%d reached=%v", response.Code, reached)
	}
}

func TestAdminMutationAuditWritesIntentAndOutcome(t *testing.T) {
	executor := &auditTestExecutor{}
	router := gin.New()
	router.POST("/v1/admin/settings", func(c *gin.Context) { c.Set("admin_id", uuid.New()); c.Next() }, AdminMutationAudit(executor), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/v1/admin/settings", nil))
	if response.Code != http.StatusNoContent {
		t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
	}
	executor.mu.Lock()
	calls := executor.calls
	executor.mu.Unlock()
	if calls != 2 {
		t.Fatalf("audit writes=%d, want 2", calls)
	}
}

func TestBoundedAuditValueCapsMetadata(t *testing.T) {
	if value := boundedAuditValue("123456", 4); value != "1234" {
		t.Fatalf("bounded value=%q", value)
	}
}
