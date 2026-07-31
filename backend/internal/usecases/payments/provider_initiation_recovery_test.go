package payments

import (
	"errors"
	"testing"
)

func TestProviderAcceptedPersistenceErrorIsDistinguishable(t *testing.T) {
	t.Parallel()

	wrapped := errors.Join(errProviderAcceptedStateNotPersisted, errors.New("database unavailable"))
	if !errors.Is(wrapped, errProviderAcceptedStateNotPersisted) {
		t.Fatal("provider-accepted persistence error must remain detectable through wrapping")
	}
}

func TestOrdinaryProviderFailureIsNotPersistenceLoss(t *testing.T) {
	t.Parallel()

	providerRejected := errors.New("provider rejected payment request")
	if errors.Is(providerRejected, errProviderAcceptedStateNotPersisted) {
		t.Fatal("ordinary provider rejection must remain eligible for failed-payment handling")
	}
}
