package config

import (
	"context"
	"testing"
	"time"

	"github.com/uduxpass/backend/internal/domain/repositories"
)

// fakeSettings is an in-memory SystemSettingsRepository for tests.
type fakeSettings struct {
	data  map[string]string
	calls int // GetAll invocation count (to assert caching)
}

func (f *fakeSettings) GetAll(ctx context.Context) (map[string]string, error) {
	f.calls++
	out := make(map[string]string, len(f.data))
	for k, v := range f.data {
		out[k] = v
	}
	return out, nil
}
func (f *fakeSettings) Set(ctx context.Context, k, v string) error { f.data[k] = v; return nil }
func (f *fakeSettings) SetBulk(ctx context.Context, m map[string]string) error {
	for k, v := range m {
		f.data[k] = v
	}
	return nil
}

var _ repositories.SystemSettingsRepository = (*fakeSettings)(nil)

func TestTypedGettersAndDefaults(t *testing.T) {
	repo := &fakeSettings{data: map[string]string{
		"booking_fee_percentage": "3.5",
		"order_hold_minutes":     "15",
		"momo_enabled":           "false",
	}}
	c := New(repo, time.Minute)
	ctx := context.Background()

	if got := c.GetFloat(ctx, "booking_fee_percentage"); got != 3.5 {
		t.Errorf("booking_fee_percentage = %v, want 3.5", got)
	}
	if got := c.GetDuration(ctx, "order_hold_minutes"); got != 15*time.Minute {
		t.Errorf("order_hold_minutes = %v, want 15m", got)
	}
	if c.GetBool(ctx, "momo_enabled") {
		t.Error("momo_enabled should be false")
	}
	// Unset key falls back to registered default.
	if got := c.GetInt(ctx, "max_tickets_per_order"); got != 10 {
		t.Errorf("max_tickets_per_order default = %v, want 10", got)
	}
	if got := c.GetString(ctx, "currency"); got != "NGN" {
		t.Errorf("currency default = %v, want NGN", got)
	}
}

func TestCacheAndInvalidate(t *testing.T) {
	repo := &fakeSettings{data: map[string]string{"currency": "NGN"}}
	c := New(repo, time.Hour)
	ctx := context.Background()
	_ = c.GetString(ctx, "currency")
	_ = c.GetString(ctx, "currency")
	if repo.calls != 1 {
		t.Errorf("expected 1 GetAll (cached), got %d", repo.calls)
	}
	c.Invalidate()
	_ = c.GetString(ctx, "currency")
	if repo.calls != 2 {
		t.Errorf("expected reload after Invalidate, got %d calls", repo.calls)
	}
}

func TestValidate(t *testing.T) {
	ok := []struct{ k, v string }{
		{"booking_fee_percentage", "2.5"}, {"order_hold_minutes", "10"},
		{"momo_enabled", "true"}, {"currency", "USD"}, {"waiting_room_event_ids", ""}, {"max_tickets_per_order", "20"},
	}
	for _, c := range ok {
		if err := Validate(c.k, c.v); err != nil {
			t.Errorf("Validate(%s,%s) unexpected error: %v", c.k, c.v, err)
		}
	}
	bad := []struct{ k, v string }{
		{"unknown_key", "x"},              // unknown
		{"booking_fee_percentage", "abc"}, // not a number
		{"booking_fee_percentage", "150"}, // above max 100
		{"order_hold_minutes", "0"},       // below min 1
		{"max_tickets_per_order", "1000"}, // above max 100
		{"momo_enabled", "maybe"},         // not a bool
		{"support_email", "   "},
		{"currency", ""}, // empty string
	}
	for _, c := range bad {
		if err := Validate(c.k, c.v); err == nil {
			t.Errorf("Validate(%s,%s) expected error, got nil", c.k, c.v)
		}
	}
}
