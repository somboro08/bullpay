package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/bullpay/api/internal/payments"
)

type Event struct {
	EventID   string                  `json:"event_id"`
	Type      string                  `json:"type"`
	CreatedAt time.Time               `json:"created_at"`
	Data      payments.PaymentRequest `json:"data"`
}

// Sign produces the X-Bullpay-Signature header value: "t=<unix>,v1=<hex_hmac_sha256>".
func Sign(secret string, timestamp int64, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(rawBody)
	return fmt.Sprintf("t=%d,v1=%s", timestamp, hex.EncodeToString(mac.Sum(nil)))
}

type Dispatcher struct {
	Client *http.Client
	// Backoffs defines retry delays in production. Keep short in tests if desired.
	Backoffs []time.Duration
}

func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		Client:   &http.Client{Timeout: 5 * time.Second},
		Backoffs: []time.Duration{1 * time.Second, 5 * time.Second, 30 * time.Second},
	}
}

// Enqueue dispatches a signed webhook asynchronously with exponential backoff retries.
func (d *Dispatcher) Enqueue(targetURL, secret, eventType string, pr payments.PaymentRequest) {
	if targetURL == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := d.Deliver(ctx, targetURL, secret, eventType, pr); err != nil {
			log.Printf("[WEBHOOK] failed event=%s url=%s err=%v", eventType, targetURL, err)
		}
	}()
}

func (d *Dispatcher) Deliver(ctx context.Context, targetURL, secret, eventType string, pr payments.PaymentRequest) error {
	evt := Event{
		EventID:   "evt_" + randomHex(8),
		Type:      eventType,
		CreatedAt: time.Now().UTC(),
		Data:      pr,
	}
	raw, err := json.Marshal(evt)
	if err != nil {
		return err
	}

	ts := time.Now().Unix()
	sig := Sign(secret, ts, raw)

	maxAttempts := len(d.Backoffs) + 1
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Bullpay-Event", eventType)
		req.Header.Set("X-Bullpay-Signature", sig)

		resp, err := d.Client.Do(req)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				log.Printf("[WEBHOOK] delivered event=%s payment=%s status=%d", eventType, pr.ID, resp.StatusCode)
				return nil
			}
			lastErr = fmt.Errorf("unexpected status %d", resp.StatusCode)
		} else {
			lastErr = err
		}

		if attempt < len(d.Backoffs) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d.Backoffs[attempt]):
			}
		}
	}
	return lastErr
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
