package entities

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestGenerateTicketSerial_DoesNotCollideWhenLegacySixCharSuffixMatches(t *testing.T) {
	eventID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	// These two IDs deliberately share the same first six hexadecimal characters.
	// The legacy TIX serial algorithm used only that six-character prefix, so it
	// would have produced the same serial for both tickets at the same event.
	first := uuid.MustParse("abcdef00-0000-4000-8000-000000000001")
	second := uuid.MustParse("abcdef11-1111-4000-8000-000000000002")

	a := GenerateTicketSerial(eventID, first)
	b := GenerateTicketSerial(eventID, second)
	if a == b {
		t.Fatalf("ticket serials collided: %q", a)
	}
	if len(a) > 50 || len(b) > 50 {
		t.Fatalf("serial must fit tickets.serial_number varchar(50): %d / %d", len(a), len(b))
	}
	if !strings.HasSuffix(a, "ABCDEF00000040008000000000000001") {
		t.Fatalf("serial must preserve full compact ticket UUID entropy, got %q", a)
	}
}

func TestIsSupportedTicketSerial_AcceptsCurrentAndLegacyFormats(t *testing.T) {
	current := "TIX-ABC123-ABCDEF00000040008000000000000001"
	for _, serial := range []string{
		current,
		strings.ToLower(current),
		"TIX-ABC123-XYZ789",
		"UDUX-ABC123-XYZ789",
	} {
		if !IsSupportedTicketSerial(serial) {
			t.Errorf("expected supported serial: %s", serial)
		}
	}
}

func TestIsSupportedTicketSerial_RejectsMalformedFormats(t *testing.T) {
	for _, serial := range []string{
		"TIX-ABC12-ABCDEF00000040008000000000000001",
		"TIX-ABC123-ABCDEF0000004000800000000000000",
		"TIX-ABC123-ABCDEF000000400080000000000000011",
		"UDUX-ABC123-ABCDEF00000040008000000000000001",
		"PASS-ABC123-ABCDEF00000040008000000000000001",
		"TIX_ABC123_ABCDEF00000040008000000000000001",
	} {
		if IsSupportedTicketSerial(serial) {
			t.Errorf("expected malformed serial to be rejected: %s", serial)
		}
	}
}
