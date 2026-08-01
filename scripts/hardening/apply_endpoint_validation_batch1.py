#!/usr/bin/env python3
"""Bound refresh credentials from every transport and optional cancellation text."""

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def replace_once(text: str, old: str, new: str, label: str) -> str:
    count = text.count(old)
    if count != 1:
        raise RuntimeError(f"{label}: expected 1 occurrence, found {count}")
    return text.replace(old, new)


# The historical gated runner has a following step that makes ReadBoundedBody's
# local limited reader explicit. Recreate its expected input, then that step
# deterministically restores the current safe implementation.
common_path = ROOT / "backend/internal/interfaces/http/handlers/common.go"
common = common_path.read_text(encoding="utf-8")
common = replace_once(
    common,
    '''\tlimitedBody := http.MaxBytesReader(c.Writer, c.Request.Body, limit)
\tc.Request.Body = limitedBody
\treturn io.ReadAll(limitedBody)''',
    '''\tc.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
\treturn io.ReadAll(c.Request.Body)''',
    "bounded-reader runner compatibility",
)
common_path.write_text(common, encoding="utf-8")

admin_path = ROOT / "backend/internal/interfaces/http/handlers/admin_handler.go"
admin = admin_path.read_text(encoding="utf-8")
admin = replace_once(
    admin,
    'RefreshToken string `json:"refresh_token" binding:"required"`',
    'RefreshToken string `json:"refresh_token" binding:"required,min=32,max=8192"`',
    "legacy admin refresh bounds",
)
admin_path.write_text(admin, encoding="utf-8")

admin_ext_path = ROOT / "backend/internal/interfaces/http/handlers/admin_handler_extended.go"
admin_ext = admin_ext_path.read_text(encoding="utf-8")
admin_ext = replace_once(
    admin_ext,
    'RefreshToken string `json:"refresh_token"`',
    'RefreshToken string `json:"refresh_token" validate:"omitempty,min=32,max=8192"`',
    "admin refresh body bounds",
)
admin_ext = replace_once(
    admin_ext,
    '''\tif refreshToken == "" {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required"})
\t\treturn
\t}

\tresponse, err :=''',
    '''\tif len(refreshToken) < 32 || len(refreshToken) > 8192 {
\t\tClearAdminRefreshTokenCookie(c)
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "valid refresh token required"})
\t\treturn
\t}

\tresponse, err :=''',
    "admin refresh transport bounds",
)
admin_ext_path.write_text(admin_ext, encoding="utf-8")

organizer_path = ROOT / "backend/internal/interfaces/http/handlers/organizer_handler.go"
organizer = organizer_path.read_text(encoding="utf-8")
organizer = replace_once(
    organizer,
    'RefreshToken string `json:"refresh_token"`',
    'RefreshToken string `json:"refresh_token" validate:"omitempty,min=32,max=8192"`',
    "organizer refresh body bounds",
)
organizer = replace_once(
    organizer,
    '''\tif refreshToken == "" {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required"})
\t\treturn
\t}
\tresp, err :=''',
    '''\tif len(refreshToken) < 32 || len(refreshToken) > 8192 {
\t\tClearOrganizerRefreshTokenCookie(c)
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "valid refresh token required"})
\t\treturn
\t}
\tresp, err :=''',
    "organizer refresh transport bounds",
)
organizer_path.write_text(organizer, encoding="utf-8")

auth_path = ROOT / "backend/internal/interfaces/http/handlers/auth_handler.go"
auth = auth_path.read_text(encoding="utf-8")
auth = replace_once(
    auth,
    '''\tif refreshToken == "" {
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "refresh token required — send in cookie or body"})
\t\treturn
\t}

\tresponse, err :=''',
    '''\tif len(refreshToken) < 32 || len(refreshToken) > 8192 {
\t\tClearUserRefreshTokenCookie(c)
\t\tc.JSON(http.StatusUnauthorized, gin.H{"error": "valid refresh token required — send in cookie or body"})
\t\treturn
\t}

\tresponse, err :=''',
    "buyer refresh transport bounds",
)
auth_path.write_text(auth, encoding="utf-8")

order_path = ROOT / "backend/internal/interfaces/http/handlers/order_handler.go"
order = order_path.read_text(encoding="utf-8")
order = replace_once(
    order,
    'Reason string `json:"reason"`',
    'Reason string `json:"reason" validate:"omitempty,max=500"`',
    "cancellation reason bound",
)
order_path.write_text(order, encoding="utf-8")

print("refresh and cancellation bounds applied")
