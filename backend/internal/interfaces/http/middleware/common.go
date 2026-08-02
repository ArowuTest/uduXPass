package middleware

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/uduxpass/backend/pkg/redisclient"
	"golang.org/x/time/rate"
)

// sharedRedis backs per-IP rate limiting when configured, so the effective
// limit is shared fleet-wide instead of multiplying with instance count (each
// Render instance previously kept its own independent in-memory counter per
// IP — found during the Jul 2026 concurrency/load-readiness audit). Set once
// at server startup via Init; nil means "Redis not configured," in which case
// every limiter below transparently falls back to the original in-memory
// per-instance behavior — unchanged from before this fix.
var sharedRedis *redisclient.Client

// Init wires the shared Redis client used for distributed rate limiting.
// Call once during server startup, before any request is served. Passing nil
// (Redis unset) is the expected single-instance/local-dev case.
func Init(rc *redisclient.Client) {
	sharedRedis = rc
}

// allow checks the rate limit for key using Redis (if configured) or falls
// back to the given in-memory limiter. On a transient Redis error, it falls
// back to the in-memory limiter rather than fail-closed — rate limiting is
// defense-in-depth here, not a correctness guarantee like payment idempotency,
// so a Redis hiccup should degrade gracefully, not lock everyone out.
func allow(ctx context.Context, redisKey string, limit int, window time.Duration, mem *rate.Limiter) (bool, error) {
	if sharedRedis != nil {
		count, err := sharedRedis.IncrWithExpire(ctx, redisKey, window)
		if err == nil {
			return count <= int64(limit), nil
		}
		log.Printf("warn: redis rate limit check failed: %v", err)
		return false, err
	}
	if requiresSharedRateLimiter() {
		return false, fmt.Errorf("shared rate limiter is unavailable")
	}
	return mem.Allow(), nil
}

// requiresSharedRateLimiter reports whether a missing/unreachable shared
// Redis must fail the request closed (production) rather than degrade to
// the in-memory per-instance limiter. Staging intentionally does not require
// this — cmd/production_guard.go only requires REDIS_URL in production, and
// every other Redis-backed code path (pkg/redisclient, the waiting-room
// service) already treats a nil client as "not configured, fall back"
// rather than fatal. Before this fix, staging without REDIS_URL configured
// (the default now that Redis is deferred to go-live) made every request
// behind AuthRateLimit/PrincipalRateLimit — including login — 503
// unconditionally, since allow() surfaces "unavailable" as an error rather
// than a plain rate-limit rejection precisely so this function could decide
// whether that's fatal.
func requiresSharedRateLimiter() bool {
	environment := strings.ToLower(strings.TrimSpace(os.Getenv("ENV")))
	return environment == "production"
}

func enforceRateLimit(c *gin.Context, key string, limit int, window time.Duration, limiter *rate.Limiter, message string) bool {
	allowed, err := allow(c.Request.Context(), key, limit, window, limiter)
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "abuse protection temporarily unavailable", "retry_after": "30s"})
		c.Abort()
		return false
	}
	if !allowed {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": message, "retry_after": "60s"})
		c.Abort()
		return false
	}
	return true
}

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
	return func(c *gin.Context) {
		ip := extractClientIP(c)
		limiter := publicMutationLimiters.get(ip, rate.Every(time.Minute/100), 100)
		if !enforceRateLimit(c, "ratelimit:public-mutation:"+ip, 100, time.Minute, limiter, "Rate limit exceeded") {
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
var publicMutationLimiters = newIPRateLimiters(5 * time.Minute)
var principalLimiters = newIPRateLimiters(10 * time.Minute)

// PrincipalRateLimit bounds expensive authenticated operations by account as
// well as fleet-wide Redis state. The context key must be populated by auth
// middleware before this middleware runs.
func PrincipalRateLimit(bucket, contextKey string, requestsPerMinute, burst int) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal, exists := c.Get(contextKey)
		if !exists || strings.TrimSpace(fmt.Sprint(principal)) == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authenticated principal required"})
			c.Abort()
			return
		}
		key := bucket + ":" + fmt.Sprint(principal)
		limiter := principalLimiters.get(key, rate.Every(time.Minute/time.Duration(requestsPerMinute)), burst)
		if !enforceRateLimit(c, "ratelimit:principal:"+key, burst, time.Minute, limiter, "Too many requests. Please try again shortly.") {
			return
		}
		c.Next()
	}
}

func authRateLimitConfig() (int, int) {
	requestsPerMinute := 10
	if raw := strings.TrimSpace(os.Getenv("AUTH_RATE_LIMIT_RPM")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 10000 {
			requestsPerMinute = parsed
		}
	}
	burst := requestsPerMinute + max(5, requestsPerMinute/2)
	return requestsPerMinute, burst
}

// AuthRateLimit applies per-IP rate limiting specifically to auth endpoints.
// Limits: 10 requests/minute per IP (burst 15). Operates on the real client IP
// extracted via X-Forwarded-For / X-Real-IP (set by the load balancer / proxy).
// This directly addresses ISSUE-006: brute-force login was completely unrestricted.
func AuthRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		// Extract real client IP (handles proxied requests)
		ip := extractClientIP(c)
		requestsPerMinute, burst := authRateLimitConfig()
		limiter := authLimiters.get(ip, rate.Every(time.Minute/time.Duration(requestsPerMinute)), burst)
		if !enforceRateLimit(c, "ratelimit:auth:"+ip, burst, time.Minute, limiter, "Too many authentication attempts. Please try again in a minute.") {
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
		if !enforceRateLimit(c, "ratelimit:checkout:"+ip, 40, time.Minute, limiter, "Too many requests. Please slow down and try again shortly.") {
			return
		}
		c.Next()
	}
}

// extractClientIP returns the real client IP, respecting X-Forwarded-For
// and X-Real-IP headers set by trusted proxies/load balancers.
func extractClientIP(c *gin.Context) string {
	remoteIP := directRemoteIP(c.Request.RemoteAddr)
	if !isTrustedProxy(remoteIP) {
		return remoteIP
	}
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
	return remoteIP
}

func directRemoteIP(remoteAddr string) string {
	ip, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		return strings.TrimSpace(remoteAddr)
	}
	return ip
}

func isTrustedProxy(remoteIP string) bool {
	ip := net.ParseIP(remoteIP)
	if ip == nil {
		return false
	}
	for _, raw := range strings.Split(os.Getenv("TRUSTED_PROXY_CIDRS"), ",") {
		cidr := strings.TrimSpace(raw)
		if cidr == "" {
			continue
		}
		_, network, err := net.ParseCIDR(cidr)
		if err == nil && network.Contains(ip) {
			return true
		}
	}
	return false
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

// NOTE: an unused CORS() middleware used to live here. It reflected the
// request Origin verbatim into Access-Control-Allow-Origin while also
// setting Access-Control-Allow-Credentials: true — a credentialed wildcard
// CORS hole. It had zero call sites (real CORS enforcement is the
// origin-allowlisted middleware wired inline in server.go's setupMiddleware,
// which correctly denies Allow-Credentials whenever the configured origin
// list is a literal "*"), so it was dead code sitting in the same file this
// hardening pass otherwise secured — a landmine for anyone who later wires
// router.Use(middleware.CORS()) back in for a "quick local fix". Removed
// rather than left in place.

// SecurityHeaders adds security headers to responses
func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		c.Header("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/v1/auth/") || strings.HasPrefix(path, "/v1/user/") ||
			strings.HasPrefix(path, "/v1/admin/") || strings.HasPrefix(path, "/v1/scanner/") ||
			strings.HasPrefix(path, "/v1/organizer/") || strings.HasPrefix(path, "/v1/payments/") ||
			strings.HasPrefix(path, "/v1/orders/") {
			c.Header("Cache-Control", "no-store, max-age=0")
			c.Header("Pragma", "no-cache")
		}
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
		log.Printf("panic recovered request_id=%v", c.GetString("request_id"))
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	})
}
