package settlement

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Rail identifies the underlying payment settlement network.
type Rail string

const (
	RailWallet    Rail = "wallet"
	RailMTNMoMo   Rail = "mtn_momo"
	RailMoovMoney Rail = "moov_money"
	RailWave      Rail = "wave"
)

var ErrUnsupportedRail = errors.New("unsupported settlement rail")

// NormalizeRail validates and canonicalizes a rail identifier (empty defaults to wallet).
func NormalizeRail(raw string) (Rail, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(RailWallet):
		return RailWallet, true
	case string(RailMTNMoMo):
		return RailMTNMoMo, true
	case string(RailMoovMoney):
		return RailMoovMoney, true
	case string(RailWave):
		return RailWave, true
	default:
		return "", false
	}
}

// Request represents a settlement instruction executed after user approval.
type Request struct {
	PaymentID   string
	MerchantID  string
	CustomerRef string
	AmountMinor int64
	Currency    string
	Rail        Rail
}

// Result contains the external settlement rail reference.
type Result struct {
	ProviderRef string
	Rail        Rail
	SettledAt   time.Time
}

// Provider abstracts Mobile Money / wallet / card settlement rails.
type Provider interface {
	Settle(ctx context.Context, req Request) (Result, error)
}

// DryRunProvider simulates instant settlement during development before real rail credentials are configured.
type DryRunProvider struct{}

func (DryRunProvider) Settle(_ context.Context, req Request) (Result, error) {
	rail := req.Rail
	if rail == "" {
		rail = RailWallet
	}
	ref := fmt.Sprintf("sim_%s_%s", rail, req.PaymentID)
	log.Printf("[SETTLEMENT:DRY-RUN] rail=%s payment=%s amount=%d %s ref=%s",
		rail, req.PaymentID, req.AmountMinor, req.Currency, ref)
	return Result{
		ProviderRef: ref,
		Rail:        rail,
		SettledAt:   time.Now().UTC(),
	}, nil
}

// RouterProvider dispatches settlement requests to rail-specific providers with an optional fallback.
type RouterProvider struct {
	Providers map[Rail]Provider
	Fallback  Provider
}

func (r *RouterProvider) Settle(ctx context.Context, req Request) (Result, error) {
	rail, ok := NormalizeRail(string(req.Rail))
	if !ok {
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedRail, req.Rail)
	}
	req.Rail = rail
	if r.Providers != nil {
		if p, exists := r.Providers[rail]; exists && p != nil {
			return p.Settle(ctx, req)
		}
	}
	if r.Fallback != nil {
		return r.Fallback.Settle(ctx, req)
	}
	return Result{}, fmt.Errorf("%w: no provider configured for %s", ErrUnsupportedRail, rail)
}

// MTNMoMoProvider calls the MTN MoMo Collection API (/collection/v1_0/requesttopay).
type MTNMoMoProvider struct {
	BaseURL         string
	SubscriptionKey string
	BearerToken     string
	Environment     string // e.g. "sandbox" or "mtnbenin"
	Client          *http.Client
}

func (m *MTNMoMoProvider) Settle(ctx context.Context, req Request) (Result, error) {
	base := strings.TrimRight(m.BaseURL, "/")
	if base == "" {
		base = "https://sandbox.momodeveloper.mtn.com"
	}
	env := strings.TrimSpace(m.Environment)
	if env == "" {
		env = "sandbox"
	}
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	payload := map[string]any{
		"amount":     strconv.FormatInt(req.AmountMinor, 10),
		"currency":   req.Currency,
		"externalId": req.PaymentID,
		"payer": map[string]string{
			"partyIdType": "MSISDN",
			"partyId":     strings.TrimPrefix(strings.TrimSpace(req.CustomerRef), "+"),
		},
		"payerMessage": "Paiement Bullpay",
		"payeeNote":    req.MerchantID,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/collection/v1_0/requesttopay", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+m.BearerToken)
	httpReq.Header.Set("X-Reference-Id", req.PaymentID)
	httpReq.Header.Set("X-Target-Environment", env)
	httpReq.Header.Set("Ocp-Apim-Subscription-Key", m.SubscriptionKey)

	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("mtn momo request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Result{}, fmt.Errorf("mtn momo returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return Result{
		ProviderRef: "momo_" + req.PaymentID,
		Rail:        RailMTNMoMo,
		SettledAt:   time.Now().UTC(),
	}, nil
}

// MoovMoneyProvider calls a Moov Money HTTP collection endpoint.
type MoovMoneyProvider struct {
	BaseURL string
	APIKey  string
	Client  *http.Client
}

func (m *MoovMoneyProvider) Settle(ctx context.Context, req Request) (Result, error) {
	base := strings.TrimRight(m.BaseURL, "/")
	if base == "" {
		return Result{}, errors.New("moov money base URL is required")
	}
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	payload := map[string]any{
		"reference":    req.PaymentID,
		"merchant_id":  req.MerchantID,
		"msisdn":       strings.TrimSpace(req.CustomerRef),
		"amount_minor": req.AmountMinor,
		"currency":     req.Currency,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/collections", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+m.APIKey)
	httpReq.Header.Set("Idempotency-Key", req.PaymentID)

	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("moov money request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Result{}, fmt.Errorf("moov money returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		TransactionID string `json:"transaction_id"`
		Reference     string `json:"reference"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out)
	ref := out.TransactionID
	if ref == "" {
		ref = out.Reference
	}
	if ref == "" {
		ref = "moov_" + req.PaymentID
	}
	return Result{
		ProviderRef: ref,
		Rail:        RailMoovMoney,
		SettledAt:   time.Now().UTC(),
	}, nil
}

// WaveProvider calls the Wave API endpoint with Bearer authentication.
type WaveProvider struct {
	BaseURL string
	APIKey  string
	Client  *http.Client
}

func (w *WaveProvider) Settle(ctx context.Context, req Request) (Result, error) {
	base := strings.TrimRight(w.BaseURL, "/")
	if base == "" {
		base = "https://api.wave.com"
	}
	client := w.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}

	payload := map[string]any{
		"amount":           strconv.FormatInt(req.AmountMinor, 10),
		"currency":         req.Currency,
		"client_reference": req.PaymentID,
		"mobile":           strings.TrimSpace(req.CustomerRef),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{}, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/payout", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+w.APIKey)
	httpReq.Header.Set("Idempotency-Key", req.PaymentID)

	resp, err := client.Do(httpReq)
	if err != nil {
		return Result{}, fmt.Errorf("wave request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Result{}, fmt.Errorf("wave returned status %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out)
	ref := out.ID
	if ref == "" {
		ref = "wave_" + req.PaymentID
	}
	return Result{
		ProviderRef: ref,
		Rail:        RailWave,
		SettledAt:   time.Now().UTC(),
	}, nil
}
