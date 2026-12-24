package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/bullpay/api/internal/config"
	"github.com/bullpay/api/internal/expiry"
	"github.com/bullpay/api/internal/httpapi"
	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/push"
	"github.com/bullpay/api/internal/ratelimit"
	"github.com/bullpay/api/internal/settlement"
	"github.com/bullpay/api/internal/webhooks"
	"github.com/redis/go-redis/v9"
)

func main() {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 1. Storage: PostgreSQL when DATABASE_URL is set, otherwise in-memory dev store.
	var repo payments.Repository
	var pgStore *payments.PostgresStore
	if cfg.DatabaseURL != "" {
		s, err := payments.NewPostgresStore(ctx, cfg.DatabaseURL, cfg.PublicWebBaseURL, cfg.DeepLinkScheme)
		if err != nil {
			log.Fatalf("postgres init failed: %v", err)
		}
		s.SetPlatformFeeBPS(cfg.PlatformFeeBPS)
		if err := s.Migrate(ctx, cfg.MigrationsDir); err != nil {
			log.Fatalf("postgres migrate failed: %v", err)
		}
		if err := s.EnsureMerchant(ctx, payments.Merchant{
			ID:            cfg.DevMerchantID,
			Name:          cfg.DevMerchantName,
			APIKey:        cfg.DevMerchantKey,
			WebhookSecret: cfg.DevWebhookSecret,
			IsVerified:    true,
		}); err != nil {
			log.Printf("seed dev merchant warning: %v", err)
		}
		pgStore = s
		repo = s
		defer pgStore.Close()
		log.Printf("PostgreSQL store enabled (migrations applied from %s)", cfg.MigrationsDir)
	} else {
		mem := payments.NewStore(cfg.PublicWebBaseURL, cfg.DeepLinkScheme)
		mem.SetPlatformFeeBPS(cfg.PlatformFeeBPS)
		repo = mem
		log.Printf("DATABASE_URL not set; using in-memory store")
	}

	// 2. Redis: durable webhook queue, distributed rate-limiter, and expiry scheduler.
	var redisClient *redis.Client
	if cfg.RedisURL != "" {
		opts, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			log.Fatalf("invalid REDIS_URL: %v", err)
		}
		rc := redis.NewClient(opts)
		if err := rc.Ping(ctx).Err(); err != nil {
			log.Fatalf("redis ping failed: %v", err)
		}
		redisClient = rc
		defer func() { _ = redisClient.Close() }()
		log.Printf("Redis enabled for durable webhooks, rate limiting, and expiry tracking")
	} else {
		log.Printf("REDIS_URL not set; using in-memory webhook dispatch, rate limit, and expiry sweep")
	}

	// 3. Webhooks dispatcher (+ Postgres persistence sink if enabled).
	wd := webhooks.NewDispatcher()
	if redisClient != nil {
		wd.WithRedis(redisClient)
	}
	if pgStore != nil {
		wd.OnRecord = func(recCtx context.Context, d payments.WebhookDelivery) {
			if err := pgStore.SaveWebhookDelivery(recCtx, d); err != nil {
				log.Printf("[WEBHOOK] persist delivery %s failed: %v", d.ID, err)
			}
		}
	}
	wd.StartWorker(ctx)

	// 4. Rate limiter.
	var limiter ratelimit.Limiter
	if redisClient != nil {
		limiter = ratelimit.NewRedisLimiter(redisClient, cfg.RateLimitPerMinute, time.Minute)
	} else {
		limiter = ratelimit.NewMemoryLimiter(cfg.RateLimitPerMinute, time.Minute)
	}

	// 5. Automatic expiry scheduler.
	sweepInterval := time.Duration(cfg.ExpirySweepSeconds) * time.Second
	scheduler := expiry.NewScheduler(repo, wd, redisClient, sweepInterval)
	scheduler.Start(ctx)

	// 6. Push dispatcher router (FCM HTTP v1 via OAuth2 service account or bearer token + APNs HTTP/2).
	pushDispatcher := buildPushDispatcher(cfg)

	// 7. Settlement rail router (MTN MoMo / Moov Money / Wave HTTP adapters, DryRun fallback in dev).
	settlementProvider := buildSettlementProvider(cfg)

	handler := httpapi.NewServer(
		cfg,
		repo,
		pushDispatcher,
		wd,
		httpapi.WithRateLimiter(limiter),
		httpapi.WithExpiryScheduler(scheduler),
		httpapi.WithSettlementProvider(settlementProvider),
	)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		log.Printf("Bullpay API listening on http://localhost:%s", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Printf("Bullpay API stopped cleanly")
}

func buildPushDispatcher(cfg config.Config) push.Dispatcher {
	var android push.Dispatcher
	var ios push.Dispatcher

	if cfg.FCMServiceAccountJSON != "" || cfg.GoogleCredentialsPath != "" {
		var ts *push.ServiceAccountTokenSource
		var err error
		if cfg.FCMServiceAccountJSON != "" {
			ts, err = push.NewServiceAccountTokenSource([]byte(cfg.FCMServiceAccountJSON))
		} else {
			ts, err = push.NewServiceAccountTokenSourceFromFile(cfg.GoogleCredentialsPath)
		}
		if err != nil {
			log.Printf("FCM service account init warning: %v", err)
		} else {
			projectID := cfg.FCMProjectID
			if projectID == "" {
				projectID = ts.ProjectID()
			}
			if projectID != "" {
				android = &push.FCMDispatcher{
					ProjectID:     projectID,
					TokenProvider: ts.Token,
				}
				log.Printf("FCM HTTP v1 OAuth2 dispatcher enabled for project %s", projectID)
			}
		}
	} else if cfg.FCMProjectID != "" && cfg.FCMBearerToken != "" {
		android = &push.FCMDispatcher{
			ProjectID:   cfg.FCMProjectID,
			BearerToken: cfg.FCMBearerToken,
		}
		log.Printf("FCM HTTP v1 bearer dispatcher enabled for project %s", cfg.FCMProjectID)
	}

	if cfg.APNSTeamID != "" && cfg.APNSKeyID != "" && (cfg.APNSPrivateKeyPEM != "" || cfg.APNSPrivateKeyPath != "") {
		var apns *push.APNSDispatcher
		var err error
		if cfg.APNSPrivateKeyPEM != "" {
			apns, err = push.NewAPNSDispatcher(cfg.APNSTeamID, cfg.APNSKeyID, cfg.APNSBundleID, cfg.APNSPrivateKeyPEM, cfg.APNSSandbox)
		} else {
			apns, err = push.NewAPNSDispatcherFromFile(cfg.APNSTeamID, cfg.APNSKeyID, cfg.APNSBundleID, cfg.APNSPrivateKeyPath, cfg.APNSSandbox)
		}
		if err != nil {
			log.Printf("APNs init warning: %v", err)
		} else {
			ios = apns
			log.Printf("APNs HTTP/2 dispatcher enabled (bundle=%s sandbox=%t)", cfg.APNSBundleID, cfg.APNSSandbox)
		}
	}

	if android == nil && ios == nil {
		log.Printf("FCM/APNs credentials not set; using dry-run LogDispatcher")
		return push.LogDispatcher{}
	}
	return &push.RouterDispatcher{
		Android:  android,
		IOS:      ios,
		Fallback: push.LogDispatcher{},
	}
}

func buildSettlementProvider(cfg config.Config) settlement.Provider {
	providers := make(map[settlement.Rail]settlement.Provider)
	if cfg.MTNMoMoSubscriptionKey != "" && cfg.MTNMoMoBearerToken != "" {
		providers[settlement.RailMTNMoMo] = &settlement.MTNMoMoProvider{
			BaseURL:         cfg.MTNMoMoBaseURL,
			SubscriptionKey: cfg.MTNMoMoSubscriptionKey,
			BearerToken:     cfg.MTNMoMoBearerToken,
			Environment:     cfg.MTNMoMoEnvironment,
		}
		log.Printf("MTN MoMo settlement rail enabled (env=%s)", cfg.MTNMoMoEnvironment)
	}
	if cfg.MoovMoneyBaseURL != "" && cfg.MoovMoneyAPIKey != "" {
		providers[settlement.RailMoovMoney] = &settlement.MoovMoneyProvider{
			BaseURL: cfg.MoovMoneyBaseURL,
			APIKey:  cfg.MoovMoneyAPIKey,
		}
		log.Printf("Moov Money settlement rail enabled")
	}
	if cfg.WaveAPIKey != "" {
		providers[settlement.RailWave] = &settlement.WaveProvider{
			BaseURL: cfg.WaveBaseURL,
			APIKey:  cfg.WaveAPIKey,
		}
		log.Printf("Wave settlement rail enabled")
	}
	if len(providers) == 0 {
		log.Printf("Settlement rail credentials not set; using DryRunProvider")
	}
	return &settlement.RouterProvider{
		Providers: providers,
		Fallback:  settlement.DryRunProvider{},
	}
}
