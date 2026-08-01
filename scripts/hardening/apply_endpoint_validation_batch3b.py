#!/usr/bin/env python3
"""Correct server-owned field binding and registration alias compatibility."""

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def replace_once(text: str, old: str, new: str, label: str) -> str:
    count = text.count(old)
    if count != 1:
        raise RuntimeError(f"{label}: expected 1 occurrence, found {count}")
    return text.replace(old, new)


order_path = ROOT / "backend/internal/usecases/orders/order_service.go"
order = order_path.read_text(encoding="utf-8")
order = replace_once(
    order,
    'UserID       uuid.UUID             `json:"-" validate:"required"`',
    'UserID       uuid.UUID             `json:"-"`',
    "server-owned order UserID tag",
)
order = replace_once(
    order,
    '''func (s *OrderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreateOrderResponse, error) {
\tlines, err := normalizeOrderLines(req.GetOrderLines())''',
    '''func (s *OrderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreateOrderResponse, error) {
\tif req == nil || req.UserID == uuid.Nil {
\t\treturn nil, entities.NewValidationError("user_id", "authenticated user is required")
\t}
\tlines, err := normalizeOrderLines(req.GetOrderLines())''',
    "order service authenticated user validation",
)
order_path.write_text(order, encoding="utf-8")

auth_service_path = ROOT / "backend/internal/usecases/auth/auth_service.go"
auth_service = auth_service_path.read_text(encoding="utf-8")
auth_service = replace_once(
    auth_service,
    'FirstName      string `json:"firstName" validate:"required,min=1,max=100"`',
    'FirstName      string `json:"firstName" validate:"omitempty,min=1,max=100"`',
    "registration first-name alias tag",
)
auth_service = replace_once(
    auth_service,
    'LastName       string `json:"lastName" validate:"required,min=1,max=100"`',
    'LastName       string `json:"lastName" validate:"omitempty,min=1,max=100"`',
    "registration last-name alias tag",
)
auth_service_path.write_text(auth_service, encoding="utf-8")

handler_path = ROOT / "backend/internal/interfaces/http/handlers/auth_handler.go"
handler = handler_path.read_text(encoding="utf-8")
handler = replace_once(
    handler,
    '''\treq.NormalizeAliases()

\treq.Email = strings.ToLower(strings.TrimSpace(req.Email))

\t// Validate request''',
    '''\treq.NormalizeAliases()
\tif req.FirstName == "" || req.LastName == "" {
\t\tc.JSON(http.StatusBadRequest, gin.H{"error": "Validation failed", "details": "first and last name are required"})
\t\treturn
\t}

\treq.Email = strings.ToLower(strings.TrimSpace(req.Email))

\t// Validate request''',
    "registration required names",
)
handler_path.write_text(handler, encoding="utf-8")

test_path = ROOT / "backend/internal/interfaces/http/handlers/mutation_validation_test.go"
test = test_path.read_text(encoding="utf-8")
test = replace_once(
    test,
    'import "testing"',
    '''import (
\t"testing"

\t"github.com/google/uuid"
\t"github.com/uduxpass/backend/internal/usecases/auth"
\t"github.com/uduxpass/backend/internal/usecases/orders"
)''',
    "mutation test imports",
)
test += r'''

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
'''
test_path.write_text(test, encoding="utf-8")

print("server-owned validation correction applied")
