//go:build !nodeps

// Package redisx holds the Redis-backed adapters.
package redisx

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

var window = redis.NewScript(`
local n = redis.call("INCR", KEYS[1])
if n == 1 then redis.call("PEXPIRE", KEYS[1], ARGV[1]) end
return {n, redis.call("PTTL", KEYS[1])}`)

// Limiter is a fixed-window limiter shared between instances.
type Limiter struct {
	Client *redis.Client
	Limit  int
	Window time.Duration
	Prefix string
}

// Allow implements ratelimit.Limiter.
func (l *Limiter) Allow(ctx context.Context, key string) (bool, time.Duration, error) {
	res, err := window.Run(ctx, l.Client, []string{"bullpay:rl:" + l.Prefix + key}, l.Window.Milliseconds()).Int64Slice()
	if err != nil || len(res) != 2 {
		return true, 0, err
	}
	return res[0] <= int64(l.Limit), time.Duration(res[1]) * time.Millisecond, nil
}
