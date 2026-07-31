package sms

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Sender is the transport contract consumed by authentication. Provider
// adapters live in this package and are selected only at composition time, so
// OTP use cases do not depend on Termii or any other vendor.
type Sender interface {
	Send(ctx context.Context, phone, message string) error
}

// EnvGetter makes provider construction testable and keeps adapters from
// reaching directly into process-global state.
type EnvGetter func(string) string

// Factory constructs one configured provider adapter.
type Factory func(EnvGetter) (Sender, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]Factory{}
)

// RegisterProvider adds an adapter to the registry. A future provider is added
// by implementing Sender and registering a factory; no auth or handler changes
// are required.
func RegisterProvider(name string, factory Factory) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" || factory == nil {
		panic("sms: provider name and factory are required")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if _, exists := registry[name]; exists {
		panic("sms: provider already registered: " + name)
	}
	registry[name] = factory
}

func isSeededE2E(getenv EnvGetter) bool {
	return strings.EqualFold(strings.TrimSpace(getenv("ENV")), "test") &&
		strings.TrimSpace(getenv("UDUXPASS_E2E_SEED")) == "YES"
}

// NewConfigured selects the adapter named by SMS_PROVIDER. Empty, "none" and
// "disabled" deliberately return nil so non-production environments can run
// without an external SMS account. The sole exception is an explicitly seeded
// E2E process: it automatically selects the file capture adapter so the normal
// repository CI can exercise real OTP flows without modifying workflow secrets
// or emitting OTPs to logs. Production cannot satisfy this exact test-only gate.
func NewConfigured(getenv EnvGetter) (Sender, error) {
	if getenv == nil {
		return nil, errors.New("sms: environment getter is required")
	}
	provider := strings.ToLower(strings.TrimSpace(getenv("SMS_PROVIDER")))
	if provider == "" && isSeededE2E(getenv) {
		provider = "capture"
	}
	switch provider {
	case "", "none", "disabled":
		return nil, nil
	}

	registryMu.RLock()
	factory, ok := registry[provider]
	registryMu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("sms: unsupported SMS_PROVIDER %q (supported: %s)", provider, strings.Join(Providers(), ", "))
	}
	return factory(getenv)
}

// Providers returns the registered provider names in stable order.
func Providers() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
