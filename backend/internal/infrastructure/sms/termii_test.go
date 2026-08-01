package sms

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewTermiiSenderRejectsUnsafeConfiguration(t *testing.T) {
	t.Parallel()

	for _, cfg := range []TermiiConfig{
		{},
		{BaseURL: "http://termii.invalid", APIKey: "key", SenderID: "uduXPass"},
		{BaseURL: "https://termii.invalid", SenderID: "uduXPass"},
		{BaseURL: "https://termii.invalid", APIKey: "key", SenderID: "x"},
	} {
		if _, err := NewTermiiSender(cfg); err == nil {
			t.Fatalf("expected configuration to be rejected: %+v", cfg)
		}
	}
}

func TestTermiiSenderUsesTransactionalDNDChannel(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sms/send" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		var body sendRequest
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		if body.APIKey != "secret" || body.To != "2348031234567" || body.From != "uduXPass" {
			t.Fatalf("unexpected request: %+v", body)
		}
		if body.Type != "plain" || body.Channel != "dnd" {
			t.Fatalf("expected transactional DND message, got %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":"ok","message":"Successfully Sent","message_id_str":"abc"}`))
	}))
	defer server.Close()
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec -- test server uses an ephemeral self-signed certificate
	client.Transport = transport

	sender := &TermiiSender{
		endpoint: server.URL + "/api/sms/send",
		apiKey:   "secret",
		senderID: "uduXPass",
		client:   client,
	}
	if err := sender.Send(context.Background(), "2348031234567", "Your code is 123456"); err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
}

func TestTermiiSenderRejectsProviderFailure(t *testing.T) {
	t.Parallel()

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"code":"error","message":"upstream unavailable"}`))
	}))
	defer server.Close()
	client := server.Client()
	transport := client.Transport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.TLSClientConfig.InsecureSkipVerify = true //nolint:gosec -- test server uses an ephemeral self-signed certificate
	client.Transport = transport

	sender := &TermiiSender{
		endpoint: server.URL,
		apiKey:   "secret",
		senderID: "uduXPass",
		client:   client,
	}
	if err := sender.Send(context.Background(), "2348031234567", "Your code is 123456"); err == nil {
		t.Fatal("expected provider failure")
	}
}
