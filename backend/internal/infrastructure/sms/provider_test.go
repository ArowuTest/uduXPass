package sms

import (
	"context"
	"testing"
)

type stubSender struct{}

func (stubSender) Send(context.Context, string, string) error { return nil }

func TestNewConfiguredSupportsRegisteredProviders(t *testing.T) {
	const providerName = "test-provider"
	RegisterProvider(providerName, func(EnvGetter) (Sender, error) { return stubSender{}, nil })

	sender, err := NewConfigured(func(name string) string {
		if name == "SMS_PROVIDER" {
			return providerName
		}
		return ""
	})
	if err != nil {
		t.Fatalf("NewConfigured returned error: %v", err)
	}
	if sender == nil {
		t.Fatal("expected configured sender")
	}
}

func TestNewConfiguredAllowsExplicitlyDisabledNonProductionProvider(t *testing.T) {
	sender, err := NewConfigured(func(string) string { return "" })
	if err != nil {
		t.Fatalf("NewConfigured returned error: %v", err)
	}
	if sender != nil {
		t.Fatal("expected nil sender when SMS_PROVIDER is empty")
	}
}

func TestNewConfiguredRejectsUnknownProvider(t *testing.T) {
	_, err := NewConfigured(func(name string) string {
		if name == "SMS_PROVIDER" {
			return "unknown-provider"
		}
		return ""
	})
	if err == nil {
		t.Fatal("expected unknown provider to be rejected")
	}
}
