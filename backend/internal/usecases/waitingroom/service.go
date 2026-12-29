package waitingroom

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/uduxpass/backend/internal/config"
	"github.com/uduxpass/backend/pkg/redisclient"
)

// Config keys (all admin-managed via the settings registry — nothing hardcoded).
const (
	cfgEnabled  = "waiting_room_enabled"
	cfgEventIDs = "waiting_room_event_ids"
	cfgRate     = "waiting_room_admission_rate_per_sec"
	cfgTokenTTL = "waiting_room_token_ttl_minutes"
)

// Status is what the frontend polls to render the waiting room.
type Status struct {
	Enabled    bool   `json:"enabled"`
	Admitted   bool   `json:"admitted"`
	Position   int64  `json:"position"`        // 1-based place in line (0 once admitted)
	Ahead      int64  `json:"ahead"`           // people still ahead of you
	Total      int64  `json:"total"`           // total waiting
	ETASeconds int64  `json:"eta_seconds"`     // rough wait estimate
	Token      string `json:"token,omitempty"` // entry token, present once admitted
}

// Service is the waiting-room use case.
type Service struct {
	store       Store
	cfg         *config.Service
	secret      []byte
	redisBacked bool
}

// BackendMode reports "redis" (multi-instance safe) or "memory" (correct only
// when exactly one instance is running — queue state is per-process). Surfaced
// in the admin settings response so enabling waiting_room_enabled without Redis
// configured is a visible warning, not just a line in server logs an admin
// scaling out Render later would never see.
func (s *Service) BackendMode() string {
	if s.redisBacked {
		return "redis"
	}
	return "memory"
}

// New builds the service. When rdb is non-nil the multi-instance Redis backend is used;
// otherwise an in-memory backend (correct for a single instance / local dev) is used.
// secret signs entry tokens — pass a stable per-deployment secret (e.g. JWT_SECRET) so
// tokens stay valid across instances and restarts; a random one is generated if empty.
func New(rc *redisclient.Client, cfg *config.Service, secret string) *Service {
	var store Store
	redisBacked := rc != nil && rc.Raw() != nil
	if redisBacked {
		store = newRedisStore(rc.Raw())
		log.Println("INFO: waiting room using Redis backend (multi-instance safe)")
	} else {
		store = newMemoryStore()
		log.Println("INFO: waiting room using in-memory backend (single instance only)")
	}
	b := []byte(secret)
	if len(b) == 0 {
		b = make([]byte, 32)
		_, _ = rand.Read(b)
		log.Println("WARNING: waiting room entry-token secret not set — using an ephemeral key (tokens won't survive restart/scale-out)")
	}
	return &Service{store: store, cfg: cfg, secret: b, redisBacked: redisBacked}
}

func (s *Service) rate(ctx context.Context) int64 {
	if s.cfg != nil {
		if r := s.cfg.GetInt(ctx, cfgRate); r > 0 {
			return int64(r)
		}
	}
	return 50
}

func (s *Service) tokenTTL(ctx context.Context) time.Duration {
	if s.cfg != nil {
		if d := s.cfg.GetDuration(ctx, cfgTokenTTL); d > 0 {
			return d
		}
	}
	return 10 * time.Minute
}

// Enabled reports whether the waiting room gates purchases for this event. It is on only
// when the master switch is true AND the event id is in the configured allow-list, so
// normal events are never affected.
func (s *Service) Enabled(ctx context.Context, eventID string) bool {
	if s.cfg == nil || !s.cfg.GetBool(ctx, cfgEnabled) {
		return false
	}
	list := s.cfg.GetString(ctx, cfgEventIDs)
	for _, id := range strings.Split(list, ",") {
		if strings.EqualFold(strings.TrimSpace(id), eventID) {
			return true
		}
	}
	return false
}

// Join places the user in the queue (idempotent) and returns the current status.
func (s *Service) Join(ctx context.Context, eventID, userKey string) (*Status, error) {
	if !s.Enabled(ctx, eventID) {
		return &Status{Enabled: false, Admitted: true}, nil
	}
	snap, err := s.store.Join(ctx, eventID, userKey, time.Now().UnixNano())
	if err != nil {
		return nil, err
	}
	return s.toStatus(ctx, eventID, userKey, snap), nil
}

// Status returns the current queue state without changing position.
func (s *Service) Status(ctx context.Context, eventID, userKey string) (*Status, error) {
	if !s.Enabled(ctx, eventID) {
		return &Status{Enabled: false, Admitted: true}, nil
	}
	snap, err := s.store.Snapshot(ctx, eventID, userKey)
	if err != nil {
		return nil, err
	}
	// Not yet in the queue — auto-join so a status poll is enough to take a place.
	if snap.Rank < 0 {
		return s.Join(ctx, eventID, userKey)
	}
	return s.toStatus(ctx, eventID, userKey, snap), nil
}

func (s *Service) toStatus(ctx context.Context, eventID, userKey string, snap Snapshot) *Status {
	st := &Status{Enabled: true, Total: snap.Total}
	admitted := snap.Rank >= 0 && snap.Rank < snap.Admitted
	if admitted {
		st.Admitted = true
		st.Position = 0
		st.Ahead = 0
		st.Token = s.issueToken(ctx, eventID, userKey)
		return st
	}
	st.Position = snap.Rank + 1
	st.Ahead = snap.Rank - snap.Admitted + 1
	if st.Ahead < 0 {
		st.Ahead = 0
	}
	r := s.rate(ctx)
	if r > 0 {
		st.ETASeconds = (st.Ahead + r - 1) / r
	}
	return st
}

// ── Entry tokens (HMAC) ───────────────────────────────────────────────────────────

func (s *Service) issueToken(ctx context.Context, eventID, userKey string) string {
	exp := time.Now().Add(s.tokenTTL(ctx)).Unix()
	payload := fmt.Sprintf("%s|%s|%d", eventID, userKey, exp)
	sig := s.sign(payload)
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." + sig
}

// ValidateToken checks a token belongs to this event+user and is unexpired.
func (s *Service) ValidateToken(token, eventID, userKey string) bool {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return false
	}
	payload := string(raw)
	if !hmac.Equal([]byte(s.sign(payload)), []byte(parts[1])) {
		return false
	}
	fields := strings.Split(payload, "|")
	if len(fields) != 3 {
		return false
	}
	var exp int64
	if _, err := fmt.Sscanf(fields[2], "%d", &exp); err != nil {
		return false
	}
	if fields[0] != eventID || fields[1] != userKey || time.Now().Unix() > exp {
		return false
	}
	return true
}

func (s *Service) sign(payload string) string {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// ── Admission worker ──────────────────────────────────────────────────────────────

// StartWorker advances admission once per second for every event currently in the
// allow-list. Safe to run on every instance — Advance is fleet-locked per second.
func (s *Service) StartWorker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// Each tick runs in its own recover scope: a panic in Advance
				// (bad Redis reply, nil deref) must not kill this goroutine — if
				// it did, admission would silently stop advancing and every
				// waiting user would be stuck in the queue forever while the HTTP
				// server kept happily serving. Log and continue to the next tick.
				s.advanceTick(ctx)
			}
		}
	}()
}

func (s *Service) advanceTick(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("error: panic in waiting-room admission worker recover=%v", r)
		}
	}()
	if s.cfg == nil || !s.cfg.GetBool(ctx, cfgEnabled) {
		return
	}
	rate := s.rate(ctx)
	for _, id := range strings.Split(s.cfg.GetString(ctx, cfgEventIDs), ",") {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 2*time.Second)
		if err := s.store.Advance(c, id, rate); err != nil {
			log.Printf("waiting room admission update failed for event %s: %v", id, err)
		}
		cancel()
	}
}
