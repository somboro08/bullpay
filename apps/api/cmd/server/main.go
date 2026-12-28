// Command server runs the BullPay API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bullpay/api/internal/app"
	"github.com/bullpay/api/internal/modules/identity"
	"github.com/bullpay/api/internal/modules/notifications"
	"github.com/bullpay/api/internal/platform/config"
	"github.com/bullpay/api/internal/platform/mailer"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	if err := run(); err != nil {
		slog.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := openStore(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	general, strict, err := limiters(ctx, cfg)
	if err != nil {
		return err
	}
	var sms identity.SMSSender
	switch {
	case cfg.SMSWebhookURL != "":
		sms = identity.WebhookSMS{URL: cfg.SMSWebhookURL, Token: cfg.SMSWebhookToken}
	case !cfg.Production():
		sms = identity.LogSMS{}
	}
	var mail identity.Mailer
	if cfg.EmailLogin {
		mail = mailer.New(cfg.MailerSendKey, cfg.ResendKey, cfg.EmailFrom, cfg.EmailFromName)
	}
	a := app.New(cfg, app.Deps{DB: db, SMS: sms, Mail: mail, Push: pushDispatcher(cfg), Limiter: general, Strict: strict})

	if !cfg.Production() {
		if err := a.Merchants.Seed(ctx, "mrc_demo_01", "Boutique Soleil", cfg.DevMerchantKey, cfg.DevWebhookSecret); err != nil {
			return err
		}
	}
	// One loop per job: a slow webhook endpoint must not delay expiry or prompts.
	for name, job := range a.Jobs() {
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := job(ctx); err != nil && ctx.Err() == nil {
						slog.Error("background job failed", "job", name, "err", err)
					}
				}
			}
		}()
	}

	srv := &http.Server{Addr: ":" + cfg.Port, Handler: a.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("BullPay API listening", "port", cfg.Port, "env", cfg.Env, "storage", db.Name())
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func pushDispatcher(cfg config.Config) notifications.Dispatcher {
	router := &notifications.RouterDispatcher{Fallback: notifications.LogDispatcher{}}
	var (
		tokens *notifications.ServiceAccountTokenSource
		err    error
	)
	switch {
	case cfg.FCMServiceAccountJSON != "":
		tokens, err = notifications.NewServiceAccountTokenSource([]byte(cfg.FCMServiceAccountJSON))
	case cfg.GoogleCredentialsPath != "":
		tokens, err = notifications.NewServiceAccountTokenSourceFromFile(cfg.GoogleCredentialsPath)
	}
	if err != nil {
		slog.Warn("FCM disabled", "err", err)
	} else if tokens != nil {
		project := cfg.FCMProjectID
		if project == "" {
			project = tokens.ProjectID()
		}
		router.Android = &notifications.FCMDispatcher{ProjectID: project, TokenProvider: tokens.Token}
	}
	if cfg.APNSTeamID != "" && cfg.APNSKeyID != "" && cfg.APNSPrivateKeyPEM != "" {
		apns, err := notifications.NewAPNSDispatcher(cfg.APNSTeamID, cfg.APNSKeyID, cfg.APNSBundleID, cfg.APNSPrivateKeyPEM, cfg.APNSSandbox)
		if err != nil {
			slog.Warn("APNs disabled", "err", err)
		} else {
			router.IOS = apns
		}
	}
	return router
}
