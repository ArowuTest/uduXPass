package ticketjwt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSignerFromProtectedFile(t *testing.T) {
	privatePEM, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "ticket-signing.pem")
	if err := os.WriteFile(path, []byte(privatePEM), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TICKET_JWT_PRIVATE_KEY_PEM", "")
	t.Setenv("TICKET_JWT_PRIVATE_KEY_FILE", path)
	if _, err := LoadSignerFromEnv(); err != nil {
		t.Fatalf("file-backed signer failed: %v", err)
	}
}

func TestInlineKeyTakesPrecedence(t *testing.T) {
	privatePEM, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TICKET_JWT_PRIVATE_KEY_PEM", privatePEM)
	t.Setenv("TICKET_JWT_PRIVATE_KEY_FILE", "/does/not/exist")
	if _, err := LoadSignerFromEnv(); err != nil {
		t.Fatalf("inline signer failed: %v", err)
	}
}
