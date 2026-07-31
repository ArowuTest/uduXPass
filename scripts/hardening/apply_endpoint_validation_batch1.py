#!/usr/bin/env python3
"""Apply the first endpoint-validation remediation batch deterministically."""

from __future__ import annotations

import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[2]


def read(path: str) -> str:
    return (ROOT / path).read_text(encoding="utf-8")


def write(path: str, content: str) -> None:
    (ROOT / path).write_text(content, encoding="utf-8")


def replace_exact(content: str, old: str, new: str, *, count: int, label: str) -> str:
    actual = content.count(old)
    if actual != count:
        raise RuntimeError(f"{label}: expected {count} occurrence(s), found {actual}")
    return content.replace(old, new)


def update_common() -> None:
    path = "backend/internal/interfaces/http/handlers/common.go"
    content = read(path)
    content = replace_exact(
        content,
        '"net/http"\n',
        '"net/http"\n\t"strconv"\n\t"strings"\n',
        count=1,
        label="common imports",
    )
    content = replace_exact(
        content,
        "const sensitiveJSONBodyLimit int64 = 4 * 1024 * 1024\n",
        "const (\n\tDefaultJSONBodyLimit int64 = 4 * 1024 * 1024\n\tWebhookBodyLimit     int64 = 1 * 1024 * 1024\n\t// Backwards-compatible name retained for existing tests.\n\tsensitiveJSONBodyLimit = DefaultJSONBodyLimit\n)\n",
        count=1,
        label="body limits",
    )
    content = replace_exact(
        content,
        "c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, sensitiveJSONBodyLimit)",
        "c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, DefaultJSONBodyLimit)",
        count=1,
        label="strict body limit",
    )
    marker = "func BindStrictJSON(c *gin.Context, destination any) error {\n\treturn bindStrictJSON(c, destination)\n}\n"
    helpers = marker + r'''

// BindOptionalStrictJSON accepts an absent body, but applies the complete strict
// contract whenever a body is present. It is used only by compatibility endpoints
// whose credential may arrive in a cookie/header instead of JSON.
func BindOptionalStrictJSON(c *gin.Context, destination any) error {
	if c.Request.Body == nil || c.Request.ContentLength == 0 {
		return nil
	}
	return bindStrictJSON(c, destination)
}

// ReadBoundedBody is the only approved raw-body reader for signed webhooks and
// request peeking. It prevents allocation before a size decision is made.
func ReadBoundedBody(c *gin.Context, limit int64) ([]byte, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("body limit must be positive")
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	return io.ReadAll(c.Request.Body)
}

// ParseBoundedIntQuery parses the entire query value and enforces inclusive
// bounds. Numeric prefixes such as "10junk" and silent defaulting are rejected.
func ParseBoundedIntQuery(c *gin.Context, name string, defaultValue, minimum, maximum int) (int, error) {
	raw, exists := c.GetQuery(name)
	if !exists {
		return defaultValue, nil
	}
	raw = strings.TrimSpace(raw)
	value, err := strconv.Atoi(raw)
	if err != nil || value < minimum || (maximum > 0 && value > maximum) {
		return 0, fmt.Errorf("%s must be an integer between %d and %d", name, minimum, maximum)
	}
	return value, nil
}
'''
    content = replace_exact(content, marker, helpers, count=1, label="common helpers")
    write(path, content)


def update_permissive_binders() -> None:
    # The cancellation body is optional; convert it before replacing required binders.
    order_path = "backend/internal/interfaces/http/handlers/order_handler.go"
    order = read(order_path)
    order = replace_exact(
        order,
        '_ = c.ShouldBindJSON(&body) // reason is optional',
        'if err := BindOptionalStrictJSON(c, &body); err != nil {\n\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid cancellation request"})\n\t\treturn\n\t}',
        count=1,
        label="optional cancellation body",
    )
    order = replace_exact(order, "c.ShouldBindJSON(&req)", "bindStrictJSON(c, &req)", count=1, label="order strict binder")

    old_pagination = '''\t// Parse pagination parameters
\tlimit := 20
\toffset := 0
\tif limitStr := c.Query("limit"); limitStr != "" {
\t\tif parsedLimit, err := parseIntParam(limitStr); err == nil && parsedLimit > 0 {
\t\t\tlimit = parsedLimit
\t\t}
\t}
\tif offsetStr := c.Query("offset"); offsetStr != "" {
\t\tif parsedOffset, err := parseIntParam(offsetStr); err == nil && parsedOffset >= 0 {
\t\t\toffset = parsedOffset
\t\t}
\t}
'''
    new_pagination = '''\t// Parse pagination parameters strictly; malformed or abusive values are not
\t// silently converted into defaults.
\tlimit, limitErr := ParseBoundedIntQuery(c, "limit", 20, 1, 100)
\toffset, offsetErr := ParseBoundedIntQuery(c, "offset", 0, 0, 1_000_000)
\tif limitErr != nil || offsetErr != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "limit or offset is invalid"})
\t\treturn
\t}
'''
    order = replace_exact(order, old_pagination, new_pagination, count=1, label="user order pagination")
    parser = '''// Helper function to parse int parameters
func parseIntParam(s string) (int, error) {
\tvar i int
\t_, err := fmt.Sscanf(s, "%d", &i)
\treturn i, err
}
'''
    order = replace_exact(order, parser, "", count=1, label="prefix integer parser")
    write(order_path, order)

    admin_path = "backend/internal/interfaces/http/handlers/admin_handler.go"
    admin = read(admin_path)
    admin = replace_exact(admin, "c.ShouldBindJSON(&req)", "bindStrictJSON(c, &req)", count=5, label="legacy admin binders")
    write(admin_path, admin)


def update_optional_refresh_bodies() -> None:
    replacement = '''if err := BindOptionalStrictJSON(c, &req); err != nil {
\t\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "invalid refresh request"})
\t\t\treturn
\t\t}'''
    for path in (
        "backend/internal/interfaces/http/handlers/admin_handler_extended.go",
        "backend/internal/interfaces/http/handlers/auth_handler.go",
        "backend/internal/interfaces/http/handlers/organizer_handler.go",
    ):
        content = read(path)
        content = replace_exact(content, "_ = bindStrictJSON(c, &req)", replacement, count=1, label=f"optional refresh body {path}")
        write(path, content)


def update_pagination_pairs() -> None:
    pattern = re.compile(
        r'(?P<indent>\t+)page, _ := strconv\.Atoi\(c\.DefaultQuery\("page", "1"\)\)\n'
        r'(?P=indent)limit, _ := strconv\.Atoi\(c\.DefaultQuery\("limit", "(?P<default>\d+)"\)\)'
    )

    def replacement(match: re.Match[str]) -> str:
        indent = match.group("indent")
        default = match.group("default")
        return (
            f'{indent}page, pageParseErr := ParseBoundedIntQuery(c, "page", 1, 1, 1_000_000)\n'
            f'{indent}limit, limitParseErr := ParseBoundedIntQuery(c, "limit", {default}, 1, 1_000)\n'
            f'{indent}if pageParseErr != nil || limitParseErr != nil {{\n'
            f'{indent}\tc.JSON(http.StatusBadRequest, gin.H{{"error": "page or limit is invalid"}})\n'
            f'{indent}\treturn\n'
            f'{indent}}}'
        )

    total = 0
    for path, expected in (
        ("backend/internal/interfaces/http/handlers/admin_handler_extended.go", 7),
        ("backend/internal/interfaces/http/handlers/scanner_handler.go", 1),
    ):
        content = read(path)
        content, count = pattern.subn(replacement, content)
        if count != expected:
            raise RuntimeError(f"pagination pairs {path}: expected {expected}, found {count}")
        total += count
        write(path, content)
    if total != 8:
        raise RuntimeError(f"pagination total: expected 8, found {total}")


def update_server_raw_bodies() -> None:
    path = "backend/internal/interfaces/http/server/server.go"
    content = read(path)
    old = '''func (s *Server) handleCreateOrder(c *gin.Context) {
\t// Waiting-room admission gate. For events flagged high-demand by an admin, a buyer must
\t// hold a valid entry token (issued when the queue admits them) to create an order. We
\t// peek the request body for the event id, then restore it so the real handler can re-read.
\tif body, err := io.ReadAll(c.Request.Body); err == nil {
\t\tc.Request.Body = io.NopCloser(strings.NewReader(string(body)))
\t\tvar peek struct {
\t\t\tEventID string `json:"event_id"`
\t\t}
\t\t_ = json.Unmarshal(body, &peek)
\t\tif peek.EventID != "" && s.waitingRoom.Enabled(c.Request.Context(), peek.EventID) {
\t\t\tuidVal, _ := c.Get("user_id")
\t\t\tuid, _ := uidVal.(string)
\t\t\tif !s.waitingRoom.ValidateToken(c.GetHeader("X-Queue-Token"), peek.EventID, uid) {
\t\t\t\tc.JSON(http.StatusForbidden, gin.H{
\t\t\t\t\t"success": false,
\t\t\t\t\t"code":    "QUEUE_REQUIRED",
\t\t\t\t\t"message": "This event is in high demand. Please join the waiting room to continue.",
\t\t\t\t})
\t\t\t\treturn
\t\t\t}
\t\t}
\t}
\ts.orderHandler.CreateOrder(c)
}
'''
    new = '''func (s *Server) handleCreateOrder(c *gin.Context) {
\t// Waiting-room admission gate. Read the request once through the shared
\t// bounded reader, validate the peek JSON, then restore it for strict decoding.
\tbody, err := handlers.ReadBoundedBody(c, handlers.DefaultJSONBodyLimit)
\tif err != nil {
\t\tc.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "order request is too large or unreadable"})
\t\treturn
\t}
\tc.Request.Body = io.NopCloser(strings.NewReader(string(body)))
\tvar peek struct {
\t\tEventID string `json:"event_id"`
\t}
\tif len(body) > 0 {
\t\tif err := json.Unmarshal(body, &peek); err != nil {
\t\t\tc.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid order request"})
\t\t\treturn
\t\t}
\t}
\tif peek.EventID != "" && s.waitingRoom.Enabled(c.Request.Context(), peek.EventID) {
\t\tuidVal, _ := c.Get("user_id")
\t\tuid, _ := uidVal.(string)
\t\tif !s.waitingRoom.ValidateToken(c.GetHeader("X-Queue-Token"), peek.EventID, uid) {
\t\t\tc.JSON(http.StatusForbidden, gin.H{
\t\t\t\t"success": false,
\t\t\t\t"code":    "QUEUE_REQUIRED",
\t\t\t\t"message": "This event is in high demand. Please join the waiting room to continue.",
\t\t\t})
\t\t\treturn
\t\t}
\t}
\ts.orderHandler.CreateOrder(c)
}
'''
    content = replace_exact(content, old, new, count=1, label="bounded order peek")
    content = replace_exact(
        content,
        "body, err := io.ReadAll(c.Request.Body)",
        "body, err := handlers.ReadBoundedBody(c, handlers.WebhookBodyLimit)",
        count=2,
        label="bounded webhook bodies",
    )
    write(path, content)


def update_upload_boundary() -> None:
    path = "backend/internal/interfaces/http/handlers/upload_handler.go"
    content = read(path)
    content = replace_exact(content, '"net/http"\n', '"errors"\n\t"net/http"\n', count=1, label="upload errors import")
    content = replace_exact(
        content,
        "func (h *UploadHandler) UploadMedia(c *gin.Context) {\n\tfileHeader, err := c.FormFile(\"file\")",
        "const multipartEnvelopeAllowance int64 = 1 * 1024 * 1024\n\nfunc (h *UploadHandler) UploadMedia(c *gin.Context) {\n\tc.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, storage.MaxVideoSize+multipartEnvelopeAllowance)\n\tfileHeader, err := c.FormFile(\"file\")",
        count=1,
        label="multipart request cap",
    )
    old_error = '''\tif err != nil {
\t\tc.JSON(http.StatusBadRequest, gin.H{
\t\t\t"success": false,
\t\t\t"error":   "No file provided",
\t\t\t"message": "Include a 'file' field in your multipart/form-data request",
\t\t})
\t\treturn
\t}
'''
    new_error = '''\tif err != nil {
\t\tvar maxErr *http.MaxBytesError
\t\tif errors.As(err, &maxErr) {
\t\t\tc.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "error": "Upload exceeds the maximum request size"})
\t\t\treturn
\t\t}
\t\tc.JSON(http.StatusBadRequest, gin.H{
\t\t\t"success": false,
\t\t\t"error":   "No file provided",
\t\t\t"message": "Include a 'file' field in your multipart/form-data request",
\t\t})
\t\treturn
\t}
'''
    content = replace_exact(content, old_error, new_error, count=1, label="multipart max error")
    write(path, content)


def main() -> None:
    update_common()
    update_permissive_binders()
    update_optional_refresh_bodies()
    update_pagination_pairs()
    update_server_raw_bodies()
    update_upload_boundary()
    print("endpoint validation batch 1 applied")


if __name__ == "__main__":
    main()
