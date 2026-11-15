package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

func TestScannerDevicePublicResponsesRetainFingerprintWithoutKeyMaterial(t *testing.T) {
	fingerprint := make([]byte, 32)
	for i := range fingerprint {
		fingerprint[i] = byte(i)
	}
	device := &entities.ScannerDevice{
		ID:          uuid.New(),
		ScannerID:   uuid.New(),
		Fingerprint: fingerprint,
		PublicKey:   []byte("private-key-not-applicable-and-must-not-be-exposed"),
		Label:       "Gate A",
		Status:      entities.ScannerDevicePending,
	}
	for _, payload := range []any{
		scannerDevicePublicResponse(device),
		scannerDevicePublicList([]*entities.ScannerDevice{device}),
	} {
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		body := string(encoded)
		if !strings.Contains(body, device.FingerprintHex()) {
			t.Fatalf("missing full SHA256 fingerprint: %s", body)
		}
		for _, forbidden := range []string{"public_key", "private_key", "password_hash", "secret"} {
			if strings.Contains(body, forbidden) {
				t.Fatalf("sensitive field %q exposed by scanner device response", forbidden)
			}
		}
	}
}
