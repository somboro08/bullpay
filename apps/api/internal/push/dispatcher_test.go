package push

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bullpay/api/internal/payments"
)

func TestServiceAccountOAuth2AndFCM(t *testing.T) {
	tokenHits := 0
	oauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tokenHits++
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		if r.Form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
			t.Fatalf("unexpected grant_type: %s", r.Form.Get("grant_type"))
		}
		if parts := strings.Split(r.Form.Get("assertion"), "."); len(parts) != 3 {
			t.Fatalf("expected 3-part JWT assertion")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "ya29.test_cached_token",
			"expires_in":   3600,
		})
	}))
	defer oauthSrv.Close()

	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(rsaKey)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})

	saJSON, _ := json.Marshal(map[string]string{
		"project_id":   "bullpay-demo",
		"client_email": "fcm@bullpay-demo.iam.gserviceaccount.com",
		"private_key":  string(pemBytes),
		"token_uri":    oauthSrv.URL,
	})
	ts, err := NewServiceAccountTokenSource(saJSON)
	if err != nil {
		t.Fatalf("new token source: %v", err)
	}
	if ts.ProjectID() != "bullpay-demo" {
		t.Fatalf("unexpected project id: %s", ts.ProjectID())
	}

	var gotAuth string
	fcmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/v1/projects/bullpay-demo/messages:send" {
			t.Fatalf("unexpected fcm path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer fcmSrv.Close()

	fcm := &FCMDispatcher{
		ProjectID:     ts.ProjectID(),
		TokenProvider: ts.Token,
		EndpointBase:  fcmSrv.URL,
	}
	pr := payments.PaymentRequest{
		ID:           "pay_fcm_1",
		MerchantName: "Boutique Soleil",
		AmountMinor:  5000,
		Currency:     "XOF",
		ExpiresAt:    time.Now().UTC().Add(5 * time.Minute),
	}
	dev := payments.Device{CustomerRef: "+2290101", Platform: "android", PushToken: "tok_android"}

	if err := fcm.SendPaymentPrompt(context.Background(), dev, pr); err != nil {
		t.Fatalf("fcm send 1 failed: %v", err)
	}
	if err := fcm.SendPaymentPrompt(context.Background(), dev, pr); err != nil {
		t.Fatalf("fcm send 2 failed: %v", err)
	}
	if tokenHits != 1 || gotAuth != "Bearer ya29.test_cached_token" {
		t.Fatalf("expected OAuth2 token caching (hits=1), got hits=%d auth=%q", tokenHits, gotAuth)
	}
}

func TestAPNSDispatcherAndRouter(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ec key: %v", err)
	}
	pkcs8, _ := x509.MarshalPKCS8PrivateKey(ecKey)
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})

	var gotTopic, gotPushType, gotAuth string
	apnsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTopic = r.Header.Get("apns-topic")
		gotPushType = r.Header.Get("apns-push-type")
		gotAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/3/device/tok_ios_123" {
			t.Fatalf("unexpected apns path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer apnsSrv.Close()

	apns, err := NewAPNSDispatcher("TEAMID", "KEYID", "com.bullpay.app", string(pemBytes), true)
	if err != nil {
		t.Fatalf("new apns dispatcher: %v", err)
	}
	apns.EndpointBase = apnsSrv.URL

	router := &RouterDispatcher{
		IOS:      apns,
		Fallback: LogDispatcher{},
	}
	err = router.SendPaymentPrompt(
		context.Background(),
		payments.Device{CustomerRef: "+2290202", Platform: "ios", PushToken: "tok_ios_123"},
		payments.PaymentRequest{ID: "pay_ios_1", MerchantName: "Café", AmountMinor: 1500, Currency: "XOF", ExpiresAt: time.Now().UTC().Add(5 * time.Minute)},
	)
	if err != nil {
		t.Fatalf("router ios send failed: %v", err)
	}
	if gotTopic != "com.bullpay.app" || gotPushType != "alert" || !strings.HasPrefix(gotAuth, "bearer ") {
		t.Fatalf("unexpected apns headers: topic=%q push-type=%q auth=%q", gotTopic, gotPushType, gotAuth)
	}
}
