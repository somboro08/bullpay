//go:build !nodeps

package main

import (
	"context"
	"database/sql"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // PostgreSQL driver
	"github.com/redis/go-redis/v9"

	"github.com/bullpay/api/internal/platform/config"
	"github.com/bullpay/api/internal/platform/ratelimit"
	"github.com/bullpay/api/internal/platform/redisx"
	"github.com/bullpay/api/internal/platform/store"
)

func openStore(ctx context.Context, url string) (store.DB, error) {
	if url == "" {
		return store.NewMemory(), nil
	}
	db, err := sql.Open("pgx", store.PostgresDSN(url))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10) // shared poolers allow few connections
	return store.NewSQL(ctx, db)
}

func limiters(ctx context.Context, cfg config.Config) (general, strict ratelimit.Limiter, err error) {
	if cfg.RedisURL == "" {
		return ratelimit.NewMemory(cfg.RateLimitPerMinute, time.Minute), ratelimit.NewMemory(20, time.Minute), nil
	}
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, nil, err
	}
	client := redis.NewClient(opts)
	if err := client.Ping(ctx).Err(); err != nil {
		return nil, nil, err
	}
	return &redisx.Limiter{Client: client, Limit: cfg.RateLimitPerMinute, Window: time.Minute},
		&redisx.Limiter{Client: client, Limit: 20, Window: time.Minute, Prefix: "strict:"}, nil
}
