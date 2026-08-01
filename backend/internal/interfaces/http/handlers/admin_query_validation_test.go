package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestOptionalBoolAndEmailQueryValidation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if _, err := ParseOptionalBoolQuery(semanticQueryContext("active=1"), "active"); err == nil {
		t.Fatal("expected non-canonical boolean rejection")
	}
	value, err := ParseOptionalBoolQuery(semanticQueryContext("active=false"), "active")
	if err != nil || value == nil || *value {
		t.Fatalf("unexpected false boolean result: value=%v err=%v", value, err)
	}
	if _, err := ParseOptionalEmailQuery(semanticQueryContext("email=not-an-email"), "email"); err == nil {
		t.Fatal("expected malformed email rejection")
	}
}

func TestDateRangeAndRequiredUUIDQueryValidation(t *testing.T) {
	if _, _, err := ParseDateRangeQuery(
		semanticQueryContext("start=2026-08-02&end=2026-08-01"),
		"start", "end", time.Now(), time.Now(),
	); err == nil {
		t.Fatal("expected backwards date range rejection")
	}
	if _, err := ParseRequiredUUIDQuery(semanticQueryContext(""), "event_id"); err == nil {
		t.Fatal("expected missing required UUID rejection")
	}
}

func TestDecodeSingleJSONBytesRejectsTrailingValues(t *testing.T) {
	var destination map[string]any
	if err := DecodeSingleJSONBytes([]byte(`{"ok":true} {"second":true}`), &destination, false); err == nil {
		t.Fatal("expected trailing JSON value rejection")
	}
}

func TestQueryHelpersUseFullInput(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/?page=10junk", nil)
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = request
	if _, err := ParseBoundedIntQuery(context, "page", 1, 1, 100); err == nil {
		t.Fatal("numeric prefixes must not be accepted")
	}
}
