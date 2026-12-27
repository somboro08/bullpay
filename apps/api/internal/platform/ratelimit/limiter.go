// Package ratelimit throttles requests per client.
package ratelimit

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
)

// Limiter counts one hit for key and reports whether it is allowed.
type Limiter interface {
	Allow(ctx context.Context, key string) (allowed bool, retryAfter time.Duration, err error)
}

type bucket struct {
	count int
	reset time.Time
}

// Memory is a fixed-window limiter for a single instance.
type Memory struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	buckets map[string]bucket
	sweepAt time.Time
}

// NewMemory allows limit hits per window.
func NewMemory(limit int, window time.Duration) *Memory {
	return &Memory{limit: limit, window: window, buckets: map[string]bucket{}}
}

// Allow implements Limiter.
func (m *Memory) Allow(_ context.Context, key string) (bool, time.Duration, error) {
	now := time.Now()
	m.mu.Lock()
	defer m.mu.Unlock()
	if now.After(m.sweepAt) { // drop expired buckets so memory stays bounded
		for k, b := range m.buckets {
			if !now.Before(b.reset) {
				delete(m.buckets, k)
			}
		}
		m.sweepAt = now.Add(m.window)
	}
	b := m.buckets[key]
	if !now.Before(b.reset) {
		b = bucket{reset: now.Add(m.window)}
	}
	b.count++
	m.buckets[key] = b
	return b.count <= m.limit, b.reset.Sub(now), nil
}

// ClientIP returns the caller address. X-Forwarded-For is read only behind a trusted proxy.
func ClientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if parts := strings.Split(r.Header.Get("X-Forwarded-For"), ","); parts[len(parts)-1] != "" {
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// Middleware rejects clients that exceed the limit. It keys on the IP, never on
// an unverified header such as an API key.
func Middleware(l Limiter, trustProxy bool, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodOptions && r.URL.Path != "/healthz" {
			ok, retry, err := l.Allow(r.Context(), ClientIP(r, trustProxy))
			if err == nil && !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(retry.Seconds())+1))
				httpx.JSON(w, http.StatusTooManyRequests,
					apperr.New(http.StatusTooManyRequests, "rate_limited", "trop de requêtes, réessayez plus tard"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
