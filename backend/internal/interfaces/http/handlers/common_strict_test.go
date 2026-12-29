package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func testJSONContext(body string) *gin.Context {
	request := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = request
	return context
}

func TestBindStrictJSONRejectsUnknownAndTrailingValues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, body := range []string{
		`{"email":"admin@example.com","unexpected":true}`,
		`{"email":"admin@example.com"} {"email":"second@example.com"}`,
	} {
		var destination struct {
			Email string `json:"email" binding:"required,email"`
		}
		if err := bindStrictJSON(testJSONContext(body), &destination); err == nil {
			t.Fatalf("expected strict JSON rejection for %s", body)
		}
	}
}

func TestBindStrictJSONRunsBindingValidation(t *testing.T) {
	var destination struct {
		Email string `json:"email" binding:"required,email"`
	}
	if err := bindStrictJSON(testJSONContext(`{"email":"not-an-email"}`), &destination); err == nil {
		t.Fatal("expected binding validation failure")
	}
}

func TestBindStrictJSONRejectsOversizedBody(t *testing.T) {
	body := `{"value":"` + strings.Repeat("x", int(sensitiveJSONBodyLimit)) + `"}`
	var destination struct {
		Value string `json:"value"`
	}
	if err := bindStrictJSON(testJSONContext(body), &destination); err == nil {
		t.Fatal("expected oversized body rejection")
	}
}

func TestBindStringMapJSONAllowsRegistryKeysButRejectsNonStringsAndTrailingValues(t *testing.T) {
	var settings map[string]string
	if err := BindStringMapJSON(testJSONContext(`{"booking_fee_percentage":"4.0"}`), &settings); err != nil {
		t.Fatalf("dynamic settings bind failed: %v", err)
	}
	if settings["booking_fee_percentage"] != "4.0" {
		t.Fatalf("unexpected settings: %#v", settings)
	}
	for _, body := range []string{
		`{"booking_fee_percentage":4.0}`,
		`{"waiting_room_event_ids":null}`,
		`{"booking_fee_percentage":"4.0"} {"other":"x"}`,
	} {
		var invalid map[string]string
		if err := BindStringMapJSON(testJSONContext(body), &invalid); err == nil {
			t.Fatalf("expected dynamic settings rejection for %s", body)
		}
	}
}
