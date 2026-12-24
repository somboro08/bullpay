package payments

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"sort"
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
	ErrNotFound        = errors.New("payment request not found")
	ErrAlreadyResolved = errors.New("payment request already resolved")
	ErrExpired         = errors.New("payment request expired")
	ErrInvalidDigits   = errors.New("confirmation digits do not match")
	ErrInvalidInput    = errors.New("invalid payment input")
	ErrMerchantMissing = errors.New("merchant not found")
)

type Merchant struct {
	ID             string
	Name           string
	APIKey         string
	APIKeyHash     string
	APIKeyPrefix   string
	WebhookSecret  string
	DefaultWebhook string
	IsVerified     bool
	CreatedAt      time.Time
}

type Device struct {
	CustomerRef  string    `json:"customer_ref"`
	Platform     string    `json:"platform"`
	PushToken    string    `json:"-"`
	PublicKeyPEM string    `json:"-"`
	HasPublicKey bool      `json:"has_public_key"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type PaymentRequest struct {
	ID                 string     `json:"id"`
	Status             Status     `json:"status"`
	AmountMinor        int64      `json:"amount_minor"`
	FeeMinor           int64      `json:"fee_minor,omitempty"`
	Currency           string     `json:"currency"`
	MerchantID         string     `json:"merchant_id"`
	MerchantName       string     `json:"merchant_name"`
	MerchantRef        string     `json:"merchant_ref"`
	Description        string     `json:"description"`
	CustomerRef        string     `json:"customer_ref,omitempty"`
	RequireDigitsMatch bool       `json:"-"`
	ConfirmDigits      string     `json:"confirm_digits,omitempty"`
	AuthMethod         string     `json:"auth_method,omitempty"`
	RejectReason       string     `json:"reject_reason,omitempty"`
	SettlementRail     string     `json:"settlement_rail,omitempty"`
	SettlementRef      string     `json:"settlement_ref,omitempty"`
	SettledAt          *time.Time `json:"settled_at,omitempty"`
	WebhookURL         string     `json:"-"`
	PaymentURL         string     `json:"payment_url"`
	DeepLink           string     `json:"deep_link"`
	PushDispatched     bool       `json:"push_dispatched"`
	ExpiresAt          time.Time  `json:"expires_at"`
	CreatedAt          time.Time  `json:"created_at"`
	ResolvedAt         *time.Time `json:"resolved_at,omitempty"`
}

// PublicView exposes only safe fields needed by the floating mobile modal, activity feed, and web fallback.
type PublicView struct {
	ID                 string     `json:"id"`
	Status             Status     `json:"status"`
	AmountMinor        int64      `json:"amount_minor"`
	Currency           string     `json:"currency"`
	MerchantName       string     `json:"merchant_name"`
	Description        string     `json:"description"`
	DeepLink           string     `json:"deep_link"`
	RequireDigitsMatch bool       `json:"require_digits_match"`
	ExpiresAt          time.Time  `json:"expires_at"`
	CreatedAt          time.Time  `json:"created_at,omitempty"`
	ResolvedAt         *time.Time `json:"resolved_at,omitempty"`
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
		CreatedAt:          p.CreatedAt,
		ResolvedAt:         p.ResolvedAt,
	}
}

type CreateInput struct {
	AmountMinor        int64  `json:"amount_minor"`
	Currency           string `json:"currency"`
	MerchantRef        string `json:"merchant_ref"`
	Description        string `json:"description"`
	CustomerRef        string `json:"customer_ref"`
	SettlementRail     string `json:"settlement_rail"`
	WebhookURL         string `json:"webhook_url"`
	RequireDigitsMatch bool   `json:"require_digits_match"`
	ExpiresInSeconds   int    `json:"expires_in_seconds"`
	IdempotencyKey     string `json:"-"`
}

type Store struct {
	mu             sync.RWMutex
	requests       map[string]*PaymentRequest
	idempotency    map[string]string // merchantID + ":" + key -> paymentID
	devices        map[string]Device // customerRef -> latest device
	merchants      map[string]Merchant
	ledger         []LedgerEntry
	nextLedgerID   int64
	webBaseURL     string
	deepLinkBase   string
	platformFeeBPS int64
	now            func() time.Time
}

var _ Repository = (*Store)(nil)

func NewStore(webBaseURL, deepLinkScheme string) *Store {
	return &Store{
		requests:     make(map[string]*PaymentRequest),
		idempotency:  make(map[string]string),
		devices:      make(map[string]Device),
		merchants:    make(map[string]Merchant),
		nextLedgerID: 1,
		webBaseURL:   strings.TrimRight(webBaseURL, "/"),
		deepLinkBase: deepLinkScheme + "://pay/",
		now:          func() time.Time { return time.Now().UTC() },
	}
}

// SetPlatformFeeBPS configures the platform fee rate in basis points (100 bps = 1%).
func (s *Store) SetPlatformFeeBPS(bps int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if bps >= 0 && bps <= 1000 {
		s.platformFeeBPS = bps
	}
}

// SetClock allows deterministic expiry testing.
func (s *Store) SetClock(fn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = fn
}

// SeedMerchant registers a merchant (used for dev bootstrap and tests).
func (s *Store) SeedMerchant(m Merchant) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.APIKeyHash == "" && m.APIKey != "" {
		m.APIKeyHash = HashAPIKey(m.APIKey)
	}
	if m.APIKeyPrefix == "" && m.APIKey != "" {
		m.APIKeyPrefix = KeyPrefix(m.APIKey)
	}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = s.now()
	}
	s.merchants[m.ID] = m
}

func (s *Store) RegisterDevice(_ context.Context, customerRef, platform, pushToken, publicKeyPEM string) (Device, error) {
	customerRef = strings.TrimSpace(customerRef)
	platform = strings.ToLower(strings.TrimSpace(platform))
	pushToken = strings.TrimSpace(pushToken)
	publicKeyPEM = strings.TrimSpace(publicKeyPEM)
	if customerRef == "" || pushToken == "" || (platform != "android" && platform != "ios") {
		return Device{}, fmt.Errorf("%w: customer_ref, platform (android|ios) and push_token are required", ErrInvalidInput)
	}
	if publicKeyPEM != "" {
		if err := ValidatePublicKeyPEM(publicKeyPEM); err != nil {
			return Device{}, fmt.Errorf("%w: invalid public_key_pem: %v", ErrInvalidInput, err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if existing, ok := s.devices[customerRef]; ok && publicKeyPEM == "" {
		publicKeyPEM = existing.PublicKeyPEM
	}
	dev := Device{
		CustomerRef:  customerRef,
		Platform:     platform,
		PushToken:    pushToken,
		PublicKeyPEM: publicKeyPEM,
		HasPublicKey: publicKeyPEM != "",
		UpdatedAt:    s.now(),
	}
	s.devices[customerRef] = dev
	return dev, nil
}

func (s *Store) LookupDevice(_ context.Context, customerRef string) (Device, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	dev, ok := s.devices[strings.TrimSpace(customerRef)]
	return dev, ok, nil
}

func (s *Store) AuthenticateMerchant(_ context.Context, apiKey string) (Merchant, bool, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return Merchant{}, false, nil
	}
	hash := HashAPIKey(key)

	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, m := range s.merchants {
		if m.APIKeyHash != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(m.APIKeyHash)) == 1 {
			return m, true, nil
		}
	}
	return Merchant{}, false, nil
}

func (s *Store) MerchantByID(_ context.Context, id string) (Merchant, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.merchants[id]
	return m, ok, nil
}

func (s *Store) ListMerchants(_ context.Context) ([]MerchantSummary, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]MerchantSummary, 0, len(s.merchants))
	for _, m := range s.merchants {
		out = append(out, MerchantSummary{
			ID:             m.ID,
			Name:           m.Name,
			APIKeyPrefix:   m.APIKeyPrefix,
			DefaultWebhook: m.DefaultWebhook,
			IsVerified:     m.IsVerified,
			CreatedAt:      m.CreatedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (s *Store) CreateMerchant(_ context.Context, in CreateMerchantInput) (CreatedMerchant, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return CreatedMerchant{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}
	rawKey := "bp_live_" + randomHex(16)
	secret := "whsec_" + randomHex(16)
	now := s.now()
	m := Merchant{
		ID:             "mrc_" + randomHex(6),
		Name:           name,
		APIKey:         rawKey,
		APIKeyHash:     HashAPIKey(rawKey),
		APIKeyPrefix:   KeyPrefix(rawKey),
		WebhookSecret:  secret,
		DefaultWebhook: strings.TrimSpace(in.DefaultWebhook),
		IsVerified:     in.IsVerified,
		CreatedAt:      now,
	}

	s.mu.Lock()
	s.merchants[m.ID] = m
	s.mu.Unlock()

	return CreatedMerchant{
		MerchantSummary: MerchantSummary{
			ID:             m.ID,
			Name:           m.Name,
			APIKeyPrefix:   m.APIKeyPrefix,
			DefaultWebhook: m.DefaultWebhook,
			IsVerified:     m.IsVerified,
			CreatedAt:      m.CreatedAt,
		},
		APIKey:        rawKey,
		WebhookSecret: secret,
	}, nil
}

func (s *Store) RotateMerchantKey(_ context.Context, merchantID string) (CreatedMerchant, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.merchants[merchantID]
	if !ok {
		return CreatedMerchant{}, ErrMerchantMissing
	}
	rawKey := "bp_live_" + randomHex(16)
	m.APIKey = rawKey
	m.APIKeyHash = HashAPIKey(rawKey)
	m.APIKeyPrefix = KeyPrefix(rawKey)
	s.merchants[merchantID] = m

	return CreatedMerchant{
		MerchantSummary: MerchantSummary{
			ID:             m.ID,
			Name:           m.Name,
			APIKeyPrefix:   m.APIKeyPrefix,
			DefaultWebhook: m.DefaultWebhook,
			IsVerified:     m.IsVerified,
			CreatedAt:      m.CreatedAt,
		},
		APIKey: rawKey,
	}, nil
}

// Create creates a new payment request or returns the existing one when Idempotency-Key matches.
func (s *Store) Create(_ context.Context, merchant Merchant, in CreateInput) (PaymentRequest, bool, error) {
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

	webhookURL := strings.TrimSpace(in.WebhookURL)
	if webhookURL == "" {
		webhookURL = strings.TrimSpace(merchant.DefaultWebhook)
	}

	rail, ok := normalizeSettlementRail(in.SettlementRail)
	if !ok {
		return PaymentRequest{}, false, fmt.Errorf("%w: invalid settlement_rail (allowed: wallet, mtn_momo, moov_money, wave)", ErrInvalidInput)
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
		SettlementRail:     rail,
		WebhookURL:         webhookURL,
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

func (s *Store) MarkPushDispatched(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pr, ok := s.requests[id]; ok {
		pr.PushDispatched = true
	}
	return nil
}

func (s *Store) Get(_ context.Context, id string) (PaymentRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.requests[id]
	if !ok {
		return PaymentRequest{}, ErrNotFound
	}
	s.expireIfNeeded(pr)
	return *pr, nil
}

func (s *Store) List(_ context.Context, filter ListFilter) ([]PaymentRequest, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	q := strings.ToLower(strings.TrimSpace(filter.Query))
	matched := make([]PaymentRequest, 0, len(s.requests))
	for _, pr := range s.requests {
		s.expireIfNeeded(pr)
		if filter.MerchantID != "" && pr.MerchantID != filter.MerchantID {
			continue
		}
		if filter.CustomerRef != "" && pr.CustomerRef != strings.TrimSpace(filter.CustomerRef) {
			continue
		}
		if filter.Status != "" && pr.Status != filter.Status {
			continue
		}
		if q != "" {
			hay := strings.ToLower(pr.ID + " " + pr.MerchantRef + " " + pr.MerchantName + " " + pr.Description + " " + pr.CustomerRef)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		matched = append(matched, *pr)
	}

	sort.Slice(matched, func(i, j int) bool {
		return matched[i].CreatedAt.After(matched[j].CreatedAt)
	})

	total := len(matched)
	offset := filter.Offset
	if offset < 0 {
		offset = 0
	}
	if offset >= total {
		return []PaymentRequest{}, total, nil
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return matched[offset:end], total, nil
}

func (s *Store) GetStats(_ context.Context, merchantID string) (Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := Stats{Currency: "XOF"}
	for _, pr := range s.requests {
		s.expireIfNeeded(pr)
		if merchantID != "" && pr.MerchantID != merchantID {
			continue
		}
		stats.TotalCount++
		switch pr.Status {
		case StatusPending:
			stats.PendingCount++
		case StatusApproved:
			stats.ApprovedCount++
			stats.ApprovedVolumeMinor += pr.AmountMinor
			stats.FeesVolumeMinor += pr.FeeMinor
			stats.Currency = pr.Currency
		case StatusRejected:
			stats.RejectedCount++
		case StatusExpired:
			stats.ExpiredCount++
		}
	}
	return stats, nil
}

func (s *Store) Approve(_ context.Context, id, digits, authMethod string, settlement SettlementResult) (PaymentRequest, []LedgerEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pr, ok := s.requests[id]
	if !ok {
		return PaymentRequest{}, nil, ErrNotFound
	}
	s.expireIfNeeded(pr)
	if pr.Status == StatusExpired {
		return *pr, nil, ErrExpired
	}
	if pr.Status != StatusPending {
		return *pr, nil, ErrAlreadyResolved
	}
	if pr.RequireDigitsMatch && strings.TrimSpace(digits) != pr.ConfirmDigits {
		return PaymentRequest{}, nil, ErrInvalidDigits
	}
	now := s.now()
	feeMinor := ComputeFeeMinor(pr.AmountMinor, s.platformFeeBPS)
	pr.Status = StatusApproved
	pr.FeeMinor = feeMinor
	pr.AuthMethod = normalizeAuthMethod(authMethod)
	if settlement.Rail != "" {
		pr.SettlementRail = settlement.Rail
	}
	if settlement.ProviderRef != "" {
		pr.SettlementRef = settlement.ProviderRef
	}
	if !settlement.SettledAt.IsZero() {
		settled := settlement.SettledAt
		pr.SettledAt = &settled
	}
	pr.ResolvedAt = &now

	entries := BuildLedgerEntries(*pr, feeMinor, now)
	for i := range entries {
		entries[i].ID = s.nextLedgerID
		s.nextLedgerID++
		s.ledger = append(s.ledger, entries[i])
	}
	return *pr, entries, nil
}

func (s *Store) Reject(_ context.Context, id, reason string) (PaymentRequest, error) {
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
	pr.RejectReason = strings.TrimSpace(reason)
	pr.ResolvedAt = &now
	return *pr, nil
}

// ExpireDue transitions pending payments past expires_at (optionally restricted to ids).
func (s *Store) ExpireDue(_ context.Context, now time.Time, ids []string) ([]PaymentRequest, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var expired []PaymentRequest

	check := func(pr *PaymentRequest) {
		if pr != nil && pr.Status == StatusPending && !now.Before(pr.ExpiresAt) {
			t := now
			pr.Status = StatusExpired
			pr.ResolvedAt = &t
			expired = append(expired, *pr)
		}
	}

	if len(ids) > 0 {
		for _, id := range ids {
			check(s.requests[id])
		}
		return expired, nil
	}
	for _, pr := range s.requests {
		check(pr)
	}
	return expired, nil
}

func (s *Store) ListLedgerEntries(_ context.Context, paymentID, accountID, merchantID string, limit int) ([]LedgerEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	out := make([]LedgerEntry, 0, limit)
	for i := len(s.ledger) - 1; i >= 0 && len(out) < limit; i-- {
		e := s.ledger[i]
		if paymentID != "" && e.PaymentRequestID != paymentID {
			continue
		}
		if accountID != "" && e.AccountID != accountID {
			continue
		}
		if merchantID != "" {
			if pr, ok := s.requests[e.PaymentRequestID]; !ok || pr.MerchantID != merchantID {
				continue
			}
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Store) expireIfNeeded(pr *PaymentRequest) {
	if pr.Status == StatusPending && !s.now().Before(pr.ExpiresAt) {
		now := s.now()
		pr.Status = StatusExpired
		pr.ResolvedAt = &now
	}
}

func normalizeAuthMethod(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case "biometric":
		return "biometric"
	case "pin":
		return "pin"
	default:
		return "pin"
	}
}

func normalizeSettlementRail(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "wallet":
		return "wallet", true
	case "mtn_momo", "moov_money", "wave":
		return strings.ToLower(strings.TrimSpace(raw)), true
	default:
		return "", false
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
