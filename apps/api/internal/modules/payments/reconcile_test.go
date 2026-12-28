package payments

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bullpay/api/internal/modules/providers"
	"github.com/bullpay/api/internal/platform/events"
	"github.com/bullpay/api/internal/platform/money"
	"github.com/bullpay/api/internal/platform/store"
)

type lost struct{}

func (lost) Capabilities() providers.Capabilities {
	return providers.Capabilities{Rail: "lost", Available: true, PhoneApproval: true, Collect: true}
}
func (lost) Collect(context.Context, providers.CollectRequest) (providers.Result, error) {
	return providers.Result{}, errors.New("connection reset")
}
func (lost) Status(context.Context, providers.CollectRequest) (providers.Result, error) {
	return providers.Result{}, providers.ErrNotReceived
}

func TestRequestNeverReceivedEventuallyFails(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := &Service{DB: store.NewMemory(), Bus: &events.Bus{}, Providers: providers.NewRegistry(lost{}),
		Money: money.Rules{Allowed: []string{"XOF"}}, Now: func() time.Time { return now }}
	ctx := context.Background()
	p, _, err := s.Create(ctx, Merchant{ID: "m"}, NewRequest{AmountMinor: 100, Currency: "XOF",
		MerchantRef: "r", Description: "d", Phone: "+2290100000001", Rail: "lost"})
	if err != nil {
		t.Fatal(err)
	}
	if p, err = s.Start(ctx, p.ID); err != nil || p.Status != Unknown {
		t.Fatalf("%v %v", p.Status, err)
	}
	if p, _ = s.Reconcile(ctx, p.ID); p.Status != Unknown {
		t.Fatalf("failed too early: %v", p.Status)
	}
	now = now.Add(11 * time.Minute)
	if p, err = s.Reconcile(ctx, p.ID); err != nil || p.Status != Failed {
		t.Fatalf("%v %v", p.Status, err)
	}
}
