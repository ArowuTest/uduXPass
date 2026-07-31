package admin

import (
	"testing"

	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestIsCreatableAdminRole(t *testing.T) {
	t.Parallel()

	allowed := []entities.AdminRole{
		entities.AdminRoleSuperAdmin,
		entities.AdminRoleAdmin,
		entities.AdminRoleEventManager,
		entities.AdminRoleSupport,
		entities.AdminRoleAnalyst,
	}
	for _, role := range allowed {
		if !isCreatableAdminRole(role) {
			t.Fatalf("expected role %q to be creatable", role)
		}
	}

	rejected := []entities.AdminRole{
		entities.AdminRoleScannerOperator,
		entities.AdminRole("moderator"),
		entities.AdminRole(""),
	}
	for _, role := range rejected {
		if isCreatableAdminRole(role) {
			t.Fatalf("expected role %q to be rejected", role)
		}
	}
}
