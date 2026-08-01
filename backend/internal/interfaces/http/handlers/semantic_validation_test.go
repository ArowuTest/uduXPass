package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestCursorRoundTripAndEndpointBinding(t *testing.T) {
	at := time.Date(2026, 8, 1, 12, 30, 0, 123, time.UTC)
	id := uuid.New()
	cursor := EncodeCursor("buyer-orders", at, id)

	position, err := ParseCursorQuery(semanticQueryContext("cursor="+cursor), "buyer-orders")
	if err != nil {
		t.Fatalf("cursor should round-trip: %v", err)
	}
	if position.ID != id || !position.Time.Equal(at) {
		t.Fatalf("unexpected cursor position: %#v", position)
	}
	if _, err := ParseCursorQuery(semanticQueryContext("cursor="+cursor), "admin-orders"); err == nil {
		t.Fatal("cursor must not be reusable across endpoints")
	}
	if _, err := ParseCursorQuery(semanticQueryContext("cursor=not-base64!"), "buyer-orders"); err == nil {
		t.Fatal("malformed cursor must be rejected")
	}
}

func TestOrganizerEventOwnershipDeniesCrossTenantAccess(t *testing.T) {
	ownerID := uuid.New()
	otherID := uuid.New()
	event := &entities.Event{OrganizerID: &ownerID}

	if !organizerOwnsEvent(event, ownerID) {
		t.Fatal("the owning organizer should be authorized")
	}
	if organizerOwnsEvent(event, otherID) {
		t.Fatal("a different organizer must not be authorized")
	}
	if organizerOwnsEvent(&entities.Event{}, ownerID) || organizerOwnsEvent(nil, ownerID) {
		t.Fatal("unassigned and missing events must not be authorized")
	}
}

func semanticQueryContext(rawQuery string) *gin.Context {
	request := httptest.NewRequest(http.MethodGet, "/?"+rawQuery, nil)
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = request
	return context
}

func TestParseBoundedIntQueryRejectsMalformedAndOutOfRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, query := range []string{"page=10junk", "page=0", "page=101"} {
		if _, err := ParseBoundedIntQuery(semanticQueryContext(query), "page", 1, 1, 100); err == nil {
			t.Fatalf("expected bounded integer rejection for %q", query)
		}
	}
	value, err := ParseBoundedIntQuery(semanticQueryContext("page=25"), "page", 1, 1, 100)
	if err != nil || value != 25 {
		t.Fatalf("unexpected bounded integer result value=%d err=%v", value, err)
	}
}

func TestParsePaginationQueryRejectsExcessiveOffset(t *testing.T) {
	context := semanticQueryContext("page=102&limit=100")
	if _, _, err := ParsePaginationQuery(context, 1, 20, 100, 10_000); err == nil {
		t.Fatal("expected excessive SQL offset to be rejected")
	}

	context = semanticQueryContext("page=101&limit=100")
	page, limit, err := ParsePaginationQuery(context, 1, 20, 100, 10_000)
	if err != nil || page != 101 || limit != 100 {
		t.Fatalf("maximum permitted pagination rejected: page=%d limit=%d err=%v", page, limit, err)
	}
}

func TestNormalizeOptionalStringRejectsWhitespaceRequiredValue(t *testing.T) {
	required := "   "
	if err := normalizeOptionalString(&required, true); err == nil {
		t.Fatal("expected whitespace-only required value to be rejected")
	}

	optional := "  description  "
	if err := normalizeOptionalString(&optional, false); err != nil || optional != "description" {
		t.Fatalf("optional value was not normalized: value=%q err=%v", optional, err)
	}
}

func TestValidateOrganizerEventMutationRejectsReversedSaleWindow(t *testing.T) {
	start := time.Now().Add(48 * time.Hour)
	end := start.Add(-time.Hour)
	event := &entities.Event{SaleStart: &start, SaleEnd: &end}
	if err := validateOrganizerEventMutation(event); err == nil {
		t.Fatal("expected reversed organizer sale window to be rejected")
	}
}

func TestSemanticQueryValidatorsRejectInvalidValues(t *testing.T) {
	if _, err := ParseBoundedStringQuery(semanticQueryContext("search="+strings.Repeat("x", 11)), "search", 10); err == nil {
		t.Fatal("expected overlong query rejection")
	}
	if _, err := ParseEnumQuery(semanticQueryContext("status=unknown"), "status", 32, "active", "inactive"); err == nil {
		t.Fatal("expected unsupported enum rejection")
	}
	if _, err := ParseOptionalUUIDQuery(semanticQueryContext("event_id=not-a-uuid"), "event_id"); err == nil {
		t.Fatal("expected malformed UUID rejection")
	}
	if _, err := ParseDateOnlyQuery(semanticQueryContext("date_from=2026-02-30"), "date_from"); err == nil {
		t.Fatal("expected invalid calendar date rejection")
	}
}

func TestValidateOptionalHTTPURL(t *testing.T) {
	valid := " https://events.example.com/media/banner.jpg "
	if err := ValidateOptionalHTTPURL(&valid); err != nil || valid != "https://events.example.com/media/banner.jpg" {
		t.Fatalf("valid HTTPS URL rejected or not normalized: value=%q err=%v", valid, err)
	}
	for _, raw := range []string{
		"javascript:alert(1)",
		"/relative/path",
		"https://user:pass@example.com/private",
		"ftp://example.com/file",
	} {
		value := raw
		if err := ValidateOptionalHTTPURL(&value); err == nil {
			t.Fatalf("expected unsafe URL rejection for %q", raw)
		}
	}
}

func TestScannerRequestDTOValidationBounds(t *testing.T) {
	var login entities.ScannerLoginRequest
	if err := bindStrictJSON(testJSONContext(`{"username":"ab","password":"Scanner@123"}`), &login); err == nil {
		t.Fatal("expected short scanner username rejection")
	}

	oversizedPassword := fmt.Sprintf(`{"username":"scanner-user","password":%q}`, strings.Repeat("x", 129))
	if err := bindStrictJSON(testJSONContext(oversizedPassword), &login); err == nil {
		t.Fatal("expected oversized scanner password rejection")
	}

	var validation entities.TicketValidationRequest
	if err := bindStrictJSON(testJSONContext(`{"ticket_code":"too-short","event_id":"not-a-uuid"}`), &validation); err == nil {
		t.Fatal("expected invalid ticket validation request rejection")
	}
}
