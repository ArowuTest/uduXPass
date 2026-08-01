#!/usr/bin/env python3
"""Enforce the order request's semantic alias contract."""

from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]

order_path = ROOT / "backend/internal/usecases/orders/order_service.go"
order = order_path.read_text(encoding="utf-8")
anchor = '''func (s *OrderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreateOrderResponse, error) {
\tif req == nil || req.UserID == uuid.Nil {
\t\treturn nil, entities.NewValidationError("user_id", "authenticated user is required")
\t}
\tlines, err := normalizeOrderLines(req.GetOrderLines())'''
replacement = '''func (s *OrderService) CreateOrder(ctx context.Context, req *CreateOrderRequest) (*CreateOrderResponse, error) {
\tif req == nil || req.UserID == uuid.Nil {
\t\treturn nil, entities.NewValidationError("user_id", "authenticated user is required")
\t}
\tif err := req.Validate(); err != nil {
\t\treturn nil, entities.NewValidationError("order_lines", err.Error())
\t}
\tlines, err := normalizeOrderLines(req.GetOrderLines())'''
if order.count(anchor) != 1:
    raise SystemExit(f"order semantic validation anchor count={order.count(anchor)}, expected 1")
order_path.write_text(order.replace(anchor, replacement), encoding="utf-8")

test_path = ROOT / "backend/internal/interfaces/http/handlers/mutation_validation_test.go"
test = test_path.read_text(encoding="utf-8")
if "func TestCreateOrderRejectsConflictingAliases" in test:
    raise SystemExit("conflicting-alias regression test already exists")
test += r'''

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
'''
test_path.write_text(test, encoding="utf-8")

print("order alias validation enforcement applied")
