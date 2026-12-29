package payments

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/uduxpass/backend/internal/domain/entities"
)

// MoMoProvider implements the MTN MoMo Collections API (see
// https://momodeveloper.mtn.com). This is a from-scratch implementation of the
// real API — the previous version hit made-up endpoints
// ({baseURL}/payments/initialize, /payments/verify/:ref) that don't exist on
// MTN's platform, had RequestToPay/GetTransactionStatus as hardcoded stubs, and
// had no OAuth2 token handling at all.
type MoMoProvider struct {
	apiUser         string
	apiKey          string
	subscriptionKey string
	environment     string // sent as X-Target-Environment, e.g. "sandbox" or a production market name
	baseURL         string
	callbackURL     string
	client          *http.Client

	mu          sync.Mutex
	cachedToken string
	tokenExpiry time.Time
}

// MoMoConfig holds MTN MoMo Collections API credentials.
//   - APIUser: the API User UUID created during MTN provisioning
//     (POST /v1_0/apiuser in sandbox; MTN-provisioned in production).
//   - APIKey: the API Key generated for that API User — used as the password
//     half of the Basic Auth exchange for an access token.
//   - SubscriptionKey: the Ocp-Apim-Subscription-Key for the Collections product,
//     from the MTN MoMo developer portal.
//   - Environment: sent as X-Target-Environment on every call; "sandbox" for
//     the sandbox base URL, or the market-specific name MTN assigns in
//     production (e.g. "mtnnigeria").
type MoMoConfig struct {
	APIUser         string
	APIKey          string
	SubscriptionKey string
	Environment     string
	CallbackURL     string
}

// ErrMoMoNotConfigured is returned by every method when credentials are
// incomplete, so callers (eligibility checks, payment initiation) can degrade
// gracefully — MoMo being unconfigured must never break Paystack checkout.
var ErrMoMoNotConfigured = fmt.Errorf("momo provider is not configured")

func NewMoMoProvider(cfg MoMoConfig) *MoMoProvider {
	env := cfg.Environment
	if env == "" {
		env = "sandbox"
	}
	baseURL := "https://sandbox.momodeveloper.mtn.com"
	if env != "sandbox" {
		// Production base URL is market-specific; MTN provisions this per
		// deployment. This default covers MTN's general proxy host — override
		// by changing this constant if a specific market requires a different host.
		baseURL = "https://proxy.momoapi.mtn.com"
	}
	return &MoMoProvider{
		apiUser:         cfg.APIUser,
		apiKey:          cfg.APIKey,
		subscriptionKey: cfg.SubscriptionKey,
		environment:     env,
		baseURL:         baseURL,
		callbackURL:     cfg.CallbackURL,
		client:          &http.Client{Timeout: 20 * time.Second},
	}
}

func (m *MoMoProvider) configured() bool {
	return m != nil && m.client != nil && strings.TrimSpace(m.apiUser) != "" && strings.TrimSpace(m.apiKey) != "" && strings.TrimSpace(m.subscriptionKey) != ""
}
func (m *MoMoProvider) Configured() bool { return m.configured() }

// getToken exchanges the API user/key for a bearer token via
// POST /collection/token/, caching it until shortly before expiry.
func (m *MoMoProvider) getToken(ctx context.Context) (string, error) {
	if !m.configured() {
		return "", ErrMoMoNotConfigured
	}

	m.mu.Lock()
	if m.cachedToken != "" && time.Now().Before(m.tokenExpiry) {
		tok := m.cachedToken
		m.mu.Unlock()
		return tok, nil
	}
	m.mu.Unlock()

	url := fmt.Sprintf("%s/collection/token/", m.baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
	if err != nil {
		return "", fmt.Errorf("build momo token request: %w", err)
	}
	basic := base64.StdEncoding.EncodeToString([]byte(m.apiUser + ":" + m.apiKey))
	req.Header.Set("Authorization", "Basic "+basic)
	req.Header.Set("Ocp-Apim-Subscription-Key", m.subscriptionKey)

	resp, err := m.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("momo token request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read momo token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("momo token request returned %d: %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil {
		return "", fmt.Errorf("parse momo token response: %w", err)
	}
	if tokenResp.AccessToken == "" {
		return "", fmt.Errorf("momo token response missing access_token")
	}

	expiresIn := tokenResp.ExpiresIn
	if expiresIn <= 30 {
		expiresIn = 3600
	}

	m.mu.Lock()
	m.cachedToken = tokenResp.AccessToken
	m.tokenExpiry = time.Now().Add(time.Duration(expiresIn-30) * time.Second)
	m.mu.Unlock()

	return tokenResp.AccessToken, nil
}

func (m *MoMoProvider) setCommonHeaders(req *http.Request, token string) {
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Ocp-Apim-Subscription-Key", m.subscriptionKey)
	req.Header.Set("X-Target-Environment", m.environment)
	req.Header.Set("Content-Type", "application/json")
}

// CheckAccountHolderActive reports whether an MSISDN has an active MTN MoMo
// wallet (GET /collection/v1_0/accountholder/msisdn/{msisdn}/active). A 404
// (the MSISDN isn't a MoMo account at all) and a 200 {"result":false} both
// resolve to (false, nil); only transport/auth failures return an error, so
// callers can distinguish "not eligible" from "couldn't check."
func (m *MoMoProvider) CheckAccountHolderActive(ctx context.Context, msisdn string) (bool, error) {
	if !m.configured() {
		return false, ErrMoMoNotConfigured
	}
	token, err := m.getToken(ctx)
	if err != nil {
		return false, err
	}

	url := fmt.Sprintf("%s/collection/v1_0/accountholder/msisdn/%s/active", m.baseURL, msisdn)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false, fmt.Errorf("build accountholder request: %w", err)
	}
	m.setCommonHeaders(req, token)

	resp, err := m.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("accountholder request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return false, fmt.Errorf("read accountholder response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("accountholder check returned %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Result bool `json:"result"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return false, fmt.Errorf("parse accountholder response: %w", err)
	}
	return result.Result, nil
}

// ErrMoMoInitiationUncertain means the provider may have accepted the POST.
var ErrMoMoInitiationUncertain = errors.New("momo initiation outcome uncertain")

// RequestToPay initiates a Collections request-to-pay
// (POST /collection/v1_0/requesttopay). The call returns 202 Accepted with no
// body; the generated X-Reference-Id is the transaction id used to poll status.
func (m *MoMoProvider) RequestToPay(ctx context.Context, request MoMoPaymentRequest) (*PaymentResponse, error) {
	if !m.configured() {
		return nil, ErrMoMoNotConfigured
	}
	token, err := m.getToken(ctx)
	if err != nil {
		return nil, err
	}

	// Use the caller's payment UUID as MTN's idempotency key whenever it is
	// valid. The payment row persists this value before the network call, so a
	// process/database failure can retry without issuing a second request-to-pay.
	referenceID := strings.TrimSpace(request.ExternalID)
	if _, err := uuid.Parse(referenceID); err != nil {
		return nil, fmt.Errorf("invalid payment reference")
	}
	currency := request.Currency
	if currency == "" {
		currency = "NGN"
	}
	payload := map[string]interface{}{
		"amount":     fmt.Sprintf("%.2f", request.Amount),
		"currency":   currency,
		"externalId": request.ExternalID,
		"payer": map[string]string{
			"partyIdType": "MSISDN",
			"partyId":     request.Phone,
		},
		"payerMessage": request.PayerMessage,
		"payeeNote":    request.PayeeNote,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal requesttopay payload: %w", err)
	}

	url := fmt.Sprintf("%s/collection/v1_0/requesttopay", m.baseURL)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build requesttopay request: %w", err)
	}
	m.setCommonHeaders(req, token)
	req.Header.Set("X-Reference-Id", referenceID)

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: transport failure: %v", ErrMoMoInitiationUncertain, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusConflict {
		// A gateway failure or timeout is not evidence that the charge was rejected.
		if resp.StatusCode == 400 || resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 422 {
			return nil, fmt.Errorf("requesttopay rejected (HTTP %d)", resp.StatusCode)
		}
		return nil, fmt.Errorf("%w: HTTP %d", ErrMoMoInitiationUncertain, resp.StatusCode)
	}

	// MTN returns 409 when this X-Reference-Id already exists. Because the
	// reference is our persisted payment UUID, that is a safe idempotent replay,
	// not a new charge. Return the existing pending reference for status polling.
	message := "Payment request sent — approve it on your phone to complete."
	if resp.StatusCode == http.StatusConflict {
		message = "An existing payment request was resumed; approve it on your phone or check its status."
	}
	now := time.Now()
	return &PaymentResponse{
		ID:            referenceID,
		Reference:     referenceID,
		TransactionID: referenceID,
		Status:        PaymentStatusPending,
		Amount:        request.Amount,
		Currency:      currency,
		Method:        entities.PaymentMethodMoMo,
		Message:       message,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

// GetTransactionStatus polls a request-to-pay's current status
// (GET /collection/v1_0/requesttopay/{referenceId}). Unlike the previous
// sandbox-stub version, MTN's real status response does include amount and
// currency, so callers can (and now do) validate the settled amount.
func (m *MoMoProvider) GetTransactionStatus(ctx context.Context, referenceID string) (*PaymentResponse, error) {
	if !m.configured() {
		return nil, ErrMoMoNotConfigured
	}
	token, err := m.getToken(ctx)
	if err != nil {
		return nil, err
	}

	url := fmt.Sprintf("%s/collection/v1_0/requesttopay/%s", m.baseURL, referenceID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("build status request: %w", err)
	}
	m.setCommonHeaders(req, token)

	resp, err := m.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("status request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read status response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status request returned %d: %s", resp.StatusCode, string(body))
	}

	var statusResp struct {
		Amount     string `json:"amount"`
		Currency   string `json:"currency"`
		ExternalID string `json:"externalId"`
		Status     string `json:"status"` // SUCCESSFUL | FAILED | PENDING
	}
	if err := json.Unmarshal(body, &statusResp); err != nil {
		return nil, fmt.Errorf("parse status response: %w", err)
	}

	var status PaymentStatus
	switch statusResp.Status {
	case "SUCCESSFUL":
		status = PaymentStatusSuccess
	case "FAILED":
		status = PaymentStatusFailed
	default:
		status = PaymentStatusPending
	}

	// Successful provider status without a trustworthy settled amount/currency
	// is not financial finality. Parse the entire decimal rather than accepting
	// a partially scanned prefix or swallowing conversion failures.
	var amount float64
	if rawAmount := strings.TrimSpace(statusResp.Amount); rawAmount != "" {
		amount, err = strconv.ParseFloat(rawAmount, 64)
		if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) || amount < 0 {
			return nil, fmt.Errorf("momo transaction status returned invalid amount")
		}
	}
	if status == PaymentStatusSuccess && (amount <= 0 || strings.TrimSpace(statusResp.Currency) == "") {
		return nil, fmt.Errorf("momo successful transaction is missing settled amount or currency")
	}
	if statusResp.ExternalID != "" && statusResp.ExternalID != referenceID {
		return nil, fmt.Errorf("momo status response external ID does not match requested payment reference")
	}

	now := time.Now()
	return &PaymentResponse{
		ID:            referenceID,
		Reference:     referenceID,
		TransactionID: referenceID,
		Status:        status,
		Amount:        amount,
		Currency:      statusResp.Currency,
		Method:        entities.PaymentMethodMoMo,
		Message:       statusResp.Status,
		CreatedAt:     now,
		UpdatedAt:     now,
	}, nil
}

// ProcessWebhook re-verifies via GetTransactionStatus rather than trusting the
// payload — MTN Collections callbacks (when registered at provisioning time)
// carry a referenceId; we never act on a webhook's claimed status directly.
func (m *MoMoProvider) ProcessWebhook(payload []byte) (*PaymentResponse, error) {
	var event map[string]interface{}
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, fmt.Errorf("failed to unmarshal webhook payload: %w", err)
	}
	reference, _ := event["referenceId"].(string)
	if reference == "" {
		reference, _ = event["reference"].(string)
	}
	if reference == "" {
		return nil, fmt.Errorf("missing reference in webhook")
	}
	return m.GetTransactionStatus(context.Background(), reference)
}

// MoMoPaymentRequest represents a Mobile Money payment request (local definition,
// distinct from the usecases/payments package's own type of the same name).
type MoMoPaymentRequest struct {
	Amount       float64 `json:"amount"`
	Currency     string  `json:"currency"`
	ExternalID   string  `json:"external_id"`
	Phone        string  `json:"phone"`
	PayerMessage string  `json:"payer_message"`
	PayeeNote    string  `json:"payee_note"`
}
