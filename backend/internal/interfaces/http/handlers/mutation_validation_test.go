package handlers

import "testing"

func TestValidateTrustedHTTPURL(t *testing.T) {
	if err := ValidateTrustedHTTPURL("https://app.example.com/orders/123", "https://app.example.com"); err != nil {
		t.Fatalf("trusted callback rejected: %v", err)
	}
	for _, candidate := range []string{
		"https://evil.example/orders/123",
		"javascript:alert(1)",
		"https://user:pass@app.example.com/orders/123",
	} {
		if err := ValidateTrustedHTTPURL(candidate, "https://app.example.com"); err == nil {
			t.Fatalf("expected callback rejection for %q", candidate)
		}
	}
}

func TestValidatePaymentCustomerFields(t *testing.T) {
	if err := ValidatePaymentCustomerFields("buyer@example.com", "+2348012345678", "Buyer", "Example"); err != nil {
		t.Fatalf("valid customer rejected: %v", err)
	}
	if err := ValidatePaymentCustomerFields("not-an-email", "", "", ""); err == nil {
		t.Fatal("expected malformed email rejection")
	}
}

func TestValidateProviderReference(t *testing.T) {
	if err := ValidateProviderReference("paystack_ref-123.abc"); err != nil {
		t.Fatalf("valid reference rejected: %v", err)
	}
	for _, value := range []string{"", "../../etc/passwd", "ref with spaces"} {
		if err := ValidateProviderReference(value); err == nil {
			t.Fatalf("expected provider reference rejection for %q", value)
		}
	}
}
