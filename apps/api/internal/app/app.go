// Package app is the composition root: the only place that knows every module.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bullpay/api/internal/modules/billing"
	"github.com/bullpay/api/internal/modules/catalog"
	"github.com/bullpay/api/internal/modules/identity"
	"github.com/bullpay/api/internal/modules/links"
	"github.com/bullpay/api/internal/modules/media"
	"github.com/bullpay/api/internal/modules/merchants"
	"github.com/bullpay/api/internal/modules/notifications"
	"github.com/bullpay/api/internal/modules/orders"
	"github.com/bullpay/api/internal/modules/payments"
	"github.com/bullpay/api/internal/modules/providers"
	"github.com/bullpay/api/internal/modules/webhooks"
	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/config"
	"github.com/bullpay/api/internal/platform/events"
	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/money"
	"github.com/bullpay/api/internal/platform/ratelimit"
	"github.com/bullpay/api/internal/platform/store"
)

// Deps are the adapters chosen by the process.
type Deps struct {
	DB      store.DB
	SMS     identity.SMSSender // nil: no SMS sign-in
	Mail    identity.Mailer    // nil: no e-mail sign-in
	Push    notifications.Dispatcher
	Limiter ratelimit.Limiter // general traffic
	Strict  ratelimit.Limiter // sign-in and anonymous writes
	Now     func() time.Time
}

// App holds the wired modules.
type App struct {
	Config        config.Config
	Identity      *identity.Service
	Merchants     *merchants.Service
	Payments      *payments.Service
	Links         *links.Service
	Catalog       *catalog.Service
	Orders        *orders.Service
	Billing       *billing.Service
	Media         *media.Service
	Webhooks      *webhooks.Module
	Notifications *notifications.Module
	deps          Deps
}

// New wires the modules.
func New(cfg config.Config, d Deps) *App {
	if d.Now == nil {
		d.Now = time.Now
	}
	rules := money.Rules{Allowed: cfg.Currencies}
	bus := &events.Bus{}
	a := &App{Config: cfg, deps: d}

	a.Identity = identity.NewService(d.DB, d.SMS, cfg.AppSecret)
	a.Identity.Mail = d.Mail
	a.Identity.Now, a.Identity.ExposeOTP = d.Now, !cfg.Production()

	a.Merchants = &merchants.Service{DB: d.DB, Secret: cfg.AppSecret, AdminKey: cfg.AdminAPIKey,
		Production: cfg.Production(), UserID: func(r *http.Request) (string, error) {
			actor, err := a.Identity.Actor(r)
			return actor.User.ID, err
		}}

	registry := providers.NewRegistry(
		providers.Sandbox{Enabled: cfg.SandboxPayments()},
		&providers.MoMo{BaseURL: cfg.MoMoBaseURL, SubscriptionKey: cfg.MoMoSubscriptionKey,
			APIUser: cfg.MoMoAPIUser, APIKey: cfg.MoMoAPIKey, Environment: cfg.MoMoEnvironment},
		providers.Unavailable{Rail: "moov_money", Name: "Moov Money", Note: "Intégration à faire à partir de la documentation marchande officielle."},
		providers.Unavailable{Rail: "wave", Name: "Wave", Note: "Désactivé : l'ancien code appelait l'API de versement (envoi d'argent), pas d'encaissement."},
	)
	a.Payments = &payments.Service{DB: d.DB, Bus: bus, Providers: registry, Money: rules,
		FeeBPS: cfg.PlatformFeeBPS, WebURL: cfg.PublicWebURL, Scheme: cfg.DeepLinkScheme, Now: d.Now,
		CheckWebhookURL: a.Merchants.CheckWebhookURL}

	lookup := func(ctx context.Context, id string) (payments.Merchant, error) {
		m, err := a.Merchants.ByID(ctx, id)
		return payments.Merchant{ID: m.ID, Name: m.Name, WebhookURL: m.WebhookURL}, err
	}
	merchant := func(r *http.Request) (payments.Merchant, error) {
		m, err := a.Merchants.Resolve(r)
		return payments.Merchant{ID: m.ID, Name: m.Name, WebhookURL: m.WebhookURL}, err
	}

	a.Links = &links.Service{DB: d.DB, Payments: a.Payments, Money: rules, WebURL: cfg.PublicWebURL,
		Now: d.Now, Merchant: merchant, Lookup: lookup}
	a.Catalog = &catalog.Service{DB: d.DB, Money: rules, WebURL: cfg.PublicWebURL,
		Merchant: func(r *http.Request) (string, error) {
			m, err := a.Merchants.Resolve(r)
			return m.ID, err
		}}
	a.Media = &media.Service{DB: d.DB, Storage: media.Database{DB: d.DB, BaseURL: cfg.PublicAPIURL},
		Allow: func(r *http.Request) error { _, err := a.Merchants.Resolve(r); return err }}
	if cfg.SupabaseURL != "" && cfg.SupabaseKey != "" {
		a.Media.Storage = media.Supabase{URL: cfg.SupabaseURL, Key: cfg.SupabaseKey, Bucket: cfg.SupabaseBucket}
	}
	a.Catalog.MediaPrefix = cfg.PublicAPIURL + "/v1/media/"
	a.Catalog.MerchantName = func(ctx context.Context, id string) (string, error) {
		m, err := a.Merchants.ByID(ctx, id)
		return m.Name, err
	}
	a.Orders = &orders.Service{DB: d.DB, Catalog: a.Catalog, Payments: a.Payments, Merchant: merchant, Lookup: lookup}
	a.Billing = &billing.Service{DB: d.DB, Payments: a.Payments, Money: rules, Now: d.Now, Merchant: merchant, Lookup: lookup}

	a.Webhooks = &webhooks.Module{DB: d.DB, Client: webhooks.SafeClient(!cfg.Production()),
		Backoffs: webhooks.DefaultBackoffs, Now: d.Now, Scope: a.Merchants.Scope,
		Secret: func(ctx context.Context, id string) (string, error) {
			m, err := a.Merchants.ByID(ctx, id)
			if err != nil {
				return "", err
			}
			return a.Merchants.OpenSecret(m.WebhookSecret)
		}}
	a.Notifications = &notifications.Module{DB: d.DB, Sender: d.Push,
		Devices: func(ctx context.Context, phone string) ([]notifications.Device, error) {
			list, err := a.Identity.DevicesByPhone(ctx, phone)
			var out []notifications.Device
			for _, x := range list {
				if x.PushToken != "" { // a device may only hold a signing key
					out = append(out, notifications.Device{CustomerRef: phone, Platform: x.Platform, PushToken: x.PushToken})
				}
			}
			return out, err
		}}

	bus.Subscribe(func(tx store.Tx, topic string, payload any) error {
		p, ok := payload.(payments.Payment)
		if !ok || topic != "payment.created" || p.Phone == "" {
			return nil
		}
		return a.Notifications.Queue(tx, p.Phone, notifications.Prompt{ID: p.ID, MerchantName: p.MerchantName,
			Description: p.Description, AmountMinor: p.AmountMinor, Currency: p.Currency, DeepLink: p.DeepLink,
			RequireDigitsMatch: p.RequireDigits, ExpiresAt: p.ExpiresAt})
	})
	bus.Subscribe(a.Links.Handle)
	bus.Subscribe(a.Orders.Handle)
	bus.Subscribe(a.Billing.Handle)
	bus.Subscribe(a.Webhooks.Handle)
	return a
}

// Handler returns the HTTP API with its middlewares.
func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Identity.Routes(mux)
	a.Merchants.Routes(mux)
	a.Payments.Routes(mux, payments.Auth{
		Sandbox: a.Config.SandboxPayments(),
		Scope:   a.Merchants.Scope,
		Merchant: func(r *http.Request) (payments.Merchant, error) {
			m, err := a.Merchants.Resolve(r)
			return payments.Merchant{ID: m.ID, Name: m.Name, WebhookURL: m.WebhookURL}, err
		},
		Payer: func(r *http.Request) (payments.Payer, error) {
			actor, err := a.Identity.Actor(r)
			if err != nil {
				return payments.Payer{}, err
			}
			return payments.Payer{Phone: actor.User.Phone,
				Authorize: func(ctx context.Context, message, pin, signature string) (string, error) {
					return a.Identity.Authorize(ctx, actor.Session, message, pin, signature)
				}}, nil
		},
	})
	a.Links.Routes(mux)
	a.Catalog.Routes(mux)
	a.Media.Routes(mux)
	a.Orders.Routes(mux)
	a.Billing.Routes(mux)
	a.Webhooks.Routes(mux)
	a.systemRoutes(mux)

	var h http.Handler = mux
	if a.deps.Strict != nil {
		strict := ratelimit.Middleware(a.deps.Strict, a.Config.TrustProxy, mux)
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && (strings.HasPrefix(r.URL.Path, "/v1/auth/otp/") || strings.HasPrefix(r.URL.Path, "/v1/public/")) {
				strict.ServeHTTP(w, r)
				return
			}
			mux.ServeHTTP(w, r)
		})
	}
	if a.deps.Limiter != nil {
		h = ratelimit.Middleware(a.deps.Limiter, a.Config.TrustProxy, h)
	}
	return a.cors(recoverer(h))
}

func (a *App) systemRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		status, code := "ok", http.StatusOK
		if err := a.deps.DB.Ping(r.Context()); err != nil {
			status, code = "unavailable", http.StatusServiceUnavailable
		}
		httpx.JSON(w, code, map[string]string{"status": status, "storage": a.deps.DB.Name()})
	})
	mux.HandleFunc("GET /.well-known/assetlinks.json", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, []map[string]any{{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target": map[string]any{"namespace": "android_app", "package_name": a.Config.AndroidPackage,
				"sha256_cert_fingerprints": a.Config.AndroidSHA256},
		}})
	})
	mux.HandleFunc("GET /.well-known/apple-app-site-association", func(w http.ResponseWriter, _ *http.Request) {
		httpx.JSON(w, http.StatusOK, map[string]any{"applinks": map[string]any{"details": []map[string]any{{
			"appIDs": []string{a.Config.AppleAppID}, "components": []map[string]string{{"/": "/p/*"}},
		}}}})
	})
}

func (a *App) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		allowed := append([]string{a.Config.PublicWebURL}, a.Config.CORSOrigins...)
		if origin != "" && (!a.Config.Production() || slices.Contains(allowed, origin)) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		}
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-API-Key, X-Admin-Key, Idempotency-Key")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				slog.Error("panic", "path", r.URL.Path, "value", v)
				httpx.JSON(w, http.StatusInternalServerError, apperr.New(500, "internal", "erreur interne"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// Jobs are the background tasks, each meant to run in its own loop.
func (a *App) Jobs() map[string]func(context.Context) error {
	return map[string]func(context.Context) error{
		"payments": a.Payments.Sweep, "billing": a.Billing.Run,
		"push": a.Notifications.Flush, "webhooks": a.Webhooks.Flush,
	}
}

// Tick runs one round of every job.
func (a *App) Tick(ctx context.Context) {
	for name, job := range a.Jobs() {
		if err := job(ctx); err != nil && ctx.Err() == nil {
			slog.Error("background job failed", "job", name, "err", err)
		}
	}
}
