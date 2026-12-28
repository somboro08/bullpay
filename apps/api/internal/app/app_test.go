package app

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
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/bullpay/api/internal/modules/identity"
	"github.com/bullpay/api/internal/modules/webhooks"
	"github.com/bullpay/api/internal/platform/config"
	"github.com/bullpay/api/internal/platform/store"
)

type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type world struct {
	t     *testing.T
	a     *App
	h     http.Handler
	clock *clock
	key   string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cfg, err := config.Load(func(k string) string {
		if k == "APP_ENV" {
			return "development"
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{now: time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)}
	a := New(cfg, Deps{DB: store.NewMemory(), SMS: identity.LogSMS{}, Now: c.Now})
	a.Identity.PINIterations = 10 // tests only
	if err := a.Merchants.Seed(context.Background(), "mrc_1", "Boutique", "key_1", "whsec_1"); err != nil {
		t.Fatal(err)
	}
	return &world{t: t, a: a, h: a.Handler(), clock: c, key: "key_1"}
}

type obj = map[string]any

// call performs a request; auth is "key", a bearer token or "".
func (w *world) call(method, path, auth string, body any, header ...string) (int, obj) {
	w.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, path, reader)
	switch auth {
	case "":
	case "key":
		req.Header.Set("X-API-Key", w.key)
	default:
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res := httptest.NewRecorder()
	w.h.ServeHTTP(res, req)
	out := obj{}
	_ = json.Unmarshal(res.Body.Bytes(), &out)
	return res.Code, out
}

func (w *world) must(code int, method, path, auth string, body any, header ...string) obj {
	w.t.Helper()
	got, out := w.call(method, path, auth, body, header...)
	if got != code {
		w.t.Fatalf("%s %s: status %d, want %d: %v", method, path, got, code, out)
	}
	return out
}

const pin = "482915"

// signIn registers a user with a PIN and returns the access token.
func (w *world) signIn(phone string) string {
	w.t.Helper()
	out := w.must(200, "POST", "/v1/auth/otp/request", "", obj{"phone": phone})
	out = w.must(200, "POST", "/v1/auth/otp/verify", "", obj{"phone": phone, "code": out["dev_code"]})
	token := out["tokens"].(obj)["access_token"].(string)
	w.must(200, "PUT", "/v1/me/pin", token, obj{"pin": pin})
	return token
}

func request(phone string) obj {
	return obj{"amount_minor": 5000, "currency": "XOF", "merchant_ref": "cmd-1", "description": "Panier",
		"customer_ref": phone, "settlement_rail": "sandbox"}
}

func (w *world) create(body obj) string {
	w.t.Helper()
	return w.must(201, "POST", "/v1/payments/requests", "key", body)["id"].(string)
}

func (w *world) status(id string) string {
	w.t.Helper()
	return w.must(200, "GET", "/v1/payments/requests/"+id, "", nil)["status"].(string)
}

const alice, bob = "+2290100000001", "+2290100000002"

func TestOnlyTheRecipientCanApprove(t *testing.T) {
	w := newWorld(t)
	a, b := w.signIn(alice), w.signIn(bob)
	id := w.create(request(alice))
	path := "/v1/me/payments/" + id + "/confirm"

	w.must(401, "POST", path, "", obj{"pin": pin})
	w.must(404, "POST", path, b, obj{"pin": pin})
	w.must(401, "POST", path, a, obj{})
	w.must(401, "POST", path, a, obj{"pin": "000001"})
	if s := w.status(id); s != "PENDING" {
		t.Fatalf("status %s", s)
	}
	out := w.must(200, "POST", path, a, obj{"pin": pin})
	if out["status"] != "APPROVED" {
		t.Fatalf("status %v", out["status"])
	}
	w.must(409, "POST", path, a, obj{"pin": pin})
	ledger := w.must(200, "GET", "/v1/ledger/entries", "key", nil)
	if ledger["balanced"] != true || ledger["debit_total"].(float64) != 5000 {
		t.Fatalf("ledger %v", ledger)
	}
}

func TestRemovedAnonymousEndpoints(t *testing.T) {
	w := newWorld(t)
	id := w.create(request(alice))
	for _, c := range [][2]string{
		{"POST", "/v1/payments/requests/" + id + "/confirm"},
		{"POST", "/v1/payments/requests/" + id + "/reject"},
		{"GET", "/v1/customers/" + alice + "/activity"},
		{"POST", "/v1/devices/register"},
	} {
		if code, _ := w.call(c[0], c[1], "", nil); code != 404 && code != 405 {
			t.Errorf("%s %s answered %d", c[0], c[1], code)
		}
	}
	public := w.must(200, "GET", "/v1/payments/requests/"+id, "", nil)
	if public["customer_ref"] != nil && public["customer_ref"] == alice {
		t.Error("public view exposes the full phone number")
	}
}

func TestConcurrentConfirmationsDebitOnce(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	id := w.create(request(alice))
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.call("POST", "/v1/me/payments/"+id+"/confirm", a, obj{"pin": pin})
		}()
	}
	wg.Wait()
	ledger := w.must(200, "GET", "/v1/ledger/entries", "key", nil)
	if ledger["debit_total"].(float64) != 5000 {
		t.Fatalf("debited %v", ledger["debit_total"])
	}
}

func TestIdempotency(t *testing.T) {
	w := newWorld(t)
	first := w.must(201, "POST", "/v1/payments/requests", "key", request(alice), "Idempotency-Key", "k1")
	again := w.must(200, "POST", "/v1/payments/requests", "key", request(alice), "Idempotency-Key", "k1")
	if first["id"] != again["id"] {
		t.Fatal("a replay created a second payment")
	}
	other := request(alice)
	other["amount_minor"] = 9000
	w.must(409, "POST", "/v1/payments/requests", "key", other, "Idempotency-Key", "k1")
}

func TestExpiryRejectionAndWrongDigits(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)

	expired := w.create(request(alice))
	rejected := w.create(request(alice))
	body := request(alice)
	body["require_digits_match"] = true
	digits := w.create(body)

	w.must(200, "POST", "/v1/me/payments/"+rejected+"/reject", a, obj{"reason": "non"})
	w.must(409, "POST", "/v1/me/payments/"+rejected+"/confirm", a, obj{"pin": pin})
	for range 3 {
		w.call("POST", "/v1/me/payments/"+digits+"/confirm", a, obj{"pin": pin, "digits": "xx"})
	}
	if s := w.status(digits); s != "FAILED" {
		t.Fatalf("after three wrong digits: %s", s)
	}
	w.clock.Add(10 * time.Minute)
	if s := w.status(expired); s != "EXPIRED" {
		t.Fatalf("status %s", s)
	}
}

func TestPendingProviderIsReconciled(t *testing.T) {
	w := newWorld(t)
	const slow = "+2290100009999"
	a := w.signIn(slow)
	id := w.create(request(slow))
	out := w.must(200, "POST", "/v1/me/payments/"+id+"/confirm", a, obj{"pin": pin})
	if out["status"] != "PROCESSING" {
		t.Fatalf("status %v", out["status"])
	}
	w.clock.Add(time.Hour) // a collection in flight never expires
	w.a.Tick(context.Background())
	if s := w.status(id); s != "APPROVED" {
		t.Fatalf("status %s", s)
	}
}

func TestPINLocksAfterRepeatedFailures(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	id := w.create(request(alice))
	for range 5 {
		w.call("POST", "/v1/me/payments/"+id+"/confirm", a, obj{"pin": "135790"})
	}
	w.must(423, "POST", "/v1/me/payments/"+id+"/confirm", a, obj{"pin": pin})
}

func TestBiometricSignature(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	device := obj{"platform": "android", "push_token": "tok", "public_key_pem": pub}
	w.must(401, "POST", "/v1/me/devices", a, device) // enrolling needs the PIN
	device["pin"] = pin
	w.must(200, "POST", "/v1/me/devices", a, device)

	first, second := w.create(request(alice)), w.create(request(alice))
	sign := func(message string) string {
		digest := sha256.Sum256([]byte(message))
		sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		if err != nil {
			t.Fatal(err)
		}
		return base64.StdEncoding.EncodeToString(sig)
	}
	proof := sign(first + "||biometric")
	w.must(401, "POST", "/v1/me/payments/"+second+"/confirm", a, obj{"signature": proof})
	w.must(200, "POST", "/v1/me/payments/"+first+"/confirm", a, obj{"signature": proof})
}

func TestOTPAndRefreshRotation(t *testing.T) {
	w := newWorld(t)
	out := w.must(200, "POST", "/v1/auth/otp/request", "", obj{"phone": alice})
	w.must(429, "POST", "/v1/auth/otp/request", "", obj{"phone": alice})
	wrong := "000000"
	if out["dev_code"] == wrong {
		wrong = "000001"
	}
	w.must(401, "POST", "/v1/auth/otp/verify", "", obj{"phone": alice, "code": wrong})
	signed := w.must(200, "POST", "/v1/auth/otp/verify", "", obj{"phone": alice, "code": out["dev_code"]})
	w.must(401, "POST", "/v1/auth/otp/verify", "", obj{"phone": alice, "code": out["dev_code"]})

	old := signed["tokens"].(obj)["refresh_token"]
	fresh := w.must(200, "POST", "/v1/auth/refresh", "", obj{"refresh_token": old})
	w.must(401, "POST", "/v1/auth/refresh", "", obj{"refresh_token": old}) // replay
	w.must(401, "GET", "/v1/me", fresh["access_token"].(string), nil)      // session revoked
}

func TestSingleUseLink(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	link := w.must(201, "POST", "/v1/links", "key", obj{"title": "Cours", "amount_minor": 2000, "currency": "XOF", "max_uses": 1})
	path := "/v1/public/links/" + link["code"].(string)
	p := w.must(201, "POST", path+"/pay", "", obj{"phone": alice, "rail": "sandbox"})
	w.must(409, "POST", path+"/pay", "", obj{"phone": bob, "rail": "sandbox"})
	w.must(200, "POST", "/v1/me/payments/"+p["id"].(string)+"/confirm", a, obj{"pin": pin})
	if w.must(200, "GET", path, "", nil)["available"] != false {
		t.Fatal("the link is still available")
	}
	w.must(410, "POST", path+"/pay", "", obj{"phone": bob, "rail": "sandbox"})
}

func TestOrderReservesAndReleasesStock(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	cat := w.must(200, "POST", "/v1/catalogs", "key", obj{"name": "Menu", "status": "published"})
	id := cat["id"].(string)
	prd := w.must(200, "POST", "/v1/catalogs/"+id+"/products", "key",
		obj{"title": "Jus", "price_minor": 700, "currency": "XOF", "stock": 2})
	order := func(qty int) obj {
		return obj{"catalog_id": id, "phone": alice, "rail": "sandbox",
			"items": []obj{{"product_id": prd["id"], "quantity": qty}}}
	}
	first := w.must(201, "POST", "/v1/public/orders", "", order(2))
	if first["order"].(obj)["total_minor"].(float64) != 1400 {
		t.Fatalf("total %v", first["order"])
	}
	w.must(409, "POST", "/v1/public/orders", "", order(1))
	pay := first["payment"].(obj)["id"].(string)
	w.must(200, "POST", "/v1/me/payments/"+pay+"/reject", a, obj{})
	second := w.must(201, "POST", "/v1/public/orders", "", order(2))
	w.must(200, "POST", "/v1/me/payments/"+second["payment"].(obj)["id"].(string)+"/confirm", a, obj{"pin": pin})
	got := w.must(200, "GET", "/v1/public/orders/"+second["order"].(obj)["id"].(string), "", nil)
	if got["status"] != "PAID" {
		t.Fatalf("order %v", got)
	}
}

func TestSignedWebhook(t *testing.T) {
	w := newWorld(t)
	a := w.signIn(alice)
	var mu sync.Mutex
	var events []string
	var bad []string
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		events = append(events, r.Header.Get("X-Bullpay-Event"))
		if r.Header.Get("X-Bullpay-Signature") != webhooks.Sign("whsec_1", w.clock.Now().Unix(), body) {
			bad = append(bad, string(body))
		}
	}))
	defer hook.Close()
	body := request(alice)
	body["webhook_url"] = hook.URL
	id := w.create(body)
	w.must(200, "POST", "/v1/me/payments/"+id+"/confirm", a, obj{"pin": pin})
	w.a.Tick(context.Background())
	w.a.Tick(context.Background())
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || events[0] != "payment.succeeded" || len(bad) != 0 {
		t.Fatalf("events %v, bad signatures %d", events, len(bad))
	}
}

func TestAnotherMerchantSeesNothing(t *testing.T) {
	w := newWorld(t)
	id := w.create(request(alice))
	if err := w.a.Merchants.Seed(context.Background(), "mrc_2", "Autre", "key_2", "whsec_2"); err != nil {
		t.Fatal(err)
	}
	w.key = "key_2"
	w.must(404, "GET", "/v1/payments/requests/"+id+"/details", "key", nil)
	w.must(404, "POST", "/v1/payments/requests/"+id+"/cancel", "key", nil)
	if w.must(200, "GET", "/v1/payments/requests", "key", nil)["total"].(float64) != 0 {
		t.Fatal("list leaks another merchant")
	}
}
