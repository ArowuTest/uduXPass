package delivery

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRetryDelayUsesBoundedExponentialBackoff(t *testing.T) {
	t.Parallel()

	cases := map[int]time.Duration{
		0:  time.Minute,
		1:  time.Minute,
		2:  2 * time.Minute,
		3:  4 * time.Minute,
		7:  64 * time.Minute,
		20: 64 * time.Minute,
	}
	for attempt, expected := range cases {
		if got := retryDelay(attempt); got != expected {
			t.Errorf("attempt %d: got %s, want %s", attempt, got, expected)
		}
	}
}

func TestSafeErrorBoundsPersistedMessage(t *testing.T) {
	t.Parallel()

	got := safeError(errors.New(strings.Repeat("x", 1500)))
	if len(got) != 1000 {
		t.Fatalf("got %d characters, want 1000", len(got))
	}
}
