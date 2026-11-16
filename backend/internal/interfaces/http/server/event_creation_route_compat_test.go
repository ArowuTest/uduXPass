package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// The Admin REST API already has GET /events/:id. A newly added nested
// creation-operation status route must coexist without wildcard collision.
// Test the actual Gin tree semantics independently of any seeded account.
func TestEventCreationStatusRoutesCoexistWithEventDetail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/v1/admin/events/:id", func(c *gin.Context) {
		c.String(http.StatusOK, "event:"+c.Param("id"))
	})
	engine.GET("/v1/admin/events/creation-operations/:operationId", func(c *gin.Context) {
		c.String(http.StatusOK, "status:"+c.Param("operationId"))
	})
	engine.GET("/v1/admin/events/creation-operations/by-key/:key", func(c *gin.Context) {
		c.String(http.StatusOK, "key:"+c.Param("key"))
	})
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/v1/admin/events/11111111-1111-4111-8111-111111111111", "event:11111111-1111-4111-8111-111111111111"},
		{"/v1/admin/events/creation-operations/22222222-2222-4222-8222-222222222222", "status:22222222-2222-4222-8222-222222222222"},
		{"/v1/admin/events/creation-operations/by-key/abcdefghijklmnop", "key:abcdefghijklmnop"},
	} {
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if response.Code != http.StatusOK || response.Body.String() != tc.want {
			t.Fatalf("REST path %s routed incorrectly: HTTP%d body=%q", tc.path, response.Code, response.Body.String())
		}
	}
}
