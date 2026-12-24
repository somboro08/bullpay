package ratelimit

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Result describes the outcome of a rate limit check.
type Result struct {
	Allowed   bool
	Limit     int
	Remaining int
	ResetAt   time.Time
}

// Limiter checks whether a client key may perform another request within the current window.
type Limiter interface {
	Allow(ctx context.Context, key string) (Result, error)
}

// MemoryLimiter provides a fixed-window in-memory limiter for local dev and tests.
type MemoryLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]memoryBucket
}

type memoryBucket struct {
	count   int
	resetAt time.Time
}

func NewMemoryLimiter(limit int, window time.Duration) *MemoryLimiter {
	if limit <= 0 {
		limit = 120
	}
	if window <= 0 {
		window = time.Minute
	}
	return &MemoryLimiter{
		limit:   limit,
		window:  window,
		buckets: make(map[string]memoryBucket),
	}
}

func (m *MemoryLimiter) Allow(_ context.Context, key string) (Result, error) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()

	b, ok := m.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		b = memoryBucket{count: 0, resetAt: now.Add(m.window)}
	}
	b.count++
	m.buckets[key] = b

	remaining := m.limit - b.count
	if remaining < 0 {
		remaining = 0
	}
	return Result{
		Allowed:   b.count <= m.limit,
		Limit:     m.limit,
		Remaining: remaining,
		ResetAt:   b.resetAt,
	}, nil
}

// RedisLimiter provides a distributed atomic fixed-window rate limiter using Redis Lua.
type RedisLimiter struct {
	client *redis.Client
	limit  int
	window time.Duration
	prefix string
}

var fixedWindowLua = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
  redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
local pttl = redis.call("PTTL", KEYS[1])
return {current, pttl}
`)

func NewRedisLimiter(client *redis.Client, limit int, window time.Duration) *RedisLimiter {
	if limit <= 0 {
		limit = 120
	}
	if window <= 0 {
		window = time.Minute
	}
	return &RedisLimiter{
		client: client,
		limit:  limit,
		window: window,
		prefix: "bullpay:rl:",
	}
}

func (r *RedisLimiter) Allow(ctx context.Context, key string) (Result, error) {
	res, err := fixedWindowLua.Run(ctx, r.client, []string{r.prefix + key}, r.window.Milliseconds()).Int64Slice()
	if err != nil || len(res) != 2 {
		return Result{Allowed: true, Limit: r.limit, Remaining: r.limit, ResetAt: time.Now().Add(r.window)}, err
	}
	current := int(res[0])
	pttl := res[1]
	if pttl < 0 {
		pttl = r.window.Milliseconds()
	}
	remaining := r.limit - current
	if remaining < 0 {
		remaining = 0
	}
	return Result{
		Allowed:   current <= r.limit,
		Limit:     r.limit,
		Remaining: remaining,
		ResetAt:   time.Now().Add(time.Duration(pttl) * time.Millisecond),
	}, nil
}

// Middleware enforces per-API-key (or per-IP) rate limiting on API endpoints.
func Middleware(limiter Limiter, next http.Handler) http.Handler {
	if limiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions || r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}

		key := clientKey(r)
		res, err := limiter.Allow(r.Context(), key)
		if err == nil {
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(res.ResetAt.Unix(), 10))
			if !res.Allowed {
				retryAfter := int(time.Until(res.ResetAt).Seconds())
				if retryAfter < 1 {
					retryAfter = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = fmt.Fprintf(w, `{"error":"rate limit exceeded, retry in %ds"}`+"\n", retryAfter)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func clientKey(r *http.Request) string {
	if apiKey := strings.TrimSpace(r.Header.Get("X-API-Key")); apiKey != "" {
		if len(apiKey) > 16 {
			apiKey = apiKey[:16]
		}
		return "key:" + apiKey
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			return "ip:" + strings.TrimSpace(first)
		}
		return "ip:" + xff
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "ip:" + r.RemoteAddr
	}
	return "ip:" + host
}
