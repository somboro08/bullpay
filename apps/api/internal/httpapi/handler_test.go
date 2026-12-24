package httpapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bullpay/api/internal/config"
	"github.com/bullpay/api/internal/expiry"
	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/ratelimit"
	"github.com/bullpay/api/internal/settlement"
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

func newTestServer(t *testing.T, opts ...Option) (*Server, *payments.Store, *spyPush, *webhooks.Dispatcher, config.Config) {
	t.Helper()
	cfg := config.Load()
	store := payments.NewStore(cfg.PublicWebBaseURL, cfg.DeepLinkScheme)
	sp := &spyPush{}
	wd := webhooks.NewDispatcher()
	wd.Backoffs = nil
	return NewServer(cfg, store, sp, wd, opts...), store, sp, wd, cfg
}

func TestPaymentLifecycle_PushAndWebhook(t *testing.T) {
	srv, _, sp, _, cfg := newTestServer(t)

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

	// 7. Customer activity returns the resolved public payment view
	actReq := httptest.NewRequest(http.MethodGet, "/v1/customers/+2290102030405/activity", nil)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, actReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on customer activity, got %d", rec.Code)
	}
	var actResp struct {
		Items []payments.PublicView `json:"items"`
		Total int                   `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &actResp); err != nil {
		t.Fatalf("decode activity: %v", err)
	}
	if actResp.Total != 1 || actResp.Items[0].Status != payments.StatusApproved {
		t.Fatalf("unexpected activity response: %+v", actResp)
	}
}

func TestPaymentExpiryAndUnauthorized(t *testing.T) {
	srv, store, _, wd, cfg := newTestServer(t)

	// Missing API key
	req := httptest.NewRequest(http.MethodPost, "/v1/payments/requests", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without API key, got %d", rec.Code)
	}

	expiredEvent := make(chan string, 1)
	wh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expiredEvent <- r.Header.Get("X-Bullpay-Event")
		w.WriteHeader(http.StatusOK)
	}))
	defer wh.Close()

	base := time.Date(2026, 12, 24, 2, 0, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return base })

	body := `{"amount_minor":1500,"currency":"XOF","merchant_ref":"ord_exp","description":"Test expiry","expires_in_seconds":60,"webhook_url":"` + wh.URL + `"}`
	req = httptest.NewRequest(http.MethodPost, "/v1/payments/requests", strings.NewReader(body))
	req.Header.Set("X-API-Key", cfg.DevMerchantKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	var pr payments.PaymentRequest
	_ = json.Unmarshal(rec.Body.Bytes(), &pr)

	// Run expiry scheduler sweep past TTL
	sched := expiry.NewScheduler(store, wd, nil, time.Second)
	if count := sched.SweepOnce(context.Background(), base.Add(61*time.Second)); count != 1 {
		t.Fatalf("expected 1 expired payment in sweep, got %d", count)
	}

	select {
	case evt := <-expiredEvent:
		if evt != "payment.expired" {
			t.Fatalf("expected payment.expired webhook, got %s", evt)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("timed out waiting for payment.expired webhook")
	}

	store.SetClock(func() time.Time { return base.Add(61 * time.Second) })
	confirm := httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+pr.ID+"/confirm", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, confirm)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for expired payment, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestDoubleEntryLedgerWithFeesAndStats(t *testing.T) {
	cfg := config.Load()
	cfg.PlatformFeeBPS = 150 // 1.5%
	store := payments.NewStore(cfg.PublicWebBaseURL, cfg.DeepLinkScheme)
	wd := webhooks.NewDispatcher()
	srv := NewServer(cfg, store, &spyPush{}, wd)

	req := httptest.NewRequest(http.MethodPost, "/v1/payments/requests", strings.NewReader(`{
		"amount_minor": 10000,
		"currency": "XOF",
		"merchant_ref": "ord_fee",
		"description": "Abonnement Pro",
		"customer_ref": "+22901010101"
	}`))
	req.Header.Set("X-API-Key", cfg.DevMerchantKey)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var pr payments.PaymentRequest
	_ = json.Unmarshal(rec.Body.Bytes(), &pr)

	confirm := httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+pr.ID+"/confirm", strings.NewReader(`{"auth_method":"biometric"}`))
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, confirm)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirm, got %d: %s", rec.Code, rec.Body.String())
	}

	// Verify ledger entries balance (10000 DEBIT = 9850 merchant CREDIT + 150 platform fee CREDIT)
	ledgerReq := httptest.NewRequest(http.MethodGet, "/v1/ledger/entries?payment_id="+pr.ID, nil)
	ledgerReq.Header.Set("X-API-Key", cfg.DevMerchantKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, ledgerReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on ledger list, got %d", rec.Code)
	}
	var ledgerResp struct {
		Items       []payments.LedgerEntry `json:"items"`
		DebitTotal  int64                  `json:"debit_total"`
		CreditTotal int64                  `json:"credit_total"`
		Balanced    bool                   `json:"balanced"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &ledgerResp); err != nil {
		t.Fatalf("decode ledger: %v", err)
	}
	if !ledgerResp.Balanced || ledgerResp.DebitTotal != 10000 || ledgerResp.CreditTotal != 10000 || len(ledgerResp.Items) != 3 {
		t.Fatalf("expected balanced 3-entry ledger for 10000 XOF with 150 fee, got %+v", ledgerResp)
	}

	// Stats check
	statsReq := httptest.NewRequest(http.MethodGet, "/v1/payments/stats", nil)
	statsReq.Header.Set("X-API-Key", cfg.DevMerchantKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, statsReq)
	var stats payments.Stats
	_ = json.Unmarshal(rec.Body.Bytes(), &stats)
	if stats.ApprovedCount != 1 || stats.ApprovedVolumeMinor != 10000 || stats.FeesVolumeMinor != 150 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestMerchantCRUDKeyRotationAndRateLimit(t *testing.T) {
	limiter := ratelimit.NewMemoryLimiter(10, time.Minute)
	srv, _, _, _, cfg := newTestServer(t, WithRateLimiter(limiter))

	// Create merchant with admin key
	req := httptest.NewRequest(http.MethodPost, "/v1/merchants", strings.NewReader(`{"name":"Café Cotonou","is_verified":true}`))
	req.Header.Set("X-Admin-Key", cfg.AdminAPIKey)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating merchant, got %d: %s", rec.Code, rec.Body.String())
	}
	var created payments.CreatedMerchant
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if !strings.HasPrefix(created.APIKey, "bp_live_") {
		t.Fatalf("expected bp_live_ key, got %q", created.APIKey)
	}

	// Rotate key
	rotReq := httptest.NewRequest(http.MethodPost, "/v1/merchants/"+created.ID+"/rotate-key", nil)
	rotReq.Header.Set("X-Admin-Key", cfg.AdminAPIKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, rotReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 rotating key, got %d", rec.Code)
	}
	var rotated payments.CreatedMerchant
	_ = json.Unmarshal(rec.Body.Bytes(), &rotated)
	if rotated.APIKey == created.APIKey {
		t.Fatalf("expected new rotated key to differ from old key")
	}

	// Old key fails, new key works
	oldAuth := httptest.NewRequest(http.MethodGet, "/v1/payments/requests", nil)
	oldAuth.Header.Set("X-API-Key", created.APIKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, oldAuth)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with old key, got %d", rec.Code)
	}

	newAuth := httptest.NewRequest(http.MethodGet, "/v1/payments/requests", nil)
	newAuth.Header.Set("X-API-Key", rotated.APIKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, newAuth)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with rotated key, got %d", rec.Code)
	}

	// Exhaust rate limit on same IP (limit=10)
	hit429 := false
	for i := 0; i < 15; i++ {
		r := httptest.NewRequest(http.MethodGet, "/v1/customers/+2290101/activity", nil)
		r.RemoteAddr = "198.51.100.42:1234"
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		if w.Code == http.StatusTooManyRequests {
			hit429 = true
			break
		}
	}
	if !hit429 {
		t.Fatalf("expected 429 Too Many Requests after exceeding limit")
	}
}

type flakySettlement struct {
	fail bool
	ref  string
}

func (f *flakySettlement) Settle(_ context.Context, req settlement.Request) (settlement.Result, error) {
	if f.fail {
		return settlement.Result{}, errors.New("upstream mobile money timeout")
	}
	return settlement.Result{
		ProviderRef: f.ref,
		Rail:        req.Rail,
		SettledAt:   time.Now().UTC(),
	}, nil
}

func TestHardwareProofAndSettlementFlow(t *testing.T) {
	flaky := &flakySettlement{fail: true, ref: "momo_tx_777"}
	srv, store, _, _, cfg := newTestServer(t, WithSettlementProvider(flaky))

	// Generate an ECDSA P-256 device keypair (Android Keystore / iOS Secure Enclave simulation)
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

	// Register device with public_key_pem
	regPayload, _ := json.Marshal(map[string]string{
		"customer_ref":   "+22901999999",
		"platform":       "android",
		"push_token":     "fcm_hw_tok",
		"public_key_pem": pubPEM,
	})
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/devices/register", bytes.NewReader(regPayload)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 registering device with key, got %d: %s", rec.Code, rec.Body.String())
	}
	var dev payments.Device
	_ = json.Unmarshal(rec.Body.Bytes(), &dev)
	if !dev.HasPublicKey {
		t.Fatalf("expected has_public_key=true on registered device")
	}

	// Reject invalid PEM key
	badKeyPayload, _ := json.Marshal(map[string]string{
		"customer_ref":   "+22901888888",
		"platform":       "android",
		"push_token":     "fcm_bad_tok",
		"public_key_pem": "not-a-valid-pem",
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/devices/register", bytes.NewReader(badKeyPayload)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid PEM, got %d", rec.Code)
	}

	// Create payment on mtn_momo rail with 2-digit matching
	createBody, _ := json.Marshal(map[string]any{
		"amount_minor":         7500,
		"currency":             "XOF",
		"merchant_ref":         "ord_hw_1",
		"description":          "Montre connectée",
		"customer_ref":         "+22901999999",
		"settlement_rail":      "mtn_momo",
		"require_digits_match": true,
	})
	req := httptest.NewRequest(http.MethodPost, "/v1/payments/requests", bytes.NewReader(createBody))
	req.Header.Set("X-API-Key", cfg.DevMerchantKey)
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating payment, got %d: %s", rec.Code, rec.Body.String())
	}
	var pr payments.PaymentRequest
	_ = json.Unmarshal(rec.Body.Bytes(), &pr)
	if pr.SettlementRail != "mtn_momo" {
		t.Fatalf("expected settlement_rail=mtn_momo, got %q", pr.SettlementRail)
	}

	// Missing signature proof must be rejected with 401
	noProof, _ := json.Marshal(map[string]string{"digits": pr.ConfirmDigits, "auth_method": "biometric"})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+pr.ID+"/confirm", bytes.NewReader(noProof)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without pin_proof, got %d: %s", rec.Code, rec.Body.String())
	}

	// Sign exact payload "<paymentID>|<digits>|<authMethod>"
	digest := sha256.Sum256([]byte(payments.ProofPayload(pr.ID, pr.ConfirmDigits, "biometric")))
	sigBytes, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign proof: %v", err)
	}
	sigB64 := base64.StdEncoding.EncodeToString(sigBytes)

	// When settlement provider fails, return 502 and keep payment PENDING (no ledger write)
	validConfirm, _ := json.Marshal(map[string]string{
		"digits":      pr.ConfirmDigits,
		"auth_method": "biometric",
		"pin_proof":   sigB64,
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+pr.ID+"/confirm", bytes.NewReader(validConfirm)))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("expected 502 when settlement fails, got %d: %s", rec.Code, rec.Body.String())
	}
	stillPending, _ := store.Get(context.Background(), pr.ID)
	if stillPending.Status != payments.StatusPending {
		t.Fatalf("expected payment to remain PENDING after settlement failure, got %s", stillPending.Status)
	}

	// Retry once settlement succeeds -> 200 APPROVED with settlement_ref recorded
	flaky.fail = false
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/payments/requests/"+pr.ID+"/confirm", bytes.NewReader(validConfirm)))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on retry after settlement recovers, got %d: %s", rec.Code, rec.Body.String())
	}
	var approved payments.PaymentRequest
	_ = json.Unmarshal(rec.Body.Bytes(), &approved)
	if approved.Status != payments.StatusApproved || approved.SettlementRef != "momo_tx_777" || approved.SettledAt == nil {
		t.Fatalf("unexpected approved payment settlement metadata: %+v", approved)
	}
}
