#!/usr/bin/env python3
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
TARGET = ROOT / "backend/internal/interfaces/http/handlers/semantic_validation_test.go"

TARGET.write_text(r'''package handlers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/domain/entities"
)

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
''', encoding="utf-8")
print(TARGET)
