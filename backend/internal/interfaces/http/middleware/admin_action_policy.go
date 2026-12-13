package middleware

import (
	"net/http"

	"github.com/uduxpass/backend/internal/domain/entities"
)

// adminActionPermissions maps each protected admin operation to the exact
// permission(s) that may perform it. The route groups in server.go deliberately
// remain coarse for organisation, while this policy is the final action-level
// authorization gate. Values are alternatives: possession of any listed
// permission is sufficient.
var adminActionPermissions = map[string][]entities.AdminPermission{
	// Events and ticket tiers.
	http.MethodGet + " /v1/admin/events": {
		entities.PermissionEventCreate,
		entities.PermissionEventEdit,
		entities.PermissionEventDelete,
		entities.PermissionEventPublish,
		entities.PermissionAnalyticsView,
	},
	http.MethodPost + " /v1/admin/events":                                 {entities.PermissionEventCreate},
	http.MethodGet + " /v1/admin/events/creation-operations/:operationId": {entities.PermissionEventCreate},
	http.MethodGet + " /v1/admin/events/creation-operations/by-key/:key":  {entities.PermissionEventCreate},
	http.MethodGet + " /v1/admin/events/:id": {
		entities.PermissionEventCreate,
		entities.PermissionEventEdit,
		entities.PermissionEventDelete,
		entities.PermissionEventPublish,
		entities.PermissionAnalyticsView,
	},
	http.MethodPut + " /v1/admin/events/:id":    {entities.PermissionEventEdit},
	http.MethodDelete + " /v1/admin/events/:id": {entities.PermissionEventDelete},
	http.MethodGet + " /v1/admin/events/:id/analytics": {
		entities.PermissionAnalyticsView,
	},
	http.MethodGet + " /v1/admin/events/:id/ticket-tiers": {
		entities.PermissionEventCreate,
		entities.PermissionEventEdit,
		entities.PermissionEventDelete,
		entities.PermissionEventPublish,
		entities.PermissionAnalyticsView,
	},
	http.MethodPost + " /v1/admin/events/:id/ticket-tiers": {
		entities.PermissionEventEdit,
	},
	http.MethodPatch + " /v1/admin/events/:id/ticket-tiers/:tier_id": {
		entities.PermissionEventEdit,
	},
	http.MethodDelete + " /v1/admin/events/:id/ticket-tiers/:tier_id": {
		entities.PermissionEventDelete,
	},
	http.MethodPost + " /v1/admin/events/:id/comp-tickets": {
		entities.PermissionEventEdit,
	},
	http.MethodPost + " /v1/admin/events/:id/publish": {
		entities.PermissionEventPublish,
	},
	http.MethodPost + " /v1/admin/events/:id/start-sale": {
		entities.PermissionEventPublish,
	},

	// Customers.
	http.MethodGet + " /v1/admin/users": {
		entities.PermissionCustomerView,
		entities.PermissionUserManagement,
	},
	http.MethodPost + " /v1/admin/users": {entities.PermissionUserManagement},
	http.MethodGet + " /v1/admin/users/:id": {
		entities.PermissionCustomerView,
		entities.PermissionUserManagement,
	},
	http.MethodPut + " /v1/admin/users/:id": {
		entities.PermissionCustomerEdit,
		entities.PermissionUserManagement,
	},
	http.MethodDelete + " /v1/admin/users/:id": {entities.PermissionUserManagement},
	http.MethodPost + " /v1/admin/users/:id/verify-email": {
		entities.PermissionCustomerEdit,
		entities.PermissionUserManagement,
	},

	// Orders, payments and tickets.
	http.MethodGet + " /v1/admin/orders":     {entities.PermissionOrderView},
	http.MethodGet + " /v1/admin/orders/:id": {entities.PermissionOrderView},
	http.MethodGet + " /v1/admin/orders/:id/refund-operation": {
		entities.PermissionOrderView, entities.PermissionOrderRefund,
	},
	http.MethodPut + " /v1/admin/orders/:id": {entities.PermissionOrderEdit},
	http.MethodDelete + " /v1/admin/orders/:id": {
		entities.PermissionOrderCancel,
	},
	http.MethodPost + " /v1/admin/orders/:id/confirm-payment": {
		entities.PermissionPaymentProcess,
	},
	http.MethodPost + " /v1/admin/orders/:id/refund": {
		entities.PermissionOrderRefund,
	},
	http.MethodPost + " /v1/admin/orders/:id/cancel": {
		entities.PermissionOrderCancel,
	},
	http.MethodGet + " /v1/admin/payments/overdue": {
		entities.PermissionOrderView, entities.PermissionOrderRefund,
	},
	http.MethodGet + " /v1/admin/payments/resolution": {
		entities.PermissionOrderView,
		entities.PermissionOrderRefund,
	},
	http.MethodPost + " /v1/admin/payments/:id/resolve": {
		entities.PermissionOrderRefund,
	},
	http.MethodGet + " /v1/admin/tickets":     {entities.PermissionOrderView},
	http.MethodGet + " /v1/admin/tickets/:id": {entities.PermissionOrderView},
	http.MethodPut + " /v1/admin/tickets/:id": {entities.PermissionOrderEdit},
	http.MethodPost + " /v1/admin/tickets/:id/validate": {
		entities.PermissionOrderEdit,
		entities.PermissionScannerManage,
	},

	// Analytics and exports.
	http.MethodGet + " /v1/admin/analytics/dashboard": {entities.PermissionAnalyticsView},
	http.MethodGet + " /v1/admin/analytics/events":    {entities.PermissionAnalyticsView},
	http.MethodGet + " /v1/admin/analytics/sales":     {entities.PermissionAnalyticsView},
	http.MethodGet + " /v1/admin/analytics/users":     {entities.PermissionAnalyticsView},
	http.MethodGet + " /v1/admin/export/users":        {entities.PermissionReportsExport},
	http.MethodGet + " /v1/admin/export/orders":       {entities.PermissionReportsExport},
	http.MethodGet + " /v1/admin/export/events":       {entities.PermissionReportsExport},
	http.MethodGet + " /v1/admin/export/tickets":      {entities.PermissionReportsExport},

	// Scanner accounts and assignments.
	http.MethodGet + " /v1/admin/scanner-users":        {entities.PermissionScannerView},
	http.MethodPost + " /v1/admin/scanner-users":       {entities.PermissionScannerManage},
	http.MethodGet + " /v1/admin/scanner-users/:id":    {entities.PermissionScannerView},
	http.MethodPut + " /v1/admin/scanner-users/:id":    {entities.PermissionScannerManage},
	http.MethodDelete + " /v1/admin/scanner-users/:id": {entities.PermissionScannerManage},
	http.MethodPost + " /v1/admin/scanner-users/:id/reset-password": {
		entities.PermissionScannerManage,
	},
	http.MethodPut + " /v1/admin/scanner-users/:id/status": {
		entities.PermissionScannerManage,
	},
	http.MethodGet + " /v1/admin/scanner-users/:id/events": {
		entities.PermissionScannerView,
	},
	http.MethodGet + " /v1/admin/scanner-users/:id/validations": {
		entities.PermissionScannerView,
	},
	http.MethodPost + " /v1/admin/scanner-users/:id/events": {
		entities.PermissionScannerManage,
	},
	http.MethodDelete + " /v1/admin/scanner-users/:id/events/:eventId": {
		entities.PermissionScannerManage,
	},
	http.MethodGet + " /v1/admin/scanner-users/:id/devices": {
		entities.PermissionScannerView,
	},
	http.MethodPost + " /v1/admin/scanner-users/:id/devices/:deviceId/approve": {
		entities.PermissionScannerManage,
	},
	http.MethodPost + " /v1/admin/scanner-users/:id/devices/:deviceId/revoke": {
		entities.PermissionScannerManage,
	},

	// Admin and organizer account administration.
	http.MethodGet + " /v1/admin/admin-users":                     {entities.PermissionAdminManagement},
	http.MethodPost + " /v1/admin/admin-users":                    {entities.PermissionAdminManagement},
	http.MethodGet + " /v1/admin/admin-users/:id":                 {entities.PermissionAdminManagement},
	http.MethodPut + " /v1/admin/admin-users/:id":                 {entities.PermissionAdminManagement},
	http.MethodPatch + " /v1/admin/admin-users/:id/status":        {entities.PermissionAdminManagement},
	http.MethodPost + " /v1/admin/admin-users/:id/reset-password": {entities.PermissionAdminManagement},
	http.MethodGet + " /v1/admin/organizers": {
		entities.PermissionOrganizerCreate,
		entities.PermissionOrganizerEdit,
		entities.PermissionOrganizerApprove,
	},
	http.MethodPost + " /v1/admin/organizers": {entities.PermissionOrganizerCreate},
	http.MethodPatch + " /v1/admin/organizers/:id": {
		entities.PermissionOrganizerEdit,
	},
	http.MethodPatch + " /v1/admin/organizers/:id/status": {
		entities.PermissionOrganizerApprove,
	},
	http.MethodPost + " /v1/admin/organizers/:id/reset-password": {
		entities.PermissionOrganizerEdit,
	},

	// Settings, tours and media.
	http.MethodGet + " /v1/admin/settings": {entities.PermissionSystemSettings},
	http.MethodPut + " /v1/admin/settings": {entities.PermissionSystemSettings},
	http.MethodPost + " /v1/admin/tours":   {entities.PermissionEventCreate},
	http.MethodGet + " /v1/admin/tours": {
		entities.PermissionEventCreate,
		entities.PermissionEventEdit,
		entities.PermissionAnalyticsView,
	},
	http.MethodGet + " /v1/admin/tours/:id": {
		entities.PermissionEventCreate,
		entities.PermissionEventEdit,
		entities.PermissionAnalyticsView,
	},
	http.MethodPut + " /v1/admin/tours/:id":    {entities.PermissionEventEdit},
	http.MethodDelete + " /v1/admin/tours/:id": {entities.PermissionEventDelete},
	http.MethodPost + " /v1/admin/upload": {
		entities.PermissionEventCreate,
		entities.PermissionEventEdit,
	},
	http.MethodDelete + " /v1/admin/upload": {entities.PermissionEventEdit},
}

func requiredPermissionsForAdminAction(method, fullPath string) ([]entities.AdminPermission, bool) {
	permissions, ok := adminActionPermissions[method+" "+fullPath]
	return permissions, ok
}

func hasAnyAdminPermission(actual entities.AdminPermissionArray, required []entities.AdminPermission) bool {
	for _, held := range actual {
		for _, wanted := range required {
			if held == wanted {
				return true
			}
		}
	}
	return false
}
