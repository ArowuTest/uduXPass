package waitingroom

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestMemoryNoIdleCredit(t *testing.T) {
	ctx := context.Background()
	s := newMemoryStore()
	if err := s.advanceAt(ctx, "event", 50, 1); err != nil {
		t.Fatal(err)
	}
	snap, err := s.Join(ctx, "event", "a", 0)
	if err != nil || snap.Admitted != 0 {
		t.Fatalf("idle credit: %+v %v", snap, err)
	}
	if err = s.advanceAt(ctx, "event", 50, 2); err != nil {
		t.Fatal(err)
	}
	snap, err = s.Join(ctx, "event", "b", 0)
	if err != nil || snap.Admitted != 1 || snap.Rank != 1 {
		t.Fatalf("drained credit: %+v %v", snap, err)
	}
	if err = s.advanceAt(ctx, "event", 50, 2); err != nil {
		t.Fatal(err)
	}
	snap, _ = s.Snapshot(ctx, "event", "b")
	if snap.Admitted != 1 {
		t.Fatal("duplicate tick admitted new buyer")
	}
	if err = s.advanceAt(ctx, "event", 50, 3); err != nil {
		t.Fatal(err)
	}
	snap, _ = s.Snapshot(ctx, "event", "b")
	if snap.Admitted != 2 {
		t.Fatal("next tick failed")
	}
	for _, rate := range []int64{-1, maxTickAdmissionRate + 1} {
		if err = s.Advance(ctx, "event", rate); err == nil {
			t.Fatal("invalid rate accepted")
		}
	}
}

func TestRedisQueueLive(t *testing.T) {
	addr := os.Getenv("UDUXPASS_TEST_REDIS_SOCKET")
	if addr == "" {
		t.Skip("dedicated Redis socket not configured")
	}
	ctx := context.Background()
	r := redis.NewClient(&redis.Options{Network: "unix", Addr: addr})
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := r.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	s := newRedisStore(r)
	event := fmt.Sprintf("uduxpass-test-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if err := r.Del(ctx, s.qKey(event), s.admKey(event), "wr:"+event+":last-tick").Err(); err != nil {
			t.Error(err)
		}
	})
	if err := s.Advance(ctx, event, 50); err != nil {
		t.Fatal(err)
	}
	// Simulate a stale counter from the previous release, with no queue.
	if err := r.Set(ctx, s.admKey(event), 100, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"z", "a", "m"} {
		snap, err := s.Join(ctx, event, id, 1)
		if err != nil || snap.Rank != int64(i) || snap.Admitted != 0 {
			t.Fatalf("join %s: %+v %v", id, snap, err)
		}
	}
	snap, err := s.Join(ctx, event, "z", 999)
	if err != nil || snap.Rank != 0 || snap.Total != 3 {
		t.Fatalf("rejoin: %+v %v", snap, err)
	}
	if err = s.Advance(ctx, event, 50); err != nil {
		t.Fatal(err)
	}
	snap, err = s.Join(ctx, event, "b", 0)
	if err != nil || snap.Admitted != 3 || snap.Rank != 3 {
		t.Fatalf("drained queue: %+v %v", snap, err)
	}
	// Set a future tick fence to make duplicate/clock rollback deterministic.
	now, err := r.Time(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Set(ctx, "wr:"+event+":last-tick", now.Unix()+2, time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := s.Advance(ctx, event, 1); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	snap, err = s.Snapshot(ctx, event, "b")
	if err != nil || snap.Admitted != 3 {
		t.Fatalf("fenced tick: %+v %v", snap, err)
	}
	if err = r.Del(ctx, "wr:"+event+":last-tick").Err(); err != nil {
		t.Fatal(err)
	}
	if err = s.Advance(ctx, event, 1); err != nil {
		t.Fatal(err)
	}
	snap, err = s.Snapshot(ctx, event, "b")
	if err != nil || snap.Admitted != 4 {
		t.Fatalf("fresh tick: %+v %v", snap, err)
	}
	// Preserve existing high-magnitude timestamp scores and FIFO.
	if err = r.ZAdd(ctx, s.qKey(event), redis.Z{Score: 1.8e18, Member: "legacy"}).Err(); err != nil {
		t.Fatal(err)
	}
	snap, err = s.Join(ctx, event, "after-legacy", 0)
	if err != nil || snap.Rank != 5 {
		t.Fatalf("legacy tail: %+v %v", snap, err)
	}
	// Redis errors must not turn into a successful snapshot.
	if err = r.Set(ctx, s.admKey(event), "corrupt", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Snapshot(ctx, event, "b"); err == nil {
		t.Fatal("corrupt counter accepted")
	}
}
