package settlement

import (
	"context"
	"fmt"
	"log"
	"time"
)

// Rail identifies the underlying payment settlement network.
type Rail string

const (
	RailWallet    Rail = "wallet"
	RailMTNMoMo   Rail = "mtn_momo"
	RailMoovMoney Rail = "moov_money"
	RailWave      Rail = "wave"
)

// Request represents a settlement instruction executed after user approval.
type Request struct {
	PaymentID   string
	MerchantID  string
	CustomerRef string
	AmountMinor int64
	Currency    string
	Rail        Rail
}

// Result contains the external settlement rail reference.
type Result struct {
	ProviderRef string
	Rail        Rail
	SettledAt   time.Time
}

// Provider abstracts Mobile Money / wallet / card settlement rails.
type Provider interface {
	Settle(ctx context.Context, req Request) (Result, error)
}

// DryRunProvider simulates instant settlement during development before real rail credentials are configured.
type DryRunProvider struct{}

func (DryRunProvider) Settle(_ context.Context, req Request) (Result, error) {
	rail := req.Rail
	if rail == "" {
		rail = RailWallet
	}
	ref := fmt.Sprintf("sim_%s_%s", rail, req.PaymentID)
	log.Printf("[SETTLEMENT:DRY-RUN] rail=%s payment=%s amount=%d %s ref=%s",
		rail, req.PaymentID, req.AmountMinor, req.Currency, ref)
	return Result{
		ProviderRef: ref,
		Rail:        rail,
		SettledAt:   time.Now().UTC(),
	}, nil
}
