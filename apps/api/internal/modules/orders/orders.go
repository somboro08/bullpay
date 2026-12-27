// Package orders turns a public cart into a reserved, payable order.
package orders

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bullpay/api/internal/modules/catalog"
	"github.com/bullpay/api/internal/modules/payments"
	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/money"
	"github.com/bullpay/api/internal/platform/store"
)

const orders = "orders"

// Order statuses are distinct from payment statuses.
const (
	AwaitingPayment = "AWAITING_PAYMENT"
	Paid            = "PAID"
	Cancelled       = "CANCELLED"
)

// Order is a frozen cart.
type Order struct {
	ID         string         `json:"id"`
	CatalogID  string         `json:"catalog_id"`
	MerchantID string         `json:"merchant_id"`
	Phone      string         `json:"phone"`
	Lines      []catalog.Line `json:"lines"`
	TotalMinor int64          `json:"total_minor"`
	Currency   string         `json:"currency"`
	Status     string         `json:"status"`
	PaymentID  string         `json:"payment_id"`
	CreatedAt  time.Time      `json:"created_at"`
}

// Item is what a buyer asks for; prices are never taken from the client.
type Item struct {
	ProductID string `json:"product_id"`
	VariantID string `json:"variant_id"`
	Quantity  int    `json:"quantity"`
}

// Service implements ordering.
type Service struct {
	DB       store.DB
	Catalog  *catalog.Service
	Payments *payments.Service
	Merchant func(*http.Request) (payments.Merchant, error)
	Lookup   func(ctx context.Context, merchantID string) (payments.Merchant, error)
}

// Place reserves stock and creates the order and its payment atomically.
func (s *Service) Place(ctx context.Context, catalogID, phone, rail string, items []Item) (Order, payments.Payment, error) {
	var (
		o Order
		p payments.Payment
	)
	phone = strings.ReplaceAll(phone, " ", "")
	if len(phone) < 9 || len(phone) > 16 || phone[0] != '+' || strings.Trim(phone[1:], "0123456789") != "" {
		return o, p, apperr.Invalid("numéro invalide, format attendu : +2290102030405")
	}
	if len(items) == 0 || len(items) > 50 {
		return o, p, apperr.Invalid("panier vide ou trop grand")
	}
	c, err := s.Catalog.Get(ctx, catalogID)
	if err != nil || c.Status != catalog.Published {
		return o, p, apperr.ErrNotFound
	}
	m, err := s.Lookup(ctx, c.MerchantID)
	if err != nil {
		return o, p, err
	}
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		o = Order{ID: ids.New("ord"), CatalogID: c.ID, MerchantID: m.ID, Phone: phone,
			Status: AwaitingPayment, CreatedAt: time.Now().UTC()}
		for _, it := range items {
			line, err := s.Catalog.Reserve(tx, c.ID, it.ProductID, it.VariantID, it.Quantity)
			if err != nil {
				return err
			}
			if o.Currency != "" && line.Currency != o.Currency {
				return apperr.Invalid("une commande ne peut pas mélanger les devises")
			}
			if line.PriceMinor > money.MaxMinor/int64(line.Quantity) {
				return apperr.Invalid("montant invalide")
			}
			o.Currency = line.Currency
			o.Lines = append(o.Lines, line)
			o.TotalMinor += line.PriceMinor * int64(line.Quantity)
		}
		p, err = s.Payments.CreateTx(tx, m, payments.NewRequest{AmountMinor: o.TotalMinor, Currency: o.Currency,
			MerchantRef: o.ID, Description: "Commande " + c.Name + " (" + strconv.Itoa(len(o.Lines)) + " article(s))",
			Phone: phone, Rail: rail, ExpiresInSeconds: 900, Source: "order", SourceID: o.ID})
		if err != nil {
			return err
		}
		o.PaymentID = p.ID
		return tx.Put(orders, o.ID, o.MerchantID, o)
	})
	return o, p, err
}

// Handle settles or releases an order when its payment ends. An UNKNOWN payment
// keeps the reservation until reconciled.
func (s *Service) Handle(tx store.Tx, _ string, payload any) error {
	p, ok := payload.(payments.Payment)
	if !ok || p.Source != "order" || !p.Status.Final() {
		return nil
	}
	var o Order
	if err := tx.Get(orders, p.SourceID, &o); err != nil {
		// The order is written after its payment in the same transaction.
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if o.Status != AwaitingPayment {
		return nil
	}
	if p.Status == payments.Approved {
		o.Status = Paid
	} else {
		o.Status = Cancelled
		for _, l := range o.Lines {
			if err := s.Catalog.Release(tx, l); err != nil {
				return err
			}
		}
	}
	return tx.Put(orders, o.ID, o.MerchantID, o)
}

// Routes registers the public and merchant endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) (int, any, error)) {
		mux.HandleFunc(pattern, httpx.Handle(fn))
	}
	handle("POST /v1/public/orders", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		var in struct {
			CatalogID string `json:"catalog_id"`
			Phone     string `json:"phone"`
			Rail      string `json:"rail"`
			Items     []Item `json:"items"`
		}
		if err := httpx.Decode(w, r, &in); err != nil {
			return 0, nil, err
		}
		o, p, err := s.Place(r.Context(), in.CatalogID, in.Phone, in.Rail, in.Items)
		if err != nil {
			return 0, nil, err
		}
		if started, err := s.Payments.Start(r.Context(), p.ID); err == nil {
			p = started
		}
		return http.StatusCreated, map[string]any{"order": o, "payment": p.Public()}, nil
	})
	handle("GET /v1/public/orders/{id}", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		o, err := store.Load[Order](r.Context(), s.DB, orders, r.PathValue("id"))
		if err != nil {
			return 0, nil, apperr.ErrNotFound
		}
		o.Phone = ""
		return http.StatusOK, o, nil
	})
	handle("GET /v1/orders", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		m, err := s.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		var all []Order
		err = s.DB.View(r.Context(), func(tx store.Tx) error {
			all, err = store.All[Order](tx, orders, m.ID)
			return err
		})
		slices.SortFunc(all, func(a, b Order) int { return b.CreatedAt.Compare(a.CreatedAt) })
		return http.StatusOK, httpx.Page(r, all), err
	})
}
