// Package ttlcache provides a lightweight, goroutine-safe in-process TTL cache
// backed by sync.Map. It is intentionally minimal — for workloads that need
// distributed invalidation or large item counts, replace with Redis.
//
// Usage:
//
//	cache := ttlcache.New(10 * time.Second)
//	cache.Set("dashboard", data)
//	if v, ok := cache.Get("dashboard"); ok {
//	    return v.(*DashboardStats)
//	}
package ttlcache

import (
	"sync"
	"time"
)

// entry holds a cached value and its expiry time.
type entry struct {
	value     interface{}
	expiresAt time.Time
}

// Cache is a goroutine-safe in-process TTL cache.
type Cache struct {
	ttl   time.Duration
	items sync.Map
}

// New creates a new Cache where every item expires after ttl.
// A background goroutine runs every ttl/2 to evict expired entries,
// preventing unbounded memory growth on long-running services.
func New(ttl time.Duration) *Cache {
	c := &Cache{ttl: ttl}
	go c.evictLoop()
	return c
}

// Set stores value under key, overwriting any existing entry.
func (c *Cache) Set(key string, value interface{}) {
	c.items.Store(key, &entry{
		value:     value,
		expiresAt: time.Now().Add(c.ttl),
	})
}

// Get returns the value for key and true if it exists and has not expired.
// Expired entries are lazily deleted on access.
func (c *Cache) Get(key string) (interface{}, bool) {
	raw, ok := c.items.Load(key)
	if !ok {
		return nil, false
	}
	e := raw.(*entry)
	if time.Now().After(e.expiresAt) {
		c.items.Delete(key)
		return nil, false
	}
	return e.value, true
}

// Delete removes a key from the cache immediately.
// Call this after any write that would invalidate cached data.
func (c *Cache) Delete(key string) {
	c.items.Delete(key)
}

// evictLoop runs in the background and purges expired entries every ttl/2.
func (c *Cache) evictLoop() {
	interval := c.ttl / 2
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		now := time.Now()
		c.items.Range(func(k, v interface{}) bool {
			if now.After(v.(*entry).expiresAt) {
				c.items.Delete(k)
			}
			return true
		})
	}
}
