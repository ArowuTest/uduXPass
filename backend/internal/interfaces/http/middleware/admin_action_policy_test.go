package middleware

import (
	"net/http"
	"testing"

	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestAdminActionPolicySeparatesReadAndWritePermissions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		method     string
		path       string
		allowed    entities.AdminPermission
		disallowed entities.AdminPermission
	}{
		{
			name:       "customer viewer cannot delete users",
			method:     http.MethodDelete,
			path:       "/v1/admin/users/:id",
			allowed:    entities.PermissionUserManagement,
			disallowed: entities.PermissionCustomerView,
		},
		{
			name:       "overdue payment queue is restricted to finance permissions",
			method:     http.MethodGet,
			path:       "/v1/admin/payments/overdue",
			allowed:    entities.PermissionOrderView,
			disallowed: entities.PermissionScannerView,
		},
		{
			name:       "order viewer cannot modify orders",
			method:     http.MethodPut,
			path:       "/v1/admin/orders/:id",
			allowed:    entities.PermissionOrderEdit,
			disallowed: entities.PermissionOrderView,
		},
		{
			name:       "order editor cannot manually confirm payment",
			method:     http.MethodPost,
			path:       "/v1/admin/orders/:id/confirm-payment",
			allowed:    entities.PermissionPaymentProcess,
			disallowed: entities.PermissionOrderEdit,
		},
		{
			name:       "scanner viewer cannot reset scanner password",
			method:     http.MethodPost,
			path:       "/v1/admin/scanner-users/:id/reset-password",
			allowed:    entities.PermissionScannerManage,
			disallowed: entities.PermissionScannerView,
		},
		{
			name:       "report generator cannot export customer data",
			method:     http.MethodGet,
			path:       "/v1/admin/export/users",
			allowed:    entities.PermissionReportsExport,
			disallowed: entities.PermissionReportsGenerate,
		},
		{
			name:       "organizer editor cannot approve organizer status",
			method:     http.MethodPatch,
			path:       "/v1/admin/organizers/:id/status",
			allowed:    entities.PermissionOrganizerApprove,
			disallowed: entities.PermissionOrganizerEdit,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			required, ok := requiredPermissionsForAdminAction(tt.method, tt.path)
			if !ok {
				t.Fatalf("policy missing for %s %s", tt.method, tt.path)
			}
			if !hasAnyAdminPermission(entities.AdminPermissionArray{tt.allowed}, required) {
				t.Fatalf("expected %q to be allowed for %s %s", tt.allowed, tt.method, tt.path)
			}
			if hasAnyAdminPermission(entities.AdminPermissionArray{tt.disallowed}, required) {
				t.Fatalf("did not expect %q to be allowed for %s %s", tt.disallowed, tt.method, tt.path)
			}
		})
	}
}

func TestAdminActionPolicyFailsUnknownRoutesClosed(t *testing.T) {
	t.Parallel()

	if permissions, ok := requiredPermissionsForAdminAction(http.MethodDelete, "/v1/admin/new-sensitive-resource/:id"); ok || len(permissions) != 0 {
		t.Fatalf("unknown route must not have an implicit permission policy")
	}
}

func TestAdminActionPolicyCoversSensitiveRoutes(t *testing.T) {
	t.Parallel()

	routes := [][2]string{
		{http.MethodDelete, "/v1/admin/events/:id"},
		{http.MethodDelete, "/v1/admin/events/:id/ticket-tiers/:tier_id"},
		{http.MethodDelete, "/v1/admin/users/:id"},
		{http.MethodDelete, "/v1/admin/orders/:id"},
		{http.MethodPost, "/v1/admin/orders/:id/confirm-payment"},
		{http.MethodPost, "/v1/admin/tickets/:id/validate"},
		{http.MethodDelete, "/v1/admin/scanner-users/:id"},
		{http.MethodPost, "/v1/admin/scanner-users/:id/reset-password"},
		{http.MethodDelete, "/v1/admin/scanner-users/:id/events/:eventId"},
		{http.MethodPost, "/v1/admin/admin-users"},
		{http.MethodPatch, "/v1/admin/organizers/:id/status"},
		{http.MethodPost, "/v1/admin/organizers/:id/reset-password"},
		{http.MethodPut, "/v1/admin/settings"},
		{http.MethodDelete, "/v1/admin/tours/:id"},
		{http.MethodDelete, "/v1/admin/upload"},
	}

	for _, route := range routes {
		if _, ok := requiredPermissionsForAdminAction(route[0], route[1]); !ok {
			t.Errorf("missing policy for %s %s", route[0], route[1])
		}
	}
}
