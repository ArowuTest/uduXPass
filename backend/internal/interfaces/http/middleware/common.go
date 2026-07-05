package middleware

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"golang.org/x/time/rate"
)

// Logger creates a custom logger middleware
func Logger() gin.HandlerFunc {
	return gin.LoggerWithFormatter(func(param gin.LogFormatterParams) string {
		return fmt.Sprintf("%s - [%s] \"%s %s %s %d %s \"%s\" %s\"\n",
			param.ClientIP,
			param.TimeStamp.Format(time.RFC3339),
			param.Method,
			param.Path,
			param.Request.Proto,
			param.StatusCode,
			param.Latency,
			param.Request.UserAgent(),
			param.ErrorMessage,
		)
	})
}

// RequestID adds a unique request ID to each request
func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader("X-Request-ID")
		if requestID == "" {
			requestID = uuid.New().String()
		}

		c.Header("X-Request-ID", requestID)
		c.Set("request_id", requestID)
		c.Next()
	}
}

// RateLimit creates a rate limiting middleware
func RateLimit() gin.HandlerFunc {
	// Create a rate limiter: 100 requests per minute
	limiter := rate.NewLimiter(rate.Every(time.Minute/100), 100)

	return func(c *gin.Context) {
		if !limiter.Allow() {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":       "Rate limit exceeded",
				"retry_after": "60s",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// ipVisitor holds a per-IP rate limiter and its last-seen time for cleanup.
type ipVisitor struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// ipRateLimiters is a registry of per-IP limiters with periodic cleanup.
type ipRateLimiters struct {
	mu       sync.Mutex
	visitors map[string]*ipVisitor
	// eviction parameters
	evictAfter time.Duration
}

// newIPRateLimiters creates a new per-IP limiter registry and starts a cleanup goroutine.
func newIPRateLimiters(evictAfter time.Duration) *ipRateLimiters {
	rl := &ipRateLimiters{
		visitors:   make(map[string]*ipVisitor),
		evictAfter: evictAfter,
	}
	go rl.cleanup()
	return rl
}

func (rl *ipRateLimiters) get(ip string, r rate.Limit, burst int) *rate.Limiter {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	v, exists := rl.visitors[ip]
	if !exists {
		v = &ipVisitor{limiter: rate.NewLimiter(r, burst)}
		rl.visitors[ip] = v
	}
	v.lastSeen = time.Now()
	return v.limiter
}

func (rl *ipRateLimiters) cleanup() {
	for {
		time.Sleep(rl.evictAfter)
		rl.mu.Lock()
		for ip, v := range rl.visitors {
			if time.Since(v.lastSeen) > rl.evictAfter {
				delete(rl.visitors, ip)
			}
		}
		rl.mu.Unlock()
	}
}

// authLimiters is the singleton per-IP registry for authentication endpoints.
// 10 auth attempts per minute per IP; burst of 15 to allow quick retries.
var authLimiters = newIPRateLimiters(5 * time.Minute)

// AuthRateLimit applies per-IP rate limiting specifically to auth endpoints.
// Limits: 10 requests/minute per IP (burst 15). Operates on the real client IP
// extracted via X-Forwarded-For / X-Real-IP (set by the load balancer / proxy).
// This directly addresses ISSUE-006: brute-force login was completely unrestricted.
func AuthRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Extract real client IP (handles proxied requests)
		ip := extractClientIP(c)
		limiter := authLimiters.get(ip, rate.Every(time.Minute/10), 15)
		if !limiter.Allow() {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":       "Too many authentication attempts. Please try again in a minute.",
				"retry_after": "60s",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// checkoutLimiters is the per-IP registry for order-creation/payment-initiation.
// 30 requests/minute per IP, burst 40 — generous enough for a legitimate buyer
// clicking through checkout/retrying a failed step, but bounds a retry storm or
// bot hammering a popular on-sale, which previously had zero throttling at all.
var checkoutLimiters = newIPRateLimiters(5 * time.Minute)

// CheckoutRateLimit applies per-IP rate limiting to order-creation and
// payment-initiation endpoints.
func CheckoutRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := extractClientIP(c)
		limiter := checkoutLimiters.get(ip, rate.Every(time.Minute/30), 40)
		if !limiter.Allow() {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error":       "Too many requests. Please slow down and try again shortly.",
				"retry_after": "60s",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// extractClientIP returns the real client IP, respecting X-Forwarded-For
// and X-Real-IP headers set by trusted proxies/load balancers.
func extractClientIP(c *gin.Context) string {
	// X-Forwarded-For is a chain "clientIP, proxy1, proxy2" — the LEFT-MOST entry is the
	// original client. Previously we keyed on the whole header value, but proxy fleets
	// (e.g. Render) append a per-request-varying hop, so the full string differed on every
	// request and per-IP rate limiting never engaged. Key on the client IP only.
	if xff := c.GetHeader("X-Forwarded-For"); xff != "" {
		first := strings.TrimSpace(strings.Split(xff, ",")[0])
		if host, _, err := net.SplitHostPort(first); err == nil {
			return host
		}
		return first
	}
	if xri := c.GetHeader("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}
	// Fall back to direct connection IP
	ip, _, err := net.SplitHostPort(c.Request.RemoteAddr)
	if err != nil {
		return c.Request.RemoteAddr
	}
	return ip
}

// ErrorHandler creates a centralized error handling middleware
func ErrorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		// Handle any errors that occurred during request processing
		if len(c.Errors) > 0 {
			err := c.Errors.Last()

			// Log the error
			log.Printf("warn: request error err=%v", err.Err)

			// Return appropriate error response
			switch err.Type {
			case gin.ErrorTypePublic:
				c.JSON(c.Writer.Status(), gin.H{
					"error": err.Error(),
				})
			default:
				c.JSON(http.StatusInternalServerError, gin.H{
					"error": "Internal server error",
				})
			}
		}
	}
}

// CORS creates a CORS middleware with custom configuration
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.Request.Header.Get("Origin")

		// Allow all origins for development
		// In production, you should restrict this to your frontend domains
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Access-Control-Allow-Credentials", "true")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		c.Header("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE, PATCH")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

// SecurityHeaders adds security headers to responses
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("X-XSS-Protection", "1; mode=block")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("Content-Security-Policy", "default-src 'self'")
		c.Next()
	}
}

// Timeout creates a timeout middleware
func Timeout(timeout time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Set a timeout for the request context
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// Recovery creates a custom recovery middleware
func Recovery() gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered interface{}) {
		if err, ok := recovered.(string); ok {
			c.String(http.StatusInternalServerError, fmt.Sprintf("error: %s", err))
		}
		c.AbortWithStatus(http.StatusInternalServerError)
	})
}
