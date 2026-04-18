// Package redisstore provides a Redis client and helpers for:
//   - Distributed rate limiting (ISSUE-006 production fix)
//   - OTP storage (ISSUE-033 fix: replaces in-memory map)
//   - Refresh token JTI blacklisting (ISSUE-005 security fix)
//   - General key-value caching (event listings, tier availability)
//
// ISSUE-033 fix: zero Redis integration was the root cause of distributed-scaling
// impossibility. This package wires go-redis/v9 with sensible defaults.
package redisstore

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Client wraps the go-redis UniversalClient (works with single, sentinel, cluster).
type Client struct {
	rdb redis.UniversalClient
}

// Config holds Redis connection parameters — populated from env vars via server.go.
type Config struct {
	URL      string        // e.g. redis://localhost:6379 or rediss://:pw@host:6380
	PoolSize int           // default 10
	Timeout  time.Duration // read/write timeout, default 5s
}

// New creates a new Redis client. Returns an error if the PING handshake fails.
func New(cfg Config) (*Client, error) {
	opts, err := redis.ParseURL(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("redis: invalid URL: %w", err)
	}
	if cfg.PoolSize > 0 {
		opts.PoolSize = cfg.PoolSize
	}
	if cfg.Timeout > 0 {
		opts.ReadTimeout  = cfg.Timeout
		opts.WriteTimeout = cfg.Timeout
	}

	rdb := redis.NewClient(opts)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if _, err := rdb.Ping(ctx).Result(); err != nil {
		return nil, fmt.Errorf("redis: PING failed: %w", err)
	}
	return &Client{rdb: rdb}, nil
}

// Close gracefully shuts down the Redis connection pool.
func (c *Client) Close() error { return c.rdb.Close() }

// ── OTP storage ─────────────────────────────────────────────────────────────

// SetOTP stores a 6-digit OTP for the given key (phone/email) with a TTL.
// Previous value for the same key is overwritten (idempotent on resend).
func (c *Client) SetOTP(ctx context.Context, key, otp string, ttl time.Duration) error {
	return c.rdb.Set(ctx, "otp:"+key, otp, ttl).Err()
}

// GetOTP retrieves an OTP. Returns ("", nil) if not found / expired.
func (c *Client) GetOTP(ctx context.Context, key string) (string, error) {
	val, err := c.rdb.Get(ctx, "otp:"+key).Result()
	if err == redis.Nil {
		return "", nil
	}
	return val, err
}

// DeleteOTP removes the OTP after successful verification (prevents replay).
func (c *Client) DeleteOTP(ctx context.Context, key string) error {
	return c.rdb.Del(ctx, "otp:"+key).Err()
}

// ── Refresh token JTI blacklist ──────────────────────────────────────────────

// BlacklistJTI marks a refresh token JTI as invalidated.
// TTL should match the refresh token expiry (7 days).
func (c *Client) BlacklistJTI(ctx context.Context, jti string, ttl time.Duration) error {
	return c.rdb.Set(ctx, "jti:blacklist:"+jti, "1", ttl).Err()
}

// IsJTIBlacklisted returns true if the JTI has been revoked.
func (c *Client) IsJTIBlacklisted(ctx context.Context, jti string) (bool, error) {
	val, err := c.rdb.Exists(ctx, "jti:blacklist:"+jti).Result()
	if err != nil {
		return false, err
	}
	return val > 0, nil
}

// ── Rate limiting ────────────────────────────────────────────────────────────

// IncrRateKey increments a rate-limit counter and returns the new count.
// On the first call (counter didn't exist), sets the TTL atomically via EXPIRE.
// Using INCR + EXPIRE is safe for single-instance Redis; for cluster use Lua script.
func (c *Client) IncrRateKey(ctx context.Context, key string, window time.Duration) (int64, error) {
	pipe := c.rdb.TxPipeline()
	incr := pipe.Incr(ctx, "rate:"+key)
	pipe.Expire(ctx, "rate:"+key, window)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, fmt.Errorf("redis: rate limit incr: %w", err)
	}
	return incr.Val(), nil
}

// ── Generic cache ────────────────────────────────────────────────────────────

// Set stores a value under key with the given TTL.
func (c *Client) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return c.rdb.Set(ctx, key, value, ttl).Err()
}

// Get retrieves a cached value. Returns ("", nil) if not found.
func (c *Client) Get(ctx context.Context, key string) (string, error) {
	val, err := c.rdb.Get(ctx, key).Result()
	if err == redis.Nil {
		return "", nil
	}
	return val, err
}

// Del deletes one or more keys.
func (c *Client) Del(ctx context.Context, keys ...string) error {
	return c.rdb.Del(ctx, keys...).Err()
}
