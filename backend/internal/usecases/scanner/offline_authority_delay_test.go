package scanner

import (
	"testing"
	"time"

	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestOfflineReconciliationAllowsDelayedReconnectAfterLeaseExpiry(t *testing.T) {
	issued := time.Date(2026, 11, 15, 13, 0, 0, 0, time.UTC)
	expires := issued.Add(5 * time.Minute)
	captured := issued.Add(4 * time.Minute)
	reconnected := expires.Add(30 * time.Minute)

	if got := classifyOfflineCaptureWindow(reconnected, issued, expires, captured); got != "" {
		t.Fatalf("valid in-lease capture must remain reconcilable after reconnect: got %q", got)
	}
}

func TestOfflineReconciliationRejectsCaptureAtOrAfterExpiry(t *testing.T) {
	issued := time.Date(2026, 11, 15, 13, 0, 0, 0, time.UTC)
	expires := issued.Add(5 * time.Minute)
	now := expires.Add(time.Hour)

	for _, captured := range []time.Time{expires, expires.Add(time.Nanosecond)} {
		if got := classifyOfflineCaptureWindow(now, issued, expires, captured); got != entities.ScannerOfflineExpiredLease {
			t.Fatalf("capture %s: got %q want %q", captured, got, entities.ScannerOfflineExpiredLease)
		}
	}
}

func TestOfflineReconciliationRejectsCaptureBeforeIssueOrInFuture(t *testing.T) {
	issued := time.Date(2026, 11, 15, 13, 0, 0, 0, time.UTC)
	expires := issued.Add(5 * time.Minute)
	now := issued.Add(2 * time.Minute)

	for _, captured := range []time.Time{issued.Add(-time.Nanosecond), now.Add(time.Nanosecond)} {
		if got := classifyOfflineCaptureWindow(now, issued, expires, captured); got != entities.ScannerOfflineInvalidManifest {
			t.Fatalf("capture %s: got %q want %q", captured, got, entities.ScannerOfflineInvalidManifest)
		}
	}
}
