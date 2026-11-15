package handlers

import (
	"github.com/uduxpass/backend/internal/domain/entities"
)

// validateGenericEventStatusMutation ensures Admin create/edit endpoints never
// act as an alternate publishing, sales or cancellation route. The dedicated
// event_publish permission and atomic Event use case own lifecycle transitions.
// A same-status value is accepted for legacy edit forms but has no effect.
func validateGenericEventStatusMutation(current entities.EventStatus, requested *string) error {
	if requested == nil {
		return nil
	}
	if entities.EventStatus(*requested) == current {
		return nil
	}
	return entities.NewBusinessRuleError("event_lifecycle_permission",
		"Event status cannot be changed through generic editing; use the authorised Event lifecycle action", nil)
}
