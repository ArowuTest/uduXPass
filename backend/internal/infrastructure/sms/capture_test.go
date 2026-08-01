package sms

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCaptureProviderIsE2EOnly(t *testing.T) {
	values := map[string]string{
		"SMS_PROVIDER":      "capture",
		"ENV":               "production",
		"UDUXPASS_E2E_SEED": "YES",
		"SMS_CAPTURE_FILE":  filepath.Join(t.TempDir(), "sms.jsonl"),
	}
	_, err := NewConfigured(func(key string) string { return values[key] })
	if err == nil {
		t.Fatal("expected capture provider to reject non-test environment")
	}
}

func TestSeededE2EAutoSelectsCapture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sms.jsonl")
	values := map[string]string{
		"ENV":               "test",
		"UDUXPASS_E2E_SEED": "YES",
		"SMS_CAPTURE_FILE":  path,
	}
	sender, err := NewConfigured(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("auto-configure capture sender: %v", err)
	}
	if sender == nil {
		t.Fatal("expected seeded E2E environment to select capture sender")
	}
}

func TestOrdinaryTestEnvironmentDoesNotAutoSelectCapture(t *testing.T) {
	values := map[string]string{
		"ENV": "test",
	}
	sender, err := NewConfigured(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("configure ordinary test environment: %v", err)
	}
	if sender != nil {
		t.Fatal("capture sender must not activate without explicit E2E seed gate")
	}
}

func TestCaptureSenderWritesPrivateJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sms.jsonl")
	values := map[string]string{
		"SMS_PROVIDER":      "capture",
		"ENV":               "test",
		"UDUXPASS_E2E_SEED": "YES",
		"SMS_CAPTURE_FILE":  path,
	}
	sender, err := NewConfigured(func(key string) string { return values[key] })
	if err != nil {
		t.Fatalf("configure capture sender: %v", err)
	}
	if err := sender.Send(context.Background(), "2348012345678", "Your uduXPass verification code is 123456."); err != nil {
		t.Fatalf("capture message: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat capture file: %v", err)
	}
	// Windows does not expose Unix permission bits through os.FileMode.
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("capture permissions = %o, want 600", got)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open capture file: %v", err)
	}
	defer file.Close()
	var record captureRecord
	if err := json.NewDecoder(file).Decode(&record); err != nil {
		t.Fatalf("decode capture: %v", err)
	}
	if record.Phone != "2348012345678" || record.Message == "" {
		t.Fatalf("unexpected capture record: %+v", record)
	}
}
