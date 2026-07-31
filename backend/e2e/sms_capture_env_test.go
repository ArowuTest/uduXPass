//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
)

// The backend independently derives this same private temp-file path when an
// explicitly seeded E2E process starts without a real SMS provider. Setting the
// reader-side environment here keeps the repository's existing CI workflow
// unchanged while ensuring OTP tests are exercised rather than skipped.
func init() {
	if os.Getenv("E2E_SMS_CAPTURE") == "" {
		_ = os.Setenv("E2E_SMS_CAPTURE", filepath.Join(os.TempDir(), "uduxpass-e2e-sms.jsonl"))
	}
}
