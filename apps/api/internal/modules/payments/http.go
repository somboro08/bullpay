package payments

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
)

// Auth is how the HTTP layer learns who is calling; wired by the application.
type Auth struct {
	Merchant func(*http.Request) (Merchant, error)
	Scope    func(*http.Request) (string, error) // "" = administrator
	Payer    func(*http.Request) (Payer, error)
	Sandbox  bool // allow merchant-side simulation (never in production)
}

// Routes registers the payment endpoints.
func (s *Service) Routes(mux *http.ServeMux, auth Auth) {
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) (int, any, error)) {
		mux.HandleFunc(pattern, httpx.Handle(fn))
	}
	status := func(r *http.Request) Status {
		return Status(strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("status"))))
	}

	handle("POST /v1/payments/requests", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		m, err := auth.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		var in NewRequest
		if err := httpx.Decode(w, r, &in); err != nil {
			return 0, nil, err
		}
		in.IdempotencyKey = r.Header.Get("Idempotency-Key")
		p, replayed, err := s.Create(r.Context(), m, in)
		if replayed {
			return http.StatusOK, p, err
		}
		return http.StatusCreated, p, err
	})
	handle("GET /v1/payments/requests", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		scope, err := auth.Scope(r)
		if err != nil {
			return 0, nil, err
		}
		all, err := s.List(r.Context(), Filter{MerchantID: scope, Status: status(r),
			Query: r.URL.Query().Get("q"), Phone: r.URL.Query().Get("customer_ref")})
		return http.StatusOK, httpx.Page(r, all), err
	})
	handle("GET /v1/payments/stats", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		scope, err := auth.Scope(r)
		if err != nil {
			return 0, nil, err
		}
		st, err := s.Stats(r.Context(), scope)
		return http.StatusOK, st, err
	})
	handle("GET /v1/payments/requests/{id}", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		p, err := s.Get(r.Context(), r.PathValue("id"))
		return http.StatusOK, p.Public(), err
	})
	handle("GET /v1/payments/requests/{id}/details", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		scope, err := auth.Scope(r)
		if err != nil {
			return 0, nil, err
		}
		p, err := s.Get(r.Context(), r.PathValue("id"))
		if err != nil || (scope != "" && p.MerchantID != scope) {
			return 0, nil, apperr.ErrNotFound
		}
		lines, err := s.Ledger(r.Context(), scope, p.ID)
		return http.StatusOK, map[string]any{"payment": p, "ledger_entries": lines}, err
	})
	handle("POST /v1/payments/requests/{id}/cancel", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		m, err := auth.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		p, err := s.Cancel(r.Context(), m.ID, r.PathValue("id"))
		return http.StatusOK, p, err
	})
	handle("GET /v1/ledger/entries", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		scope, err := auth.Scope(r)
		if err != nil {
			return 0, nil, err
		}
		lines, err := s.Ledger(r.Context(), scope, r.URL.Query().Get("payment_id"))
		var debit, credit int64
		for _, l := range lines {
			if l.Direction == "DEBIT" {
				debit += l.AmountMinor
			} else {
				credit += l.AmountMinor
			}
		}
		page := httpx.Page(r, lines)
		return http.StatusOK, map[string]any{"items": page.Items, "total": page.Total,
			"debit_total": debit, "credit_total": credit, "balanced": debit == credit}, err
	})

	// Payer endpoints (signed-in app).
	payer := func(pattern string, fn func(w http.ResponseWriter, r *http.Request, who Payer) (any, error)) {
		handle(pattern, func(w http.ResponseWriter, r *http.Request) (int, any, error) {
			who, err := auth.Payer(r)
			if err != nil {
				return 0, nil, err
			}
			out, err := fn(w, r, who)
			return http.StatusOK, out, err
		})
	}
	payer("GET /v1/me/activity", func(_ http.ResponseWriter, r *http.Request, who Payer) (any, error) {
		since, _ := time.Parse(time.RFC3339, r.URL.Query().Get("since")) // invalid or absent: no limit
		all, err := s.List(r.Context(), Filter{Phone: who.Phone, Status: status(r), Since: since,
			Query: r.URL.Query().Get("q"), Rail: r.URL.Query().Get("rail")})
		views := make([]PublicView, len(all))
		for i, p := range all {
			views[i] = p.Public()
		}
		return httpx.Page(r, views), err
	})
	payer("GET /v1/me/payments/{id}", func(_ http.ResponseWriter, r *http.Request, who Payer) (any, error) {
		p, err := s.ForPayer(r.Context(), who, r.PathValue("id"))
		return p.Public(), err
	})
	payer("POST /v1/me/payments/{id}/confirm", func(w http.ResponseWriter, r *http.Request, who Payer) (any, error) {
		var in struct {
			Digits    string `json:"digits"`
			PIN       string `json:"pin"`
			Signature string `json:"signature"`
		}
		if err := httpx.Decode(w, r, &in); err != nil {
			return nil, err
		}
		p, err := s.Confirm(r.Context(), who, r.PathValue("id"), in.Digits, in.PIN, in.Signature)
		return p.Public(), err
	})
	payer("POST /v1/me/payments/{id}/reject", func(w http.ResponseWriter, r *http.Request, who Payer) (any, error) {
		var in struct {
			Reason string `json:"reason"`
		}
		if err := httpx.Decode(w, r, &in); err != nil {
			return nil, err
		}
		p, err := s.Reject(r.Context(), who, r.PathValue("id"), in.Reason)
		return p.Public(), err
	})

	// Providers. A callback body is never trusted: it only triggers a status check.
	handle("GET /v1/providers", func(_ http.ResponseWriter, _ *http.Request) (int, any, error) {
		return http.StatusOK, map[string]any{"items": s.Providers.List(), "default": s.Providers.Default()}, nil
	})
	callback := func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		_, _ = s.Reconcile(r.Context(), r.PathValue("id"))
		return http.StatusAccepted, map[string]bool{"received": true}, nil
	}
	handle("POST /v1/providers/callback/{id}", callback)
	handle("PUT /v1/providers/callback/{id}", callback)

	if auth.Sandbox {
		handle("POST /v1/payments/requests/{id}/simulate", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
			m, err := auth.Merchant(r)
			if err != nil {
				return 0, nil, err
			}
			var in struct {
				Outcome string `json:"outcome"`
			}
			if err := httpx.Decode(w, r, &in); err != nil {
				return 0, nil, err
			}
			p, err := s.Get(r.Context(), r.PathValue("id"))
			if err != nil || p.MerchantID != m.ID || p.Rail != "sandbox" {
				return 0, nil, apperr.ErrNotFound
			}
			if in.Outcome == "reject" {
				p, err = s.close(r.Context(), p.ID, m.ID, Rejected, "simulated")
				return http.StatusOK, p, err
			}
			who := Payer{Phone: p.Phone, Authorize: simulated}
			if who.Phone == "" {
				return 0, nil, apperr.Invalid("la simulation exige un numéro client")
			}
			p, err = s.Confirm(r.Context(), who, p.ID, p.ConfirmDigits, "", "")
			return http.StatusOK, p, err
		})
	}
}

func simulated(context.Context, string, string, string) (string, error) { return "simulation", nil }
