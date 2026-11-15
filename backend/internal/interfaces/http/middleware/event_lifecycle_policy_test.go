package middleware

import (
	"net/http"
	"testing"

	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestEventPublicationAndSalePermissionNotInheritedFromEventEdit(t *testing.T) {
	for _, action := range []string{
		"/v1/admin/events/:id/publish",
		"/v1/admin/events/:id/start-sale",
	} {
		t.Run(action, func(t *testing.T) {
			required, ok := requiredPermissionsForAdminAction(http.MethodPost, action)
			if !ok || len(required) != 1 || required[0] != entities.PermissionEventPublish {
				t.Fatalf("lifecycle endpoint must require only event_publish; policy=%v known=%t", required, ok)
			}
			for _, p := range []entities.AdminPermission{
				entities.PermissionEventCreate, entities.PermissionEventEdit,
				entities.PermissionEventDelete,
			} {
				if hasAnyAdminPermission(entities.AdminPermissionArray{p}, required) {
					t.Fatalf("permission %q unexpectedly authorized Event lifecycle action %s", p, action)
				}
			}
		})
	}
}
