package server

import (
	"testing"
)

func TestPaystackRefundWebhookReceiptKeyPreservesLifecycle(t *testing.T) {
	base := map[string]interface{}{
		"transaction_reference": "charge-123",
		"refund_reference":      nil,
	}
	pending := []byte(`{"event":"refund.pending","data":{"transaction_reference":"charge-123","refund_reference":null,"status":"pending"}}`)
	processed := []byte(`{"event":"refund.processed","data":{"transaction_reference":"charge-123","refund_reference":null,"status":"processed"}}`)
	pendingKey := paystackWebhookReceiptKey("refund.pending", base, pending)
	processedKey := paystackWebhookReceiptKey("refund.processed", base, processed)
	if pendingKey == "" || processedKey == "" || pendingKey == processedKey {
		t.Fatalf("separate refund status events collapsed into one receipt pending=%q processed=%q", pendingKey, processedKey)
	}
	if again := paystackWebhookReceiptKey("refund.pending", base, pending); again != pendingKey {
		t.Fatalf("identical signed webhook retry was not deduplicated: %q vs %q", pendingKey, again)
	}
	if got := paystackWebhookReceiptKey("refund.pending", base, nil); got != "" {
		t.Fatalf("empty refund webhook body accepted: %q", got)
	}
	charge := map[string]interface{}{"reference": "charge-123"}
	if got := paystackWebhookReceiptKey("charge.success", charge, []byte("charge-event")); got != "charge-123" {
		t.Fatalf("legacy charge idempotency reference was modified: %q", got)
	}
}
