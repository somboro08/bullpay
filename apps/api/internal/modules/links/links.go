// Package links owns shareable payment links.
package links

import (
	"context"
	"errors"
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

const (
	links       = "payment_links"
	holdSeconds = 300 // an unpaid attempt holds a use for this long
	maxTracked  = 100
)

// Errors returned by the module.
var (
	ErrUnavailable = apperr.New(http.StatusGone, "link_unavailable", "ce lien n'est plus disponible")
	ErrBusy        = apperr.New(http.StatusConflict, "link_busy", "un paiement est déjà en cours sur ce lien")
)

// Link is a reusable or single-use payment request template.
type Link struct {
	Code        string     `json:"code"`
	MerchantID  string     `json:"merchant_id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	AmountMinor int64      `json:"amount_minor"`
	Currency    string     `json:"currency"`
	MaxUses     int        `json:"max_uses"` // 0 = unlimited
	Uses        int        `json:"uses"`     // successful payments
	ActiveIDs   []string   `json:"active_payment_ids,omitempty"`
	Disabled    bool       `json:"disabled"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	URL         string     `json:"url"`
}

// PublicLink is what an anonymous visitor sees.
type PublicLink struct {
	Code         string `json:"code"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	MerchantName string `json:"merchant_name"`
	AmountMinor  int64  `json:"amount_minor"`
	Currency     string `json:"currency"`
	Available    bool   `json:"available"`
}

// Service implements payment links.
type Service struct {
	DB       store.DB
	Payments *payments.Service
	Money    money.Rules
	WebURL   string
	Now      func() time.Time
	Merchant func(*http.Request) (payments.Merchant, error)
	Lookup   func(ctx context.Context, merchantID string) (payments.Merchant, error)
}

// open reports whether one more payment may start.
func (s *Service) open(l Link) bool {
	return !l.Disabled && (l.ExpiresAt == nil || s.Now().Before(*l.ExpiresAt)) && (l.MaxUses == 0 || l.Uses < l.MaxUses)
}

// Create validates and stores a link.
func (s *Service) Create(ctx context.Context, merchantID string, l Link) (Link, error) {
	currency, err := s.Money.Check(l.AmountMinor, l.Currency)
	if err != nil {
		return Link{}, err
	}
	l.Title = strings.TrimSpace(l.Title)
	if l.Title == "" || len(l.Title) > 120 || len(l.Description) > 280 || l.MaxUses < 0 {
		return Link{}, apperr.Invalid("titre obligatoire ; vérifiez la longueur des champs")
	}
	if l.ExpiresAt != nil && !l.ExpiresAt.After(s.Now()) {
		return Link{}, apperr.Invalid("la date d'expiration est passée")
	}
	code := ids.Hex(16)
	l = Link{Code: code, MerchantID: merchantID, Title: l.Title, Description: l.Description,
		AmountMinor: l.AmountMinor, Currency: currency, MaxUses: l.MaxUses, ExpiresAt: l.ExpiresAt,
		CreatedAt: s.Now().UTC(), URL: s.WebURL + "/l/" + code}
	err = s.DB.Update(ctx, func(tx store.Tx) error { return tx.Put(links, code, merchantID, l) })
	return l, err
}

func load(tx store.Tx, code string) (Link, error) {
	var l Link
	err := tx.Get(links, code, &l)
	if errors.Is(err, store.ErrNotFound) {
		err = apperr.ErrNotFound
	}
	return l, err
}

// Pay creates the payment of one visitor.
func (s *Service) Pay(ctx context.Context, code, phone, rail string) (payments.Payment, error) {
	l, err := store.Load[Link](ctx, s.DB, links, code)
	if err != nil {
		return payments.Payment{}, apperr.ErrNotFound
	}
	m, err := s.Lookup(ctx, l.MerchantID)
	if err != nil {
		return payments.Payment{}, err
	}
	var p payments.Payment
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		if l, err = load(tx, code); err != nil {
			return err
		}
		if !s.open(l) {
			return ErrUnavailable
		}
		for _, id := range l.ActiveIDs {
			if existing, ok, err := s.Payments.PendingFor(tx, id, phone); err != nil || ok {
				p = existing
				return err
			}
		}
		// A limited link never has more payments in flight than uses left.
		if l.MaxUses > 0 && l.Uses+len(l.ActiveIDs) >= l.MaxUses {
			return ErrBusy
		}
		desc := l.Description
		if desc == "" {
			desc = l.Title
		}
		p, err = s.Payments.CreateTx(tx, m, payments.NewRequest{AmountMinor: l.AmountMinor, Currency: l.Currency,
			MerchantRef: "link_" + l.Code[:8], Description: desc, Phone: phone, Rail: rail,
			ExpiresInSeconds: holdSeconds, Source: "link", SourceID: l.Code})
		if err != nil {
			return err
		}
		if len(l.ActiveIDs) < maxTracked {
			l.ActiveIDs = append(l.ActiveIDs, p.ID)
		}
		return tx.Put(links, l.Code, l.MerchantID, l)
	})
	return p, err
}

// Handle counts successful uses and frees the slot of finished payments.
func (s *Service) Handle(tx store.Tx, _ string, payload any) error {
	p, ok := payload.(payments.Payment)
	if !ok || p.Source != "link" || !p.Status.Final() {
		return nil
	}
	l, err := load(tx, p.SourceID)
	if err != nil {
		return err
	}
	l.ActiveIDs = slices.DeleteFunc(l.ActiveIDs, func(id string) bool { return id == p.ID })
	if p.Status == payments.Approved {
		l.Uses++
	}
	return tx.Put(links, l.Code, l.MerchantID, l)
}

// Routes registers the merchant and public endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) (int, any, error)) {
		mux.HandleFunc(pattern, httpx.Handle(fn))
	}
	handle("POST /v1/links", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		m, err := s.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		var in Link
		if err := httpx.Decode(w, r, &in); err != nil {
			return 0, nil, err
		}
		l, err := s.Create(r.Context(), m.ID, in)
		return http.StatusCreated, l, err
	})
	handle("GET /v1/links", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		m, err := s.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		var all []Link
		err = s.DB.View(r.Context(), func(tx store.Tx) error {
			all, err = store.All[Link](tx, links, m.ID)
			return err
		})
		slices.SortFunc(all, func(a, b Link) int { return b.CreatedAt.Compare(a.CreatedAt) })
		return http.StatusOK, httpx.Page(r, all), err
	})
	handle("POST /v1/links/{code}/disable", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		m, err := s.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		var l Link
		err = s.DB.Update(r.Context(), func(tx store.Tx) error {
			if l, err = load(tx, r.PathValue("code")); err != nil || l.MerchantID != m.ID {
				return apperr.ErrNotFound
			}
			l.Disabled = true
			return tx.Put(links, l.Code, l.MerchantID, l)
		})
		return http.StatusOK, l, err
	})
	handle("GET /v1/public/links/{code}", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		l, err := store.Load[Link](r.Context(), s.DB, links, r.PathValue("code"))
		if err != nil {
			return 0, nil, apperr.ErrNotFound
		}
		m, err := s.Lookup(r.Context(), l.MerchantID)
		return http.StatusOK, PublicLink{l.Code, l.Title, l.Description, m.Name, l.AmountMinor, l.Currency, s.open(l)}, err
	})
	handle("POST /v1/public/links/{code}/pay", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		var in struct {
			Phone string `json:"phone"`
			Rail  string `json:"rail"`
		}
		if err := httpx.Decode(w, r, &in); err != nil {
			return 0, nil, err
		}
		number, err := phone.Normalize(in.Phone)
		if err != nil {
			return 0, nil, err
		}
		p, err := s.Pay(r.Context(), r.PathValue("code"), number, in.Rail)
		if err != nil {
			return 0, nil, err
		}
		// Providers that ask the payer on their phone need no app.
		if started, err := s.Payments.Start(r.Context(), p.ID); err == nil {
			p = started
		}
		return http.StatusCreated, p.Public(), nil
	})
}
