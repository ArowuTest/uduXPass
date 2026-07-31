package sms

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

func defaultCaptureFile() string {
	return filepath.Join(os.TempDir(), "uduxpass-e2e-sms.jsonl")
}

func init() {
	RegisterProvider("capture", func(getenv EnvGetter) (Sender, error) {
		if !isSeededE2E(getenv) {
			return nil, errors.New("sms: capture provider is permitted only for explicitly seeded E2E tests")
		}
		path := strings.TrimSpace(getenv("SMS_CAPTURE_FILE"))
		if path == "" {
			path = defaultCaptureFile()
		}
		return NewCaptureSender(path)
	})
}

func NewCaptureSender(path string) (*CaptureSender, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("SMS capture path is required")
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
