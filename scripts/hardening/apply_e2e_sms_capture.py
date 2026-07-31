from pathlib import Path


def replace_once(path: str, old: str, new: str) -> None:
    file = Path(path)
    text = file.read_text()
    count = text.count(old)
    if count != 1:
        raise SystemExit(f"{path}: expected one match, found {count}: {old[:140]!r}")
    file.write_text(text.replace(old, new, 1))


capture = r'''package sms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CaptureSender is a test-only SMS transport that appends messages to a
// permission-restricted JSONL file. It exists solely for full-stack E2E tests,
// allowing tests to exercise the real OTP flow without logging secrets or
// calling an external provider.
type CaptureSender struct {
	path string
}

type captureRecord struct {
	Phone      string    `json:"phone"`
	Message    string    `json:"message"`
	CapturedAt time.Time `json:"captured_at"`
}

var captureFileMu sync.Mutex

func init() {
	RegisterProvider("capture", func(getenv EnvGetter) (Sender, error) {
		if !strings.EqualFold(strings.TrimSpace(getenv("ENV")), "test") || strings.TrimSpace(getenv("UDUXPASS_E2E_SEED")) != "YES" {
			return nil, errors.New("sms: capture provider is permitted only for explicitly seeded E2E tests")
		}
		return NewCaptureSender(getenv("SMS_CAPTURE_FILE"))
	})
}

func NewCaptureSender(path string) (*CaptureSender, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("SMS_CAPTURE_FILE is required for the capture provider")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve SMS capture path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		return nil, fmt.Errorf("create SMS capture directory: %w", err)
	}
	file, err := os.OpenFile(absolute, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open SMS capture file: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return nil, fmt.Errorf("secure SMS capture file: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close SMS capture file: %w", err)
	}
	return &CaptureSender{path: absolute}, nil
}

func (s *CaptureSender) Send(ctx context.Context, phone, message string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	phone = strings.TrimSpace(phone)
	message = strings.TrimSpace(message)
	if phone == "" || message == "" {
		return errors.New("phone and message are required")
	}

	captureFileMu.Lock()
	defer captureFileMu.Unlock()
	file, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open SMS capture file: %w", err)
	}
	defer func() { _ = file.Close() }()
	if err := json.NewEncoder(file).Encode(captureRecord{
		Phone:      phone,
		Message:    message,
		CapturedAt: time.Now().UTC(),
	}); err != nil {
		return fmt.Errorf("write SMS capture: %w", err)
	}
	return nil
}
'''
Path("backend/internal/infrastructure/sms/capture.go").write_text(capture)

capture_test = r'''package sms

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureProviderIsE2EOnly(t *testing.T) {
	values := map[string]string{
		"SMS_PROVIDER":       "capture",
		"ENV":                "production",
		"UDUXPASS_E2E_SEED": "YES",
		"SMS_CAPTURE_FILE":   filepath.Join(t.TempDir(), "sms.jsonl"),
	}
	_, err := NewConfigured(func(key string) string { return values[key] })
	if err == nil {
		t.Fatal("expected capture provider to reject non-test environment")
	}
}

func TestCaptureSenderWritesPrivateJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sms.jsonl")
	values := map[string]string{
		"SMS_PROVIDER":       "capture",
		"ENV":                "test",
		"UDUXPASS_E2E_SEED": "YES",
		"SMS_CAPTURE_FILE":   path,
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
	if got := info.Mode().Perm(); got != 0o600 {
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
'''
Path("backend/internal/infrastructure/sms/capture_test.go").write_text(capture_test)

path = "backend/e2e/e2e_test.go"
replace_once(path, "OTP read from the backend log", "OTP read from a private test-only SMS capture file")
replace_once(path, "E2E_LOG (backend log path for OTP).", "E2E_SMS_CAPTURE (private test SMS capture path).")
replace_once(path, '"regexp"\n\t"sync"', '"regexp"\n\t"strings"\n\t"sync"')
old_helper = r'''// otpFromLog extracts the most recent OTP for a normalized phone from the backend log.
func otpFromLog(t *testing.T, normPhone string) string {
	t.Helper()
	logPath := os.Getenv("E2E_LOG")
	if logPath == "" {
		t.Skip("E2E_LOG not set — cannot read OTP from backend log")
	}
	re := regexp.MustCompile(`\[OTP-FALLBACK\] phone=` + regexp.QuoteMeta(normPhone) + ` code=(\d{4,8})`)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(logPath)
		if err == nil {
			matches := re.FindAllStringSubmatch(string(b), -1)
			if len(matches) > 0 {
				return matches[len(matches)-1][1] // most recent
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("OTP for %s not found in log %s", normPhone, logPath)
	return ""
}'''
new_helper = r'''type capturedSMS struct {
	Phone   string `json:"phone"`
	Message string `json:"message"`
}

// otpFromCapture extracts the newest OTP for a normalized phone from the
// permission-restricted E2E SMS sink. Production code never exposes or logs it.
func otpFromCapture(t *testing.T, normPhone string) string {
	t.Helper()
	capturePath := os.Getenv("E2E_SMS_CAPTURE")
	if capturePath == "" {
		t.Skip("E2E_SMS_CAPTURE not set — cannot read the test SMS sink")
	}
	codePattern := regexp.MustCompile(`verification code is (\d{4,8})`)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(capturePath)
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			for i := len(lines) - 1; i >= 0; i-- {
				var record capturedSMS
				if json.Unmarshal([]byte(lines[i]), &record) != nil || record.Phone != normPhone {
					continue
				}
				match := codePattern.FindStringSubmatch(record.Message)
				if len(match) == 2 {
					return match[1]
				}
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("OTP for %s not found in capture file %s", normPhone, capturePath)
	return ""
}'''
replace_once(path, old_helper, new_helper)
replace_once(path, "TestPhoneOTPSignup proves phone identity end-to-end (read OTP from log).", "TestPhoneOTPSignup proves phone identity end-to-end through the test SMS adapter.")
text = Path(path).read_text()
count = text.count("otpFromLog(t, norm)")
if count != 2:
    raise SystemExit(f"{path}: expected two OTP helper calls, found {count}")
Path(path).write_text(text.replace("otpFromLog(t, norm)", "otpFromCapture(t, norm)"))

workflow = ".github/workflows/ci.yml"
replace_once(
    workflow,
    '''          ENABLE_SCHEMA_REPAIR: "true"
        run: |
          go run ./cmd > /tmp/e2e-backend.log 2>&1 &''',
    '''          ENABLE_SCHEMA_REPAIR: "true"
          SMS_PROVIDER: capture
          SMS_CAPTURE_FILE: /tmp/e2e-sms.jsonl
        run: |
          rm -f /tmp/e2e-sms.jsonl
          go run ./cmd > /tmp/e2e-backend.log 2>&1 &''',
)
replace_once(
    workflow,
    '''          E2E_BASE: http://localhost:8080
          E2E_LOG: /tmp/e2e-backend.log
        run: go test -tags e2e -v ./e2e/...''',
    '''          E2E_BASE: http://localhost:8080
          E2E_SMS_CAPTURE: /tmp/e2e-sms.jsonl
        run: go test -tags e2e -v ./e2e/...''',
)
