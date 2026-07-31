package middleware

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

// AdminMutationAudit records intent before a privileged mutation and
// outcome afterwards. Intent persistence is fail-closed: no mutation
// executes while its security evidence store is unavailable.
func AdminMutationAudit(db auditExecutor) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead || c.Request.Method == http.MethodOptions {
			c.Next()
			return
		}
		if db == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "security audit unavailable"})
			return
		}
		adminID, ok := adminUUID(c)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "administrator identity missing"})
			return
		}
		action := c.Request.Method + " " + c.FullPath()
		resourceType, resourceID := auditResource(c)
		requestID := c.GetString("request_id")
		started := time.Now().UTC()
		if err := appendAdminAudit(c.Request.Context(), db, adminID, action, resourceType, resourceID, map[string]any{
			"phase": "started", "request_id": requestID,
		}, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
			log.Printf("[security-audit] refusing mutation because intent audit failed: %v", err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "security audit unavailable"})
			return
		}

		c.Next()
		auditCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := appendAdminAudit(auditCtx, db, adminID, action, resourceType, resourceID, map[string]any{
			"phase": "completed", "request_id": requestID,
			"status": c.Writer.Status(), "duration_ms": time.Since(started).Milliseconds(),
		}, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
			log.Printf("[security-audit] CRITICAL completion audit failed request_id=%s: %v", requestID, err)
		}
	}
}

func appendAdminAudit(ctx context.Context, db auditExecutor, adminID uuid.UUID, action, resourceType string, resourceID any, details map[string]any, ipAddress, userAgent string) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `
		INSERT INTO admin_activity_log
			(admin_id, action, resource_type, resource_id, details, ip_address, user_agent, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NOW())`,
		adminID, action, resourceType, resourceID, encoded, boundedAuditValue(ipAddress, 128), boundedAuditValue(userAgent, 512),
	)
	return err
}

func boundedAuditValue(value string, limit int) string {
	if len(value) > limit {
		return value[:limit]
	}
	return value
}

func adminUUID(c *gin.Context) (uuid.UUID, bool) {
	value, ok := c.Get("admin_id")
	if !ok {
		return uuid.Nil, false
	}
	switch v := value.(type) {
	case uuid.UUID:
		return v, true
	case string:
		id, err := uuid.Parse(v)
		return id, err == nil
	default:
		return uuid.Nil, false
	}
}

func auditResource(c *gin.Context) (string, any) {
	path := strings.TrimPrefix(c.FullPath(), "/v1/admin/")
	resource := strings.Split(path, "/")[0]
	for _, key := range []string{"id", "eventId", "tier_id"} {
		if raw := c.Param(key); raw != "" {
			if id, err := uuid.Parse(raw); err == nil {
				return resource, id
			}
		}
	}
	return resource, nil
}
