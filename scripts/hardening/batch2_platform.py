#!/usr/bin/env python3
from __future__ import annotations

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def read(path: str) -> str:
    return (ROOT / path).read_text()


def write(path: str, content: str) -> None:
    target = ROOT / path
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_text(content)


def replace_once(path: str, old: str, new: str) -> None:
    text = read(path)
    count = text.count(old)
    if count != 1:
        raise RuntimeError(f"{path}: expected exactly one match, found {count}: {old[:120]!r}")
    write(path, text.replace(old, new, 1))


def replace_at_least_once(path: str, old: str, new: str) -> None:
    text = read(path)
    if old not in text:
        raise RuntimeError(f"{path}: required text not found: {old[:120]!r}")
    write(path, text.replace(old, new))


# ---------------------------------------------------------------------------
# 1. Controlled admin creation endpoint.
# ---------------------------------------------------------------------------
handler_path = "backend/internal/interfaces/http/handlers/admin_handler_extended.go"
handler = read(handler_path)
marker = "\n// GetOrganizers returns a list of all organizers\n"
if "func (h *AdminHandlerExtended) CreateAdminUser(" not in handler:
    method = r'''
// CreateAdminUser creates a new privileged portal account. The route is restricted
// to a super-admin and the account is forced through the normal password-strength
// validation and first-login password-change controls.
func (h *AdminHandlerExtended) CreateAdminUser(c *gin.Context) {
	var req admin.CreateAdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid admin account request"})
		return
	}
	if err := validateStruct(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "validation failed", "details": err.Error()})
		return
	}

	response, err := h.adminAuthService.CreateAdmin(c.Request.Context(), &req)
	if err != nil {
		handleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"success": true, "data": response})
}
'''
    if marker not in handler:
        raise RuntimeError("admin handler insertion marker missing")
    handler = handler.replace(marker, method + marker, 1)
    write(handler_path, handler)

server_path = "backend/internal/interfaces/http/server/server.go"
server = read(server_path)
old_admin_route = '\t\t\t\t\tadminMgmt.GET("/admin-users", s.adminHandler.GetAdminUsers)\n'
new_admin_route = old_admin_route + '\t\t\t\t\tadminMgmt.POST("/admin-users", s.rbacMiddleware.RequireRole(entities.AdminRoleSuperAdmin), s.adminHandler.CreateAdminUser)\n'
if 'adminMgmt.POST("/admin-users"' not in server:
    if old_admin_route not in server:
        raise RuntimeError("admin management route marker missing")
    server = server.replace(old_admin_route, new_admin_route, 1)

# ---------------------------------------------------------------------------
# 2. Separate signing secrets for user/admin/organizer/scanner/waiting-room JWTs.
# ---------------------------------------------------------------------------
if 'userJWTSecret := principalJWTSecret(' not in server:
    marker = '\t// Initialize services\n'
    secret_block = '''\t// Separate signing domains prevent compromise of one principal type from\n\t// becoming a universal token-forging capability. Development/test may fall\n\t// back to JWT_SECRET; production-like environments require each value.\n\tuserJWTSecret := principalJWTSecret("JWT_USER_SECRET", config.JWTSecret)\n\tadminJWTSecret := principalJWTSecret("JWT_ADMIN_SECRET", config.JWTSecret)\n\tscannerJWTSecret := principalJWTSecret("JWT_SCANNER_SECRET", config.JWTSecret)\n\torganizerJWTSecret := principalJWTSecret("JWT_ORGANIZER_SECRET", config.JWTSecret)\n\twaitingRoomJWTSecret := principalJWTSecret("JWT_WAITING_ROOM_SECRET", config.JWTSecret)\n\n'''
    if marker not in server:
        raise RuntimeError("server service marker missing")
    server = server.replace(marker, marker + secret_block, 1)

    replacements = [
        ('jwtService := jwt.NewJWTServiceWithAudience(\n\t\tconfig.JWTSecret,', 'jwtService := jwt.NewJWTServiceWithAudience(\n\t\tuserJWTSecret,'),
        ('adminJWTService := jwt.NewJWTServiceWithAudience(\n\t\tconfig.JWTSecret,', 'adminJWTService := jwt.NewJWTServiceWithAudience(\n\t\tadminJWTSecret,'),
        ('scannerJWTService := jwt.NewJWTServiceWithAudience(\n\t\tconfig.JWTSecret,', 'scannerJWTService := jwt.NewJWTServiceWithAudience(\n\t\tscannerJWTSecret,'),
        ('organizerJWTService := jwt.NewJWTServiceWithAudience(\n\t\tconfig.JWTSecret,', 'organizerJWTService := jwt.NewJWTServiceWithAudience(\n\t\torganizerJWTSecret,'),
        ('waitingroom.New(redisClient, cfg, config.JWTSecret)', 'waitingroom.New(redisClient, cfg, waitingRoomJWTSecret)'),
    ]
    for old, new in replacements:
        if old not in server:
            raise RuntimeError(f"JWT replacement marker missing: {old}")
        server = server.replace(old, new, 1)

    helper_marker = '\nfunc envSecondsDuration('
    helper = '''
func principalJWTSecret(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

'''
    if helper_marker not in server:
        raise RuntimeError("JWT helper insertion marker missing")
    server = server.replace(helper_marker, '\n' + helper + 'func envSecondsDuration(', 1)

# ---------------------------------------------------------------------------
# 3. Browser CSRF protection for cookie-authenticated refresh/logout routes.
# ---------------------------------------------------------------------------
csrf_file = r'''package middleware

import (
	"crypto/subtle"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
)

// BrowserCSRFCookieGuard applies origin validation and a double-submit token to
// endpoints that authenticate through a refresh-token cookie. Non-browser API
// clients that do not send the cookie remain compatible with JSON/header tokens.
func BrowserCSRFCookieGuard(allowedOrigins, environment, refreshCookie, csrfCookie string) gin.HandlerFunc {
	allowed := parseAllowedOrigins(allowedOrigins, environment)
	return func(c *gin.Context) {
		_, hasRefreshCookie := c.Cookie(refreshCookie)
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if !hasRefreshCookie && origin == "" {
			c.Next()
			return
		}
		if origin == "" || !allowed[origin] {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "untrusted browser origin"})
			return
		}
		cookieToken, err := c.Cookie(csrfCookie)
		headerToken := c.GetHeader("X-CSRF-Token")
		if err != nil || cookieToken == "" || headerToken == "" ||
			subtle.ConstantTimeCompare([]byte(cookieToken), []byte(headerToken)) != 1 {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "invalid CSRF token"})
			return
		}
		c.Header("Vary", "Origin")
		c.Next()
	}
}

func parseAllowedOrigins(configured, environment string) map[string]bool {
	out := map[string]bool{}
	for _, raw := range strings.Split(configured, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "*" {
			continue
		}
		if parsed, err := url.Parse(raw); err == nil && parsed.Scheme != "" && parsed.Host != "" {
			out[parsed.Scheme+"://"+parsed.Host] = true
		}
	}
	if len(out) == 0 && (environment == "development" || environment == "test" || environment == "sandbox") {
		for _, origin := range []string{"http://localhost:3000", "http://127.0.0.1:3000", "http://localhost:5173"} {
			out[origin] = true
		}
	}
	return out
}
'''
write("backend/internal/interfaces/http/middleware/csrf.go", csrf_file)

csrf_cookie_file = r'''package handlers

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	userCSRFCookieName      = "user_csrf_token"
	adminCSRFCookieName     = "admin_csrf_token"
	organizerCSRFCookieName = "organizer_csrf_token"
)

func setCSRFCookie(c *gin.Context, name string) {
	buffer := make([]byte, 32)
	if _, err := rand.Read(buffer); err != nil {
		panic("unable to generate CSRF token")
	}
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	sameSite := http.SameSiteStrictMode
	if isHTTPS && isCrossOriginRequest(c) {
		sameSite = http.SameSiteNoneMode
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: base64.RawURLEncoding.EncodeToString(buffer), Path: "/",
		MaxAge: int((7 * 24 * time.Hour).Seconds()), HttpOnly: false,
		Secure: isHTTPS, SameSite: sameSite,
	})
}

func clearCSRFCookie(c *gin.Context, name string) {
	isHTTPS := c.GetHeader("X-Forwarded-Proto") == "https" || c.Request.TLS != nil
	http.SetCookie(c.Writer, &http.Cookie{
		Name: name, Value: "", Path: "/", MaxAge: -1, Expires: time.Unix(1, 0),
		HttpOnly: false, Secure: isHTTPS, SameSite: http.SameSiteStrictMode,
	})
}

func UserCSRFCookieName() string { return userCSRFCookieName }
func AdminCSRFCookieName() string { return adminCSRFCookieName }
func OrganizerCSRFCookieName() string { return organizerCSRFCookieName }
'''
write("backend/internal/interfaces/http/handlers/csrf_cookie.go", csrf_cookie_file)

# User refresh cookie issues/rotates a user CSRF token.
auth_handler_path = "backend/internal/interfaces/http/handlers/auth_handler.go"
auth_handler = read(auth_handler_path)
needle = '\thttp.SetCookie(c.Writer, &http.Cookie{\n\t\tName:     "refresh_token",'
if 'setCSRFCookie(c, userCSRFCookieName)' not in auth_handler:
    idx = auth_handler.find(needle)
    if idx < 0:
        raise RuntimeError("user refresh cookie marker missing")
    # Insert after the full cookie block by targeting the exact tail.
    tail = '\t\tSameSite: sameSite,\n\t})\n}\n\nfunc isCrossOriginRequest'
    repl = '\t\tSameSite: sameSite,\n\t})\n\tsetCSRFCookie(c, userCSRFCookieName)\n}\n\nfunc isCrossOriginRequest'
    if tail not in auth_handler:
        raise RuntimeError("user refresh cookie tail missing")
    auth_handler = auth_handler.replace(tail, repl, 1)
    write(auth_handler_path, auth_handler)

portal_cookie_path = "backend/internal/interfaces/http/handlers/portal_session_cookies.go"
portal = read(portal_cookie_path)
if 'setCSRFCookie(c, csrfCookieNameForRefreshCookie(name))' not in portal:
    old = '\t\tSameSite: sameSite,\n\t})\n}\n\nfunc clearPortalRefreshTokenCookie'
    new = '\t\tSameSite: sameSite,\n\t})\n\tsetCSRFCookie(c, csrfCookieNameForRefreshCookie(name))\n}\n\nfunc clearPortalRefreshTokenCookie'
    if old not in portal:
        raise RuntimeError("portal cookie set tail missing")
    portal = portal.replace(old, new, 1)
    old_clear = '\t\tSameSite: sameSite,\n\t})\n}\n\nfunc readPortalRefreshToken'
    new_clear = '\t\tSameSite: sameSite,\n\t})\n\tclearCSRFCookie(c, csrfCookieNameForRefreshCookie(name))\n}\n\nfunc csrfCookieNameForRefreshCookie(name string) string {\n\tif name == adminRefreshCookieName {\n\t\treturn adminCSRFCookieName\n\t}\n\treturn organizerCSRFCookieName\n}\n\nfunc readPortalRefreshToken'
    if old_clear not in portal:
        raise RuntimeError("portal cookie clear tail missing")
    portal = portal.replace(old_clear, new_clear, 1)
    write(portal_cookie_path, portal)

# Route guards.
if 'BrowserCSRFCookieGuard(' not in server:
    route_replacements = {
        'auth.POST("/refresh", s.authHandler.RefreshToken)': 'auth.POST("/refresh", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "refresh_token", handlers.UserCSRFCookieName()), s.authHandler.RefreshToken)',
        'auth.POST("/logout", s.handleUserLogout)': 'auth.POST("/logout", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "refresh_token", handlers.UserCSRFCookieName()), s.handleUserLogout)',
        'organizerAuth.POST("/logout", s.handleOrganizerPortalLogout)': 'organizerAuth.POST("/logout", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "organizer_refresh_token", handlers.OrganizerCSRFCookieName()), s.handleOrganizerPortalLogout)',
        'organizerAuth.POST("/refresh", s.organizerHandler.RefreshToken)': 'organizerAuth.POST("/refresh", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "organizer_refresh_token", handlers.OrganizerCSRFCookieName()), s.organizerHandler.RefreshToken)',
        'adminAuth.POST("/refresh", s.adminHandler.RefreshToken)': 'adminAuth.POST("/refresh", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", handlers.AdminCSRFCookieName()), s.adminHandler.RefreshToken)',
        'adminAuthProtected.POST("/logout", s.handleAdminPortalLogout)': 'adminAuthProtected.POST("/logout", middleware.BrowserCSRFCookieGuard(s.config.CORSAllowedOrigins, s.config.Environment, "admin_refresh_token", handlers.AdminCSRFCookieName()), s.handleAdminPortalLogout)',
    }
    for old, new in route_replacements.items():
        if old not in server:
            raise RuntimeError(f"CSRF route marker missing: {old}")
        server = server.replace(old, new, 1)

# User logout clears the matching CSRF cookie.
logout_marker = '\t})\n\tc.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})\n}\n\nfunc (s *Server) handleLive'
if 'clearCSRFCookie(c, handlers.UserCSRFCookieName())' not in server:
    logout_new = '\t})\n\thandlers.ClearUserCSRFCookie(c)\n\tc.JSON(http.StatusOK, gin.H{"success": true, "message": "logged out"})\n}\n\nfunc (s *Server) handleLive'
    if logout_marker not in server:
        raise RuntimeError("user logout marker missing")
    server = server.replace(logout_marker, logout_new, 1)

# Export a user CSRF clear helper.
csrf_cookie = read("backend/internal/interfaces/http/handlers/csrf_cookie.go")
if 'func ClearUserCSRFCookie' not in csrf_cookie:
    csrf_cookie += '\nfunc ClearUserCSRFCookie(c *gin.Context) { clearCSRFCookie(c, userCSRFCookieName) }\n'
    write("backend/internal/interfaces/http/handlers/csrf_cookie.go", csrf_cookie)

# Frontend sends the correct double-submit token, including the direct refresh call.
api_path = "uduxpass-web/src/api/index.ts"
api = read(api_path)
if 'function csrfTokenForPrincipal' not in api:
    marker = 'function tokenForPrincipal(principal: Principal): string | null {'
    helper = '''function cookieValue(name: string): string | null {
  if (typeof document === "undefined") return null;
  const prefix = `${encodeURIComponent(name)}=`;
  for (const part of document.cookie.split(";")) {
    const trimmed = part.trim();
    if (trimmed.startsWith(prefix)) return decodeURIComponent(trimmed.slice(prefix.length));
  }
  return null;
}

function csrfTokenForPrincipal(principal: Principal): string | null {
  return cookieValue(`${principal}_csrf_token`);
}

'''
    if marker not in api:
        raise RuntimeError("frontend token helper marker missing")
    api = api.replace(marker, helper + marker, 1)
    old_direct = '{ withCredentials: true, headers: { "Content-Type": "application/json" } },'
    new_direct = '{ withCredentials: true, headers: { "Content-Type": "application/json", ...(csrfTokenForPrincipal(principal) ? { "X-CSRF-Token": csrfTokenForPrincipal(principal)! } : {}) } },'
    if old_direct not in api:
        raise RuntimeError("direct refresh headers marker missing")
    api = api.replace(old_direct, new_direct, 1)
    old_interceptor = '  if (token) config.headers.Authorization = `Bearer ${token}`;\n  return config;'
    new_interceptor = '  if (token) config.headers.Authorization = `Bearer ${token}`;\n  const csrfToken = csrfTokenForPrincipal(principal);\n  if (csrfToken) config.headers["X-CSRF-Token"] = csrfToken;\n  return config;'
    if old_interceptor not in api:
        raise RuntimeError("frontend interceptor marker missing")
    api = api.replace(old_interceptor, new_interceptor, 1)
    write(api_path, api)

# ---------------------------------------------------------------------------
# 4. Broad privileged mutation audit trail (no request bodies/secrets captured).
# ---------------------------------------------------------------------------
audit_file = r'''package middleware

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type auditExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// AdminMutationAudit writes a durable, redacted record for every successful
// privileged mutation. It intentionally records metadata only; request bodies may
// contain passwords, tokens, personal information or payment details.
func AdminMutationAudit(db auditExecutor) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		started := time.Now().UTC()
		c.Next()
		if c.Writer.Status() >= 400 || db == nil {
			return
		}
		adminID, ok := adminUUID(c)
		if !ok {
			return
		}
		details, _ := json.Marshal(map[string]any{
			"request_id": c.GetString("request_id"),
			"status": c.Writer.Status(),
			"duration_ms": time.Since(started).Milliseconds(),
		})
		resourceType, resourceID := auditResource(c)
		_, err := db.ExecContext(c.Request.Context(), `
			INSERT INTO admin_activity_log
				(admin_id, action, resource_type, resource_id, details, ip_address, user_agent, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())`,
			adminID, c.Request.Method+" "+c.FullPath(), resourceType, resourceID,
			details, c.ClientIP(), c.GetHeader("User-Agent"),
		)
		if err != nil {
			log.Printf("[security-audit] failed to persist admin mutation audit: %v", err)
		}
	}
}

func adminUUID(c *gin.Context) (uuid.UUID, bool) {
	value, ok := c.Get("admin_id")
	if !ok { return uuid.Nil, false }
	switch v := value.(type) {
	case uuid.UUID:
		return v, true
	case string:
		id, err := uuid.Parse(v); return id, err == nil
	default:
		return uuid.Nil, false
	}
}

func auditResource(c *gin.Context) (string, any) {
	path := strings.TrimPrefix(c.FullPath(), "/v1/admin/")
	resource := strings.Split(path, "/")[0]
	for _, key := range []string{"id", "eventId", "tier_id"} {
		if raw := c.Param(key); raw != "" {
			if id, err := uuid.Parse(raw); err == nil { return resource, id }
		}
	}
	return resource, nil
}
'''
write("backend/internal/interfaces/http/middleware/admin_mutation_audit.go", audit_file)
if 'AdminMutationAudit(s.dbManager.GetDB())' not in server:
    old = '\t\t\tadminProtected := admin.Group("")\n\t\t\tadminProtected.Use(s.adminAuthMiddleware())\n'
    new = old + '\t\t\tadminProtected.Use(middleware.AdminMutationAudit(s.dbManager.GetDB()))\n'
    if old not in server:
        raise RuntimeError("admin protected group marker missing")
    server = server.replace(old, new, 1)

# ---------------------------------------------------------------------------
# 5. Production-like defaults and staging guard.
# ---------------------------------------------------------------------------
main_path = "backend/cmd/main.go"
main = read(main_path)
main = main.replace('if envBoolDefault("ENABLE_SCHEMA_REPAIR", true) {', 'if envBoolDefault("ENABLE_SCHEMA_REPAIR", environment == "development" || environment == "test") {', 1)
main = main.replace('if envBoolDefault("SEED_DEMO_DATA", true) {', 'if envBoolDefault("SEED_DEMO_DATA", environment == "development" || environment == "test") {', 1)
# JWT_SECRET is a development fallback only; production-like safety is enforced by
# the per-principal guard.
old_jwt = '''\tjwtSecret := os.Getenv("JWT_SECRET")
\tif jwtSecret == "" {
\t\tif environment == "production" {
\t\t\tlog.Fatal("JWT_SECRET must be set in production")
\t\t}
\t\tjwtSecret = "uduxpass-development-only-secret"
\t}
'''
new_jwt = '''\tjwtSecret := os.Getenv("JWT_SECRET")
\tif jwtSecret == "" {
\t\tjwtSecret = "uduxpass-development-only-secret"
\t}
'''
if old_jwt in main:
    main = main.replace(old_jwt, new_jwt, 1)
write(main_path, main)

prod_path = "backend/cmd/production_guard.go"
prod = read(prod_path)
if 'JWT_USER_SECRET' not in prod:
    after = '''\tjwtSecret := require("JWT_SECRET")
\tif jwtSecret != "" && len(jwtSecret) < 32 {
\t\terrors = append(errors, "JWT_SECRET must be at least 32 characters")
\t}
'''
    block = '''\tjwtSecret := strings.TrimSpace(getenv("JWT_SECRET"))
\tif jwtSecret != "" && len(jwtSecret) < 32 {
\t\terrors = append(errors, "JWT_SECRET must be at least 32 characters when configured")
\t}
\tjwtDomains := map[string]string{
\t\t"JWT_USER_SECRET": require("JWT_USER_SECRET"),
\t\t"JWT_ADMIN_SECRET": require("JWT_ADMIN_SECRET"),
\t\t"JWT_SCANNER_SECRET": require("JWT_SCANNER_SECRET"),
\t\t"JWT_ORGANIZER_SECRET": require("JWT_ORGANIZER_SECRET"),
\t\t"JWT_WAITING_ROOM_SECRET": require("JWT_WAITING_ROOM_SECRET"),
\t}
\tseenJWTSecrets := map[string]string{}
\tfor name, value := range jwtDomains {
\t\tif value == "" { continue }
\t\tif len(value) < 32 { errors = append(errors, name+" must be at least 32 characters") }
\t\tif previous, exists := seenJWTSecrets[value]; exists {
\t\t\terrors = append(errors, name+" must be different from "+previous)
\t\t} else { seenJWTSecrets[value] = name }
\t}
'''
    if after not in prod:
        raise RuntimeError("production JWT guard marker missing")
    prod = prod.replace(after, block, 1)

# Production/staging payment-mode split and guard activation.
prod = prod.replace('if !strings.EqualFold(strings.TrimSpace(getenv("PAYSTACK_MODE")), "live") {\n\t\terrors = append(errors, "PAYSTACK_MODE must be live in production")\n\t}', '''environment := strings.ToLower(strings.TrimSpace(getenv("ENV")))
\tisProduction := environment == "production"
\tif isProduction && !strings.EqualFold(strings.TrimSpace(getenv("PAYSTACK_MODE")), "live") {
\t\terrors = append(errors, "PAYSTACK_MODE must be live in production")
\t}
\tif !isProduction && !strings.EqualFold(strings.TrimSpace(getenv("PAYSTACK_MODE")), "test") {
\t\terrors = append(errors, "PAYSTACK_MODE must be test in staging")
\t}''', 1)
prod = prod.replace('if paystackSecret != "" && !strings.HasPrefix(paystackSecret, "sk_live_") {\n\t\terrors = append(errors, "PAYSTACK_SECRET_KEY must be a live key in production")\n\t}', 'if paystackSecret != "" && isProduction && !strings.HasPrefix(paystackSecret, "sk_live_") {\n\t\terrors = append(errors, "PAYSTACK_SECRET_KEY must be a live key in production")\n\t}', 1)
prod = prod.replace('if paystackPublic != "" && !strings.HasPrefix(paystackPublic, "pk_live_") {\n\t\terrors = append(errors, "PAYSTACK_PUBLIC_KEY must be a live key in production")\n\t}', 'if paystackPublic != "" && isProduction && !strings.HasPrefix(paystackPublic, "pk_live_") {\n\t\terrors = append(errors, "PAYSTACK_PUBLIC_KEY must be a live key in production")\n\t}', 1)
prod = prod.replace('if !strings.EqualFold(strings.TrimSpace(getenv("MOMO_ENVIRONMENT")), "production") {\n\t\terrors = append(errors, "MOMO_ENVIRONMENT must be production")\n\t}', '''if isProduction && !strings.EqualFold(strings.TrimSpace(getenv("MOMO_ENVIRONMENT")), "production") {
\t\terrors = append(errors, "MOMO_ENVIRONMENT must be production")
\t}
\tif !isProduction && !strings.EqualFold(strings.TrimSpace(getenv("MOMO_ENVIRONMENT")), "sandbox") {
\t\terrors = append(errors, "MOMO_ENVIRONMENT must be sandbox in staging")
\t}''', 1)
prod = prod.replace('if !strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") {\n\t\treturn\n\t}', 'environment := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))\n\tif environment != "production" && environment != "staging" {\n\t\treturn\n\t}', 1)
write(prod_path, prod)

# Tests receive separated secrets and explicit ENV.
test_path = "backend/cmd/production_guard_test.go"
test = read(test_path)
if '"JWT_USER_SECRET"' not in test:
    old = '\t\t"JWT_SECRET":                 strings.Repeat("a", 64),\n'
    new = '''\t\t"ENV":                        "production",
\t\t"JWT_SECRET":                 strings.Repeat("z", 64),
\t\t"JWT_USER_SECRET":            strings.Repeat("a", 64),
\t\t"JWT_ADMIN_SECRET":           strings.Repeat("b", 64),
\t\t"JWT_SCANNER_SECRET":         strings.Repeat("c", 64),
\t\t"JWT_ORGANIZER_SECRET":       strings.Repeat("d", 64),
\t\t"JWT_WAITING_ROOM_SECRET":    strings.Repeat("e", 64),
'''
    if old not in test:
        raise RuntimeError("production guard test env marker missing")
    test = test.replace(old, new, 1)
    test += r'''

func TestStagingConfigUsesSandboxPaymentModesButKeepsSecurityControls(t *testing.T) {
	values := validProductionEnvironment()
	values["ENV"] = "staging"
	values["PAYSTACK_MODE"] = "test"
	values["PAYSTACK_SECRET_KEY"] = "sk_test_example"
	values["PAYSTACK_PUBLIC_KEY"] = "pk_test_example"
	values["MOMO_ENVIRONMENT"] = "sandbox"
	if errors := productionConfigErrors(getter(values)); len(errors) != 0 {
		t.Fatalf("expected secure staging configuration, got %v", errors)
	}
}

func TestProductionConfigRejectsSharedPrincipalSigningSecrets(t *testing.T) {
	values := validProductionEnvironment()
	values["JWT_ADMIN_SECRET"] = values["JWT_USER_SECRET"]
	errors := strings.Join(productionConfigErrors(getter(values)), "\n")
	if !strings.Contains(errors, "JWT_ADMIN_SECRET must be different from JWT_USER_SECRET") &&
		!strings.Contains(errors, "JWT_USER_SECRET must be different from JWT_ADMIN_SECRET") {
		t.Fatalf("expected duplicate signing secret to be rejected, got %s", errors)
	}
}
'''
    write(test_path, test)

# Env documentation.
env_path = "backend/.env.example"
env = read(env_path)
if 'JWT_USER_SECRET=' not in env:
    marker = 'JWT_SECRET='
    pos = env.find(marker)
    if pos < 0:
        raise RuntimeError("env JWT marker missing")
    line_end = env.find('\n', pos)
    insertion = '''
# Separate signing domains (required in staging/production; use unique 32+ char values)
JWT_USER_SECRET=
JWT_ADMIN_SECRET=
JWT_SCANNER_SECRET=
JWT_ORGANIZER_SECRET=
JWT_WAITING_ROOM_SECRET=
'''
    env = env[:line_end+1] + insertion + env[line_end+1:]
    write(env_path, env)

write(server_path, server)
print("platform hardening codemod applied")
