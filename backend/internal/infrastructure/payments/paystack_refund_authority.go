package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// RefundProviderEvidence is Paystack's observed refund state, not an Order
// refund or ticket cancellation. Only verified 'processed' may authorise those
// later transitions, after source/amount/currency checks in the Payment use case.
type RefundProviderEvidence struct {
	ID                   int64
	Reference            string
	TransactionID        int64
	TransactionReference string
	AmountMinor          int64
	Currency             string
	Status               string
}

var (
	refundReferencePattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)
	ErrRefundReferenceNotFound = errors.New("paystack refund reference is not visible yet")
	ErrRefundProviderEvidence  = errors.New("paystack refund evidence does not match expected identity")
)

func validRefundState(status string) bool {
	switch status {
	case "pending", "processing", "needs-attention", "processed", "failed":
		return true
	default:
		return false
	}
}

type paystackRefundWire struct {
	ID          int64           `json:"id"`
	Reference   string          `json:"reference"`
	Transaction json.RawMessage `json:"transaction"`
	Status      string          `json:"status"`
	Currency    string          `json:"currency"`
	Amount      int64           `json:"amount"`
}

func (w paystackRefundWire) validated(expectedRef string) (*RefundProviderEvidence, error) {
	if w.Reference != expectedRef || w.ID <= 0 || w.Amount <= 0 ||
		len(w.Currency) != 3 || !validRefundState(w.Status) {
		return nil, fmt.Errorf("%w: incomplete provider refund identity/status", ErrRefundProviderEvidence)
	}
	e := &RefundProviderEvidence{
		ID: w.ID, Reference: w.Reference, AmountMinor: w.Amount,
		Currency: w.Currency, Status: w.Status,
	}
	if len(w.Transaction) == 0 || string(w.Transaction) == "null" {
		return nil, fmt.Errorf("%w: refund lacks source transaction", ErrRefundProviderEvidence)
	}
	if w.Transaction[0] == '{' {
		var tx struct {
			ID        int64  `json:"id"`
			Reference string `json:"reference"`
		}
		if err := json.Unmarshal(w.Transaction, &tx); err != nil {
			return nil, fmt.Errorf("%w: invalid source transaction object", ErrRefundProviderEvidence)
		}
		e.TransactionID, e.TransactionReference = tx.ID, tx.Reference
	} else {
		if err := json.Unmarshal(w.Transaction, &e.TransactionID); err != nil {
			return nil, fmt.Errorf("%w: invalid source transaction ID", ErrRefundProviderEvidence)
		}
	}
	if e.TransactionID <= 0 {
		return nil, fmt.Errorf("%w: source transaction ID is absent", ErrRefundProviderEvidence)
	}
	return e, nil
}

// CreateRefundWithReference makes at most one Paystack POST for the explicitly
// persisted business reference. If the same reference already exists (409), it
// fetches that exact refund, never generates or retries under another reference.
// This is provider initiation evidence, never refund financial finality.
func (p *PaystackProvider) CreateRefundWithReference(
	ctx context.Context, transactionRef, refundRef string, amountMinor int64, currency string,
) (*RefundProviderEvidence, error) {
	if p == nil || strings.TrimSpace(p.secretKey) == "" || p.client == nil {
		return nil, errors.New("Paystack refund provider is unavailable")
	}
	if strings.TrimSpace(transactionRef) == "" || !refundReferencePattern.MatchString(refundRef) ||
		amountMinor <= 0 || len(currency) != 3 {
		return nil, errors.New("invalid Paystack refund amount or reference")
	}
	body, err := json.Marshal(map[string]interface{}{
		"transaction": transactionRef, "reference": refundRef,
		"amount": amountMinor, "currency": currency,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/refund", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.secretKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("create Paystack refund with stored reference: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusConflict {
		// Paystack documents 409 for an already used refund reference.
		return p.FetchRefundByReference(ctx, refundRef)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Paystack refund initiation returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Status bool               `json:"status"`
		Data   paystackRefundWire `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || !envelope.Status {
		return nil, errors.New("Paystack did not confirm refund initiation")
	}
	e, err := envelope.Data.validated(refundRef)
	if err != nil {
		return nil, err
	}
	if e.TransactionReference != "" && e.TransactionReference != transactionRef {
		return nil, fmt.Errorf("%w: initiated refund belongs to a different charge", ErrRefundProviderEvidence)
	}
	if !strings.EqualFold(e.Currency, currency) || e.AmountMinor != amountMinor {
		return nil, fmt.Errorf("%w: initiated amount or currency differs", ErrRefundProviderEvidence)
	}
	return e, nil
}

// FetchRefundByReference is the documented Paystack GET /refund?reference= API.
// The caller must separately compare the numeric source TransactionID against
// Paystack's independently verified payment ID; no refund status alone is
// sufficient to void tickets or free physical seats.
func (p *PaystackProvider) FetchRefundByReference(
	ctx context.Context, refundRef string,
) (*RefundProviderEvidence, error) {
	if p == nil || strings.TrimSpace(p.secretKey) == "" || p.client == nil ||
		!refundReferencePattern.MatchString(refundRef) {
		return nil, errors.New("invalid Paystack refund verification configuration/reference")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		p.baseURL+"/refund?reference="+url.QueryEscape(refundRef), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+p.secretKey)
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch Paystack refund by reference: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Paystack refund fetch returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Status bool                 `json:"status"`
		Data   []paystackRefundWire `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil || !envelope.Status {
		return nil, errors.New("invalid Paystack refund lookup response")
	}
	if len(envelope.Data) == 0 {
		return nil, ErrRefundReferenceNotFound
	}
	if len(envelope.Data) != 1 {
		return nil, fmt.Errorf("%w: non-unique reference result", ErrRefundProviderEvidence)
	}
	return envelope.Data[0].validated(refundRef)
}

func (p *PaystackProvider) RefundAuthorityConfigured() bool {
	return p != nil && p.client != nil && strings.TrimSpace(p.secretKey) != ""
}
