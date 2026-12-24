package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/bullpay/api/internal/payments"
)

// Dispatcher sends high-priority push payloads so Android/iOS display a heads-up banner
// above whichever app the user is currently using (Facebook, Instagram, LinkedIn, etc.).
type Dispatcher interface {
	SendPaymentPrompt(ctx context.Context, device payments.Device, pr payments.PaymentRequest) error
}

// LogDispatcher logs push payloads during local development when FCM credentials are unset.
type LogDispatcher struct{}

func (LogDispatcher) SendPaymentPrompt(_ context.Context, device payments.Device, pr payments.PaymentRequest) error {
	log.Printf("[PUSH:DRY-RUN] platform=%s customer=%s payment=%s amount=%d %s merchant=%q require_digits=%t",
		device.Platform, device.CustomerRef, pr.ID, pr.AmountMinor, pr.Currency, pr.MerchantName, pr.RequireDigitsMatch)
	return nil
}

// FCMDispatcher sends high-priority FCM HTTP v1 data messages (no notification block so
// Android's FirebaseMessagingService always builds the heads-up notification targeting PaymentModalActivity).
type FCMDispatcher struct {
	ProjectID   string
	BearerToken string
	Client      *http.Client
}

func (f *FCMDispatcher) SendPaymentPrompt(ctx context.Context, device payments.Device, pr payments.PaymentRequest) error {
	client := f.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}

	payload := map[string]any{
		"message": map[string]any{
			"token": device.PushToken,
			"android": map[string]any{
				"priority": "HIGH",
				"ttl":      "120s",
			},
			"apns": map[string]any{
				"headers": map[string]string{
					"apns-priority": "10",
				},
				"payload": map[string]any{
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
				},
			},
			"data": map[string]string{
				"type":                 "payment_request",
				"payment_id":           pr.ID,
				"merchant_name":        pr.MerchantName,
				"description":          pr.Description,
				"amount_minor":         strconv.FormatInt(pr.AmountMinor, 10),
				"currency":             pr.Currency,
				"deep_link":            pr.DeepLink,
				"require_digits_match": strconv.FormatBool(pr.RequireDigitsMatch),
				"expires_at":           pr.ExpiresAt.Format(time.RFC3339),
			},
		},
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", f.ProjectID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.BearerToken)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		return fmt.Errorf("fcm returned status %d", resp.StatusCode)
	}
	return nil
}
