package sms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultTimeout       = 10 * time.Second
	defaultTermiiBaseURL = "https://api.ng.termii.com"
)

// TermiiConfig contains the server-side credentials and routing details for
// Termii's Messaging API. OTPs always use the transactional DND channel.
type TermiiConfig struct {
	BaseURL  string
	APIKey   string
	SenderID string
	Timeout  time.Duration
}

// TermiiSender is one Sender adapter. Authentication knows only the Sender
// contract and can be switched to another registered provider with SMS_PROVIDER.
type TermiiSender struct {
	endpoint string
	apiKey   string
	senderID string
	client   *http.Client
}

type sendRequest struct {
	APIKey  string `json:"api_key"`
	To      string `json:"to"`
	From    string `json:"from"`
	SMS     string `json:"sms"`
	Type    string `json:"type"`
	Channel string `json:"channel"`
}

type sendResponse struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	MessageID string `json:"message_id_str"`
}

func init() {
	RegisterProvider("termii", func(getenv EnvGetter) (Sender, error) {
		baseURL := strings.TrimSpace(getenv("TERMII_BASE_URL"))
		if baseURL == "" {
			baseURL = defaultTermiiBaseURL
		}
		return NewTermiiSender(TermiiConfig{
			BaseURL:  baseURL,
			APIKey:   getenv("TERMII_API_KEY"),
			SenderID: getenv("TERMII_SENDER_ID"),
		})
	})
}

// NewTermiiSender validates configuration up front so production cannot start
// with a sender that will only fail after an OTP has already been persisted.
func NewTermiiSender(cfg TermiiConfig) (*TermiiSender, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, errors.New("TERMII_BASE_URL is required")
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("TERMII_BASE_URL must be an absolute https URL")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("TERMII_API_KEY is required")
	}
	senderID := strings.TrimSpace(cfg.SenderID)
	if len(senderID) < 3 || len(senderID) > 11 {
		return nil, errors.New("TERMII_SENDER_ID must contain 3 to 11 characters")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &TermiiSender{
		endpoint: base + "/api/sms/send",
		apiKey:   strings.TrimSpace(cfg.APIKey),
		senderID: senderID,
		client:   &http.Client{Timeout: timeout},
	}, nil
}

// Send delivers one transactional SMS. The destination must already be in
// international digit format, which auth.NormalizePhone guarantees.
func (s *TermiiSender) Send(ctx context.Context, phone, message string) error {
	phone = strings.TrimSpace(phone)
	message = strings.TrimSpace(message)
	if phone == "" || message == "" {
		return errors.New("phone and message are required")
	}
	for _, r := range phone {
		if r < '0' || r > '9' {
			return errors.New("phone must be in international digit format")
		}
	}

	payload, err := json.Marshal(sendRequest{
		APIKey:  s.apiKey,
		To:      phone,
		From:    s.senderID,
		SMS:     message,
		Type:    "plain",
		Channel: "dnd",
	})
	if err != nil {
		return fmt.Errorf("encode SMS request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create SMS request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("send SMS request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return fmt.Errorf("read SMS response: %w", err)
	}
	var result sendResponse
	_ = json.Unmarshal(body, &result)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("SMS provider returned HTTP %d: %s", resp.StatusCode, safeProviderMessage(result.Message))
	}
	if !strings.EqualFold(strings.TrimSpace(result.Code), "ok") {
		return fmt.Errorf("SMS provider rejected message: %s", safeProviderMessage(result.Message))
	}
	return nil
}

func safeProviderMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return "unspecified provider error"
	}
	if len(message) > 200 {
		return message[:200]
	}
	return message
}
