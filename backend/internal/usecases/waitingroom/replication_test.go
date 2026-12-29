package waitingroom

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/redis/go-redis/v9"
)

func TestRedisQueueLiveRequiresReplica(t *testing.T) {
	addr := os.Getenv("UDUXPASS_TEST_REDIS_SOCKET")
	if addr == "" {
		t.Skip("dedicated standalone Redis socket not configured")
	}
	ctx := context.Background()
	r := redis.NewClient(&redis.Options{Network: "unix", Addr: addr, PoolSize: 1})
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	})
	s := newRedisStore(r)
	const event = "replication-test"
	if err := r.Del(ctx, s.qKey(event), s.admKey(event), "wr:"+event+":last-tick", "wr:"+event+":sync").Err(); err != nil {
		t.Fatal(err)
	}
	a, err := s.Join(ctx, event, "first", 0)
	if err != nil || a.Rank != 0 {
		t.Fatal(a, err)
	}
	s.requiredReplicas = 1
	b, err := s.Join(ctx, event, "second", 0)
	if !errors.Is(err, ErrUnconfirmed) || b != (Snapshot{}) {
		t.Errorf("unconfirmed join returned %+v %v", b, err)
	}
	if err := s.Advance(ctx, event, 1); !errors.Is(err, ErrUnconfirmed) {
		t.Errorf("advance: %v", err)
	}
	a, err = s.Snapshot(ctx, event, "first")
	if !errors.Is(err, ErrUnconfirmed) || a != (Snapshot{}) {
		t.Errorf("unconfirmed admission returned %+v %v", a, err)
	}
	s.requiredReplicas = 0
	b, err = s.Join(ctx, event, "second", 0)
	if err != nil || b.Rank != 1 || b.Total != 2 || b.Admitted != 1 {
		t.Fatalf("retry changed order: %+v %v", b, err)
	}
}

func TestReplicaConfiguration(t *testing.T) {
	s := New(nil, nil, "test")
	for _, v := range []string{"1", "-1", "65536", "bad", " "} {
		if s.RequireReplicas(v) == nil {
			t.Errorf("accepted %q without Redis", v)
		}
	}
	for _, v := range []string{"", "0"} {
		if err := s.RequireReplicas(v); err != nil {
			t.Fatal(err)
		}
	}
	r := newRedisStore(nil)
	s.store = r
	if err := s.RequireReplicas("2"); err != nil || r.requiredReplicas != 2 {
		t.Fatal(err, r.requiredReplicas)
	}
}
