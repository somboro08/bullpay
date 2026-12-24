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
	"sync"
	"time"

	"github.com/bullpay/api/internal/payments"
	"github.com/redis/go-redis/v9"
)

const (
	RedisQueueKey   = "bullpay:webhooks:queue"
	RedisRetriesKey = "bullpay:webhooks:retries"
	RedisDLQKey     = "bullpay:webhooks:dlq"
)

type Event struct {
	EventID   string                  `json:"event_id"`
	Type      string                  `json:"type"`
	CreatedAt time.Time               `json:"created_at"`
	Data      payments.PaymentRequest `json:"data"`
}

// Job is the durable JSON envelope stored in Redis for async delivery and retries.
type Job struct {
	ID         string          `json:"id"`
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	TargetURL  string          `json:"target_url"`
	Secret     string          `json:"secret"`
	Payload    json.RawMessage `json:"payload"`
	Signature  string          `json:"signature"`
	Attempts   int             `json:"attempts"`
	MaxRetries int             `json:"max_retries"`
	CreatedAt  time.Time       `json:"created_at"`
}

// Sign produces the X-Bullpay-Signature header value: "t=<unix>,v1=<hex_hmac_sha256>".
func Sign(secret string, timestamp int64, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(rawBody)
	return fmt.Sprintf("t=%d,v1=%s", timestamp, hex.EncodeToString(mac.Sum(nil)))
}

// DeliverySink persists webhook delivery attempts (Postgres in prod, memory ring in dev).
type DeliverySink func(ctx context.Context, d payments.WebhookDelivery)

// Dispatcher dispatches signed webhooks either directly (in-memory goroutine) or via a durable Redis queue.
type Dispatcher struct {
	Client   *http.Client
	Backoffs []time.Duration
	Redis    *redis.Client
	OnRecord DeliverySink

	mu      sync.RWMutex
	history []payments.WebhookDelivery
}

func NewDispatcher() *Dispatcher {
	return &Dispatcher{
		Client:   &http.Client{Timeout: 5 * time.Second},
		Backoffs: []time.Duration{1 * time.Second, 5 * time.Second, 30 * time.Second},
	}
}

// WithRedis enables durable Redis queuing with delayed exponential retries and DLQ.
func (d *Dispatcher) WithRedis(client *redis.Client) *Dispatcher {
	d.Redis = client
	return d
}

// ListHistory returns in-memory recorded webhook deliveries (used when Postgres sink is absent).
func (d *Dispatcher) ListHistory(merchantID string, limit int) []payments.WebhookDelivery {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := make([]payments.WebhookDelivery, 0, limit)
	for i := len(d.history) - 1; i >= 0 && len(out) < limit; i-- {
		item := d.history[i]
		if merchantID != "" {
			var probe struct {
				Data struct {
					MerchantID string `json:"merchant_id"`
				} `json:"data"`
			}
			if err := json.Unmarshal(item.Payload, &probe); err != nil || probe.Data.MerchantID != merchantID {
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

func (d *Dispatcher) record(ctx context.Context, item payments.WebhookDelivery) {
	d.mu.Lock()
	found := false
	for i := len(d.history) - 1; i >= 0; i-- {
		if d.history[i].ID == item.ID {
			d.history[i] = item
			found = true
			break
		}
	}
	if !found {
		d.history = append(d.history, item)
		if len(d.history) > 200 {
			d.history = d.history[len(d.history)-200:]
		}
	}
	d.mu.Unlock()

	if d.OnRecord != nil {
		d.OnRecord(ctx, item)
	}
}

func (d *Dispatcher) buildJob(targetURL, secret, eventType string, pr payments.PaymentRequest) (Job, error) {
	now := time.Now().UTC()
	evt := Event{
		EventID:   "evt_" + randomHex(8),
		Type:      eventType,
		CreatedAt: now,
		Data:      pr,
	}
	raw, err := json.Marshal(evt)
	if err != nil {
		return Job{}, err
	}
	return Job{
		ID:         "whd_" + randomHex(8),
		EventID:    evt.EventID,
		EventType:  eventType,
		TargetURL:  targetURL,
		Secret:     secret,
		Payload:    raw,
		Signature:  Sign(secret, now.Unix(), raw),
		Attempts:   0,
		MaxRetries: len(d.Backoffs),
		CreatedAt:  now,
	}, nil
}

// Enqueue dispatches a signed webhook asynchronously (durably via Redis if configured).
func (d *Dispatcher) Enqueue(targetURL, secret, eventType string, pr payments.PaymentRequest) {
	if targetURL == "" {
		return
	}
	if d.Redis != nil {
		job, err := d.buildJob(targetURL, secret, eventType, pr)
		if err != nil {
			log.Printf("[WEBHOOK] build job error: %v", err)
			return
		}
		rawJob, err := json.Marshal(job)
		if err != nil {
			log.Printf("[WEBHOOK] marshal job error: %v", err)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		d.record(ctx, jobToDelivery(job, nil, nil, nil))
		if err := d.Redis.LPush(ctx, RedisQueueKey, rawJob).Err(); err != nil {
			log.Printf("[WEBHOOK] redis enqueue failed, falling back to direct dispatch: %v", err)
		} else {
			return
		}
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := d.Deliver(ctx, targetURL, secret, eventType, pr); err != nil {
			log.Printf("[WEBHOOK] failed event=%s url=%s err=%v", eventType, targetURL, err)
		}
	}()
}

// StartWorker runs the durable Redis webhook consumer and delayed retry promoter until ctx is canceled.
func (d *Dispatcher) StartWorker(ctx context.Context) {
	if d.Redis == nil {
		return
	}
	go d.promoteRetriesLoop(ctx)
	go d.consumeLoop(ctx)
}

func (d *Dispatcher) promoteRetriesLoop(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			nowScore := strconv.FormatInt(time.Now().UnixMilli(), 10)
			due, err := d.Redis.ZRangeByScore(ctx, RedisRetriesKey, &redis.ZRangeBy{
				Min:   "-inf",
				Max:   nowScore,
				Count: 25,
			}).Result()
			if err != nil || len(due) == 0 {
				continue
			}
			for _, raw := range due {
				removed, err := d.Redis.ZRem(ctx, RedisRetriesKey, raw).Result()
				if err == nil && removed > 0 {
					_ = d.Redis.LPush(ctx, RedisQueueKey, raw).Err()
				}
			}
		}
	}
}

func (d *Dispatcher) consumeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		res, err := d.Redis.BRPop(ctx, 1*time.Second, RedisQueueKey).Result()
		if err != nil {
			continue
		}
		if len(res) < 2 {
			continue
		}
		var job Job
		if err := json.Unmarshal([]byte(res[1]), &job); err != nil {
			log.Printf("[WEBHOOK] invalid queued job: %v", err)
			continue
		}
		d.processJob(ctx, job)
	}
}

func (d *Dispatcher) processJob(ctx context.Context, job Job) {
	job.Attempts++
	status, err := d.sendOnce(ctx, job)
	var statusPtr *int
	if status > 0 {
		statusPtr = &status
	}
	if err == nil {
		now := time.Now().UTC()
		d.record(ctx, jobToDelivery(job, statusPtr, &now, nil))
		log.Printf("[WEBHOOK] delivered event=%s id=%s status=%d attempts=%d", job.EventType, job.ID, status, job.Attempts)
		return
	}

	if job.Attempts <= job.MaxRetries && len(d.Backoffs) > 0 {
		idx := job.Attempts - 1
		if idx >= len(d.Backoffs) {
			idx = len(d.Backoffs) - 1
		}
		nextAt := time.Now().UTC().Add(d.Backoffs[idx])
		d.record(ctx, jobToDelivery(job, statusPtr, nil, &nextAt))
		if raw, mErr := json.Marshal(job); mErr == nil {
			_ = d.Redis.ZAdd(ctx, RedisRetriesKey, redis.Z{
				Score:  float64(nextAt.UnixMilli()),
				Member: raw,
			}).Err()
		}
		return
	}

	d.record(ctx, jobToDelivery(job, statusPtr, nil, nil))
	if raw, mErr := json.Marshal(job); mErr == nil {
		_ = d.Redis.LPush(ctx, RedisDLQKey, raw).Err()
	}
	log.Printf("[WEBHOOK] moved to DLQ event=%s id=%s attempts=%d err=%v", job.EventType, job.ID, job.Attempts, err)
}

func (d *Dispatcher) Deliver(ctx context.Context, targetURL, secret, eventType string, pr payments.PaymentRequest) error {
	job, err := d.buildJob(targetURL, secret, eventType, pr)
	if err != nil {
		return err
	}

	maxAttempts := len(d.Backoffs) + 1
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		job.Attempts = attempt + 1
		status, err := d.sendOnce(ctx, job)
		var statusPtr *int
		if status > 0 {
			statusPtr = &status
		}
		if err == nil {
			now := time.Now().UTC()
			d.record(ctx, jobToDelivery(job, statusPtr, &now, nil))
			log.Printf("[WEBHOOK] delivered event=%s payment=%s status=%d", eventType, pr.ID, status)
			return nil
		}
		lastErr = err

		if attempt < len(d.Backoffs) {
			nextAt := time.Now().UTC().Add(d.Backoffs[attempt])
			d.record(ctx, jobToDelivery(job, statusPtr, nil, &nextAt))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d.Backoffs[attempt]):
			}
		} else {
			d.record(ctx, jobToDelivery(job, statusPtr, nil, nil))
		}
	}
	return lastErr
}

func (d *Dispatcher) sendOnce(ctx context.Context, job Job) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, job.TargetURL, bytes.NewReader(job.Payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Bullpay-Event", job.EventType)
	req.Header.Set("X-Bullpay-Delivery", job.ID)
	req.Header.Set("X-Bullpay-Signature", job.Signature)

	resp, err := d.Client.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp.StatusCode, nil
	}
	return resp.StatusCode, fmt.Errorf("unexpected status %d", resp.StatusCode)
}

func jobToDelivery(job Job, lastStatus *int, deliveredAt, nextRetryAt *time.Time) payments.WebhookDelivery {
	return payments.WebhookDelivery{
		ID:             job.ID,
		EventID:        job.EventID,
		EventType:      job.EventType,
		TargetURL:      job.TargetURL,
		Payload:        job.Payload,
		Signature:      job.Signature,
		Attempts:       job.Attempts,
		LastHTTPStatus: lastStatus,
		DeliveredAt:    deliveredAt,
		NextRetryAt:    nextRetryAt,
		CreatedAt:      job.CreatedAt,
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
