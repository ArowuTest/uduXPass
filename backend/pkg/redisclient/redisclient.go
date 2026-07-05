// Package redisclient provides a thin wrapper around go-redis/v9 for use
// across the uduXPass backend. It is intentionally minimal — only the
// patterns actually used in the application are exposed here.
//
// If REDIS_URL is empty or the connection fails, New returns (nil, nil)
// and callers must treat a nil *Client as "Redis unavailable" and fall
// back to their DB-level guards (e.g., the unique partial index on payments).
package redisclient

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
)

// Client wraps a go-redis client with helper methods used by the application.
type Client struct {
	rdb *redis.Client
}

// New creates a Redis client from the REDIS_URL environment variable.
// Returns (nil, nil) if REDIS_URL is not set — callers must handle nil gracefully.
// Returns (nil, err) if the URL is set but the connection fails.
func New() (*Client, error) {
	url := os.Getenv("REDIS_URL")
	if url == "" {
		return nil, nil // Redis not configured — callers fall back to DB guards
	}

	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("redisclient: invalid REDIS_URL: %w", err)
	}

	rdb := redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redisclient: ping failed: %w", err)
	}

	return &Client{rdb: rdb}, nil
}

// SetNX sets key=value with the given TTL only if the key does not already exist.
// Returns true if the key was set (i.e., this is the first caller), false if the
// key already existed (i.e., a duplicate request). Returns an error on Redis failure.
func (c *Client) SetNX(ctx context.Context, key string, value string, ttl time.Duration) (bool, error) {
	ok, err := c.rdb.SetNX(ctx, key, value, ttl).Result()
	if err != nil {
		return false, fmt.Errorf("redisclient.SetNX(%q): %w", key, err)
	}
	return ok, nil
}

// Del removes a key from Redis. Used to release an idempotency lock when a
// payment initiation fails after the lock was acquired.
func (c *Client) Del(ctx context.Context, key string) error {
	return c.rdb.Del(ctx, key).Err()
}

// incrWithExpireScript atomically increments a counter and sets its expiry only
// on the first increment (the window's start) — a fixed-window rate-limit
// counter shared across every instance hitting the same Redis. Doing INCR then
// EXPIRE as two separate calls would leave a key with no expiry forever if the
// process died between them; the script makes it one atomic op.
var incrWithExpireScript = redis.NewScript(`
	local current = redis.call("INCR", KEYS[1])
	if current == 1 then
		redis.call("EXPIRE", KEYS[1], ARGV[1])
	end
	return current
`)

// IncrWithExpire increments key and returns the new count, setting the key to
// expire after window on its first increment (starting a new fixed window).
// Used for distributed per-IP rate limiting: shared across every instance, so
// (unlike an in-memory limiter) the effective limit doesn't multiply with
// instance count.
func (c *Client) IncrWithExpire(ctx context.Context, key string, window time.Duration) (int64, error) {
	result, err := incrWithExpireScript.Run(ctx, c.rdb, []string{key}, int(window.Seconds())).Int64()
	if err != nil {
		return 0, fmt.Errorf("redisclient.IncrWithExpire(%q): %w", key, err)
	}
	return result, nil
}

// Close closes the underlying Redis connection pool.
func (c *Client) Close() error {
	return c.rdb.Close()
}

// Raw returns the underlying go-redis client for callers that need operations beyond
// this wrapper's small surface (e.g. the waiting room's sorted-set queue).
func (c *Client) Raw() *redis.Client {
	return c.rdb
}
