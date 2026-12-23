// Package config provides a single, admin-managed source of truth for all
// operational settings. Values live in the system_settings table (editable via
// the admin API/UI) — nothing operational is hardcoded. A typed registry defines
// every setting's key, type, default, validation bounds, and grouping, so the
// admin UI can render them and the backend can read them with safe fallbacks.
//
// Reads are served from a short-TTL in-memory cache and fall back to the
// registered default when a value is missing or unparseable, so the platform is
// always operable even on a fresh database.
package config

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/uduxpass/backend/internal/domain/repositories"
)

// Kind is the value type of a setting (drives parsing + UI rendering + validation).
type Kind string

const (
	KindInt      Kind = "int"
	KindFloat    Kind = "float"
	KindBool     Kind = "bool"
	KindString   Kind = "string"
	KindDuration Kind = "duration_minutes" // stored as an integer number of minutes
)

// Setting describes one configurable value.
type Setting struct {
	Key        string   `json:"key"`
	Kind       Kind     `json:"kind"`
	Default    string   `json:"default"`
	Group      string   `json:"group"`
	Label      string   `json:"label"`
	Help       string   `json:"help"`
	Min        *float64 `json:"min,omitempty"`
	Max        *float64 `json:"max,omitempty"`
	AllowEmpty bool     `json:"allow_empty,omitempty"`
	Secret     bool     `json:"secret,omitempty"` // never returned in plaintext to the UI
}

func f(v float64) *float64 { return &v }

// Registry is the authoritative list of admin-configurable settings.
// Add a setting here once; the typed getters, defaults, validation, and admin UI
// all derive from it.
var Registry = []Setting{
	// ── Payments & orders ──────────────────────────────────────────────
	{Key: "booking_fee_percentage", Kind: KindFloat, Default: "2.5", Group: "Payments", Label: "Booking fee (%)", Help: "Platform fee added to each order, as a percentage of the subtotal.", Min: f(0), Max: f(100)},
	{Key: "currency", Kind: KindString, Default: "NGN", Group: "Payments", Label: "Currency", Help: "ISO currency code used for all transactions."},
	{Key: "paystack_enabled", Kind: KindBool, Default: "true", Group: "Payments", Label: "Paystack enabled", Help: "Allow card payments via Paystack platform-wide."},
	{Key: "paystack_refund_enabled", Kind: KindBool, Default: "false", Group: "Payments", Label: "Enable verified Paystack refunds", Help: "Release gate for the durable asynchronous Paystack refund workflow. Keep off until independent financial and browser acceptance."},
	{Key: "paystack_refund_reconcile_seconds", Kind: KindInt, Default: "120", Group: "Payments", Label: "Refund status poll interval (seconds)", Help: "Minimum interval for reading authoritative refund status by the persistent provider reference.", Min: f(30), Max: f(3600)},
	{Key: "paystack_refund_review_after_minutes", Kind: KindInt, Default: "30", Group: "Payments", Label: "Ambiguous refund review after (minutes)", Help: "Unconfirmed initiation without a provider reference after this age is retained for Finance review, never re-POSTed automatically.", Min: f(5), Max: f(1440)},
	{Key: "paystack_refund_batch_size", Kind: KindInt, Default: "50", Group: "Payments", Label: "Refund reconciliation batch size", Help: "Maximum refund operations checked per reconciliation pass.", Min: f(1), Max: f(500)},
	{Key: "momo_enabled", Kind: KindBool, Default: "true", Group: "Payments", Label: "MoMo enabled", Help: "Allow MTN MoMo wallet payments platform-wide."},
	{Key: "payment_reconcile_enabled", Kind: KindBool, Default: "true", Group: "Payments", Label: "Payment reconciliation enabled", Help: "Background job that re-verifies payments stuck in pending (recovers lost webhooks) and flags provider-confirmed-but-expired orders for admin resolution."},
	{Key: "payment_reconcile_interval_seconds", Kind: KindInt, Default: "120", Group: "Payments", Label: "Reconcile interval (seconds)", Help: "How often the reconciliation job scans for stale pending payments.", Min: f(30), Max: f(3600)},
	{Key: "payment_pending_stale_seconds", Kind: KindInt, Default: "180", Group: "Payments", Label: "Pending payment stale after (seconds)", Help: "A pending payment older than this is re-verified with the provider. Should exceed the order hold window's normal completion time.", Min: f(60), Max: f(3600)},
	{Key: "payment_pending_max_age_seconds", Kind: KindInt, Default: "3600", Group: "Payments", Label: "Pending payment escalation age (seconds)", Help: "Unresolved payments past this age are flagged for operational investigation and remain pending until authoritative provider evidence establishes finality.", Min: f(300), Max: f(86400)},
	{Key: "order_hold_minutes", Kind: KindDuration, Default: "10", Group: "Orders", Label: "Order hold (minutes)", Help: "How long ticket inventory is held while a buyer completes payment.", Min: f(1), Max: f(120)},
	{Key: "max_tickets_per_order", Kind: KindInt, Default: "10", Group: "Orders", Label: "Max tickets per order", Help: "Maximum total tickets a single order may contain.", Min: f(1), Max: f(100)},

	// ── OTP / phone auth ───────────────────────────────────────────────
	{Key: "otp_length", Kind: KindInt, Default: "6", Group: "OTP", Label: "OTP length", Help: "Number of digits in a one-time code.", Min: f(4), Max: f(8)},
	{Key: "otp_expiry_minutes", Kind: KindDuration, Default: "10", Group: "OTP", Label: "OTP expiry (minutes)", Help: "How long a one-time code remains valid.", Min: f(1), Max: f(60)},
	{Key: "otp_max_attempts", Kind: KindInt, Default: "5", Group: "OTP", Label: "OTP max attempts", Help: "Failed verifications allowed before a code is invalidated.", Min: f(1), Max: f(20)},
	{Key: "otp_requests_per_10min", Kind: KindInt, Default: "5", Group: "OTP", Label: "OTP requests / 10 min", Help: "Max codes that can be requested for one number in a 10-minute window.", Min: f(1), Max: f(50)},

	// ── Admin security ─────────────────────────────────────────────────
	{Key: "admin_max_login_attempts", Kind: KindInt, Default: "5", Group: "Security", Label: "Admin max login attempts", Help: "Failed admin logins before the account locks.", Min: f(1), Max: f(20)},
	{Key: "admin_lockout_minutes", Kind: KindDuration, Default: "30", Group: "Security", Label: "Admin lockout (minutes)", Help: "How long an admin account stays locked after too many failures.", Min: f(1), Max: f(1440)},

	// ── Scanner security ───────────────────────────────────────────────
	{Key: "scanner_max_login_attempts", Kind: KindInt, Default: "5", Group: "Security", Label: "Scanner max login attempts", Help: "Failed scanner logins before the account locks.", Min: f(1), Max: f(20)},
	{Key: "scanner_lockout_minutes", Kind: KindDuration, Default: "15", Group: "Security", Label: "Scanner lockout (minutes)", Help: "How long a scanner account stays locked after too many failed logins.", Min: f(1), Max: f(1440)},

	// ── Complimentary tickets ──────────────────────────────────────────
	{Key: "comp_max_per_allocation", Kind: KindInt, Default: "10000", Group: "Complimentary", Label: "Max MSISDNs per allocation", Help: "Maximum phone numbers in a single free-ticket allocation request.", Min: f(1), Max: f(100000)},

	// ── Waiting room (high-demand on-sales) ────────────────────────────
	{Key: "waiting_room_enabled", Kind: KindBool, Default: "false", Group: "Waiting Room", Label: "Waiting room enabled", Help: "Master switch. When on, purchases for the listed events are gated by a fair admission queue."},
	{Key: "waiting_room_event_ids", Kind: KindString, AllowEmpty: true, Default: "", Group: "Waiting Room", Label: "High-demand event IDs", Help: "Comma-separated event IDs the waiting room applies to. Empty = none. Other events are never gated."},
	{Key: "waiting_room_admission_rate_per_sec", Kind: KindInt, Default: "50", Group: "Waiting Room", Label: "Admission rate (per second)", Help: "How many queued buyers to admit each second. Set to the load-tested capacity of the backend.", Min: f(1), Max: f(10000)},
	{Key: "waiting_room_token_ttl_minutes", Kind: KindDuration, Default: "10", Group: "Waiting Room", Label: "Entry token TTL (minutes)", Help: "How long an admitted buyer has to complete checkout before their queue pass expires.", Min: f(1), Max: f(120)},

	// ── Platform ───────────────────────────────────────────────────────
	{Key: "support_email", Kind: KindString, Default: "support@uduxpass.com", Group: "Platform", Label: "Support email", Help: "Customer support contact address."},
	{Key: "maintenance_mode", Kind: KindBool, Default: "false", Group: "Platform", Label: "Maintenance mode", Help: "When on, the storefront can show a maintenance notice."},

	// ── Organizer self-service portal ──────────────────────────────────
	// Legacy organizer_auto_publish is intentionally retired: an Organizer
	// principal cannot bypass separate Admin event_publish authorization.
	// Historical DB settings remain for migration audit, but are not exposed
	// as an operational toggle that would silently weaken publication review.

	// ── Events ───────────────────────────────────────────────────────
	{Key: "event_creation_max_pending", Kind: KindInt, Default: "32", Group: "Events", Label: "Outstanding Event creations", Help: "Multi-instance queued/processing assigned-seat operation limit.", Min: f(1), Max: f(500)},
	{Key: "event_creation_poll_seconds", Kind: KindInt, Default: "5", Group: "Events", Label: "Creation polling (seconds)", Help: "Worker queue polling interval.", Min: f(1), Max: f(60)},
	{Key: "event_creation_worker_lease_seconds", Kind: KindInt, Default: "180", Group: "Events", Label: "Creation worker lease (seconds)", Help: "Must exceed the execution budget.", Min: f(30), Max: f(3600)},
	{Key: "event_creation_execution_budget_seconds", Kind: KindInt, Default: "120", Group: "Events", Label: "Creation execution budget (seconds)", Help: "Maximum one physical-seat transaction execution.", Min: f(30), Max: f(300)},
	{Key: "event_creation_max_attempts", Kind: KindInt, Default: "5", Group: "Events", Label: "Creation recovery attempts", Help: "Use identical reserved Event/Tier IDs for all retries.", Min: f(1), Max: f(20)},
	{Key: "event_creation_retry_backoff_seconds", Kind: KindInt, Default: "30", Group: "Events", Label: "Creation retry delay", Help: "Delay between retryable operation attempts.", Min: f(10), Max: f(3600)},
	{Key: "event_archive_after_days", Kind: KindInt, Default: "30", Group: "Events", Label: "Archive completed events after (days)", Help: "How long a finished event stays visible in the public \"Completed\" tab (view-only, no ticket purchase) before it's hidden from all public pages entirely. Admin/organizer can still see and manage it at any time regardless of this setting.", Min: f(1), Max: f(365)},
}

var registryByKey = func() map[string]Setting {
	m := make(map[string]Setting, len(Registry))
	for _, s := range Registry {
		m[s.Key] = s
	}
	return m
}()

// Lookup returns the registry entry for a key.
func Lookup(key string) (Setting, bool) { s, ok := registryByKey[key]; return s, ok }

// Service reads/writes settings with a typed, cached, default-backed API.
type Service struct {
	repo repositories.SystemSettingsRepository
	ttl  time.Duration

	mu       sync.RWMutex
	cache    map[string]string
	loadedAt time.Time
}

// New creates a config Service. ttl<=0 defaults to 30s.
func New(repo repositories.SystemSettingsRepository, ttl time.Duration) *Service {
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	return &Service{repo: repo, ttl: ttl}
}

// raw returns the cached value for key (refreshing the cache if stale), or "" if absent.
func (s *Service) raw(ctx context.Context, key string) string {
	s.mu.RLock()
	fresh := s.cache != nil && time.Since(s.loadedAt) < s.ttl
	if fresh {
		v, ok := s.cache[key]
		s.mu.RUnlock()
		if ok {
			return v
		}
		return ""
	}
	s.mu.RUnlock()

	// Refresh from the repository.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cache == nil || time.Since(s.loadedAt) >= s.ttl {
		if all, err := s.repo.GetAll(ctx); err == nil {
			s.cache = all
			s.loadedAt = time.Now()
		}
	}
	if s.cache == nil {
		return ""
	}
	return s.cache[key]
}

// Invalidate forces the next read to reload from the repository. Call after writes.
func (s *Service) Invalidate() {
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
}

// Snapshot returns the current effective value (stored value, or registered
// default when unset) for every non-secret registry key, as strings. Used by the
// admin settings API to render the editable form.
func (s *Service) Snapshot(ctx context.Context) map[string]string {
	out := make(map[string]string, len(Registry))
	for _, st := range Registry {
		if st.Secret {
			continue
		}
		raw := strings.TrimSpace(s.raw(ctx, st.Key))
		if raw == "" {
			raw = st.Default
		}
		out[st.Key] = raw
	}
	return out
}

func defaultFor(key string) string {
	if s, ok := registryByKey[key]; ok {
		return s.Default
	}
	return ""
}

// GetString returns the configured string for key, or its registered default.
func (s *Service) GetString(ctx context.Context, key string) string {
	v := strings.TrimSpace(s.raw(ctx, key))
	if v == "" {
		return defaultFor(key)
	}
	return v
}

// GetInt returns the configured int for key, or its registered default.
func (s *Service) GetInt(ctx context.Context, key string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s.raw(ctx, key))); err == nil {
		return n
	}
	n, _ := strconv.Atoi(defaultFor(key))
	return n
}

// GetFloat returns the configured float for key, or its registered default.
func (s *Service) GetFloat(ctx context.Context, key string) float64 {
	if v, err := strconv.ParseFloat(strings.TrimSpace(s.raw(ctx, key)), 64); err == nil {
		return v
	}
	v, _ := strconv.ParseFloat(defaultFor(key), 64)
	return v
}

// GetBool returns the configured bool for key, or its registered default.
func (s *Service) GetBool(ctx context.Context, key string) bool {
	switch strings.ToLower(strings.TrimSpace(s.raw(ctx, key))) {
	case "true", "1", "yes", "on":
		return true
	case "false", "0", "no", "off":
		return false
	default:
		return strings.EqualFold(defaultFor(key), "true")
	}
}

// GetDuration returns a KindDuration setting (stored in minutes) as a Duration.
func (s *Service) GetDuration(ctx context.Context, key string) time.Duration {
	return time.Duration(s.GetInt(ctx, key)) * time.Minute
}

// Validate checks a proposed key/value against the registry (unknown keys are
// rejected; values must parse to the right kind and respect min/max bounds).
// Returns a human-readable error suitable for an API response, or nil if valid.
func Validate(key, value string) error {
	s, ok := registryByKey[key]
	if !ok {
		return &ValidationError{Key: key, Msg: "unknown setting"}
	}
	value = strings.TrimSpace(value)
	switch s.Kind {
	case KindString:
		if value == "" && !s.AllowEmpty {
			return &ValidationError{Key: key, Msg: "must not be empty"}
		}
	case KindBool:
		switch strings.ToLower(value) {
		case "true", "false", "1", "0", "yes", "no", "on", "off":
		default:
			return &ValidationError{Key: key, Msg: "must be a boolean (true/false)"}
		}
	case KindInt, KindDuration:
		n, err := strconv.Atoi(value)
		if err != nil {
			return &ValidationError{Key: key, Msg: "must be a whole number"}
		}
		if err := checkBounds(s, float64(n)); err != nil {
			return err
		}
	case KindFloat:
		v, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return &ValidationError{Key: key, Msg: "must be a number"}
		}
		if err := checkBounds(s, v); err != nil {
			return err
		}
	}
	return nil
}

func checkBounds(s Setting, v float64) error {
	if s.Min != nil && v < *s.Min {
		return &ValidationError{Key: s.Key, Msg: "below minimum allowed value"}
	}
	if s.Max != nil && v > *s.Max {
		return &ValidationError{Key: s.Key, Msg: "above maximum allowed value"}
	}
	return nil
}

// ValidationError is returned by Validate for an invalid setting.
type ValidationError struct {
	Key string
	Msg string
}

func (e *ValidationError) Error() string { return e.Key + ": " + e.Msg }
