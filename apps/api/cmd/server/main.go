package main

import (
	"log"
	"net/http"
	"time"

	"github.com/bullpay/api/internal/config"
	"github.com/bullpay/api/internal/httpapi"
	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/push"
	"github.com/bullpay/api/internal/webhooks"
)

func main() {
	cfg := config.Load()
	store := payments.NewStore(cfg.PublicWebBaseURL, cfg.DeepLinkScheme)

	var pushDispatcher push.Dispatcher = push.LogDispatcher{}
	if cfg.FCMProjectID != "" && cfg.FCMBearerToken != "" {
		pushDispatcher = &push.FCMDispatcher{
			ProjectID:   cfg.FCMProjectID,
			BearerToken: cfg.FCMBearerToken,
		}
		log.Printf("FCM HTTP v1 push dispatcher enabled for project %s", cfg.FCMProjectID)
	} else {
		log.Printf("FCM credentials not set; using dry-run LogDispatcher")
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           httpapi.NewServer(cfg, store, pushDispatcher, webhooks.NewDispatcher()),
		ReadHeaderTimeout: 5 * time.Second,
	}

	log.Printf("Bullpay API listening on http://localhost:%s", cfg.Port)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
