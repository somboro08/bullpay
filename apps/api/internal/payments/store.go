package payments

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	StatusPending  Status = "PENDING"
	StatusApproved Status = "APPROVED"
	StatusRejected Status = "REJECTED"
	StatusExpired  Status = "EXPIRED"
)

var (
	ErrNotFound         = errors.New("payment request not found")
	ErrAlreadyResolved  = errors.New("payment request already resolved")
	ErrExpired          = errors.New("payment request expired")
	ErrInvalidDigits    = errors.New("confirmation digits do not match")
	ErrInvalidInput     = errors.New("invalid payment input")
)

type Merchant struct {
	ID            string
	Name          string
	APIKey        string
	WebhookSecret string
}

type Device struct {
	CustomerRef string    `json:"customer_ref"`
	Platform    string    `json:"platform"`
	PushToken   string    `json:"-"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type PaymentRequest struct {
	ID                 string     `json:"id"`
	Status             Status     `json:"status"`
	AmountMinor        int64      `json:"amount_minor"`
	Currency           string     `json:"currency"`
	MerchantID         string     `json:"merchant_id"`
	MerchantName       string     `json:"merchant_name"`
	MerchantRef        string     `json:"merchant_ref"`
	Description        string     `json:"description"`
	CustomerRef        string     `json:"customer_ref,omitempty"`
	RequireDigitsMatch bool       `json:"-"`
	ConfirmDigits      string     `json:"confirm_digits,omitempty"`
	WebhookURL         string     `json:"-"`
	PaymentURL         string     `json:"payment_url"`
	DeepLink           string     `json:"deep_link"`
	PushDispatched     bool       `json:"push_dispatched"`
	ExpiresAt          time.Time  `json:"expires_at"`
	CreatedAt          time.Time  `json:"created_at"`
	ResolvedAt         *time.Time `json:"resolved_at,omitempty"`
}

// PublicView exposes only safe fields needed by the floating mobile modal and web fallback.
type PublicView struct {
	ID                 string    `json:"id"`
	Status             Status    `json:"status"`
	AmountMinor        int64     `json:"amount_minor"`
	Currency           string    `json:"currency"`
	MerchantName       string    `json:"merchant_name"`
	Description        string    `json:"description"`
	DeepLink           string    `json:"deep_link"`
	RequireDigitsMatch bool      `json:"require_digits_match"`
	ExpiresAt          time.Time `json:"expires_at"`
}

func (p PaymentRequest) ToPublicView() PublicView {
	return PublicView{
		ID:                 p.ID,
		Status:             p.Status,
		AmountMinor:        p.AmountMinor,
		Currency:           p.Currency,
		MerchantName:       p.MerchantName,
		Description:        p.Description,
		DeepLink:           p.DeepLink,
		RequireDigitsMatch: p.RequireDigitsMatch,
		ExpiresAt:          p.ExpiresAt,
	}
}

type CreateInput struct {
	AmountMinor        int64  `json:"amount_minor"`
	Currency           string `json:"currency"`
	MerchantRef        string `json:"merchant_ref"`
	Description        string `json:"description"`
	CustomerRef        string `json:"customer_ref"`
	WebhookURL         string `json:"webhook_url"`
	RequireDigitsMatch bool   `json:"require_digits_match"`
	ExpiresInSeconds   int    `json:"expires_in_seconds"`
	IdempotencyKey     string `json:"-"`
}

type Store struct {
	mu           sync.RWMutex
	requests     map[string]*PaymentRequest
	idempotency  map[string]string // merchantID + ":" + key -> paymentID
	devices      map[string]Device // customerRef -> latest device
	webBaseURL   string
	deepLinkBase string
	now          func() time.Time
}

func NewStore(webBaseURL, deepLinkScheme string) *Store {
	return &Store{
		requests:     make(map[string]*PaymentRequest),
		idempotency:  make(map[string]string),
		devices:      make(map[string]Device),
		webBaseURL:   strings.TrimRight(webBaseURL, "/"),
		deepLinkBase: deepLinkScheme + "://pay/",
		now:          func() time.Time { return time.Now().UTC() },
	}
}

// SetClock allows deterministic expiry testing.
func (s *Store) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = fn
}

func (s *Store) RegisterDevice(customerRef, platform, pushToken string) (Device, error) {
	customerRef = strings.TrimSpace(customerRef)
	platform = strings.ToLower(strings.TrimSpace(platform))
	pushToken = strings.TrimSpace(pushToken)
	if customerRef == "" || pushToken == "" || (platform != "android" && platform != "ios") {
		return Device{}, fmt.Errorf("%w: customer_ref, platform (android|ios) and push_token are required", ErrInvalidInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	dev := Device{
		CustomerRef: customerRef,
		Platform:    platform,
		PushToken:   pushToken,
		UpdatedAt:   s.now(),
	}
	s.devices[customerRef] = dev
	return dev, nil
}

func (s *Store) LookupDevice(customerRef string) (Device, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	dev, ok := s.devices[strings.TrimSpace(customerRef)]
	return dev, ok
}

// Create creates a new payment request or returns the existing one when Idempotency-Key matches.
func (s *Store) Create(merchant Merchant, in CreateInput) (PaymentRequest, bool, error) {
	if in.AmountMinor <= 0 {
		return PaymentRequest{}, false, fmt.Errorf("%w: amount_minor must be > 0", ErrInvalidInput)
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if len(currency) != 3 {
		return PaymentRequest{}, false, fmt.Errorf("%w: currency must be a 3-letter ISO code", ErrInvalidInput)
	}
	if strings.TrimSpace(in.MerchantRef) == "" || strings.TrimSpace(in.Description) == "" {
		return PaymentRequest{}, false, fmt.Errorf("%w: merchant_ref and description are required", ErrInvalidInput)
	}
	ttl := in.ExpiresInSeconds
	if ttl == 0 {
		ttl = 300
	}
	if ttl < 60 || ttl > 900 {
		return PaymentRequest{}, false, fmt.Errorf("%w: expires_in_seconds must be between 60 and 900", ErrInvalidInput)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if key := strings.TrimSpace(in.IdempotencyKey); key != "" {
		idemKey := merchant.ID + ":" + key
		if existingID, ok := s.idempotency[idemKey]; ok {
			existing := s.requests[existingID]
			return *existing, true, nil
		}
	}

	id := "pay_" + randomHex(8)
	now := s.now()
	var confirmDigits string
	if in.RequireDigitsMatch {
		confirmDigits = randomTwoDigits()
	}

	pr := &PaymentRequest{
		ID:                 id,
		Status:             StatusPending,
		AmountMinor:        in.AmountMinor,
		Currency:           currency,
		MerchantID:         merchant.ID,
		MerchantName:       merchant.Name,
		MerchantRef:        strings.TrimSpace(in.MerchantRef),
		Description:        strings.TrimSpace(in.Description),
		CustomerRef:        strings.TrimSpace(in.CustomerRef),
		RequireDigitsMatch: in.RequireDigitsMatch,
		ConfirmDigits:      confirmDigits,
		WebhookURL:         strings.TrimSpace(in.WebhookURL),
		PaymentURL:         s.webBaseURL + "/p/" + id,
		DeepLink:           s.deepLinkBase + id,
		ExpiresAt:          now.Add(time.Duration(ttl) * time.Second),
		CreatedAt:          now,
	}

	s.requests[id] = pr
	if key := strings.TrimSpace(in.IdempotencyKey); key != "" {
		s.idempotency[merchant.ID+":"+key] = id
	}
	return *pr, false, nil
}

func (s *Store) MarkPushDispatched(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pr, ok := s.requests[id]; ok {
		pr.PushDispatched = true
	}
}

func (s *Store) Get(id string) (PaymentRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.requests[id]
	if !ok {
		return PaymentRequest{}, ErrNotFound
	}
	s.expireIfNeeded(pr)
	return *pr, nil
}

func (s *Store) Approve(id, digits string) (PaymentRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.requests[id]
	if !ok {
		return PaymentRequest{}, ErrNotFound
	}
	s.expireIfNeeded(pr)
	if pr.Status == StatusExpired {
		return *pr, ErrExpired
	}
	if pr.Status != StatusPending {
		return *pr, ErrAlreadyResolved
	}
	if pr.RequireDigitsMatch && strings.TrimSpace(digits) != pr.ConfirmDigits {
		return PaymentRequest{}, ErrInvalidDigits
	}
	now := s.now()
	pr.Status = StatusApproved
	pr.ResolvedAt = &now
	return *pr, nil
}

func (s *Store) Reject(id string) (PaymentRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.requests[id]
	if !ok {
		return PaymentRequest{}, ErrNotFound
	}
	s.expireIfNeeded(pr)
	if pr.Status == StatusExpired {
		return *pr, ErrExpired
	}
	if pr.Status != StatusPending {
		return *pr, ErrAlreadyResolved
	}
	now := s.now()
	pr.Status = StatusRejected
	pr.ResolvedAt = &now
	return *pr, nil
}

func (s *Store) expireIfNeeded(pr *PaymentRequest) {
	if pr.Status == StatusPending && !s.now().Before(pr.ExpiresAt) {
		now := s.now()
		pr.Status = StatusExpired
		pr.ResolvedAt = &now
	}
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func randomTwoDigits() string {
	n, err := rand.Int(rand.Reader, big.NewInt(100))
	if err != nil {
		panic(err)
	}
	return fmt.Sprintf("%02d", n.Int64())
}
