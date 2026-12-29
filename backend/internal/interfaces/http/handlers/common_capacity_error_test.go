package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func capacityErrorResponse(t *testing.T, err error) (int, map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	handleError(ctx, err)
	var body map[string]any
	if decodeErr := json.Unmarshal(rec.Body.Bytes(), &body); decodeErr != nil {
		t.Fatalf("decode response: %v body=%q", decodeErr, rec.Body.String())
	}
	return rec.Code, body
}

func TestHandleErrorDistinguishesEventWideCapacity(t *testing.T) {
	status, body := capacityErrorResponse(t, entities.ErrEventCapacityExceeded)
	if status != 409 {
		t.Fatalf("status=%d want 409", status)
	}
	if body["error"] != "Event capacity exceeded" {
		t.Fatalf("unexpected response: %#v", body)
	}
}

func TestHandleErrorDistinguishesTierCommitmentFloor(t *testing.T) {
	status, body := capacityErrorResponse(t, entities.ErrTicketTierCapacityCommitted)
	if status != 409 {
		t.Fatalf("status=%d want 409", status)
	}
	if body["error"] != "Ticket tier capacity conflict" {
		t.Fatalf("unexpected response: %#v", body)
	}
}

func TestHandleErrorPreservesSoldOutInventoryMessage(t *testing.T) {
	status, body := capacityErrorResponse(t, entities.ErrInsufficientTickets)
	if status != 409 {
		t.Fatalf("status=%d want 409", status)
	}
	if body["error"] != "Insufficient inventory" {
		t.Fatalf("unexpected response: %#v", body)
	}
}

func TestClosedEventReservationIsNotAServerFailure(t *testing.T) {
	for _, err := range []error{entities.ErrEventSalePending, entities.ErrEventExpired, entities.ErrEventNotActive} {
		status, body := capacityErrorResponse(t, err)
		if status != 422 || body["message"] != err.Error() {
			t.Fatalf("closed sale %v: %d %v", err, status, body)
		}
	}
}
