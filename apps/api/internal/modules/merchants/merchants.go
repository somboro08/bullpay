// Package merchants owns merchant accounts, API keys and webhook secrets.
package merchants

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
	"github.com/bullpay/api/internal/platform/httpx"
	"github.com/bullpay/api/internal/platform/ids"
	"github.com/bullpay/api/internal/platform/store"
)

const (
	merchants = "merchants"
	keys      = "merchant_keys" // key hash -> merchant id
)

// Merchant is the stored account. WebhookSecret is encrypted at rest.
type Merchant struct {
	ID, OwnerID, Name, APIKeyHash, APIKeyPrefix, WebhookSecret, WebhookURL string
	IsVerified                                                             bool
	CreatedAt                                                              time.Time
}

// View never exposes the key or the secret.
type View struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	APIKeyPrefix   string    `json:"api_key_prefix"`
	DefaultWebhook string    `json:"default_webhook,omitempty"`
	IsVerified     bool      `json:"is_verified"`
	CreatedAt      time.Time `json:"created_at"`
}

// View returns the safe representation.
func (m Merchant) View() View {
	return View{m.ID, m.Name, m.APIKeyPrefix, m.WebhookURL, m.IsVerified, m.CreatedAt}
}

// Credentials are shown once.
type Credentials struct {
	View
	APIKey        string `json:"api_key"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
}

// Service implements merchant rules.
type Service struct {
	DB         store.DB
	Secret     string
	AdminKey   string
	Production bool
	// UserID returns the signed-in user of a request; wired by the application.
	UserID func(*http.Request) (string, error)
}

func (s *Service) gcm() (cipher.AEAD, error) {
	k := sha256.Sum256([]byte("webhook-secret|" + s.Secret))
	block, err := aes.NewCipher(k[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (s *Service) seal(plain string) (string, error) {
	g, err := s.gcm()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	_, _ = rand.Read(nonce)
	return base64.StdEncoding.EncodeToString(g.Seal(nonce, nonce, []byte(plain), nil)), nil
}

// OpenSecret decrypts a stored webhook secret.
func (s *Service) OpenSecret(sealed string) (string, error) {
	g, err := s.gcm()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(sealed)
	if err != nil || len(raw) < g.NonceSize() {
		return "", errors.New("merchants: corrupt webhook secret")
	}
	plain, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], nil)
	return string(plain), err
}

// CheckWebhookURL validates a callback address.
func (s *Service) CheckWebhookURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && (s.Production || u.Scheme != "http")) {
		return apperr.Invalid("URL de webhook invalide (https requis en production)")
	}
	return nil
}

func prefix(key string) string { return key[:min(len(key), 12)] + "…" }

// Create opens a merchant account. ownerID may be empty for admin-created ones.
func (s *Service) Create(ctx context.Context, ownerID, name, webhookURL string, verified bool) (Credentials, error) {
	return s.seed(ctx, Merchant{ID: ids.New("mrc"), OwnerID: ownerID, Name: name, WebhookURL: webhookURL, IsVerified: verified},
		"bp_live_"+ids.Hex(24), "whsec_"+ids.Hex(24))
}

// Seed installs a merchant with known credentials, for development only.
func (s *Service) Seed(ctx context.Context, id, name, key, secret string) error {
	_, err := s.seed(ctx, Merchant{ID: id, Name: name, IsVerified: true}, key, secret)
	return err
}

func (s *Service) seed(ctx context.Context, m Merchant, key, secret string) (Credentials, error) {
	m.Name, m.WebhookURL = strings.TrimSpace(m.Name), strings.TrimSpace(m.WebhookURL)
	if m.Name == "" || len(m.Name) > 80 {
		return Credentials{}, apperr.Invalid("nom du marchand obligatoire")
	}
	if err := s.CheckWebhookURL(m.WebhookURL); err != nil {
		return Credentials{}, err
	}
	sealed, err := s.seal(secret)
	if err != nil {
		return Credentials{}, err
	}
	m.APIKeyHash, m.APIKeyPrefix, m.WebhookSecret, m.CreatedAt = ids.Hash(key), prefix(key), sealed, time.Now().UTC()
	err = s.DB.Update(ctx, func(tx store.Tx) error {
		var old Merchant
		switch err := tx.Get(merchants, m.ID, &old); {
		case err == nil: // re-seeding an existing development merchant
			if err := tx.Delete(keys, old.APIKeyHash); err != nil {
				return err
			}
			m.CreatedAt = old.CreatedAt
		case !errors.Is(err, store.ErrNotFound):
			return err
		}
		if err := tx.Put(keys, m.APIKeyHash, "", m.ID); err != nil {
			return err
		}
		return tx.Put(merchants, m.ID, m.OwnerID, m)
	})
	return Credentials{View: m.View(), APIKey: key, WebhookSecret: secret}, err
}

// RotateKey replaces the API key and invalidates the old one at once.
func (s *Service) RotateKey(ctx context.Context, id string) (Credentials, error) {
	key := "bp_live_" + ids.Hex(24)
	var m Merchant
	err := s.DB.Update(ctx, func(tx store.Tx) error {
		if err := tx.Get(merchants, id, &m); err != nil {
			return apperr.ErrNotFound
		}
		if err := tx.Delete(keys, m.APIKeyHash); err != nil {
			return err
		}
		m.APIKeyHash, m.APIKeyPrefix = ids.Hash(key), prefix(key)
		if err := tx.Put(keys, m.APIKeyHash, "", m.ID); err != nil {
			return err
		}
		return tx.Put(merchants, m.ID, m.OwnerID, m)
	})
	return Credentials{View: m.View(), APIKey: key}, err
}

// ByID loads a merchant.
func (s *Service) ByID(ctx context.Context, id string) (Merchant, error) {
	m, err := store.Load[Merchant](ctx, s.DB, merchants, id)
	if errors.Is(err, store.ErrNotFound) {
		err = apperr.ErrNotFound
	}
	return m, err
}

// IsAdmin checks the platform key. An unset key disables administration.
func (s *Service) IsAdmin(r *http.Request) bool {
	got := r.Header.Get("X-Admin-Key")
	return s.AdminKey != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.AdminKey)) == 1
}

// Resolve returns the merchant acting on a request: by API key, or by the
// session of the merchant's owner (mobile Studio).
func (s *Service) Resolve(r *http.Request) (Merchant, error) {
	if key := strings.TrimSpace(r.Header.Get("X-API-Key")); key != "" {
		id, err := store.Load[string](r.Context(), s.DB, keys, ids.Hash(key))
		if err != nil {
			return Merchant{}, apperr.ErrUnauthorized
		}
		return s.ByID(r.Context(), id)
	}
	uid, err := s.UserID(r)
	if err != nil {
		return Merchant{}, err
	}
	all, err := s.list(r.Context(), uid)
	if err != nil {
		return Merchant{}, err
	}
	if uid == "" || len(all) == 0 {
		return Merchant{}, apperr.New(http.StatusForbidden, "merchant_required", "créez d'abord votre espace marchand")
	}
	return all[0], nil
}

// Scope is Resolve with the administrator seeing every merchant ("").
func (s *Service) Scope(r *http.Request) (string, error) {
	if s.IsAdmin(r) {
		return r.URL.Query().Get("merchant_id"), nil
	}
	m, err := s.Resolve(r)
	return m.ID, err
}

func (s *Service) list(ctx context.Context, owner string) (out []Merchant, err error) {
	err = s.DB.View(ctx, func(tx store.Tx) error {
		out, err = store.All[Merchant](tx, merchants, owner)
		return err
	})
	return out, err
}

// Routes registers the merchant endpoints.
func (s *Service) Routes(mux *http.ServeMux) {
	type input struct {
		Name           string `json:"name"`
		DefaultWebhook string `json:"default_webhook"`
		IsVerified     bool   `json:"is_verified"`
	}
	mux.HandleFunc("GET /v1/merchants", httpx.Handle(func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		var all []Merchant
		if s.IsAdmin(r) {
			var err error
			if all, err = s.list(r.Context(), ""); err != nil {
				return 0, nil, err
			}
		} else {
			m, err := s.Resolve(r)
			if err != nil {
				return 0, nil, err
			}
			all = []Merchant{m}
		}
		views := []View{}
		for _, m := range all {
			views = append(views, m.View())
		}
		return http.StatusOK, map[string]any{"items": views}, nil
	}))
	mux.HandleFunc("POST /v1/merchants", httpx.Handle(func(w http.ResponseWriter, r *http.Request) (int, any, error) {
		var in input
		if err := httpx.Decode(w, r, &in); err != nil {
			return 0, nil, err
		}
		owner := ""
		if !s.IsAdmin(r) {
			uid, err := s.UserID(r)
			if err != nil {
				return 0, nil, err
			}
			existing, err := s.list(r.Context(), uid)
			if err != nil {
				return 0, nil, err
			}
			if len(existing) > 0 {
				return 0, nil, apperr.New(http.StatusConflict, "merchant_exists", "vous avez déjà un espace marchand")
			}
			owner, in.IsVerified = uid, false // only an administrator can verify
		}
		c, err := s.Create(r.Context(), owner, in.Name, in.DefaultWebhook, in.IsVerified)
		return http.StatusCreated, c, err
	}))
	mux.HandleFunc("POST /v1/merchants/{id}/rotate-key", httpx.Handle(func(_ http.ResponseWriter, r *http.Request) (int, any, error) {
		id := r.PathValue("id")
		if !s.IsAdmin(r) {
			m, err := s.Resolve(r)
			if err != nil || m.ID != id {
				return 0, nil, apperr.ErrForbidden
			}
		}
		c, err := s.RotateKey(r.Context(), id)
		return http.StatusOK, c, err
	}))
}
