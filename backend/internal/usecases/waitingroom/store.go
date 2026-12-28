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
	requiredReplicas int
	rdb              *redis.Client
	ttl              time.Duration // how long idle queue keys live before cleanup
}

func newRedisStore(rdb *redis.Client) *redisStore {
	return &redisStore{rdb: rdb, ttl: 12 * time.Hour}
}

func (s *redisStore) qKey(event string) string   { return "wr:" + event + ":q" }
func (s *redisStore) admKey(event string) string { return "wr:" + event + ":adm" }

const maxTickAdmissionRate int64 = 1_000_000

// Preserve existing standalone Redis keys. All queue mutations and reads are
// atomic, and unused admission capacity is never carried into a future tick.
var joinQueueScript = redis.NewScript(`
local q,a=KEYS[1],KEYS[2]
local before=redis.call('ZCARD',q)
local admitted=math.max(0,math.min(before,tonumber(redis.call('GET',a) or '0')))
-- Redis serializes joins. Assign a score after the current tail, preserving
-- legacy timestamp scores and avoiding ties from client clocks.
if not redis.call('ZSCORE',q,ARGV[1]) then
  local tail=redis.call('ZRANGE',q,-1,-1,'WITHSCORES')
  local score=0
  if #tail>0 then
    local last=tonumber(tail[2])
    score=last+math.max(1,math.abs(last)*0.000000000000001)
  end
  redis.call('ZADD',q,'NX',score,ARGV[1])
end
redis.call('SET',a,admitted,'PX',ARGV[2])
redis.call('PEXPIRE',q,ARGV[2])
return {redis.call('ZRANK',q,ARGV[1]),redis.call('ZCARD',q),admitted}
`)

var snapshotQueueScript = redis.NewScript(`
-- A poll can issue an admission token. Write a short-lived marker after
-- prior mutations so WAIT covers them even on a fresh pooled connection.
-- Never extend queue lifetime or change the buyer's rank on a poll.
if KEYS[3] then redis.call('SET',KEYS[3],'1','PX',5000) end
local total=redis.call('ZCARD',KEYS[1])
local admitted=math.max(0,math.min(total,tonumber(redis.call('GET',KEYS[2]) or '0')))
return {redis.call('ZRANK',KEYS[1],ARGV[1]) or -1,total,admitted}
`)

var advanceQueueScript = redis.NewScript(`
local q,a,tick=KEYS[1],KEYS[2],KEYS[3]
local total=redis.call('ZCARD',q)
if total==0 then redis.call('DEL',a); return 0 end
local ttl=redis.call('PTTL',q)
if ttl<=0 then return redis.error_reply('waiting room queue has no valid expiry') end
local now=tonumber(redis.call('TIME')[1])
local last=tonumber(redis.call('GET',tick) or '-1')
local admitted=math.max(0,math.min(total,tonumber(redis.call('GET',a) or '0')))
if now>last then
  admitted=math.min(total,admitted+tonumber(ARGV[1]))
  redis.call('SET',tick,now,'PX',ttl)
end
redis.call('SET',a,admitted,'PX',ttl)
return admitted
`)

func decodeSnapshot(raw interface{}) (Snapshot, error) {
	parts, ok := raw.([]interface{})
	if !ok || len(parts) != 3 {
		return Snapshot{}, fmt.Errorf("unexpected waiting-room snapshot")
	}
	rank, rOK := parts[0].(int64)
	total, tOK := parts[1].(int64)
	admitted, aOK := parts[2].(int64)
	if !rOK || !tOK || !aOK || total < 0 || admitted < 0 || admitted > total || rank < -1 || rank >= total {
		return Snapshot{}, fmt.Errorf("invalid waiting-room snapshot")
	}
	return Snapshot{Rank: rank, Total: total, Admitted: admitted}, nil
}

func (s *redisStore) Join(ctx context.Context, event, id string, _ int64) (Snapshot, error) {
	raw, err := s.run(ctx, joinQueueScript, []string{s.qKey(event), s.admKey(event)}, id, s.ttl.Milliseconds())
	if err != nil {
		return Snapshot{}, err
	}
	return decodeSnapshot(raw)
}

func (s *redisStore) Snapshot(ctx context.Context, event, id string) (Snapshot, error) {
	keys := []string{s.qKey(event), s.admKey(event)}
	if s.requiredReplicas > 0 {
		keys = append(keys, "wr:"+event+":sync")
	}
	raw, err := s.run(ctx, snapshotQueueScript, keys, id)
	if err != nil {
		return Snapshot{}, err
	}
	return decodeSnapshot(raw)
}

func (s *redisStore) Advance(ctx context.Context, event string, rate int64) error {
	if rate < 0 || rate > maxTickAdmissionRate {
		return fmt.Errorf("waiting-room admission rate outside safety bound")
	}
	if rate == 0 {
		return nil
	}
	_, err := s.run(ctx, advanceQueueScript, []string{s.qKey(event), s.admKey(event), "wr:" + event + ":last-tick"}, rate)
	return err
}

// In-memory backend (single instance / development).

type memEvent struct {
	order    []string       // FIFO member ids
	index    map[string]int // id -> position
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
	e.admitted = max(0, min(e.admitted, int64(len(e.order))))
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
	return s.advanceAt(ctx, event, rate, time.Now().Unix())
}

func (s *memoryStore) advanceAt(ctx context.Context, event string, rate, tick int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if rate < 0 || rate > maxTickAdmissionRate {
		return fmt.Errorf("waiting-room admission rate outside safety bound")
	}
	if rate == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.ev(event)
	e.admitted = max(0, min(e.admitted, int64(len(e.order))))
	if tick <= e.lastTick {
		return nil
	}
	e.lastTick = tick
	e.admitted = min(int64(len(e.order)), e.admitted+rate)
	return nil
}
