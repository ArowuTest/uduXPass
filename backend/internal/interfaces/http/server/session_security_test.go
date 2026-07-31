package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/usecases/sessions"
)

func targetForRequest(t *testing.T, method, path, contextKey string, contextValue any) (sessionRevocationTarget, bool) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var target sessionRevocationTarget
	var ok bool
	router := gin.New()
	router.Handle(method, path, func(c *gin.Context) {
		if contextKey != "" {
			c.Set(contextKey, contextValue)
		}
		target, ok = sessionRevocationTargetFor(c)
		c.Status(http.StatusNoContent)
	})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(method, concretePath(path), nil))
	return target, ok
}

func concretePath(path string) string {
	if path == "/v1/admin/users/:id" {
		return "/v1/admin/users/" + uuid.NewString()
	}
	return path
}

func TestSessionRevocationTargetsSelfPasswordChanges(t *testing.T) {
	tests := []struct {
		name, method, path, key, principal string
	}{
		{"buyer", http.MethodPut, "/v1/user/password", "user_id", sessions.PrincipalUser},
		{"admin", http.MethodPost, "/v1/admin/auth/change-password", "admin_id", sessions.PrincipalAdmin},
		{"organizer", http.MethodPost, "/v1/organizer/auth/change-password", "organizer_user_id", sessions.PrincipalOrganizer},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := uuid.New()
			target, ok := targetForRequest(t, tt.method, tt.path, tt.key, id)
			if !ok || target.principalType != tt.principal || target.principalID != id {
				t.Fatalf("target=%+v ok=%v", target, ok)
			}
		})
	}
}

func TestSessionRevocationTargetsAdminUserMutation(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			var target sessionRevocationTarget
			var ok bool
			id := uuid.New()
			router := gin.New()
			router.Handle(method, "/v1/admin/users/:id", func(c *gin.Context) {
				target, ok = sessionRevocationTargetFor(c)
				c.Status(http.StatusNoContent)
			})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(method, "/v1/admin/users/"+id.String(), nil))
			if !ok || target.principalType != sessions.PrincipalUser || target.principalID != id {
				t.Fatalf("target=%+v ok=%v", target, ok)
			}
		})
	}
}

func TestSessionRevocationIgnoresUnrelatedRequests(t *testing.T) {
	target, ok := targetForRequest(t, http.MethodGet, "/health", "", nil)
	if ok || target.principalID != uuid.Nil || target.principalType != "" {
		t.Fatalf("unexpected target=%+v ok=%v", target, ok)
	}
}
