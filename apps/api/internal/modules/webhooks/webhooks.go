// Package webhooks delivers signed events to merchants from a durable outbox.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"syscall"
	"time"

	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/store"
)

const (
	deliveries = "webhook_deliveries"
	pending    = "webhook_pending"
)

// Source is implemented by event payloads that can be sent to a merchant.
type Source interface {
	WebhookData() (merchantID, url string, data any)
}

// Delivery is one outgoing event and its attempts.
type Delivery struct {
	ID             string     `json:"id"`
	MerchantID     string     `json:"merchant_id"`
	EventID        string     `json:"event_id"`
	EventType      string     `json:"event_type"`
	TargetURL      string     `json:"target_url"`
	Payload        string     `json:"payload"`
	Attempts       int        `json:"attempts"`
	LastHTTPStatus int        `json:"last_http_status,omitempty"`
	DeliveredAt    *time.Time `json:"delivered_at,omitempty"`
	NextRetryAt    *time.Time `json:"next_retry_at,omitempty"`
	Dead           bool       `json:"dead"`
	CreatedAt      time.Time  `json:"created_at"`
}

// Module queues and delivers webhooks.
type Module struct {
	DB       store.DB
	Client   *http.Client
	Backoffs []time.Duration
	Now      func() time.Time
	// Secret returns the signing secret of a merchant.
	Secret func(ctx context.Context, merchantID string) (string, error)
	// Scope authorizes the delivery log; "" means administrator.
	Scope func(*http.Request) (string, error)
}

// SafeClient refuses redirects and, in production, private network targets
// (checked on the resolved address, so DNS tricks do not bypass it).
func SafeClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if !allowPrivate && (ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate()) {
			return errors.New("webhooks: private address refused")
		}
		return nil
	}}
	return &http.Client{
		Timeout:       8 * time.Second,
		Transport:     &http.Transport{DialContext: dialer.DialContext},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// DefaultBackoffs is the retry schedule.
var DefaultBackoffs = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// Handle records an event in the publisher's transaction.
func (m *Module) Handle(tx store.Tx, topic string, payload any) error {
	src, ok := payload.(Source)
	if !ok || topic == "payment.created" || topic == "payment.processing" {
		return nil
	}
	merchantID, url, data := src.WebhookData()
	if url == "" {
		return nil
	}
	now := m.Now().UTC()
	eventID := ids.New("evt")
	raw, err := json.Marshal(map[string]any{"event_id": eventID, "type": topic, "created_at": now, "data": data})
	if err != nil {
		return err
	}
	d := Delivery{ID: ids.New("whd"), MerchantID: merchantID, EventID: eventID, EventType: topic,
		TargetURL: url, Payload: string(raw), CreatedAt: now}
	if err := tx.Put(pending, d.ID, "", d.ID); err != nil {
		return err
	}
	return tx.Put(deliveries, d.ID, merchantID, d)
}

// Sign builds the X-Bullpay-Signature header: "t=<unix>,v1=<hmac-sha256>".
func Sign(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = fmt.Fprintf(mac, "%d.", timestamp)
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", timestamp, hex.EncodeToString(mac.Sum(nil)))
}

func (m *Module) send(ctx context.Context, d Delivery) (int, error) {
	secret, err := m.Secret(ctx, d.MerchantID)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.TargetURL, bytes.NewReader([]byte(d.Payload)))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Bullpay-Event", d.EventType)
	req.Header.Set("X-Bullpay-Delivery", d.ID)
	req.Header.Set("X-Bullpay-Signature", Sign(secret, m.Now().Unix(), []byte(d.Payload)))
	res, err := m.Client.Do(req)
	if err != nil {
		return 0, err
	}
	_ = res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return res.StatusCode, fmt.Errorf("webhooks: status %d", res.StatusCode)
	}
	return res.StatusCode, nil
}

// Flush attempts every due delivery. Delivery is at least once: receivers
// deduplicate on event_id.
func (m *Module) Flush(ctx context.Context) error {
	var due []Delivery
	err := m.DB.View(ctx, func(tx store.Tx) error {
		queued, err := store.All[string](tx, pending, "")
		if err != nil {
			return err
		}
		for _, id := range queued {
			var d Delivery
			if err := tx.Get(deliveries, id, &d); err != nil {
				return err
			}
			if d.NextRetryAt == nil || !m.Now().Before(*d.NextRetryAt) {
				due = append(due, d)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, d := range due {
		code, sendErr := m.send(ctx, d)
		now := m.Now().UTC()
		d.Attempts++
		d.LastHTTPStatus, d.NextRetryAt = code, nil
		switch {
		case sendErr == nil:
			d.DeliveredAt = &now
		case d.Attempts > len(m.Backoffs):
			d.Dead = true
		default:
			next := now.Add(m.Backoffs[d.Attempts-1])
			d.NextRetryAt = &next
		}
		if err := m.DB.Update(ctx, func(tx store.Tx) error {
			if d.NextRetryAt == nil {
				if err := tx.Delete(pending, d.ID); err != nil {
					return err
				}
			}
			return tx.Put(deliveries, d.ID, d.MerchantID, d)
		}); err != nil {
			return err
		}
	}
	return nil
}

// Routes registers the delivery log.
func (m *Module) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/webhooks/deliveries", httpx.Handle(func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		scope, err := m.Scope(r)
		if err != nil {
			return 0, nil, err
		}
		var out []Delivery
		err = m.DB.View(r.Context(), func(tx store.Tx) error {
			out, err = store.All[Delivery](tx, deliveries, scope)
			return err
		})
		slices.SortFunc(out, func(a, b Delivery) int { return b.CreatedAt.Compare(a.CreatedAt) })
		return http.StatusOK, httpx.Page(r, out), err
	}))
}
