package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestAdminPrivilegeFieldsCannotBeSelfUpdated(t *testing.T) {
	gin.SetMode(gin.TestMode)
	adminID := uuid.New()
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodPut, "/admins/"+adminID.String(), strings.NewReader(`{"role":"super_admin"}`))
	context.Request.Header.Set("Content-Type", "application/json")
	context.Params = gin.Params{{Key: "id", Value: adminID.String()}}
	context.Set("admin_id", adminID)
	context.Set("admin_role", entities.AdminRoleAdmin)

	handler := &AdminHandler{}
	handler.UpdateAdmin(context)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d; body=%s", recorder.Code, http.StatusForbidden, recorder.Body.String())
	}
}
