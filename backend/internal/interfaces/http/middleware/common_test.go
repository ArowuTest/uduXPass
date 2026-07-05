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
	sharedRedis = nil // explicit: this is the "Redis not configured" case

	limiter := rate.NewLimiter(rate.Limit(0), 2) // burst of 2, no refill (rate.Every(0) means Inf, not 0 — must use rate.Limit(0) directly)
	ctx := context.Background()

	if !allow(ctx, "test:key:a", 100, 0, limiter) {
		t.Fatal("expected first call to be allowed (burst available)")
	}
	if !allow(ctx, "test:key:a", 100, 0, limiter) {
		t.Fatal("expected second call to be allowed (burst available)")
	}
	if allow(ctx, "test:key:a", 100, 0, limiter) {
		t.Fatal("expected third call to be denied (burst exhausted, no refill)")
	}
}
