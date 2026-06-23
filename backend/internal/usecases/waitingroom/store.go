// Package waitingroom implements a virtual waiting room (admission control) for
// high-demand on-sales. It shapes a sudden flood of buyers into a fair FIFO queue and
// admits them at a configurable rate the backend can actually sustain, protecting the
// database (and the hot inventory row) from a thundering herd.
//
// Model: each waiting user is a member of a per-event FIFO queue scored by join time.
// A background worker advances an "admitted" counter by the admission rate every second.
// A user is admitted once their 0-based rank in the queue is below the admitted counter —
// a position-based scheme that is naturally consistent across many app instances.
//
// Two Store backends:
//   - redisStore  (multi-instance correct; used when a Redis client is available)
//   - memoryStore (single-instance/dev fallback)
package waitingroom

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Snapshot is the queue state for one member at a point in time.
type Snapshot struct {
	Rank     int64 // 0-based position in the queue (-1 if not queued)
	Total    int64 // total members currently in the queue
	Admitted int64 // how many have been admitted so far
}

// Store is the shared, cross-instance state behind the waiting room.
type Store interface {
	// Join adds member id to the event queue (idempotent — keeps the original position)
	// and returns the current snapshot for that member.
	Join(ctx context.Context, event, id string, joinUnixNano int64) (Snapshot, error)
	// Snapshot returns the current state for a member without changing the queue.
	Snapshot(ctx context.Context, event, id string) (Snapshot, error)
	// Advance moves the admitted counter forward by up to `rate`, but only once per
	// wall-clock second across the whole fleet (so multiple instances don't over-admit).
	Advance(ctx context.Context, event string, rate int64) error
}

// ── Redis backend ───────────────────────────────────────────────────────────────

type redisStore struct {
	rdb *redis.Client
	ttl time.Duration // how long idle queue keys live before cleanup
}

func newRedisStore(rdb *redis.Client) *redisStore {
	return &redisStore{rdb: rdb, ttl: 12 * time.Hour}
}

func (s *redisStore) qKey(event string) string   { return "wr:" + event + ":q" }
func (s *redisStore) admKey(event string) string { return "wr:" + event + ":adm" }

func (s *redisStore) Join(ctx context.Context, event, id string, joinUnixNano int64) (Snapshot, error) {
	qk := s.qKey(event)
	// ZADD NX: only set the score the first time, so re-joining keeps the original spot.
	if err := s.rdb.ZAddNX(ctx, qk, redis.Z{Score: float64(joinUnixNano), Member: id}).Err(); err != nil {
		return Snapshot{}, err
	}
	s.rdb.Expire(ctx, qk, s.ttl)
	s.rdb.Expire(ctx, s.admKey(event), s.ttl)
	return s.Snapshot(ctx, event, id)
}

func (s *redisStore) Snapshot(ctx context.Context, event, id string) (Snapshot, error) {
	qk := s.qKey(event)
	snap := Snapshot{Rank: -1}
	if total, err := s.rdb.ZCard(ctx, qk).Result(); err == nil {
		snap.Total = total
	}
	if adm, err := s.rdb.Get(ctx, s.admKey(event)).Int64(); err == nil {
		snap.Admitted = adm
	}
	rank, err := s.rdb.ZRank(ctx, qk, id).Result()
	if err == redis.Nil {
		return snap, nil // not in queue
	}
	if err != nil {
		return snap, err
	}
	snap.Rank = rank
	return snap, nil
}

func (s *redisStore) Advance(ctx context.Context, event string, rate int64) error {
	// One advance per second across the fleet: whichever instance wins the SETNX lock
	// for the current second performs the increment.
	lock := fmt.Sprintf("wr:%s:tick:%d", event, time.Now().Unix())
	ok, err := s.rdb.SetNX(ctx, lock, 1, 2*time.Second).Result()
	if err != nil || !ok {
		return err
	}
	return s.rdb.IncrBy(ctx, s.admKey(event), rate).Err()
}

// ── In-memory backend (single instance / dev) ───────────────────────────────────

type memEvent struct {
	order    []string         // FIFO member ids
	index    map[string]int   // id -> position
	admitted int64
	lastTick int64
}

type memoryStore struct {
	mu     sync.Mutex
	events map[string]*memEvent
}

func newMemoryStore() *memoryStore {
	return &memoryStore{events: make(map[string]*memEvent)}
}

func (s *memoryStore) ev(event string) *memEvent {
	e := s.events[event]
	if e == nil {
		e = &memEvent{index: make(map[string]int)}
		s.events[event] = e
	}
	return e
}

func (s *memoryStore) Join(ctx context.Context, event, id string, _ int64) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.ev(event)
	if _, ok := e.index[id]; !ok {
		e.index[id] = len(e.order)
		e.order = append(e.order, id)
	}
	return s.snapLocked(e, id), nil
}

func (s *memoryStore) Snapshot(ctx context.Context, event, id string) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapLocked(s.ev(event), id), nil
}

func (s *memoryStore) snapLocked(e *memEvent, id string) Snapshot {
	snap := Snapshot{Rank: -1, Total: int64(len(e.order)), Admitted: e.admitted}
	if pos, ok := e.index[id]; ok {
		snap.Rank = int64(pos)
	}
	return snap
}

func (s *memoryStore) Advance(ctx context.Context, event string, rate int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.ev(event)
	now := time.Now().Unix()
	if e.lastTick == now {
		return nil // already advanced this second
	}
	e.lastTick = now
	e.admitted += rate
	return nil
}
