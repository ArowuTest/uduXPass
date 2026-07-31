package payments

import (
	"errors"
	"testing"
)

func TestProviderAcceptedPersistenceErrorIsDistinguishable(t *testing.T) {
	wrapped := errors.Join(errProviderAcceptedStateNotPersisted, errors.New("database unavailable"))
	if !errors.Is(wrapped, errProviderAcceptedStateNotPersisted) {
		t.Fatal("provider-accepted persistence error must remain detectable through wrapping")
	}
}
