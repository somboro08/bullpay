package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bullpay/api/internal/payments"
)

// APNSDispatcher sends high-priority time-sensitive notifications to iOS devices over APNs HTTP/2
// using ES256 provider authentication tokens (.p8 key).
type APNSDispatcher struct {
	TeamID       string
	KeyID        string
	BundleID     string
	Sandbox      bool
	EndpointBase string // Optional override for testing
	Client       *http.Client

	privateKey *ecdsa.PrivateKey
	now        func() time.Time

	mu          sync.Mutex
	cachedJWT   string
	jwtIssuedAt time.Time
}

// NewAPNSDispatcher constructs an APNs HTTP/2 dispatcher from a PKCS#8 EC private key PEM (.p8).
func NewAPNSDispatcher(teamID, keyID, bundleID, privateKeyPEM string, sandbox bool) (*APNSDispatcher, error) {
	if strings.TrimSpace(teamID) == "" || strings.TrimSpace(keyID) == "" || strings.TrimSpace(bundleID) == "" {
		return nil, errors.New("apns team_id, key_id, and bundle_id are required")
	}
	block, _ := pem.Decode([]byte(strings.TrimSpace(privateKeyPEM)))
	if block == nil {
		return nil, errors.New("invalid APNs .p8 PEM block")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse APNs .p8 private key: %w", err)
	}
	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNs .p8 private key must be ECDSA (P-256)")
	}
	return &APNSDispatcher{
		TeamID:     strings.TrimSpace(teamID),
		KeyID:      strings.TrimSpace(keyID),
		BundleID:   strings.TrimSpace(bundleID),
		Sandbox:    sandbox,
		privateKey: ecKey,
		now:        func() time.Time { return time.Now().UTC() },
	}, nil
}

// NewAPNSDispatcherFromFile loads an APNs .p8 key file from disk.
func NewAPNSDispatcherFromFile(teamID, keyID, bundleID, keyPath string, sandbox bool) (*APNSDispatcher, error) {
	data, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, fmt.Errorf("read APNs key file: %w", err)
	}
	return NewAPNSDispatcher(teamID, keyID, bundleID, string(data), sandbox)
}

func (a *APNSDispatcher) SendPaymentPrompt(ctx context.Context, device payments.Device, pr payments.PaymentRequest) error {
	jwtToken, err := a.providerJWT()
	if err != nil {
		return err
	}

	base := strings.TrimRight(a.EndpointBase, "/")
	if base == "" {
		if a.Sandbox {
			base = "https://api.sandbox.push.apple.com"
		} else {
			base = "https://api.push.apple.com"
		}
	}

	payload := map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{
				"title": "Demande de paiement",
				"body":  fmt.Sprintf("%s • %d %s", pr.MerchantName, pr.AmountMinor, pr.Currency),
			},
			"sound":              "default",
			"interruption-level": "time-sensitive",
			"category":           "BULLPAY_PAYMENT_REQUEST",
			"mutable-content":    1,
		},
		"type":                 "payment_request",
		"payment_id":           pr.ID,
		"merchant_name":        pr.MerchantName,
		"description":          pr.Description,
		"amount_minor":         strconv.FormatInt(pr.AmountMinor, 10),
		"currency":             pr.Currency,
		"deep_link":            pr.DeepLink,
		"require_digits_match": strconv.FormatBool(pr.RequireDigitsMatch),
		"expires_at":           pr.ExpiresAt.Format(time.RFC3339),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/3/device/%s", base, device.PushToken)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "bearer "+jwtToken)
	req.Header.Set("apns-topic", a.BundleID)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("apns-priority", "10")
	req.Header.Set("apns-expiration", strconv.FormatInt(pr.ExpiresAt.Unix(), 10))

	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("apns request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("apns returned status %d", resp.StatusCode)
	}
	return nil
}

// providerJWT mints and caches an ES256 JWT (Apple accepts tokens up to 60 minutes; refresh after 45m).
func (a *APNSDispatcher) providerJWT() (string, error) {
	now := a.now()
	a.mu.Lock()
	if a.cachedJWT != "" && now.Sub(a.jwtIssuedAt) < 45*time.Minute {
		tok := a.cachedJWT
		a.mu.Unlock()
		return tok, nil
	}
	a.mu.Unlock()

	headerJSON, _ := json.Marshal(map[string]string{
		"alg": "ES256",
		"kid": a.KeyID,
		"typ": "JWT",
	})
	claimsJSON, _ := json.Marshal(map[string]any{
		"iss": a.TeamID,
		"iat": now.Unix(),
	})
	enc := base64.RawURLEncoding
	unsigned := enc.EncodeToString(headerJSON) + "." + enc.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(unsigned))

	// RFC 7515 ES256 uses fixed-width 64-byte raw R||S signature (not ASN.1 DER).
	r, s, err := ecdsa.Sign(rand.Reader, a.privateKey, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign apns jwt: %w", err)
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	token := unsigned + "." + enc.EncodeToString(sig)

	a.mu.Lock()
	a.cachedJWT = token
	a.jwtIssuedAt = now
	a.mu.Unlock()
	return token, nil
}
