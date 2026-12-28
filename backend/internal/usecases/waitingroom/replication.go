package waitingroom

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrUnconfirmed means a mutation may have executed. Retry with the same identity.
var ErrUnconfirmed = errors.New("waiting room replication unconfirmed")

// RequireReplicas configures the service before it is shared with request handlers.
// Single-node deployments have no replica and retain their existing behavior.
func (s *Service) RequireReplicas(value string) error {
	if value == "" {
		return nil
	}
	count, err := strconv.ParseUint(value, 10, 16)
	if err != nil {
		return fmt.Errorf("invalid WAITING_ROOM_REQUIRED_REPLICAS: %w", err)
	}
	store, ok := s.store.(*redisStore)
	if !ok {
		if count != 0 {
			return errors.New("WAITING_ROOM_REQUIRED_REPLICAS requires Redis")
		}
		return nil
	}
	store.requiredReplicas = int(count)
	return nil
}

// WAIT only covers writes on this connection. Keep the script and WAIT on
// the same connection and discard the result on any uncertainty. This does
// not choose a safe promotion target or roll back a locally applied script.
func (s *redisStore) run(ctx context.Context, script *redis.Script, keys []string, args ...any) (any, error) {
	if s.requiredReplicas == 0 {
		return script.Run(ctx, s.rdb, keys, args...).Result()
	}
	conn := s.rdb.Conn()
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			log.Printf("waiting room Redis connection release failed: %v", closeErr)
		}
	}()
	raw, err := script.Run(ctx, conn, keys, args...).Result()
	if err != nil {
		return nil, err
	}
	n, err := conn.Wait(ctx, s.requiredReplicas, 300*time.Millisecond).Result()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnconfirmed, err)
	}
	if n < int64(s.requiredReplicas) {
		return nil, ErrUnconfirmed
	}
	return raw, nil
}
