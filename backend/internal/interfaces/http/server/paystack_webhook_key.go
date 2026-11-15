package server

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// paystackWebhookReceiptKey avoids losing distinct refund lifecycle events in
// the existing per-provider receipt inbox. Refunds can emit multiple events
// for one transaction (pending, processing, needs-attention, failed, processed).
// Keying only on transaction reference would swallow subsequent events.
//
// A cryptographic body digest is safe even when Paystack omits a numeric
// refund ID or refund_reference from an early pending event. Duplicate byte-
// identical signed deliveries are deduplicated; different state evidence is
// independently receipted and later resolved under database row locks.
func paystackWebhookReceiptKey(event string, data map[string]interface{}, body []byte) string {
	if strings.HasPrefix(event, "refund.") {
		if len(body) == 0 {
			return ""
		}
		digest := sha256.Sum256(body)
		return "refund:" + event + ":" + hex.EncodeToString(digest[:])
	}
	return firstWebhookString(data, "reference", "id")
}
