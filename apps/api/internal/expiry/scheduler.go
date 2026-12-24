package expiry

import (
	"context"
	"log"
	"strconv"
	"time"

	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/webhooks"
	"github.com/redis/go-redis/v9"
)

const RedisExpiryKey = "bullpay:payments:expiry"

// Scheduler tracks pending payment deadlines (optionally in Redis ZSET) and
// sweeps expired payments to emit signed payment.expired webhooks automatically.
type Scheduler struct {
	repo     payments.Repository
	webhooks *webhooks.Dispatcher
	redis    *redis.Client
	interval time.Duration
}

func NewScheduler(repo payments.Repository, wd *webhooks.Dispatcher, redisClient *redis.Client, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	return &Scheduler{
		repo:     repo,
		webhooks: wd,
		redis:    redisClient,
		interval: interval,
	}
}

func (s *Scheduler) Register(ctx context.Context, paymentID string, expiresAt time.Time) {
	if s.redis == nil || paymentID == "" {
		return
	}
	if err := s.redis.ZAdd(ctx, RedisExpiryKey, redis.Z{
		Score:  float64(expiresAt.UnixMilli()),
		Member: paymentID,
	}).Err(); err != nil {
		log.Printf("[EXPIRY] redis register failed payment=%s: %v", paymentID, err)
	}
}

func (s *Scheduler) Cancel(ctx context.Context, paymentID string) {
	if s.redis == nil || paymentID == "" {
		return
	}
	_ = s.redis.ZRem(ctx, RedisExpiryKey, paymentID).Err()
}

// Start runs the periodic expiry sweep until ctx is canceled.
func (s *Scheduler) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.SweepOnce(ctx, time.Now().UTC())
			}
		}
	}()
}

// SweepOnce expires overdue payments and enqueues signed payment.expired webhooks.
func (s *Scheduler) SweepOnce(ctx context.Context, now time.Time) int {
	var dueIDs []string
	if s.redis != nil {
		maxScore := strconv.FormatInt(now.UnixMilli(), 10)
		ids, err := s.redis.ZRangeByScore(ctx, RedisExpiryKey, &redis.ZRangeBy{
			Min:   "-inf",
			Max:   maxScore,
			Count: 100,
		}).Result()
		if err == nil && len(ids) > 0 {
			dueIDs = ids
		}
	}

	// Expire due IDs from Redis first, or fall back to full repo scan so nothing is ever missed.
	var expired []payments.PaymentRequest
	if len(dueIDs) > 0 {
		list, err := s.repo.ExpireDue(ctx, now, dueIDs)
		if err != nil {
			log.Printf("[EXPIRY] sweep error: %v", err)
			return 0
		}
		expired = list
		members := make([]any, 0, len(dueIDs))
		for _, id := range dueIDs {
			members = append(members, id)
		}
		_ = s.redis.ZRem(ctx, RedisExpiryKey, members...).Err()
	} else if s.redis == nil {
		list, err := s.repo.ExpireDue(ctx, now, nil)
		if err != nil {
			log.Printf("[EXPIRY] sweep error: %v", err)
			return 0
		}
		expired = list
	}

	for _, pr := range expired {
		if pr.WebhookURL == "" || s.webhooks == nil {
			continue
		}
		if merchant, ok, err := s.repo.MerchantByID(ctx, pr.MerchantID); err == nil && ok {
			s.webhooks.Enqueue(pr.WebhookURL, merchant.WebhookSecret, "payment.expired", pr)
		}
	}
	return len(expired)
}
