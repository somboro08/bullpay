// Package payments is the transactional core: the state machine, the ledger and
// the only place where a payment can become APPROVED.
package payments

import (
	"net/http"
	"slices"
	"time"

	"github.com/bullpay/api/internal/platform/apperr"
)

// Status of a payment. Only the server changes it.
type Status string

// Payment states.
const (
	Pending    Status = "PENDING"    // waiting for the payer
	Processing Status = "PROCESSING" // sent to the provider, not final
	Unknown    Status = "UNKNOWN"    // provider answer lost; to reconcile
	Approved   Status = "APPROVED"
	Rejected   Status = "REJECTED"
	Cancelled  Status = "CANCELLED"
	Expired    Status = "EXPIRED"
	Failed     Status = "FAILED"
)

// transitions is the whole state machine. A status absent from it is final.
var transitions = map[Status][]Status{
	Pending:    {Processing, Rejected, Cancelled, Expired, Failed},
	Processing: {Approved, Failed, Unknown},
	Unknown:    {Approved, Failed},
}

// CanMove reports whether a transition is allowed.
func CanMove(from, to Status) bool { return slices.Contains(transitions[from], to) }

// Final reports whether the status can no longer change.
func (s Status) Final() bool { return len(transitions[s]) == 0 }

var topics = map[Status]string{
	Processing: "payment.processing", Unknown: "payment.unknown", Approved: "payment.succeeded",
	Rejected: "payment.rejected", Cancelled: "payment.cancelled", Expired: "payment.expired",
	Failed: "payment.failed",
}

// Module errors.
var (
	ErrResolved    = apperr.New(http.StatusConflict, "already_resolved", "demande déjà traitée")
	ErrExpired     = apperr.New(http.StatusConflict, "expired", "demande expirée")
	ErrDigits      = apperr.New(http.StatusBadRequest, "digits_mismatch", "les 2 chiffres ne correspondent pas")
	ErrIdempotency = apperr.New(http.StatusConflict, "idempotency_conflict", "clé d'idempotence réutilisée avec une autre demande")
	ErrTooMany     = apperr.New(http.StatusTooManyRequests, "too_many_pending", "trop de demandes en attente sur ce numéro")
	ErrRail        = apperr.New(http.StatusBadRequest, "rail_unavailable", "moyen de paiement indisponible")
)

// Payment is the stored record. It is also the merchant's view.
type Payment struct {
	ID            string     `json:"id"`
	Status        Status     `json:"status"`
	AmountMinor   int64      `json:"amount_minor"`
	FeeMinor      int64      `json:"fee_minor"`
	Currency      string     `json:"currency"`
	MerchantID    string     `json:"merchant_id"`
	MerchantName  string     `json:"merchant_name"`
	MerchantRef   string     `json:"merchant_ref"`
	Description   string     `json:"description"`
	Phone         string     `json:"customer_ref,omitempty"`
	RequireDigits bool       `json:"require_digits_match"`
	ConfirmDigits string     `json:"confirm_digits,omitempty"`
	DigitTries    int        `json:"digit_tries,omitempty"`
	Rail          string     `json:"settlement_rail"`
	ProviderRef   string     `json:"settlement_ref,omitempty"`
	AuthMethod    string     `json:"auth_method,omitempty"`
	Reason        string     `json:"reject_reason,omitempty"`
	WebhookURL    string     `json:"webhook_url,omitempty"`
	Source        string     `json:"source"`
	SourceID      string     `json:"source_id,omitempty"`
	PaymentURL    string     `json:"payment_url"`
	DeepLink      string     `json:"deep_link"`
	ExpiresAt     time.Time  `json:"expires_at"`
	CreatedAt     time.Time  `json:"created_at"`
	SentAt        *time.Time `json:"sent_at,omitempty"` // handed to the provider
	ResolvedAt    *time.Time `json:"resolved_at,omitempty"`
}

// PublicView carries no phone number, digits or internal reference.
type PublicView struct {
	ID            string     `json:"id"`
	Status        Status     `json:"status"`
	AmountMinor   int64      `json:"amount_minor"`
	Currency      string     `json:"currency"`
	MerchantName  string     `json:"merchant_name"`
	Description   string     `json:"description"`
	DeepLink      string     `json:"deep_link"`
	Rail          string     `json:"settlement_rail"`
	RequireDigits bool       `json:"require_digits_match"`
	ExpiresAt     time.Time  `json:"expires_at"`
	CreatedAt     time.Time  `json:"created_at"`
	ResolvedAt    *time.Time `json:"resolved_at,omitempty"`
}

// Public strips private fields.
func (p Payment) Public() PublicView {
	return PublicView{p.ID, p.Status, p.AmountMinor, p.Currency, p.MerchantName, p.Description,
		p.DeepLink, p.Rail, p.RequireDigits, p.ExpiresAt, p.CreatedAt, p.ResolvedAt}
}

// WebhookData tells the webhook module what to send and where.
func (p Payment) WebhookData() (merchantID, url string, data any) {
	url, p.WebhookURL, p.ConfirmDigits = p.WebhookURL, "", ""
	return p.MerchantID, url, p
}

// LedgerEntry is one immutable double-entry line.
type LedgerEntry struct {
	PaymentID   string    `json:"payment_request_id"`
	AccountID   string    `json:"account_id"`
	Direction   string    `json:"direction"`
	AmountMinor int64     `json:"amount_minor"`
	Currency    string    `json:"currency"`
	CreatedAt   time.Time `json:"created_at"`
}

// Stats summarizes the payments of a merchant.
type Stats struct {
	TotalCount          int    `json:"total_count"`
	PendingCount        int    `json:"pending_count"`
	ApprovedCount       int    `json:"approved_count"`
	RejectedCount       int    `json:"rejected_count"`
	ExpiredCount        int    `json:"expired_count"`
	ApprovedVolumeMinor int64  `json:"approved_volume_minor"`
	FeesVolumeMinor     int64  `json:"fees_volume_minor"`
	Currency            string `json:"currency"`
}
