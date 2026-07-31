package middleware

import (
	"context"
	"log"
	"net/http"
	"sort"
	"time"

	"github.com/gin-gonic/gin"
)

// AdminSensitiveReadAudit records access to privileged data exports. Unlike the
// mutation audit, this middleware is intended for explicitly selected GET routes
// whose response contains personal, financial, ticketing, or operational data.
// The intent write is fail-closed so data is never exported without durable
// evidence of who requested it.
func AdminSensitiveReadAudit(db auditExecutor) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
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
		queryKeys := make([]string, 0, len(c.Request.URL.Query()))
		for key := range c.Request.URL.Query() {
			queryKeys = append(queryKeys, key)
		}
		sort.Strings(queryKeys)
		started := time.Now().UTC()
		if err := appendAdminAudit(c.Request.Context(), db, adminID, action, resourceType, resourceID, map[string]any{
			"phase": "started", "request_id": requestID, "query_keys": queryKeys,
		}, c.ClientIP(), c.GetHeader("User-Agent")); err != nil {
			log.Printf("[security-audit] refusing sensitive read because intent audit failed: %v", err)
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
			log.Printf("[security-audit] CRITICAL sensitive-read completion audit failed request_id=%s: %v", requestID, err)
		}
	}
}
