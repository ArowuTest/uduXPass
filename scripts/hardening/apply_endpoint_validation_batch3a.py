#!/usr/bin/env python3
"""Eliminate unresolved endpoint query parsers and record reviewed exceptions."""

from __future__ import annotations

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(path: str) -> str:
    return (ROOT / path).read_text(encoding="utf-8")


def write(path: str, content: str) -> None:
    (ROOT / path).write_text(content, encoding="utf-8")


def replace(text: str, old: str, new: str, count: int, label: str) -> str:
    actual = text.count(old)
    if actual != count:
        raise RuntimeError(f"{label}: expected {count}, found {actual}")
    return text.replace(old, new)


def update_common() -> None:
    path = "backend/internal/interfaces/http/handlers/common.go"
    text = read(path)
    text = replace(text, 'import (\n', 'import (\n\t"bytes"\n', 1, "bytes import")
    marker = '''func ParseDateOnlyQuery(c *gin.Context, name string) (*string, error) {
\tvalue, err := ParseBoundedStringQuery(c, name, 10)
\tif err != nil || value == "" {
\t\treturn nil, err
\t}
\tparsed, err := time.Parse("2006-01-02", value)
\tif err != nil {
\t\treturn nil, fmt.Errorf("%s must use YYYY-MM-DD", name)
\t}
\tcanonical := parsed.Format("2006-01-02")
\treturn &canonical, nil
}
'''
    helpers = marker + r'''

// ParseOptionalDateQuery returns an optional validated date at UTC midnight.
func ParseOptionalDateQuery(c *gin.Context, name string) (*time.Time, error) {
	value, err := ParseDateOnlyQuery(c, name)
	if err != nil || value == nil {
		return nil, err
	}
	parsed, err := time.Parse("2006-01-02", *value)
	if err != nil {
		return nil, fmt.Errorf("%s must use YYYY-MM-DD", name)
	}
	return &parsed, nil
}

// ParseDateRangeQuery validates an optional date range and applies defaults for
// omitted bounds. The range is inclusive and must not run backwards.
func ParseDateRangeQuery(c *gin.Context, startName, endName string, defaultStart, defaultEnd time.Time) (time.Time, time.Time, error) {
	start, err := ParseOptionalDateQuery(c, startName)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end, err := ParseOptionalDateQuery(c, endName)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if start != nil {
		defaultStart = *start
	}
	if end != nil {
		defaultEnd = *end
	}
	if defaultStart.After(defaultEnd) {
		return time.Time{}, time.Time{}, fmt.Errorf("%s cannot be after %s", startName, endName)
	}
	return defaultStart, defaultEnd, nil
}

// ParseOptionalBoolQuery accepts only the canonical true/false spellings.
func ParseOptionalBoolQuery(c *gin.Context, name string) (*bool, error) {
	value, err := ParseBoundedStringQuery(c, name, 5)
	if err != nil || value == "" {
		return nil, err
	}
	var parsed bool
	switch value {
	case "true":
		parsed = true
	case "false":
		parsed = false
	default:
		return nil, fmt.Errorf("%s must be true or false", name)
	}
	return &parsed, nil
}

// ParseOptionalEmailQuery validates and bounds an optional email filter.
func ParseOptionalEmailQuery(c *gin.Context, name string) (*string, error) {
	value, err := ParseBoundedStringQuery(c, name, 254)
	if err != nil || value == "" {
		return nil, err
	}
	if err := validate.Var(value, "email,max=254"); err != nil {
		return nil, fmt.Errorf("%s must be a valid email address", name)
	}
	return &value, nil
}

// ParseRequiredUUIDQuery validates a required UUID query parameter.
func ParseRequiredUUIDQuery(c *gin.Context, name string) (uuid.UUID, error) {
	value, err := ParseOptionalUUIDQuery(c, name)
	if err != nil {
		return uuid.Nil, err
	}
	if value == nil {
		return uuid.Nil, fmt.Errorf("%s is required", name)
	}
	return *value, nil
}

// DecodeSingleJSONBytes applies the one-value JSON contract to an already
// bounded byte slice. Webhook maps permit dynamic keys; fixed schemas may reject
// unknown fields.
func DecodeSingleJSONBytes(body []byte, destination any, rejectUnknown bool) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	if rejectUnknown {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(destination); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return fmt.Errorf("request body must contain exactly one JSON value")
		}
		return err
	}
	return nil
}
'''
    text = replace(text, marker, helpers, 1, "query and byte helpers")
    write(path, text)


def update_admin_handler() -> None:
    path = "backend/internal/interfaces/http/handlers/admin_handler.go"
    text = read(path)
    old = '''\t// Parse query parameters into the request — all filter fields forwarded
\treq := &admin.ListAdminsRequest{
\t\tPage:          1,
\t\tLimit:         20,
\t\tSearch:        c.Query("search"),
\t\tSortBy:        c.Query("sort_by"),
\t\tSortDirection: c.Query("sort_direction"),
\t}

\tif role := c.Query("role"); role != "" {
\t\tadminRole := entities.AdminRole(role)
\t\treq.Role = &adminRole
\t}

\tif status := c.Query("status"); status != "" {
\t\tadminStatus := entities.AdminStatus(status)
\t\treq.Status = &adminStatus
\t}

\tif email := c.Query("email"); email != "" {
\t\treq.Email = &email
\t}

\tif active := c.Query("is_active"); active != "" {
\t\tif b, err := strconv.ParseBool(active); err == nil {
\t\t\treq.IsActive = &b
\t\t}
\t}

\tif limit := c.Query("limit"); limit != "" {
\t\tif l, err := strconv.Atoi(limit); err == nil && l > 0 {
\t\t\treq.Limit = l
\t\t}
\t}

\tif page := c.Query("page"); page != "" {
\t\tif p, err := strconv.Atoi(page); err == nil && p > 0 {
\t\t\treq.Page = p
\t\t}
\t}
'''
    new = '''\tpage, pageErr := ParseBoundedIntQuery(c, "page", 1, 1, 1_000_000)
\tlimit, limitErr := ParseBoundedIntQuery(c, "limit", 20, 1, 100)
\tsearch, searchErr := ParseBoundedStringQuery(c, "search", 200)
\tsortBy, sortByErr := ParseEnumQuery(c, "sort_by", 32,
\t\t"created_at", "updated_at", "email", "first_name", "last_name", "role", "last_login")
\tsortDirection, sortDirectionErr := ParseEnumQuery(c, "sort_direction", 4, "asc", "desc")
\trole, roleErr := ParseEnumQuery(c, "role", 32,
\t\t"super_admin", "admin", "event_manager", "support", "analyst", "scanner_operator")
\tstatus, statusErr := ParseEnumQuery(c, "status", 32, "active", "inactive", "locked", "suspended")
\temail, emailErr := ParseOptionalEmailQuery(c, "email")
\tactive, activeErr := ParseOptionalBoolQuery(c, "is_active")
\tif pageErr != nil || limitErr != nil || searchErr != nil || sortByErr != nil ||
\t\tsortDirectionErr != nil || roleErr != nil || statusErr != nil || emailErr != nil || activeErr != nil {
\t\tc.JSON(http.StatusBadRequest, ErrorResponse{Error: "Invalid filters", Message: "One or more admin-list filters are invalid"})
\t\treturn
\t}

\treq := &admin.ListAdminsRequest{
\t\tPage:          page,
\t\tLimit:         limit,
\t\tSearch:        search,
\t\tSortBy:        sortBy,
\t\tSortDirection: sortDirection,
\t\tEmail:         email,
\t\tIsActive:      active,
\t}
\tif role != "" {
\t\tadminRole := entities.AdminRole(role)
\t\treq.Role = &adminRole
\t}
\tif status != "" {
\t\tadminStatus := entities.AdminStatus(status)
\t\treq.Status = &adminStatus
\t}
'''
    text = replace(text, old, new, 1, "admin listing filters")
    # strconv is no longer used in this handler after the query parser replacement.
    text = text.replace('\t"strconv"\n', '')
    write(path, text)


def update_admin_extended() -> None:
    path = "backend/internal/interfaces/http/handlers/admin_handler_extended.go"
    text = read(path)

    event_filters = '''\t// Server-side search (name/venue/city) so pickers scale past a single page of events.
\tif search := c.Query("search"); search != "" {
\t\tfilter.Search = search
\t}
\tif statusStr := c.Query("status"); statusStr != "" {
\t\tstatus := entities.EventStatus(statusStr)
\t\tfilter.Status = &status
\t}
\tif orgIDStr := c.Query("organizer_id"); orgIDStr != "" {
\t\tif orgID, err := uuid.Parse(orgIDStr); err == nil {
\t\t\tfilter.OrganizerID = &orgID
\t\t}
\t}
\t// "admin" | "organizer" — powers the admin "Organizer Drafts" review tab.
\tif createdByRole := c.Query("created_by_role"); createdByRole != "" {
\t\tfilter.CreatedByRole = createdByRole
\t}
\t// "true" | "false" — gates the two-stage organizer submit flow: only genuinely
\t// submitted events should be treated as the admin's actionable review queue.
\tif submitted := c.Query("submitted_for_review"); submitted != "" {
\t\tval := submitted == "true"
\t\tfilter.SubmittedForReview = &val
\t}
\tif from := c.Query("event_date_from"); from != "" {
\t\tif t, err := time.Parse("2006-01-02", from); err == nil {
\t\t\tfilter.EventDateFrom = &t
\t\t}
\t}
\tif to := c.Query("event_date_to"); to != "" {
\t\tif t, err := time.Parse("2006-01-02", to); err == nil {
\t\t\tfilter.EventDateTo = &t
\t\t}
\t}
'''
    event_filters_new = '''\t// Server-side filters are strict so malformed UUIDs, dates or enums never
\t// silently broaden a privileged result set.
\tsearch, searchErr := ParseBoundedStringQuery(c, "search", 200)
\tstatusStr, statusErr := ParseEnumQuery(c, "status", 32,
\t\t"draft", "published", "on_sale", "sold_out", "cancelled", "completed")
\torganizerID, organizerIDErr := ParseOptionalUUIDQuery(c, "organizer_id")
\tcreatedByRole, createdByRoleErr := ParseEnumQuery(c, "created_by_role", 16, "admin", "organizer")
\tsubmitted, submittedErr := ParseOptionalBoolQuery(c, "submitted_for_review")
\tdateFrom, dateFromErr := ParseOptionalDateQuery(c, "event_date_from")
\tdateTo, dateToErr := ParseOptionalDateQuery(c, "event_date_to")
\tif searchErr != nil || statusErr != nil || organizerIDErr != nil || createdByRoleErr != nil ||
\t\tsubmittedErr != nil || dateFromErr != nil || dateToErr != nil ||
\t\t(dateFrom != nil && dateTo != nil && dateFrom.After(*dateTo)) {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid event filters"})
\t\treturn
\t}
\tfilter.Search = search
\tif statusStr != "" {
\t\tstatus := entities.EventStatus(statusStr)
\t\tfilter.Status = &status
\t}
\tfilter.OrganizerID = organizerID
\tfilter.CreatedByRole = createdByRole
\tfilter.SubmittedForReview = submitted
\tfilter.EventDateFrom = dateFrom
\tfilter.EventDateTo = dateTo
'''
    text = replace(text, event_filters, event_filters_new, 1, "admin event filters")

    ticket_filters = '''\t// Apply status filter — critical for admin reconciliation (Bug #3 fix)
\tif statusStr := c.Query("status"); statusStr != "" {
\t\tstatus := entities.TicketStatus(statusStr)
\t\tfilter.Status = &status
\t}

\t// Apply event filter
\tif eventIDStr := c.Query("event_id"); eventIDStr != "" {
\t\tif eventID, err := uuid.Parse(eventIDStr); err == nil {
\t\t\tfilter.EventID = &eventID
\t\t}
\t}

\t// Apply ticket-tier filter (used by Scan Ops to slice by tier)
\tif tierIDStr := c.Query("ticket_tier_id"); tierIDStr != "" {
\t\tif tierID, err := uuid.Parse(tierIDStr); err == nil {
\t\t\tfilter.TicketTierID = &tierID
\t\t}
\t}

\t// Apply user filter
\tif userIDStr := c.Query("user_id"); userIDStr != "" {
\t\tif userID, err := uuid.Parse(userIDStr); err == nil {
\t\t\tfilter.UserID = &userID
\t\t}
\t}

\t// Apply order filter
\tif orderIDStr := c.Query("order_id"); orderIDStr != "" {
\t\tif orderID, err := uuid.Parse(orderIDStr); err == nil {
\t\t\tfilter.OrderID = &orderID
\t\t}
\t}

\t// Apply search filter
\tif search := c.Query("search"); search != "" {
\t\tfilter.Search = search
\t}

\t// Apply sort parameters
\tif sortBy := c.Query("sort_by"); sortBy != "" {
\t\tfilter.SortBy = sortBy
\t}
\tif sortOrder := c.Query("sort_order"); sortOrder != "" {
\t\tfilter.SortOrder = repositories.SortOrder(sortOrder)
\t}
'''
    ticket_filters_new = '''\tstatusStr, statusErr := ParseEnumQuery(c, "status", 16, "active", "redeemed", "voided")
\teventID, eventIDErr := ParseOptionalUUIDQuery(c, "event_id")
\ttierID, tierIDErr := ParseOptionalUUIDQuery(c, "ticket_tier_id")
\tuserID, userIDErr := ParseOptionalUUIDQuery(c, "user_id")
\torderID, orderIDErr := ParseOptionalUUIDQuery(c, "order_id")
\tsearch, searchErr := ParseBoundedStringQuery(c, "search", 200)
\tsortBy, sortByErr := ParseEnumQuery(c, "sort_by", 32,
\t\t"created_at", "updated_at", "serial_number", "status", "event_date", "event_name", "tier_name")
\tsortOrder, sortOrderErr := ParseEnumQuery(c, "sort_order", 4, "asc", "desc")
\tif statusErr != nil || eventIDErr != nil || tierIDErr != nil || userIDErr != nil ||
\t\torderIDErr != nil || searchErr != nil || sortByErr != nil || sortOrderErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid ticket filters"})
\t\treturn
\t}
\tif statusStr != "" {
\t\tstatus := entities.TicketStatus(statusStr)
\t\tfilter.Status = &status
\t}
\tfilter.EventID = eventID
\tfilter.TicketTierID = tierID
\tfilter.UserID = userID
\tfilter.OrderID = orderID
\tfilter.Search = search
\tfilter.SortBy = sortBy
\tif sortOrder != "" {
\t\tfilter.SortOrder = repositories.SortOrder(sortOrder)
\t}
'''
    text = replace(text, ticket_filters, ticket_filters_new, 1, "admin ticket filters")

    date_block = '''\tstartDateStr := c.Query("start_date")
\tendDateStr := c.Query("end_date")

\tstartDate := time.Now().AddDate(0, -1, 0)
\tendDate := time.Now()
\tif startDateStr != "" {
\t\tif t, err := time.Parse("2006-01-02", startDateStr); err == nil {
\t\t\tstartDate = t
\t\t}
\t}
\tif endDateStr != "" {
\t\tif t, err := time.Parse("2006-01-02", endDateStr); err == nil {
\t\t\tendDate = t
\t\t}
\t}
'''
    date_block_new = '''\tstartDate, endDate, dateErr := ParseDateRangeQuery(c, "start_date", "end_date",
\t\ttime.Now().AddDate(0, -1, 0), time.Now())
\tif dateErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid analytics date range"})
\t\treturn
\t}
'''
    text = replace(text, date_block, date_block_new, 2, "analytics date ranges")

    validation_filters = '''\tfilter := &repositories.TicketValidationFilter{}
\tfilter.Page = 1
\tfilter.Limit = 100
\tif v := c.Query("page"); v != "" {
\t\tif n, perr := strconv.Atoi(v); perr == nil && n > 0 {
\t\t\tfilter.Page = n
\t\t}
\t}
\tif v := c.Query("limit"); v != "" {
\t\tif n, perr := strconv.Atoi(v); perr == nil && n > 0 && n <= 500 {
\t\t\tfilter.Limit = n
\t\t}
\t}
\tif v := c.Query("validation_result"); v != "" {
\t\tfilter.ValidationResult = v
\t}
\tif v := c.Query("session_id"); v != "" {
\t\tif sid, perr := uuid.Parse(v); perr == nil {
\t\t\tfilter.SessionID = &sid
\t\t}
\t}
'''
    validation_filters_new = '''\tpage, pageErr := ParseBoundedIntQuery(c, "page", 1, 1, 1_000_000)
\tlimit, limitErr := ParseBoundedIntQuery(c, "limit", 100, 1, 500)
\tresult, resultErr := ParseEnumQuery(c, "validation_result", 32,
\t\t"valid", "not_found", "invalid_signature", "malformed_claims", "wrong_event",
\t\t"already_redeemed", "voided", "invalid_status")
\tsessionID, sessionIDErr := ParseOptionalUUIDQuery(c, "session_id")
\tif pageErr != nil || limitErr != nil || resultErr != nil || sessionIDErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid validation-history filters"})
\t\treturn
\t}
\tfilter := &repositories.TicketValidationFilter{ValidationResult: result, SessionID: sessionID}
\tfilter.Page = page
\tfilter.Limit = limit
'''
    text = replace(text, validation_filters, validation_filters_new, 1, "admin scanner validation filters")

    export_orders = '''\tvar eventIDPtr *uuid.UUID
\tif eventIDStr := c.Query("event_id"); eventIDStr != "" {
\t\tif parsed, err := uuid.Parse(eventIDStr); err == nil {
\t\t\teventIDPtr = &parsed
\t\t}
\t}
'''
    export_orders_new = '''\teventIDPtr, eventIDErr := ParseOptionalUUIDQuery(c, "event_id")
\tif eventIDErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_id"})
\t\treturn
\t}
'''
    text = replace(text, export_orders, export_orders_new, 1, "export orders event filter")
    export_tickets = '''\teventIDStr := c.Query("event_id")
\tif eventIDStr == "" {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "event_id query parameter required"})
\t\treturn
\t}
\teventID, err := uuid.Parse(eventIDStr)
\tif err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid event_id"})
\t\treturn
\t}
'''
    export_tickets_new = '''\teventID, err := ParseRequiredUUIDQuery(c, "event_id")
\tif err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "valid event_id query parameter required"})
\t\treturn
\t}
\teventIDStr := eventID.String()
'''
    text = replace(text, export_tickets, export_tickets_new, 1, "export tickets event filter")

    tour_filters = '''\tfilter := repositories.TourFilter{}
\tfilter.Page = page
\tfilter.Limit = limit
\tfilter.Search = c.Query("search")

\tif orgIDStr := c.Query("organizer_id"); orgIDStr != "" {
\t\tif id, err := uuid.Parse(orgIDStr); err == nil {
\t\t\tfilter.OrganizerID = &id
\t\t}
\t}

\tif activeStr := c.Query("is_active"); activeStr != "" {
\t\tactive := activeStr == "true"
\t\tfilter.IsActive = &active
\t}
'''
    tour_filters_new = '''\tsearch, searchErr := ParseBoundedStringQuery(c, "search", 200)
\torganizerID, organizerIDErr := ParseOptionalUUIDQuery(c, "organizer_id")
\tactive, activeErr := ParseOptionalBoolQuery(c, "is_active")
\tif searchErr != nil || organizerIDErr != nil || activeErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid tour filters"})
\t\treturn
\t}
\tfilter := repositories.TourFilter{}
\tfilter.Page = page
\tfilter.Limit = limit
\tfilter.Search = search
\tfilter.OrganizerID = organizerID
\tfilter.IsActive = active
'''
    text = replace(text, tour_filters, tour_filters_new, 1, "admin tour filters")
    write(path, text)


def update_server() -> None:
    path = "backend/internal/interfaces/http/server/server.go"
    text = read(path)
    public_filters = '''\t// Parse query parameters
\tpage := 1
\tif pageStr := c.Query("page"); pageStr != "" {
\t\tif p, err := strconv.Atoi(pageStr); err == nil && p > 0 {
\t\t\tpage = p
\t\t}
\t}

\tlimit := 20
\tif limitStr := c.Query("limit"); limitStr != "" {
\t\tif l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 100 {
\t\t\tlimit = l
\t\t}
\t}

\tsearch := c.Query("search")
\tcity := c.Query("city")
'''
    public_filters_new = '''\tpage, pageErr := handlers.ParseBoundedIntQuery(c, "page", 1, 1, 1_000_000)
\tlimit, limitErr := handlers.ParseBoundedIntQuery(c, "limit", 20, 1, 100)
\tsearch, searchErr := handlers.ParseBoundedStringQuery(c, "search", 200)
\tcity, cityErr := handlers.ParseBoundedStringQuery(c, "city", 120)
\twhen, whenErr := handlers.ParseEnumQuery(c, "when", 16, "completed")
\tif pageErr != nil || limitErr != nil || searchErr != nil || cityErr != nil || whenErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid event-list filters"})
\t\treturn
\t}
'''
    text = replace(text, public_filters, public_filters_new, 1, "public event filters")
    text = replace(text, 'if c.Query("when") == "completed" {', 'if when == "completed" {', 1, "public event when filter")
    text = replace(text, 'json.Unmarshal(body, &peek)', 'handlers.DecodeSingleJSONBytes(body, &peek, false)', 1, "bounded order peek decode")
    text = replace(text, 'json.Unmarshal(body, &payload)', 'handlers.DecodeSingleJSONBytes(body, &payload, false)', 2, "bounded webhook decodes")
    write(path, text)


def update_audit() -> None:
    path = "scripts/security/audit_endpoint_validation.py"
    text = read(path)
    marker = '''WARNING_RULES: tuple[tuple[str, re.Pattern[str], str], ...] = (
'''
    exceptions = '''REVIEWED_WARNING_EXCEPTIONS: dict[tuple[str, str], str] = {
    ("multipart-form-file", "backend/internal/interfaces/http/handlers/upload_handler.go"): "Multipart parsing is preceded by MaxBytesReader and storage-layer MIME/content validation.",
    ("query-parser", "backend/internal/interfaces/http/middleware/admin_sensitive_read_audit.go"): "This middleware records bounded query-key names for audit evidence; it does not interpret endpoint input.",
    ("raw-json-unmarshal", "backend/internal/interfaces/http/server/jwt_rotation_config.go"): "This parses a bounded process environment variable at startup, not an HTTP request.",
}


''' + marker
    text = replace(text, marker, exceptions, 1, "reviewed warning exceptions")
    old_loop = '''            for rule, pattern, advice in WARNING_RULES:
                if pattern.search(line):
                    findings.append(Finding("warning", rule, relative(path), number, f"{line.strip()} — {advice}"))
'''
    new_loop = '''            for rule, pattern, advice in WARNING_RULES:
                if pattern.search(line):
                    rel = relative(path)
                    reviewed = REVIEWED_WARNING_EXCEPTIONS.get((rule, rel))
                    if reviewed:
                        findings.append(Finding("reviewed", rule, rel, number, f"{line.strip()} — {reviewed}"))
                    else:
                        findings.append(Finding("warning", rule, rel, number, f"{line.strip()} — {advice}"))
'''
    text = replace(text, old_loop, new_loop, 1, "audit exception classification")
    text = replace(
        text,
        'f"Review warnings: **{counts[\'warning\']}**",\n',
        'f"Review warnings: **{counts[\'warning\']}**",\n        f"Reviewed safe exceptions: **{counts[\'reviewed\']}**",\n',
        1,
        "audit reviewed count",
    )
    text = replace(text, 'for severity in ("critical", "warning"):', 'for severity in ("critical", "warning", "reviewed"):', 1, "audit reviewed section")
    write(path, text)


def write_tests() -> None:
    target = ROOT / "backend/internal/interfaces/http/handlers/admin_query_validation_test.go"
    target.write_text(r'''package handlers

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
''', encoding="utf-8")


def main() -> None:
    update_common()
    update_admin_handler()
    update_admin_extended()
    update_server()
    update_audit()
    write_tests()
    print("endpoint validation batch 3a applied")


if __name__ == "__main__":
    main()
