package httpapi

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/bullpay/api/internal/config"
	"github.com/bullpay/api/internal/payments"
	"github.com/bullpay/api/internal/push"
	"github.com/bullpay/api/internal/webhooks"
)

type Server struct {
	cfg       config.Config
	store     *payments.Store
	push      push.Dispatcher
	webhooks  *webhooks.Dispatcher
	merchants map[string]payments.Merchant // apiKey -> merchant
	mux       *http.ServeMux
}

func NewServer(cfg config.Config, store *payments.Store, pd push.Dispatcher, wd *webhooks.Dispatcher) *Server {
	s := &Server{
		cfg:       cfg,
		store:     store,
		push:      pd,
		webhooks:  wd,
		merchants: make(map[string]payments.Merchant),
		mux:       http.NewServeMux(),
	}

	// Register default dev merchant; in production load hashed API keys from PostgreSQL.
	s.merchants[cfg.DevMerchantKey] = payments.Merchant{
		ID:            cfg.DevMerchantID,
		Name:          cfg.DevMerchantName,
		APIKey:        cfg.DevMerchantKey,
		WebhookSecret: cfg.DevWebhookSecret,
	}

	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Basic CORS for pay.js and local Next.js dashboard development.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-API-Key, Idempotency-Key")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /.well-known/assetlinks.json", s.handleAssetLinks)
	s.mux.HandleFunc("GET /.well-known/apple-app-site-association", s.handleAppleAssociation)

	s.mux.HandleFunc("POST /v1/devices/register", s.handleRegisterDevice)
	s.mux.HandleFunc("POST /v1/payments/requests", s.handleCreatePayment)
	s.mux.HandleFunc("GET /v1/payments/requests/{id}", s.handleGetPayment)
	s.mux.HandleFunc("POST /v1/payments/requests/{id}/confirm", s.handleConfirmPayment)
	s.mux.HandleFunc("POST /v1/payments/requests/{id}/reject", s.handleRejectPayment)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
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
		CustomerRef string `json:"customer_ref"`
		Platform    string `json:"platform"`
		PushToken   string `json:"push_token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
		return
	}
	dev, err := s.store.RegisterDevice(body.CustomerRef, body.Platform, body.PushToken)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, dev)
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

	pr, replayed, err := s.store.Create(merchant, in)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Only send push on initial creation, never on idempotent replay.
	if !replayed && pr.CustomerRef != "" {
		if dev, found := s.store.LookupDevice(pr.CustomerRef); found {
			if err := s.push.SendPaymentPrompt(r.Context(), dev, pr); err == nil {
				s.store.MarkPushDispatched(pr.ID)
				pr.PushDispatched = true
			}
		}
	}

	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	writeJSON(w, status, pr)
}

func (s *Server) handleGetPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pr, err := s.store.Get(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, pr.ToPublicView())
}

func (s *Server) handleConfirmPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Digits     string `json:"digits"`
		AuthMethod string `json:"auth_method"`
		PinProof   string `json:"pin_proof"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)

	pr, err := s.store.Approve(id, body.Digits)
	if err != nil {
		s.writePaymentError(w, err)
		return
	}

	if merchant, ok := s.merchantByID(pr.MerchantID); ok {
		s.webhooks.Enqueue(pr.WebhookURL, merchant.WebhookSecret, "payment.succeeded", pr)
	}
	writeJSON(w, http.StatusOK, pr)
}

func (s *Server) handleRejectPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	pr, err := s.store.Reject(id)
	if err != nil {
		s.writePaymentError(w, err)
		return
	}

	if merchant, ok := s.merchantByID(pr.MerchantID); ok {
		s.webhooks.Enqueue(pr.WebhookURL, merchant.WebhookSecret, "payment.rejected", pr)
	}
	writeJSON(w, http.StatusOK, pr)
}

func (s *Server) authenticateMerchant(r *http.Request) (payments.Merchant, bool) {
	key := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if key == "" {
		return payments.Merchant{}, false
	}
	for storedKey, merchant := range s.merchants {
		if subtle.ConstantTimeCompare([]byte(key), []byte(storedKey)) == 1 {
			return merchant, true
		}
	}
	return payments.Merchant{}, false
}

func (s *Server) merchantByID(id string) (payments.Merchant, bool) {
	for _, m := range s.merchants {
		if m.ID == id {
			return m, true
		}
	}
	return payments.Merchant{}, false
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

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
