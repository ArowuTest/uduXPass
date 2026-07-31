package server

import "testing"

func TestParsePreviousJWTKeys(t *testing.T) {
	keys, err := parsePreviousJWTKeys(`{"2026-06":"old-secret","2026-05":"older-secret"}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 2 || keys["2026-06"] != "old-secret" {
		t.Fatalf("unexpected keys: %#v", keys)
	}
}

func TestParsePreviousJWTKeysRejectsMalformedOrEmptyValues(t *testing.T) {
	for _, raw := range []string{`not-json`, `{"":"secret"}`, `{"old":""}`} {
		if _, err := parsePreviousJWTKeys(raw); err == nil {
			t.Fatalf("expected error for %q", raw)
		}
	}
}
