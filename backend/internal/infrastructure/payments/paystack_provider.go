package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/uduxpass/backend/internal/domain/entities"
)

// PaystackProvider implements payment processing for Paystack
type PaystackProvider struct {
	secretKey string
	baseURL   string
	client    *http.Client
}

// NewPaystackProvider creates a new Paystack payment provider
func NewPaystackProvider(secretKey string) *PaystackProvider {
	return &PaystackProvider{
		secretKey: secretKey,
		baseURL:   "https://api.paystack.co",
		client:    &http.Client{Timeout: 30 * time.Second},
	}
}

// VerifyPayment verifies a payment with Paystack
func (p *PaystackProvider) VerifyPayment(reference string) (*PaymentResponse, error) {
	url := fmt.Sprintf("%s/transaction/verify/%s", p.baseURL, reference)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+p.secretKey)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to make request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("paystack verification returned HTTP %d", resp.StatusCode)
	}

	var verifyResp PaystackVerifyResponse
	if err := json.Unmarshal(body, &verifyResp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}

	if !verifyResp.Status {
		return nil, fmt.Errorf("paystack error: %s", verifyResp.Message)
	}

	// Convert status
	var status PaymentStatus
	switch verifyResp.Data.Status {
	case "success":
		status = PaymentStatusSuccess
	case "failed":
		status = PaymentStatusFailed
	case "abandoned":
		status = PaymentStatusCancelled
	default:
		status = PaymentStatusPending
	}

	// Parse paid_at timestamp
	var paidAt *time.Time
	if verifyResp.Data.PaidAt != nil && *verifyResp.Data.PaidAt != "" {
		if t, err := time.Parse(time.RFC3339, *verifyResp.Data.PaidAt); err == nil {
			paidAt = &t
		}
	}

	// Convert amount from kobo to naira
	amount := float64(verifyResp.Data.Amount) / 100

	return &PaymentResponse{
		ID:         strconv.FormatInt(verifyResp.Data.ID, 10),
		Reference:  verifyResp.Data.Reference,
		Status:     status,
		Amount:     amount,
		Currency:   verifyResp.Data.Currency,
		Method:     entities.PaymentMethodCard,
		GatewayRef: verifyResp.Data.GatewayResponse,
		PaidAt:     paidAt,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		Metadata: map[string]interface{}{
			"channel": verifyResp.Data.Channel,
			"fees":    verifyResp.Data.Fees,
		},
	}, nil
}

// ProcessWebhook processes Paystack webhook events
func (p *PaystackProvider) ProcessWebhook(payload []byte) (*PaymentResponse, error) {
	var event map[string]interface{}
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, fmt.Errorf("failed to unmarshal webhook payload: %w", err)
	}

	eventType, ok := event["event"].(string)
	if !ok {
		return nil, fmt.Errorf("missing event type in webhook")
	}

	if eventType != "charge.success" {
		return nil, fmt.Errorf("unsupported event type: %s", eventType)
	}

	data, ok := event["data"].(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("missing data in webhook")
	}

	reference, ok := data["reference"].(string)
	if !ok {
		return nil, fmt.Errorf("missing reference in webhook data")
	}

	// Verify the payment to ensure authenticity
	return p.VerifyPayment(reference)
}

// ErrPaystackInitiationUncertain means the POST may have been accepted.
var ErrPaystackInitiationUncertain = errors.New("paystack initiation outcome uncertain")

// InitializeTransaction initializes a transaction with Paystack
func (p *PaystackProvider) InitializeTransaction(ctx context.Context, request PaystackPaymentRequest) (*PaymentResponse, error) {
	if !p.RefundAuthorityConfigured() {
		return nil, errors.New("paystack provider is not configured")
	}
	endpoint := fmt.Sprintf("%s/transaction/initialize", p.baseURL)

	// Convert amount to kobo (Paystack uses kobo for NGN)
	amountInKobo := int64(math.Round(request.Amount * 100))

	payload := map[string]interface{}{
		"email":        request.Email,
		"amount":       amountInKobo,
		"reference":    request.Reference,
		"currency":     request.Currency,
		"callback_url": request.CallbackURL,
		"metadata":     request.Metadata,
	}

	jsonPayload, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewBuffer(jsonPayload))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+p.secretKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: transport failure: %v", ErrPaystackInitiationUncertain, err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: response read failed", ErrPaystackInitiationUncertain)
	}

	var paystackResp PaystackResponse
	if err := json.Unmarshal(body, &paystackResp); err != nil {
		return nil, fmt.Errorf("%w: invalid response", ErrPaystackInitiationUncertain)
	}

	if !paystackResp.Status || resp.StatusCode != http.StatusOK {
		// A definitive validation/auth rejection is distinct from a lost ACK.
		if !paystackResp.Status && (resp.StatusCode == 400 || resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 422) {
			return nil, fmt.Errorf("paystack rejected initiation (HTTP %d)", resp.StatusCode)
		}
		return nil, fmt.Errorf("%w: HTTP %d", ErrPaystackInitiationUncertain, resp.StatusCode)
	}

	// Extract authorization URL from response
	authURL, _ := paystackResp.Data["authorization_url"].(string)
	accessCode, _ := paystackResp.Data["access_code"].(string)
	ref, _ := paystackResp.Data["reference"].(string)
	parsed, parseErr := url.Parse(authURL)
	if ref != request.Reference || strings.TrimSpace(accessCode) == "" || parseErr != nil || parsed.Scheme != "https" || parsed.Hostname() != "checkout.paystack.com" || parsed.User != nil {
		return nil, fmt.Errorf("%w: invalid reference or checkout URL", ErrPaystackInitiationUncertain)
	}
	return &PaymentResponse{
		ID:            accessCode,
		Reference:     ref,
		Status:        "pending",
		Amount:        request.Amount,
		Currency:      request.Currency,
		Method:        entities.PaymentMethodCard,
		PaymentURL:    authURL,
		TransactionID: accessCode,
		Message:       "Transaction initialized successfully",
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}, nil
}

// PaystackPaymentRequest represents a Paystack payment request (local definition)
type PaystackPaymentRequest struct {
	Amount      float64           `json:"amount"`
	Currency    string            `json:"currency"`
	Email       string            `json:"email"`
	Reference   string            `json:"reference"`
	CallbackURL string            `json:"callback_url"`
	Metadata    map[string]string `json:"metadata"`
}
