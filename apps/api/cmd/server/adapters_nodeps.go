//go:build nodeps

// This build has no third-party code: in-memory only, for offline development.

package main

import (
	"context"
	"errors"
	"time"

	"github.com/bullpay/api/internal/platform/config"
	"github.com/bullpay/api/internal/platform/ratelimit"
	"github.com/bullpay/api/internal/platform/store"
)

func openStore(_ context.Context, url string) (store.DB, error) {
	if url != "" {
		return nil, errors.New("this build has no PostgreSQL driver: remove -tags nodeps")
	}
	return store.NewMemory(), nil
}

func limiters(_ context.Context, cfg config.Config) (general, strict ratelimit.Limiter, err error) {
	return ratelimit.NewMemory(cfg.RateLimitPerMinute, time.Minute), ratelimit.NewMemory(20, time.Minute), nil
}
