//go:build integration

package payments

import "net/http"

// NewPaystackProviderForIntegration injects a synthetic HTTP endpoint only
// into integration-tag test binaries. Production builds cannot call it.
func NewPaystackProviderForIntegration(secret, endpoint string, client *http.Client) PaystackProvider {
	return PaystackProvider{secretKey: secret, baseURL: endpoint, client: client}
}
