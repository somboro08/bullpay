package payments

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// LedgerEntry represents an immutable double-entry accounting line.
type LedgerEntry struct {
	ID               int64     `json:"id"`
	PaymentRequestID string    `json:"payment_request_id"`
	AccountID        string    `json:"account_id"`
	Direction        string    `json:"direction"` // DEBIT | CREDIT
	AmountMinor      int64     `json:"amount_minor"`
	Currency         string    `json:"currency"`
	CreatedAt        time.Time `json:"created_at"`
}

// MerchantSummary exposes safe merchant metadata (never the raw API key or webhook secret).
type MerchantSummary struct {
	ID             string    `json:"id"`
	Name           string    `json:"name"`
	APIKeyPrefix   string    `json:"api_key_prefix"`
	DefaultWebhook string    `json:"default_webhook,omitempty"`
	IsVerified     bool      `json:"is_verified"`
	CreatedAt      time.Time `json:"created_at"`
}

// CreateMerchantInput configures a new merchant account.
type CreateMerchantInput struct {
	Name           string `json:"name"`
	DefaultWebhook string `json:"default_webhook"`
	IsVerified     bool   `json:"is_verified"`
}

// CreatedMerchant returns credentials once upon creation or rotation.
type CreatedMerchant struct {
	MerchantSummary
	APIKey        string `json:"api_key"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
}

// ListFilter filters payment requests for dashboards and mobile activity feeds.
type ListFilter struct {
	MerchantID  string
	CustomerRef string
	Status      Status
	Query       string
	Limit       int
	Offset      int
}

// Stats summarizes payment request metrics and ledger volumes.
type Stats struct {
	TotalCount          int64  `json:"total_count"`
	PendingCount        int64  `json:"pending_count"`
	ApprovedCount       int64  `json:"approved_count"`
	RejectedCount       int64  `json:"rejected_count"`
	ExpiredCount        int64  `json:"expired_count"`
	ApprovedVolumeMinor int64  `json:"approved_volume_minor"`
	FeesVolumeMinor     int64  `json:"fees_volume_minor"`
	Currency            string `json:"currency"`
}

// SettlementResult carries external settlement metadata persisted atomically upon approval.
type SettlementResult struct {
	Rail        string
	ProviderRef string
	SettledAt   time.Time
}

// Repository abstracts payment, device, merchant, and double-entry ledger persistence.
// Implemented by both in-memory *Store (local dev/tests) and *PostgresStore (production).
type Repository interface {
	RegisterDevice(ctx context.Context, customerRef, platform, pushToken, publicKeyPEM string) (Device, error)
	LookupDevice(ctx context.Context, customerRef string) (Device, bool, error)

	AuthenticateMerchant(ctx context.Context, apiKey string) (Merchant, bool, error)
	MerchantByID(ctx context.Context, id string) (Merchant, bool, error)
	ListMerchants(ctx context.Context) ([]MerchantSummary, error)
	CreateMerchant(ctx context.Context, in CreateMerchantInput) (CreatedMerchant, error)
	RotateMerchantKey(ctx context.Context, merchantID string) (CreatedMerchant, error)

	Create(ctx context.Context, merchant Merchant, in CreateInput) (PaymentRequest, bool, error)
	MarkPushDispatched(ctx context.Context, id string) error
	Get(ctx context.Context, id string) (PaymentRequest, error)
	List(ctx context.Context, filter ListFilter) ([]PaymentRequest, int, error)
	GetStats(ctx context.Context, merchantID string) (Stats, error)

	Approve(ctx context.Context, id, digits, authMethod string, settlement SettlementResult) (PaymentRequest, []LedgerEntry, error)
	Reject(ctx context.Context, id, reason string) (PaymentRequest, error)
	ExpireDue(ctx context.Context, now time.Time, ids []string) ([]PaymentRequest, error)

	ListLedgerEntries(ctx context.Context, paymentID, accountID, merchantID string, limit int) ([]LedgerEntry, error)
}

// HashAPIKey produces a deterministic SHA-256 hex digest for API key storage/lookup.
func HashAPIKey(rawKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawKey)))
	return hex.EncodeToString(sum[:])
}

// KeyPrefix returns a safe masked prefix (e.g. "bp_live_1a2b…") for UI display.
func KeyPrefix(rawKey string) string {
	k := strings.TrimSpace(rawKey)
	if len(k) <= 12 {
		return k + "…"
	}
	return k[:12] + "…"
}

// ComputeFeeMinor computes platform fee in minor units from basis points (100 bps = 1%).
func ComputeFeeMinor(amountMinor int64, bps int64) int64 {
	if amountMinor <= 0 || bps <= 0 {
		return 0
	}
	return (amountMinor * bps) / 10000
}

// BuildLedgerEntries returns balanced double-entry rows for an approved payment.
// Sum of DEBIT amounts always equals sum of CREDIT amounts.
func BuildLedgerEntries(pr PaymentRequest, feeMinor int64, createdAt time.Time) []LedgerEntry {
	customerAccount := "user:guest"
	if strings.TrimSpace(pr.CustomerRef) != "" {
		customerAccount = "user:" + strings.TrimSpace(pr.CustomerRef)
	}
	merchantNet := pr.AmountMinor - feeMinor
	entries := []LedgerEntry{
		{
			PaymentRequestID: pr.ID,
			AccountID:        customerAccount,
			Direction:        "DEBIT",
			AmountMinor:      pr.AmountMinor,
			Currency:         pr.Currency,
			CreatedAt:        createdAt,
		},
		{
			PaymentRequestID: pr.ID,
			AccountID:        "merchant:" + pr.MerchantID,
			Direction:        "CREDIT",
			AmountMinor:      merchantNet,
			Currency:         pr.Currency,
			CreatedAt:        createdAt,
		},
	}
	if feeMinor > 0 {
		entries = append(entries, LedgerEntry{
			PaymentRequestID: pr.ID,
			AccountID:        "fees:platform",
			Direction:        "CREDIT",
			AmountMinor:      feeMinor,
			Currency:         pr.Currency,
			CreatedAt:        createdAt,
		})
	}
	return entries
}
