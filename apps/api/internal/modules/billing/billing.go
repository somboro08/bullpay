// Package billing is periodic invoicing: each period creates a new request the
// payer must authorize. It never debits anyone automatically.
package billing

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/bullpay/api/internal/modules/payments"
	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/money"
	"github.com/bullpay/api/internal/platform/phone"
	"github.com/bullpay/api/internal/platform/store"
)

const schedules = "billing_schedules"

// maxFailures stops a schedule after consecutive unpaid periods.
const maxFailures = 3

// Schedule is a periodic payment request.
type Schedule struct {
	ID          string     `json:"id"`
	MerchantID  string     `json:"merchant_id"`
	Phone       string     `json:"customer_ref"`
	Description string     `json:"description"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	Interval    string     `json:"interval"` // weekly | monthly
	StartAt     time.Time  `json:"start_at"`
	NextRun     time.Time  `json:"next_run"`
	EndAt       *time.Time `json:"end_at,omitempty"`
	Periods     int        `json:"periods"`
	Failures    int        `json:"failures"`
	Active      bool       `json:"active"`
}

// Service implements periodic billing.
type Service struct {
	DB       store.DB
	Payments *payments.Service
	Money    money.Rules
	Now      func() time.Time
	Merchant func(*http.Request) (payments.Merchant, error)
	Lookup   func(ctx context.Context, merchantID string) (payments.Merchant, error)
}

// due returns the date of period n. Monthly dates clamp to the month's end, so a
// schedule started on the 31st does not drift.
func due(start time.Time, interval string, n int) time.Time {
	if interval == "weekly" {
		return start.AddDate(0, 0, 7*n)
	}
	first := time.Date(start.Year(), start.Month()+time.Month(n), 1, start.Hour(), start.Minute(), start.Second(), 0, start.Location())
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(start.Day(), last)-1)
}

// Create validates and stores a schedule.
func (s *Service) Create(ctx context.Context, merchantID string, in Schedule) (Schedule, error) {
	currency, err := s.Money.Check(in.AmountMinor, in.Currency)
	if err != nil {
		return in, err
	}
	number, err := phone.Normalize(in.Phone)
	if err != nil {
		return in, err
	}
	in.Phone = number
	if strings.TrimSpace(in.Description) == "" ||
		len(in.Description) > 280 ||
		(in.Interval != "weekly" && in.Interval != "monthly") {
		return in, apperr.Invalid("numéro, description et intervalle (weekly|monthly) obligatoires")
	}
	now := s.Now().UTC()
	if in.StartAt.Before(now) {
		in.StartAt = now
	}
	in.StartAt = in.StartAt.UTC()
	in.ID, in.MerchantID, in.Currency, in.NextRun = ids.New("sch"), merchantID, currency, in.StartAt
	in.Periods, in.Failures, in.Active = 0, 0, true
	err = s.DB.Update(ctx, func(tx store.Tx) error { return tx.Put(schedules, in.ID, merchantID, in) })
	return in, err
}

// Run creates the requests that are due. A period is created once.
func (s *Service) Run(ctx context.Context) error {
	var all []Schedule
	if err := s.DB.View(ctx, func(tx store.Tx) (err error) {
		all, err = store.All[Schedule](tx, schedules, "")
		return err
	}); err != nil {
		return err
	}
	for _, x := range all {
		if !x.Active || s.Now().Before(x.NextRun) {
			continue
		}
		// One broken schedule must not stop the others.
		m, err := s.Lookup(ctx, x.MerchantID)
		if err != nil {
			slog.Warn("schedule skipped", "schedule", x.ID, "err", err)
			continue
		}
		if err := s.DB.Update(ctx, func(tx store.Tx) error {
			var cur Schedule
			if err := tx.Get(schedules, x.ID, &cur); err != nil {
				return err
			}
			if !cur.Active || s.Now().Before(cur.NextRun) {
				return nil
			}
			if cur.EndAt != nil && cur.NextRun.After(*cur.EndAt) {
				cur.Active = false
				return tx.Put(schedules, cur.ID, cur.MerchantID, cur)
			}
			if _, err := s.Payments.CreateTx(tx, m, payments.NewRequest{AmountMinor: cur.AmountMinor,
				Currency: cur.Currency, MerchantRef: cur.ID, Description: cur.Description, Phone: cur.Phone,
				ExpiresInSeconds: 3 * 24 * 3600, Source: "schedule", SourceID: cur.ID}); err != nil {
				return err
			}
			cur.Periods++
			cur.NextRun = due(cur.StartAt, cur.Interval, cur.Periods)
			return tx.Put(schedules, cur.ID, cur.MerchantID, cur)
		}); err != nil {
			slog.Warn("schedule skipped", "schedule", x.ID, "err", err)
		}
	}
	return nil
}

// Handle stops schedules that keep going unpaid.
func (s *Service) Handle(tx store.Tx, _ string, payload any) error {
	p, ok := payload.(payments.Payment)
	if !ok || p.Source != "schedule" || !p.Status.Final() {
		return nil
	}
	var x Schedule
	if err := tx.Get(schedules, p.SourceID, &x); err != nil {
		return err
	}
	if p.Status == payments.Approved {
		x.Failures = 0
	} else if x.Failures++; x.Failures >= maxFailures {
		x.Active = false
	}
	return tx.Put(schedules, x.ID, x.MerchantID, x)
}

// Routes registers the merchant endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request, m payments.Merchant) (int, any, error)) {
		mux.HandleFunc(pattern, httpx.Handle(func(w http.ResponseWriter, r *http.Request) (int, any, error) {
			m, err := s.Merchant(r)
			if err != nil {
				return 0, nil, err
			}
			return fn(w, r, m)
		}))
	}
	handle("POST /v1/schedules", func(w http.ResponseWriter, r *http.Request, m payments.Merchant) (int, any, error) {
		var in Schedule
		if err := httpx.Decode(w, r, &in); err != nil {
			return 0, nil, err
		}
		out, err := s.Create(r.Context(), m.ID, in)
		return http.StatusCreated, out, err
	})
	handle("GET /v1/schedules", func(_ http.ResponseWriter, r *http.Request, m payments.Merchant) (int, any, error) {
		var all []Schedule
		err := s.DB.View(r.Context(), func(tx store.Tx) (err error) {
			all, err = store.All[Schedule](tx, schedules, m.ID)
			return err
		})
		slices.SortFunc(all, func(a, b Schedule) int { return b.StartAt.Compare(a.StartAt) })
		return http.StatusOK, httpx.Page(r, all), err
	})
	handle("POST /v1/schedules/{id}/stop", func(_ http.ResponseWriter, r *http.Request, m payments.Merchant) (int, any, error) {
		var x Schedule
		err := s.DB.Update(r.Context(), func(tx store.Tx) error {
			if err := tx.Get(schedules, r.PathValue("id"), &x); err != nil || x.MerchantID != m.ID {
				return apperr.ErrNotFound
			}
			x.Active = false
			return tx.Put(schedules, x.ID, x.MerchantID, x)
		})
		return http.StatusOK, x, err
	})
}
