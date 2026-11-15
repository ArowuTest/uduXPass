package handlers

import (
	"github.com/uduxpass/backend/internal/domain/entities"
	"testing"
)

func TestGenericEventUpdateCannotBypassPublication(t *testing.T) {
	for _, tc := range []struct {
		current   entities.EventStatus
		requested string
		reject    bool
	}{
		{entities.EventStatusDraft, "published", true},
		{entities.EventStatusDraft, "on_sale", true},
		{entities.EventStatusDraft, "cancelled", true},
		{entities.EventStatusPublished, "draft", true},
		{entities.EventStatusPublished, "on_sale", true},
		{entities.EventStatusDraft, "draft", false},
		{entities.EventStatusPublished, "published", false},
	} {
		t.Run(string(tc.current)+"_to_"+tc.requested, func(t *testing.T) {
			err := validateGenericEventStatusMutation(tc.current, &tc.requested)
			if (err != nil) != tc.reject {
				t.Fatalf("unexpected status mutation guard: err=%v reject=%t", err, tc.reject)
			}
		})
	}
	if err := validateGenericEventStatusMutation(entities.EventStatusDraft, nil); err != nil {
		t.Fatal(err)
	}
}
