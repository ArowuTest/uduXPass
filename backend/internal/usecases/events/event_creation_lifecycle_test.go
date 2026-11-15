package events

import (
	"context"
	"testing"

	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestEventCreationRejectsPublicStatusWithoutPublicationAuthorization(t *testing.T) {
	svc := &EventService{}
	if _, err := svc.CreateEvent(context.Background(), nil); err == nil {
		t.Fatal("nil request accepted")
	}
	for _, status := range []entities.EventStatus{
		entities.EventStatusPublished, entities.EventStatusOnSale,
		entities.EventStatusSoldOut, entities.EventStatusCompleted,
		entities.EventStatusCancelled,
	} {
		t.Run(string(status), func(t *testing.T) {
			if _, err := svc.CreateEvent(context.Background(), &CreateEventRequest{Status: status}); err == nil {
				t.Fatalf("public lifecycle %s bypassed create gate", status)
			}
		})
	}
}
