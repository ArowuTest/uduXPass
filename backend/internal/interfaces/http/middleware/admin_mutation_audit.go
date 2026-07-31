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
			"request_id":  c.GetString("request_id"),
			"status":      c.Writer.Status(),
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
