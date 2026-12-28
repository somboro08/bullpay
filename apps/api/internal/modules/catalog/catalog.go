// Package catalog owns catalogs, products, variants and stock.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/money"
	"github.com/bullpay/api/internal/platform/store"
)

const (
	catalogs = "catalogs"
	products = "products"
)

// ErrStock means the requested quantity is not available.
var ErrStock = apperr.New(http.StatusConflict, "out_of_stock", "stock insuffisant ou article indisponible")

// Catalog statuses.
const (
	Draft     = "draft"
	Published = "published"
	Archived  = "archived"
)

// Catalog groups products of one merchant.
type Catalog struct {
	ID          string    `json:"id"`
	MerchantID  string    `json:"merchant_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CoverURL    string    `json:"cover_url,omitempty"`
	Status      string    `json:"status"`
	URL         string    `json:"url"`
	CreatedAt   time.Time `json:"created_at"`
}

// Variant is a sellable option with its own stock.
type Variant struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PriceMinor int64  `json:"price_minor"` // 0 = product price
	Stock      int    `json:"stock"`
}

// Product is an item of a catalog.
type Product struct {
	ID          string    `json:"id"`
	CatalogID   string    `json:"catalog_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Images      []string  `json:"images"`
	PriceMinor  int64     `json:"price_minor"`
	Currency    string    `json:"currency"`
	SaleMode    string    `json:"sale_mode"` // unit | lot | weight
	SKU         string    `json:"sku,omitempty"`
	Active      bool      `json:"active"`
	Stock       int       `json:"stock"` // ignored when there are variants
	Variants    []Variant `json:"variants"`
	URL         string    `json:"url"` // public page, computed on read
}

// Line is a priced quantity taken from stock. Price and titles are frozen here.
type Line struct {
	ProductID  string `json:"product_id"`
	VariantID  string `json:"variant_id,omitempty"`
	Title      string `json:"title"`
	Quantity   int    `json:"quantity"`
	PriceMinor int64  `json:"price_minor"`
	Currency   string `json:"currency"`
}

// Service implements the catalog rules.
type Service struct {
	DB       store.DB
	Money    money.Rules
	WebURL   string
	Merchant func(*http.Request) (merchantID string, err error)
	// MerchantName is shown on public pages.
	MerchantName func(ctx context.Context, merchantID string) (string, error)
	MediaPrefix  string // our own image addresses, plain http in development
}

func (s *Service) productURL(id string) string { return s.WebURL + "/produit/" + id }

// Reserve takes stock and returns the priced line, inside the order transaction.
func (s *Service) Reserve(tx store.Tx, catalogID, productID, variantID string, qty int) (Line, error) {
	var p Product
	if err := tx.Get(products, productID, &p); err != nil || p.CatalogID != catalogID || !p.Active {
		return Line{}, ErrStock
	}
	if qty < 1 || qty > 1000 {
		return Line{}, apperr.Invalid("quantité invalide")
	}
	line := Line{ProductID: p.ID, Title: p.Title, Quantity: qty, PriceMinor: p.PriceMinor, Currency: p.Currency}
	stock := &p.Stock
	if len(p.Variants) > 0 {
		i := slices.IndexFunc(p.Variants, func(v Variant) bool { return v.ID == variantID })
		if i < 0 {
			return Line{}, apperr.Invalid("choisissez une variante")
		}
		stock, line.VariantID, line.Title = &p.Variants[i].Stock, variantID, p.Title+" · "+p.Variants[i].Name
		if p.Variants[i].PriceMinor > 0 {
			line.PriceMinor = p.Variants[i].PriceMinor
		}
	}
	if *stock < qty {
		return Line{}, ErrStock
	}
	*stock -= qty
	return line, tx.Put(products, p.ID, p.CatalogID, p)
}

// Release returns reserved stock.
func (s *Service) Release(tx store.Tx, line Line) error {
	var p Product
	if err := tx.Get(products, line.ProductID, &p); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil
		}
		return err
	}
	if i := slices.IndexFunc(p.Variants, func(v Variant) bool { return v.ID == line.VariantID }); i >= 0 {
		p.Variants[i].Stock += line.Quantity
	} else {
		p.Stock += line.Quantity
	}
	return tx.Put(products, p.ID, p.CatalogID, p)
}

// Get returns a catalog.
func (s *Service) Get(ctx context.Context, id string) (Catalog, error) {
	c, err := store.Load[Catalog](ctx, s.DB, catalogs, id)
	if errors.Is(err, store.ErrNotFound) {
		err = apperr.ErrNotFound
	}
	return c, err
}

func (s *Service) products(ctx context.Context, catalogID string) (out []Product, err error) {
	err = s.DB.View(ctx, func(tx store.Tx) error {
		out, err = store.All[Product](tx, products, catalogID)
		return err
	})
	if out == nil {
		out = []Product{}
	}
	for i := range out {
		out[i].URL = s.productURL(out[i].ID)
	}
	return out, err
}

func httpsOnly(urls ...string) error {
	for _, raw := range urls {
		if u, err := url.Parse(raw); raw != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
			return apperr.Invalid("les images doivent être des adresses https")
		}
	}
	return nil
}

func checkCatalog(c *Catalog) error {
	c.Name = strings.TrimSpace(c.Name)
	if c.Status == "" {
		c.Status = Draft
	}
	if c.Name == "" || len(c.Name) > 120 || len(c.Description) > 1000 ||
		!slices.Contains([]string{Draft, Published, Archived}, c.Status) {
		return apperr.Invalid("catalogue invalide : nom, description ou statut")
	}
	return httpsOnly(c.CoverURL)
}

func (s *Service) checkProduct(p *Product) error {
	currency, err := s.Money.Check(p.PriceMinor, p.Currency)
	if err != nil {
		return err
	}
	p.Currency, p.Title = currency, strings.TrimSpace(p.Title)
	if p.SaleMode == "" {
		p.SaleMode = "unit"
	}
	if p.Title == "" || len(p.Title) > 120 || len(p.Description) > 2000 || p.Stock < 0 ||
		len(p.Images) > 8 || len(p.Variants) > 50 || !slices.Contains([]string{"unit", "lot", "weight"}, p.SaleMode) {
		return apperr.Invalid("produit invalide : titre, stock, images, variantes ou mode de vente")
	}
	for i := range p.Variants {
		v := &p.Variants[i]
		if v.ID == "" {
			v.ID = ids.New("var")
		}
		if strings.TrimSpace(v.Name) == "" || v.Stock < 0 || v.PriceMinor < 0 || v.PriceMinor > money.MaxMinor {
			return apperr.Invalid("variante invalide")
		}
	}
	for _, image := range p.Images {
		if s.MediaPrefix != "" && strings.HasPrefix(image, s.MediaPrefix) {
			continue
		}
		if image == "" {
			return apperr.Invalid("image vide")
		}
		if err := httpsOnly(image); err != nil {
			return err
		}
	}
	return nil
}

// owned returns the catalog only to its merchant.
func (s *Service) owned(r *http.Request, id string) (Catalog, error) {
	mid, err := s.Merchant(r)
	if err != nil {
		return Catalog{}, err
	}
	c, err := s.Get(r.Context(), id)
	if err == nil && c.MerchantID != mid {
		err = apperr.ErrNotFound
	}
	return c, err
}

func (s *Service) put(ctx context.Context, collection, id, owner string, v any) error {
	return s.DB.Update(ctx, func(tx store.Tx) error { return tx.Put(collection, id, owner, v) })
}

// Routes registers the merchant and public endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	handle := func(pattern string, fn func(w http.ResponseWriter, r *http.Request) (int, any, error)) {
		mux.HandleFunc(pattern, httpx.Handle(fn))
	}
	saveCatalog := func(w http.ResponseWriter, r *http.Request, c Catalog) (int, any, error) {
		old := c
		if err := httpx.Decode(w, r, &c); err != nil {
			return 0, nil, err
		}
		c.ID, c.MerchantID, c.URL, c.CreatedAt = old.ID, old.MerchantID, old.URL, old.CreatedAt
		if err := checkCatalog(&c); err != nil {
			return 0, nil, err
		}
		return http.StatusOK, c, s.put(r.Context(), catalogs, c.ID, c.MerchantID, c)
	}
	// saveProduct applies the sent fields to the stored record in one
	// transaction, so an edit cannot restore stock sold in the meantime.
	saveProduct := func(w http.ResponseWriter, r *http.Request, fresh Product, create bool) (int, any, error) {
		var body json.RawMessage
		if err := httpx.Decode(w, r, &body); err != nil {
			return 0, nil, err
		}
		var sent map[string]json.RawMessage
		if json.Unmarshal(body, &sent) != nil {
			return 0, nil, apperr.Invalid("produit invalide")
		}
		var p Product
		err := s.DB.Update(r.Context(), func(tx store.Tx) error {
			p = fresh
			if !create {
				if err := tx.Get(products, fresh.ID, &p); err != nil || p.CatalogID != fresh.CatalogID {
					return apperr.ErrNotFound
				}
			}
			if _, ok := sent["variants"]; ok {
				p.Variants = nil
			}
			if _, ok := sent["images"]; ok {
				p.Images = nil
			}
			if json.Unmarshal(body, &p) != nil {
				return apperr.Invalid("produit invalide")
			}
			p.ID, p.CatalogID = fresh.ID, fresh.CatalogID
			if err := s.checkProduct(&p); err != nil {
				return err
			}
			return tx.Put(products, p.ID, p.CatalogID, p)
		})
		p.URL = s.productURL(p.ID)
		return http.StatusOK, p, err
	}

	handle("POST /v1/catalogs", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		mid, err := s.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		id := ids.New("cat")
		return saveCatalog(w, r, Catalog{ID: id, MerchantID: mid, URL: s.WebURL + "/c/" + id, CreatedAt: time.Now().UTC()})
	})
	handle("GET /v1/catalogs", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		mid, err := s.Merchant(r)
		if err != nil {
			return 0, nil, err
		}
		var all []Catalog
		err = s.DB.View(r.Context(), func(tx store.Tx) error {
			all, err = store.All[Catalog](tx, catalogs, mid)
			return err
		})
		slices.SortFunc(all, func(a, b Catalog) int { return b.CreatedAt.Compare(a.CreatedAt) })
		return http.StatusOK, httpx.Page(r, all), err
	})
	handle("GET /v1/catalogs/{id}", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		c, err := s.owned(r, r.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		list, err := s.products(r.Context(), c.ID)
		return http.StatusOK, map[string]any{"catalog": c, "products": list}, err
	})
	handle("PUT /v1/catalogs/{id}", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		c, err := s.owned(r, r.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		return saveCatalog(w, r, c)
	})
	handle("POST /v1/catalogs/{id}/products", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		c, err := s.owned(r, r.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		return saveProduct(w, r, Product{ID: ids.New("prd"), CatalogID: c.ID, Active: true}, true)
	})
	handle("PUT /v1/catalogs/{id}/products/{product}", func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		c, err := s.owned(r, r.PathValue("id"))
		if err != nil {
			return 0, nil, err
		}
		return saveProduct(w, r, Product{ID: r.PathValue("product"), CatalogID: c.ID}, false)
	})
	handle("GET /v1/public/products/{id}", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		p, err := store.Load[Product](r.Context(), s.DB, products, r.PathValue("id"))
		if err != nil || !p.Active {
			return 0, nil, apperr.ErrNotFound
		}
		c, err := s.Get(r.Context(), p.CatalogID)
		if err != nil || c.Status != Published {
			return 0, nil, apperr.ErrNotFound
		}
		name, err := s.MerchantName(r.Context(), c.MerchantID)
		p.URL = s.productURL(p.ID)
		return http.StatusOK, map[string]any{"catalog": c, "product": p, "merchant_name": name}, err
	})
	handle("GET /v1/public/catalogs/{id}", func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		c, err := s.Get(r.Context(), r.PathValue("id"))
		if err != nil || c.Status != Published {
			return 0, nil, apperr.ErrNotFound
		}
		list, err := s.products(r.Context(), c.ID)
		list = slices.DeleteFunc(list, func(p Product) bool { return !p.Active })
		return http.StatusOK, map[string]any{"catalog": c, "products": list}, err
	})
}
