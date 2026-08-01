package middleware

import (
	"context"
	"testing"

	"golang.org/x/time/rate"
)

// allow() must fall back cleanly to the in-memory limiter when Redis is not
// configured (sharedRedis == nil) — the default/current production state.
// This is the path every existing single-instance deployment actually runs.
func TestAllow_FallsBackToInMemoryWhenRedisNotConfigured(t *testing.T) {
	t.Setenv("ENV", "development")
	sharedRedis = nil // explicit: this is the "Redis not configured" case

	limiter := rate.NewLimiter(rate.Limit(0), 2) // burst of 2, no refill (rate.Every(0) means Inf, not 0 — must use rate.Limit(0) directly)
	ctx := context.Background()

	if allowed, err := allow(ctx, "test:key:a", 100, 0, limiter); err != nil || !allowed {
		t.Fatal("expected first call to be allowed (burst available)")
	}
	if allowed, err := allow(ctx, "test:key:a", 100, 0, limiter); err != nil || !allowed {
		t.Fatal("expected second call to be allowed (burst available)")
	}
	if allowed, err := allow(ctx, "test:key:a", 100, 0, limiter); err != nil || allowed {
		t.Fatal("expected third call to be denied (burst exhausted, no refill)")
	}
}

func TestAllowFailsClosedWithoutRedisInProduction(t *testing.T) {
	t.Setenv("ENV", "production")
	sharedRedis = nil
	allowed, err := allow(context.Background(), "test:key:production", 10, 0, rate.NewLimiter(rate.Inf, 10))
	if err == nil || allowed {
		t.Fatalf("allowed=%v err=%v, want fail-closed error", allowed, err)
	}
}

func TestAuthRateLimitConfigHonorsEnvironment(t *testing.T) {
	t.Setenv("AUTH_RATE_LIMIT_RPM", "120")
	rpm, burst := authRateLimitConfig()
	if rpm != 120 || burst != 180 {
		t.Fatalf("configured auth rate limit = (%d, %d), want (120, 180)", rpm, burst)
	}

	t.Setenv("AUTH_RATE_LIMIT_RPM", "invalid")
	rpm, burst = authRateLimitConfig()
	if rpm != 10 || burst != 15 {
		t.Fatalf("invalid auth rate limit fallback = (%d, %d), want (10, 15)", rpm, burst)
	}
}
