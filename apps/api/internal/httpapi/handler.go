package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/bullpay/api/internal/config"
	"github.com/bullpay/api/internal/expiry"
	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/push"
	"github.com/bullpay/api/internal/ratelimit"
	"github.com/bullpay/api/internal/settlement"
	"github.com/bullpay/api/internal/webhooks"
)

type Server struct {
	cfg        config.Config
	store      payments.Repository
	push       push.Dispatcher
	webhooks   *webhooks.Dispatcher
	expiry     *expiry.Scheduler
	limiter    ratelimit.Limiter
	settlement settlement.Provider
	mux        *http.ServeMux
	handler    http.Handler
}

// Option customizes optional Server collaborators (rate limiter, expiry scheduler, settlement provider).
type Option func(*Server)

func WithRateLimiter(l ratelimit.Limiter) Option {
	return func(s *Server) {
		s.limiter = l
	}
}

func WithExpiryScheduler(e *expiry.Scheduler) Option {
	return func(s *Server) {
		s.expiry = e
	}
}

func WithSettlementProvider(p settlement.Provider) Option {
	return func(s *Server) {
		s.settlement = p
	}
}

func NewServer(cfg config.Config, store payments.Repository, pd push.Dispatcher, wd *webhooks.Dispatcher, opts ...Option) *Server {
	s := &Server{
		cfg:        cfg,
		store:      store,
		push:       pd,
		webhooks:   wd,
		settlement: settlement.DryRunProvider{},
		mux:        http.NewServeMux(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}

	// Automatically seed default dev merchant on in-memory stores so tests and local dev work out of the box.
	if mem, ok := store.(*payments.Store); ok {
		mem.SetPlatformFeeBPS(cfg.PlatformFeeBPS)
		mem.SeedMerchant(payments.Merchant{
			ID:            cfg.DevMerchantID,
			Name:          cfg.DevMerchantName,
			APIKey:        cfg.DevMerchantKey,
			WebhookSecret: cfg.DevWebhookSecret,
			IsVerified:    true,
		})
	}

	s.routes()
	s.handler = s.mux
	if s.limiter != nil {
		s.handler = ratelimit.Middleware(s.limiter, s.mux)
	}
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// CORS for pay.js, mobile web preview, and local Next.js dashboard development.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key, X-Admin-Key, Idempotency-Key")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.handler.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /.well-known/assetlinks.json", s.handleAssetLinks)
	s.mux.HandleFunc("GET /.well-known/apple-app-site-association", s.handleAppleAssociation)

	// Devices & mobile activity
	s.mux.HandleFunc("POST /v1/devices/register", s.handleRegisterDevice)
	s.mux.HandleFunc("GET /v1/customers/{customer_ref}/activity", s.handleCustomerActivity)

	// Payment requests
	s.mux.HandleFunc("GET /v1/payments/stats", s.handlePaymentStats)
	s.mux.HandleFunc("GET /v1/payments/requests", s.handleListPayments)
	s.mux.HandleFunc("POST /v1/payments/requests", s.handleCreatePayment)
	s.mux.HandleFunc("GET /v1/payments/requests/{id}", s.handleGetPayment)
	s.mux.HandleFunc("GET /v1/payments/requests/{id}/details", s.handleGetPaymentDetails)
	s.mux.HandleFunc("POST /v1/payments/requests/{id}/confirm", s.handleConfirmPayment)
	s.mux.HandleFunc("POST /v1/payments/requests/{id}/reject", s.handleRejectPayment)

	// Double-entry ledger & webhooks observability
	s.mux.HandleFunc("GET /v1/ledger/entries", s.handleListLedgerEntries)
	s.mux.HandleFunc("GET /v1/webhooks/deliveries", s.handleListWebhookDeliveries)

	// Merchant management
	s.mux.HandleFunc("GET /v1/merchants", s.handleListMerchants)
	s.mux.HandleFunc("POST /v1/merchants", s.handleCreateMerchant)
	s.mux.HandleFunc("POST /v1/merchants/{id}/rotate-key", s.handleRotateMerchantKey)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	backend := "memory"
	if _, ok := s.store.(*payments.PostgresStore); ok {
		backend = "postgres"
	}
	queue := "memory"
	if s.webhooks != nil && s.webhooks.Redis != nil {
		queue = "redis"
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"storage": backend,
		"queue":   queue,
	})
}

func (s *Server) handleAssetLinks(w http.ResponseWriter, _ *http.Request) {
	payload := []map[string]any{
		{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target": map[string]any{
				"namespace":                "android_app",
				"package_name":             s.cfg.AndroidPackage,
				"sha256_cert_fingerprints": s.cfg.AndroidSHA256List,
			},
		},
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleAppleAssociation(w http.ResponseWriter, _ *http.Request) {
	payload := map[string]any{
		"applinks": map[string]any{
			"details": []map[string]any{
				{
					"appIDs": []string{s.cfg.AppleAppID},
					"components": []map[string]string{
						{"/": "/p/*"},
					},
				},
			},
		},
	}
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleRegisterDevice(w http.ResponseWriter, r *http.Request) {
	var body struct {
		CustomerRef  string `json:"customer_ref"`
		Platform     string `json:"platform"`
		PushToken    string `json:"push_token"`
		PublicKeyPEM string `json:"public_key_pem"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	dev, err := s.store.RegisterDevice(r.Context(), body.CustomerRef, body.Platform, body.PushToken, body.PublicKeyPEM)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, dev)
}

func (s *Server) handleCustomerActivity(w http.ResponseWriter, r *http.Request) {
	customerRef := strings.TrimSpace(r.PathValue("customer_ref"))
	if customerRef == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "customer_ref is required"})
		return
	}
	limit := parseIntQuery(r, "limit", 50)
	offset := parseIntQuery(r, "offset", 0)
	status := payments.Status(strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status"))))

	list, total, err := s.store.List(r.Context(), payments.ListFilter{
		CustomerRef: customerRef,
		Status:      status,
		Limit:       limit,
		Offset:      offset,
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load activity"})
		return
	}

	items := make([]payments.PublicView, 0, len(list))
	for _, pr := range list {
		items = append(items, pr.ToPublicView())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}

func (s *Server) handleCreatePayment(w http.ResponseWriter, r *http.Request) {
	merchant, ok := s.authenticateMerchant(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-API-Key"})
		return
	}

	var in payments.CreateInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	in.IdempotencyKey = r.Header.Get("Idempotency-Key")

	pr, replayed, err := s.store.Create(r.Context(), merchant, in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Only register expiry and dispatch push on initial creation, never on idempotent replay.
	if !replayed {
		if s.expiry != nil {
			s.expiry.Register(r.Context(), pr.ID, pr.ExpiresAt)
		}
		if pr.CustomerRef != "" {
			if dev, found, err := s.store.LookupDevice(r.Context(), pr.CustomerRef); err == nil && found {
				if err := s.push.SendPaymentPrompt(r.Context(), dev, pr); err == nil {
					_ = s.store.MarkPushDispatched(r.Context(), pr.ID)
					pr.PushDispatched = true
				}
			}
		}
	}

	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, pr)
}

func (s *Server) handleListPayments(w http.ResponseWriter, r *http.Request) {
	merchantID, ok := s.authorizeScope(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-API-Key or X-Admin-Key"})
		return
	}

	status := payments.Status(strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status"))))
	if status != "" && status != payments.StatusPending && status != payments.StatusApproved && status != payments.StatusRejected && status != payments.StatusExpired {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid status filter"})
		return
	}

	items, total, err := s.store.List(r.Context(), payments.ListFilter{
		MerchantID:  merchantID,
		CustomerRef: r.URL.Query().Get("customer_ref"),
		Status:      status,
		Query:       r.URL.Query().Get("q"),
		Limit:       parseIntQuery(r, "limit", 50),
		Offset:      parseIntQuery(r, "offset", 0),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list payments"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
	})
}

func (s *Server) handlePaymentStats(w http.ResponseWriter, r *http.Request) {
	merchantID, ok := s.authorizeScope(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-API-Key or X-Admin-Key"})
		return
	}
	stats, err := s.store.GetStats(r.Context(), merchantID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to compute stats"})
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pr, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, pr.ToPublicView())
}

func (s *Server) handleGetPaymentDetails(w http.ResponseWriter, r *http.Request) {
	merchantID, ok := s.authorizeScope(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-API-Key or X-Admin-Key"})
		return
	}
	id := r.PathValue("id")
	pr, err := s.store.Get(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	if merchantID != "" && pr.MerchantID != merchantID {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": payments.ErrNotFound.Error()})
		return
	}
	entries, err := s.store.ListLedgerEntries(r.Context(), id, "", merchantID, 50)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load ledger entries"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"payment":        pr,
		"ledger_entries": entries,
	})
}

func (s *Server) handleConfirmPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Digits     string `json:"digits"`
		AuthMethod string `json:"auth_method"`
		PinProof   string `json:"pin_proof"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
	}

	existing, err := s.store.Get(r.Context(), id)
	if err != nil {
		s.writePaymentError(w, err)
		return
	}
	if existing.Status == payments.StatusExpired {
		s.writePaymentError(w, payments.ErrExpired)
		return
	}
	if existing.Status != payments.StatusPending {
		s.writePaymentError(w, payments.ErrAlreadyResolved)
		return
	}
	if existing.RequireDigitsMatch && strings.TrimSpace(body.Digits) != existing.ConfirmDigits {
		s.writePaymentError(w, payments.ErrInvalidDigits)
		return
	}

	// Verify ECDSA hardware signature whenever the customer device has a registered public key
	// (or always when REQUIRE_HARDWARE_PROOF=true).
	var pubKeyPEM string
	if existing.CustomerRef != "" {
		if dev, found, err := s.store.LookupDevice(r.Context(), existing.CustomerRef); err == nil && found {
			pubKeyPEM = strings.TrimSpace(dev.PublicKeyPEM)
		}
	}
	if pubKeyPEM != "" {
		if err := payments.VerifyHardwareProof(pubKeyPEM, existing.ID, body.Digits, body.AuthMethod, body.PinProof); err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
			return
		}
	} else if s.cfg.RequireHardwareProof {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "hardware signature proof required"})
		return
	}

	// Execute settlement on the configured rail before marking the payment approved in the ledger.
	rail, _ := settlement.NormalizeRail(existing.SettlementRail)
	var settled payments.SettlementResult
	if s.settlement != nil {
		res, err := s.settlement.Settle(r.Context(), settlement.Request{
			PaymentID:   existing.ID,
			MerchantID:  existing.MerchantID,
			CustomerRef: existing.CustomerRef,
			AmountMinor: existing.AmountMinor,
			Currency:    existing.Currency,
			Rail:        rail,
		})
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "settlement failed: " + err.Error()})
			return
		}
		settled = payments.SettlementResult{
			Rail:        string(res.Rail),
			ProviderRef: res.ProviderRef,
			SettledAt:   res.SettledAt,
		}
	}

	pr, _, err := s.store.Approve(r.Context(), id, body.Digits, body.AuthMethod, settled)
	if err != nil {
		s.writePaymentError(w, err)
		return
	}
	if s.expiry != nil {
		s.expiry.Cancel(r.Context(), pr.ID)
	}

	if merchant, ok, err := s.store.MerchantByID(r.Context(), pr.MerchantID); err == nil && ok {
		s.webhooks.Enqueue(pr.WebhookURL, merchant.WebhookSecret, "payment.succeeded", pr)
	}
	writeJSON(w, http.StatusOK, pr)
}

func (s *Server) handleRejectPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Reason string `json:"reason"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
	}

	pr, err := s.store.Reject(r.Context(), id, body.Reason)
	if err != nil {
		s.writePaymentError(w, err)
		return
	}
	if s.expiry != nil {
		s.expiry.Cancel(r.Context(), pr.ID)
	}

	if merchant, ok, err := s.store.MerchantByID(r.Context(), pr.MerchantID); err == nil && ok {
		s.webhooks.Enqueue(pr.WebhookURL, merchant.WebhookSecret, "payment.rejected", pr)
	}
	writeJSON(w, http.StatusOK, pr)
}

func (s *Server) handleListLedgerEntries(w http.ResponseWriter, r *http.Request) {
	merchantID, ok := s.authorizeScope(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-API-Key or X-Admin-Key"})
		return
	}
	entries, err := s.store.ListLedgerEntries(
		r.Context(),
		strings.TrimSpace(r.URL.Query().Get("payment_id")),
		strings.TrimSpace(r.URL.Query().Get("account_id")),
		merchantID,
		parseIntQuery(r, "limit", 100),
	)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load ledger entries"})
		return
	}
	var debitTotal, creditTotal int64
	for _, e := range entries {
		if e.Direction == "DEBIT" {
			debitTotal += e.AmountMinor
		} else if e.Direction == "CREDIT" {
			creditTotal += e.AmountMinor
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":        entries,
		"debit_total":  debitTotal,
		"credit_total": creditTotal,
		"balanced":     debitTotal == creditTotal,
	})
}

func (s *Server) handleListWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	merchantID, ok := s.authorizeScope(r)
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-API-Key or X-Admin-Key"})
		return
	}
	limit := parseIntQuery(r, "limit", 50)
	if pg, isPG := s.store.(*payments.PostgresStore); isPG {
		items, err := pg.ListWebhookDeliveries(r.Context(), merchantID, limit)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to load webhook deliveries"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	items := s.webhooks.ListHistory(merchantID, limit)
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleListMerchants(w http.ResponseWriter, r *http.Request) {
	if s.isAdmin(r) {
		items, err := s.store.ListMerchants(r.Context())
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to list merchants"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	if merchant, ok := s.authenticateMerchant(r); ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"items": []payments.MerchantSummary{
				{
					ID:             merchant.ID,
					Name:           merchant.Name,
					APIKeyPrefix:   merchant.APIKeyPrefix,
					DefaultWebhook: merchant.DefaultWebhook,
					IsVerified:     merchant.IsVerified,
					CreatedAt:      merchant.CreatedAt,
				},
			},
		})
		return
	}
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-Admin-Key or X-API-Key"})
}

func (s *Server) handleCreateMerchant(w http.ResponseWriter, r *http.Request) {
	if !s.isAdmin(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid X-Admin-Key"})
		return
	}
	var in payments.CreateMerchantInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	created, err := s.store.CreateMerchant(r.Context(), in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleRotateMerchantKey(w http.ResponseWriter, r *http.Request) {
	targetID := r.PathValue("id")
	allowed := s.isAdmin(r)
	if !allowed {
		if m, ok := s.authenticateMerchant(r); ok && m.ID == targetID {
			allowed = true
		}
	}
	if !allowed {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized to rotate merchant key"})
		return
	}
	rotated, err := s.store.RotateMerchantKey(r.Context(), targetID)
	if err != nil {
		if errors.Is(err, payments.ErrMerchantMissing) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to rotate key"})
		return
	}
	writeJSON(w, http.StatusOK, rotated)
}

func (s *Server) isAdmin(r *http.Request) bool {
	if strings.TrimSpace(s.cfg.AdminAPIKey) == "" {
		return false
	}
	provided := strings.TrimSpace(r.Header.Get("X-Admin-Key"))
	if provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.cfg.AdminAPIKey)) == 1
}

// authorizeScope returns (merchantID, true) for merchant keys, ("", true) for admin keys, or ("", false).
func (s *Server) authorizeScope(r *http.Request) (string, bool) {
	if s.isAdmin(r) {
		return strings.TrimSpace(r.URL.Query().Get("merchant_id")), true
	}
	if m, ok := s.authenticateMerchant(r); ok {
		return m.ID, true
	}
	return "", false
}

func (s *Server) authenticateMerchant(r *http.Request) (payments.Merchant, bool) {
	key := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if key == "" {
		return payments.Merchant{}, false
	}
	m, ok, err := s.store.AuthenticateMerchant(r.Context(), key)
	if err != nil || !ok {
		return payments.Merchant{}, false
	}
	return m, true
}

func (s *Server) writePaymentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, payments.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, payments.ErrInvalidDigits):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	case errors.Is(err, payments.ErrExpired), errors.Is(err, payments.ErrAlreadyResolved):
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal error"})
	}
}

func parseIntQuery(r *http.Request, name string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
