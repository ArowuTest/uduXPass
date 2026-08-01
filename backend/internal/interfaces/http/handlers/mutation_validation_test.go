package handlers

import (
	"testing"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/usecases/admin"
	"github.com/uduxpass/backend/internal/usecases/auth"
	"github.com/uduxpass/backend/internal/usecases/orders"
)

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

func TestCreateOrderBindingAllowsServerOwnedUserID(t *testing.T) {
	body := `{"order_lines":[{"ticket_tier_id":"11111111-1111-4111-8111-111111111111","quantity":1}]}`
	var request orders.CreateOrderRequest
	if err := bindStrictJSON(testJSONContext(body), &request); err != nil {
		t.Fatalf("client order body rejected before authenticated UserID assignment: %v", err)
	}
	if request.UserID != uuid.Nil {
		t.Fatalf("client body populated server-owned UserID: %s", request.UserID)
	}
}

func TestRegistrationSnakeCaseAliasesSurviveStrictBinding(t *testing.T) {
	body := `{"email":"alias@example.com","password":"StrongPass!234","first_name":"Ada","last_name":"Lovelace"}`
	var request auth.RegisterRequest
	if err := bindStrictJSON(testJSONContext(body), &request); err != nil {
		t.Fatalf("legacy registration aliases rejected by strict binding: %v", err)
	}
	if err := request.ValidateAliases(); err != nil {
		t.Fatalf("valid aliases rejected: %v", err)
	}
	request.NormalizeAliases()
	if request.FirstName != "Ada" || request.LastName != "Lovelace" {
		t.Fatalf("aliases not normalized: first=%q last=%q", request.FirstName, request.LastName)
	}
}

func TestCreateOrderRejectsConflictingAliases(t *testing.T) {
	line := orders.CreateOrderLineItem{
		TicketTierID: uuid.MustParse("11111111-1111-4111-8111-111111111111"),
		Quantity:     1,
	}
	request := orders.CreateOrderRequest{
		OrderLines: []orders.CreateOrderLineItem{line},
		Items:      []orders.CreateOrderLineItem{line},
	}
	if err := request.Validate(); err == nil {
		t.Fatal("expected conflicting order_lines/items aliases to be rejected")
	}
}

func TestAdminTrustedIDsAreNotClientBound(t *testing.T) {
	var password admin.ChangePasswordRequest
	if err := bindStrictJSON(testJSONContext(`{"current_password":"CurrentPass!1","new_password":"NewPass!234"}`), &password); err != nil {
		t.Fatalf("admin password body rejected before trusted AdminID assignment: %v", err)
	}
	if password.AdminID != uuid.Nil {
		t.Fatalf("client populated server-owned password AdminID: %s", password.AdminID)
	}
	if err := bindStrictJSON(testJSONContext(`{"admin_id":"11111111-1111-4111-8111-111111111111","current_password":"CurrentPass!1","new_password":"NewPass!234"}`), &password); err == nil {
		t.Fatal("expected spoofed admin_id field to be rejected")
	}

	var update admin.UpdateAdminRequest
	if err := bindStrictJSON(testJSONContext(`{"first_name":"Updated"}`), &update); err != nil {
		t.Fatalf("admin update body rejected before trusted path AdminID assignment: %v", err)
	}
	if update.AdminID != uuid.Nil {
		t.Fatalf("client populated server-owned update AdminID: %s", update.AdminID)
	}
}
