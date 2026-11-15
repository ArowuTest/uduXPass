package entities

import (
	"strings"
	"testing"
)

func TestOrderReferencesFitLegacySchemaWithHighEntropy(t *testing.T) {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	const count = 25000
	seen := make(map[string]struct{}, count)
	for i := 0; i < count; i++ {
		reference := generateOrderCode()
		if len(reference) != 16 || !strings.HasPrefix(reference, "UDX-") {
			t.Fatalf("invalid new order reference length/prefix: %q", reference)
		}
		for _, char := range reference[4:] {
			if !strings.ContainsRune(alphabet, char) {
				t.Fatalf("order reference contains unsupported character: %q", reference)
			}
		}
		if _, duplicate := seen[reference]; duplicate {
			t.Fatalf("unexpected 60-bit collision among %d generated references: %s", count, reference)
		}
		seen[reference] = struct{}{}
	}
}

func TestOrderReferenceRegenerationPreservesImmutableIdentity(t *testing.T) {
	order := NewOrder("11111111-1111-4111-8111-111111111111", "")
	originalID, originalSecret, originalCode := order.ID, order.Secret, order.Code
	order.RegenerateCode()
	if order.ID != originalID || order.Secret != originalSecret {
		t.Fatal("order reference retry mutated identity or secret")
	}
	if order.Code == originalCode {
		t.Fatal("order reference regeneration repeated identical code")
	}
	if len(order.Secret) != 32 {
		t.Fatalf("unexpected order secret length: %d", len(order.Secret))
	}
}
