package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bullpay/api/internal/config"
	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/webhooks"
)

type spyPush struct {
	count int
	last  payments.PaymentRequest
}

func (s *spyPush) SendPaymentPrompt(_ context.Context, _ payments.Device, pr payments.PaymentRequest) error {
	s.count++
	s.last = pr
	return nil
}

func newTestServer(t *testing.T) (*Server, *payments.Store, *spyPush, config.Config) {
	t.Helper()
	cfg := config.Load()
	store := payments.NewStore(cfg.PublicWebBaseURL, cfg.DeepLinkScheme)
	sp := &spyPush{}
	wd := webhooks.NewDispatcher()
	wd.Backoffs = nil
	return NewServer(cfg, store, sp, wd), store, sp, cfg
}

func TestPaymentLifecycle_PushAndWebhook(t *testing.T) {
	srv, _, sp, cfg := newTestServer(t)

	webhookCh := make(chan string, 1)
	var gotSig string
	var gotBody []byte
	merchantWH := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Bullpay-Signature")
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(r.Body)
		gotBody = buf.Bytes()
		webhookCh <- r.Header.Get("X-Bullpay-Event")
		w.WriteHeader(http.StatusOK)
	}))
	defer merchantWH.Close()

	// 1. Register user device token
	regBody := `{"customer_ref":"+2290102030405","platform":"android","push_token":"fcm_tok_123"}`
	req := httptest.NewRequest(http.MethodPost, "/v1/devices/register", strings.NewReader(regBody))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on device register, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Create payment request with Idempotency-Key and 2-digit number matching
	createPayload := map[string]any{
		"amount_minor":         5000,
		"currency":             "XOF",
		"merchant_ref":         "order_101",
		"description":          "T-shirt coton",
		"customer_ref":         "+2290102030405",
		"webhook_url":          merchantWH.URL,
		"require_digits_match": true,
	}
	rawCreate, _ := json.Marshal(createPayload)
	req = httptest.NewRequest(http.MethodPost, "/v1/payments/requests", bytes.NewReader(rawCreate))
	req.Header.Set("X-API-Key", cfg.DevMerchantKey)
	req.Header.Set("Idempotency-Key", "idem_101")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create, got %d: %s", rec.Code, rec.Body.String())
	}

	var created payments.PaymentRequest
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if !created.PushDispatched || sp.count != 1 {
		t.Fatalf("expected push to be dispatched once, got dispatched=%t count=%d", created.PushDispatched, sp.count)
	}
	if len(created.ConfirmDigits) != 2 {
		t.Fatalf("expected 2-digit confirm code, got %q", created.ConfirmDigits)
	}

	// 3. Replaying with same Idempotency-Key returns same payment without second push
	req = httptest.NewRequest(http.MethodPost, "/v1/payments/requests", bytes.NewReader(rawCreate))
	req.Header.Set("X-API-Key", cfg.DevMerchantKey)
	req.Header.Set("Idempotency-Key", "idem_101")
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || sp.count != 1 {
		t.Fatalf("expected idempotent replay 200 with count=1, got status=%d count=%d", rec.Code, sp.count)
	}

	// 4. Confirm with wrong digits fails
	badConfirm := httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+created.ID+"/confirm", strings.NewReader(`{"digits":"xx"}`))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, badConfirm)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong digits, got %d", rec.Code)
	}

	// 5. Confirm with matching digits succeeds and triggers signed webhook
	okBody, _ := json.Marshal(map[string]string{"digits": created.ConfirmDigits, "auth_method": "biometric"})
	okConfirm := httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+created.ID+"/confirm", bytes.NewReader(okBody))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, okConfirm)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for confirm, got %d: %s", rec.Code, rec.Body.String())
	}

	select {
	case evt := <-webhookCh:
		if evt != "payment.succeeded" {
			t.Fatalf("expected payment.succeeded webhook, got %s", evt)
		}
		if !strings.HasPrefix(gotSig, "t=") || !strings.Contains(gotSig, ",v1=") || len(gotBody) == 0 {
			t.Fatalf("unexpected webhook signature header: %q", gotSig)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for webhook delivery")
	}

	// 6. Second resolve returns 409 Conflict
	dupReject := httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+created.ID+"/reject", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, dupReject)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate resolve, got %d", rec.Code)
	}
}

func TestPaymentExpiryAndUnauthorized(t *testing.T) {
	srv, store, _, cfg := newTestServer(t)

	// Missing API key
	req := httptest.NewRequest(http.MethodPost, "/v1/payments/requests", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without API key, got %d", rec.Code)
	}

	base := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return base })

	req = httptest.NewRequest(http.MethodPost, "/v1/payments/requests", strings.NewReader(`{
		"amount_minor": 1500,
		"currency": "XOF",
		"merchant_ref": "ord_exp",
		"description": "Test expiry",
		"expires_in_seconds": 60
	}`))
	req.Header.Set("X-API-Key", cfg.DevMerchantKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	var pr payments.PaymentRequest
	_ = json.Unmarshal(rec.Body.Bytes(), &pr)

	// Advance clock past TTL
	store.SetClock(func() time.Time { return base.Add(61 * time.Second) })

	confirm := httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+pr.ID+"/confirm", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, confirm)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for expired payment, got %d: %s", rec.Code, rec.Body.String())
	}
}
