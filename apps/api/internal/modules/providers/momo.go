package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// MoMo is the MTN Mobile Money Collection API. A 202 answer only means the
// request was accepted: the payer still has to confirm on their phone.
// Contract tests use a fake server; certify against MTN's sandbox before use.
type MoMo struct {
	BaseURL, SubscriptionKey, APIUser, APIKey, Environment string
	Client                                                 *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

// Capabilities implements Provider.
func (m *MoMo) Capabilities() Capabilities {
	ready := m.SubscriptionKey != "" && m.APIUser != "" && m.APIKey != ""
	return Capabilities{Rail: "mtn_momo", Name: "MTN Mobile Money", Currencies: currenciesFor(m.Environment),
		Collect: true, PhoneApproval: true, Available: ready,
		Note: "Encaissement uniquement. Nécessite un compte marchand MTN et ses clés."}
}

// The MTN sandbox only accepts EUR.
func currenciesFor(env string) []string {
	if env == "sandbox" {
		return []string{"EUR"}
	}
	return []string{"XOF", "XAF", "GHS"}
}

func (m *MoMo) call(ctx context.Context, method, path string, body any, headers map[string]string, out any) (int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(m.BaseURL, "/")+path, reader)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Ocp-Apim-Subscription-Key", m.SubscriptionKey)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	client := m.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	if out != nil && res.StatusCode < 300 {
		if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(out); err != nil {
			return res.StatusCode, err
		}
	}
	return res.StatusCode, nil
}

func (m *MoMo) auth(ctx context.Context) (map[string]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.token == "" || time.Now().After(m.expires) {
		basic, _ := http.NewRequest(http.MethodPost, "http://x", nil)
		basic.SetBasicAuth(m.APIUser, m.APIKey)
		var out struct {
			AccessToken string `json:"access_token"`
			ExpiresIn   int    `json:"expires_in"`
		}
		code, err := m.call(ctx, http.MethodPost, "/collection/token/", nil,
			map[string]string{"Authorization": basic.Header.Get("Authorization")}, &out)
		if err != nil || code != http.StatusOK || out.AccessToken == "" {
			return nil, fmt.Errorf("momo token: status %d: %v", code, err)
		}
		m.token = out.AccessToken
		m.expires = time.Now().Add(time.Duration(out.ExpiresIn)*time.Second - time.Minute)
	}
	return map[string]string{"Authorization": "Bearer " + m.token, "X-Target-Environment": m.Environment}, nil
}

// Collect implements Provider.
func (m *MoMo) Collect(ctx context.Context, r CollectRequest) (Result, error) {
	h, err := m.auth(ctx)
	if err != nil { // nothing was sent to the payer
		return Result{State: Failed, Reason: "provider_auth"}, nil
	}
	h["X-Reference-Id"] = r.Reference
	amount := strconv.FormatInt(r.AmountMinor, 10)
	if r.Currency == "GHS" || r.Currency == "EUR" { // two decimals
		amount = fmt.Sprintf("%d.%02d", r.AmountMinor/100, r.AmountMinor%100)
	}
	code, err := m.call(ctx, http.MethodPost, "/collection/v1_0/requesttopay", map[string]any{
		"amount": amount, "currency": r.Currency, "externalId": r.PaymentID,
		"payer":        map[string]string{"partyIdType": "MSISDN", "partyId": strings.TrimPrefix(r.Phone, "+")},
		"payerMessage": "Paiement BullPay", "payeeNote": r.PaymentID,
	}, h, nil)
	switch {
	case err != nil:
		return Result{}, fmt.Errorf("momo requesttopay: %w", err)
	case code == http.StatusAccepted || code == http.StatusConflict:
		return Result{State: Pending}, nil
	case code >= 400 && code < 500:
		return Result{State: Failed, Reason: "provider_rejected_" + strconv.Itoa(code)}, nil
	}
	return Result{}, fmt.Errorf("momo requesttopay: status %d", code)
}

// Status implements Provider.
func (m *MoMo) Status(ctx context.Context, r CollectRequest) (Result, error) {
	h, err := m.auth(ctx)
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Status string `json:"status"`
	}
	code, err := m.call(ctx, http.MethodGet, "/collection/v1_0/requesttopay/"+r.Reference, nil, h, &out)
	if err == nil && code == http.StatusNotFound {
		return Result{}, ErrNotReceived
	}
	if err != nil || code != http.StatusOK {
		return Result{}, fmt.Errorf("momo status: %d: %v", code, err)
	}
	switch out.Status {
	case "SUCCESSFUL":
		return Result{State: Succeeded}, nil
	case "FAILED":
		return Result{State: Failed, Reason: "provider_failed"}, nil
	}
	return Result{State: Pending}, nil
}
