package orders

import (
	"testing"

	"github.com/google/uuid"
)

func TestNormalizeOrderLineBeneficiariesAndInputFingerprint(t *testing.T) {
	a := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	b := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	for _, tc := range []struct {
		name  string
		lines []CreateOrderLineItem
	}{
		{"missing multi-ticket declarations", []CreateOrderLineItem{{TicketTierID: a, Quantity: 2}}},
		{"wrong recipient count", []CreateOrderLineItem{{TicketTierID: a, Quantity: 2, Beneficiaries: []BeneficiaryReference{{Self: true}}}}},
		{"self and email conflict", []CreateOrderLineItem{{TicketTierID: a, Quantity: 1, Beneficiaries: []BeneficiaryReference{{Self: true, Email: "guest@example.com"}}}}},
		{"empty recipient", []CreateOrderLineItem{{TicketTierID: a, Quantity: 1, Beneficiaries: []BeneficiaryReference{{}}}}},
		{"missing tier", []CreateOrderLineItem{{TicketTierID: uuid.Nil, Quantity: 1}}},
		{"zero quantity", []CreateOrderLineItem{{TicketTierID: a, Quantity: 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := normalizeOrderLines(tc.lines); err == nil {
				t.Fatal("invalid group attendee declaration was accepted")
			}
		})
	}
	original := []CreateOrderLineItem{
		{TicketTierID: b, Quantity: 1},
		{TicketTierID: a, Quantity: 2,
			Beneficiaries: []BeneficiaryReference{
				{Self: true}, {Email: "guest@example.com"},
			},
		},
	}
	normalized, err := normalizeOrderLines(original)
	if err != nil {
		t.Fatal(err)
	}
	if len(normalized) != 2 || normalized[0].TicketTierID != a ||
		normalized[1].TicketTierID != b ||
		len(normalized[0].Beneficiaries) != 2 ||
		!normalized[1].Beneficiaries[0].Self {
		t.Fatalf("recipient normalization lost tier identity/ordinal: %+v", normalized)
	}
	again, err := normalizeOrderLines([]CreateOrderLineItem{original[1], original[0]})
	if err != nil {
		t.Fatal(err)
	}
	if beneficiaryInputFingerprint(normalized) != beneficiaryInputFingerprint(again) {
		t.Fatal("canonical OrderLine ordering changed beneficiary source fingerprint")
	}
	const crossLanguageGoldenSHA256 = "6eed5b07211cc4543e6a381dd90e21c58787e771ba0050f1fd1127f8f7e7de33"
	if actual := beneficiaryInputFingerprint(normalized); actual != crossLanguageGoldenSHA256 {
		t.Fatalf("Go/TypeScript attendee fingerprint diverged: got %s", actual)
	}
	changed := []CreateOrderLineItem{original[1], original[0]}
	changed[0].Beneficiaries = []BeneficiaryReference{
		{Self: true}, {Email: "another@example.com"},
	}
	mutated, err := normalizeOrderLines(changed)
	if err != nil {
		t.Fatal(err)
	}
	if beneficiaryInputFingerprint(normalized) == beneficiaryInputFingerprint(mutated) {
		t.Fatal("attendee changed but pending checkout fingerprint stayed identical")
	}
	// The same tier may appear in multiple API entries; normalization must
	// concatenate their recipient declarations in a stable order instead of
	// discarding, duplicating or replacing a purchased attendee.
	merged, err := normalizeOrderLines([]CreateOrderLineItem{
		{TicketTierID: a, Quantity: 1, Beneficiaries: []BeneficiaryReference{{Self: true}}},
		{TicketTierID: a, Quantity: 1, Beneficiaries: []BeneficiaryReference{{Email: "guest@example.com"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 1 || merged[0].Quantity != 2 ||
		len(merged[0].Beneficiaries) != 2 || merged[0].Beneficiaries[1].Email != "guest@example.com" {
		t.Fatalf("duplicate-tier group declarations lost recipient detail %+v", merged)
	}
}
