#!/usr/bin/env python3
"""Wire already-reviewed remaining hardening controls into composition and CI."""

from pathlib import Path


def replace_once(text: str, old: str, new: str, label: str) -> str:
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{label}: expected one match, found {count}")
    return text.replace(old, new, 1)


def patch_server() -> None:
    path = Path("backend/internal/interfaces/http/server/server.go")
    text = path.read_text()
    text = replace_once(
        text,
        "\ts.router.Use(middleware.SecurityHeaders())\n\n\t// CORS middleware",
        "\ts.router.Use(middleware.SecurityHeaders())\n\n"
        "\t// Revoke refresh sessions before credential/account mutations. Failure is\n"
        "\t// fail-closed so old sessions cannot survive a sensitive change.\n"
        "\ts.router.Use(s.SessionRevocationBeforeAccountChange())\n\n"
        "\t// CORS middleware",
        "global session revocation middleware",
    )
    text = replace_once(
        text,
        '\t\t\tuser.PUT("/password", s.handleUpdatePassword)\n',
        '\t\t\tuser.PUT("/password", s.handleUpdatePassword)\n'
        '\t\t\tuser.POST("/sessions/revoke-all", middleware.BrowserCSRFCookieGuard('
        's.config.CORSAllowedOrigins, s.config.Environment, "refresh_token", '
        'handlers.UserCSRFCookieName()), s.handleUserLogoutAll)\n',
        "buyer logout-all route",
    )
    text = replace_once(
        text,
        '\t\t\t\tscannerProtected.POST("/logout", s.scannerHandler.Logout)\n',
        '\t\t\t\tscannerProtected.POST("/logout", s.scannerHandler.Logout)\n'
        '\t\t\t\tscannerProtected.POST("/logout-all", s.handleScannerLogoutAll)\n',
        "scanner logout-all route",
    )
    text = replace_once(
        text,
        '\t\t\t\torganizerProtected.POST("/auth/change-password", s.organizerHandler.ChangePassword)\n',
        '\t\t\t\torganizerProtected.POST("/auth/logout-all", middleware.BrowserCSRFCookieGuard('
        's.config.CORSAllowedOrigins, s.config.Environment, "organizer_refresh_token", '
        'handlers.OrganizerCSRFCookieName()), s.handleOrganizerLogoutAll)\n'
        '\t\t\t\torganizerProtected.POST("/auth/change-password", s.organizerHandler.ChangePassword)\n',
        "organizer logout-all route",
    )
    text = replace_once(
        text,
        '\t\t\t\tadminAuthProtected.POST("/logout", middleware.BrowserCSRFCookieGuard('
        's.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", '
        'handlers.AdminCSRFCookieName()), s.handleAdminPortalLogout)\n'
        '\t\t\t\tadminAuthProtected.POST("/change-password", s.handleAdminChangePassword)\n',
        '\t\t\t\tadminAuthProtected.POST("/logout", middleware.BrowserCSRFCookieGuard('
        's.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", '
        'handlers.AdminCSRFCookieName()), s.handleAdminPortalLogout)\n'
        '\t\t\t\tadminAuthProtected.POST("/logout-all", middleware.BrowserCSRFCookieGuard('
        's.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", '
        'handlers.AdminCSRFCookieName()), s.handleAdminLogoutAll)\n'
        '\t\t\t\tadminAuthProtected.POST("/change-password", s.handleAdminChangePassword)\n',
        "admin logout-all route",
    )
    text = replace_once(
        text,
        "\t\t\t\texportGroup.Use(s.rbacMiddleware.RequireAnyPermission(\n"
        "\t\t\t\t\tentities.PermissionReportsExport, entities.PermissionReportsGenerate,\n"
        "\t\t\t\t))\n\t\t\t\t{\n",
        "\t\t\t\texportGroup.Use(s.rbacMiddleware.RequireAnyPermission(\n"
        "\t\t\t\t\tentities.PermissionReportsExport, entities.PermissionReportsGenerate,\n"
        "\t\t\t\t))\n"
        "\t\t\t\texportGroup.Use(middleware.AdminSensitiveReadAudit(s.dbManager.GetDB()))\n"
        "\t\t\t\t{\n",
        "sensitive export audit",
    )
    path.write_text(text)


def patch_ci() -> None:
    path = Path(".github/workflows/ci.yml")
    text = path.read_text()
    audit_old = "npm audit --omit=dev --audit-level=high"
    if text.count(audit_old) != 2:
        raise SystemExit(
            f"full dependency audit: expected two production-only audits, found {text.count(audit_old)}"
        )
    text = text.replace(audit_old, "npm audit --audit-level=high")
    text = replace_once(
        text,
        "      - name: Backend log on failure\n"
        "        if: failure()\n"
        "        working-directory: backend\n"
        "        run: cat /tmp/uduxpass-backend.log || true\n",
        "      - name: Scan backend runtime log for private keys\n"
        "        if: always()\n"
        "        working-directory: backend\n"
        "        run: python3 ../scripts/security/scan_runtime_logs.py /tmp/uduxpass-backend.log\n\n"
        "      - name: Backend log on failure\n"
        "        if: failure()\n"
        "        working-directory: backend\n"
        "        run: cat /tmp/uduxpass-backend.log || true\n",
        "frontend runtime log scan",
    )
    text = replace_once(
        text,
        "      - name: Backend log on failure\n"
        "        if: failure()\n"
        "        run: cat /tmp/e2e-backend.log\n",
        "      - name: Scan backend runtime log for private keys\n"
        "        if: always()\n"
        "        run: python3 ../scripts/security/scan_runtime_logs.py /tmp/e2e-backend.log\n\n"
        "      - name: Backend log on failure\n"
        "        if: failure()\n"
        "        run: cat /tmp/e2e-backend.log\n",
        "full-stack runtime log scan",
    )
    path.write_text(text)


if __name__ == "__main__":
    patch_server()
    patch_ci()
