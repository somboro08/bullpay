// Package providers isolates each payment provider behind one interface.
// Adding a provider means implementing Provider and registering it.
package providers

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// State is the outcome reported by a provider.
type State string

// Provider outcomes. Pending never counts as paid.
const (
	Pending   State = "pending"
	Succeeded State = "succeeded"
	Failed    State = "failed"
)

// Capabilities describes what an adapter really does.
type Capabilities struct {
	Rail          string   `json:"rail"`
	Name          string   `json:"name"`
	Currencies    []string `json:"currencies"`
	Collect       bool     `json:"collect"`
	Refund        bool     `json:"refund"`
	PhoneApproval bool     `json:"phone_approval"` // the provider asks the payer to confirm
	Available     bool     `json:"available"`
	Note          string   `json:"note"`
}

// CollectRequest asks to take money from a payer.
type CollectRequest struct {
	Reference   string // UUID chosen and persisted before the call
	PaymentID   string
	Phone       string
	AmountMinor int64
	Currency    string
}

// Result is a provider answer.
type Result struct {
	State  State
	Reason string
}

// Provider collects money and reports the status of a collection.
type Provider interface {
	Capabilities() Capabilities
	Collect(ctx context.Context, req CollectRequest) (Result, error)
	Status(ctx context.Context, req CollectRequest) (Result, error)
}

// Registry holds the adapters by rail.
type Registry struct{ byRail map[string]Provider }

// NewRegistry indexes the providers.
func NewRegistry(list ...Provider) *Registry {
	r := &Registry{byRail: map[string]Provider{}}
	for _, p := range list {
		r.byRail[p.Capabilities().Rail] = p
	}
	return r
}

// Get returns an available provider for a rail and currency.
func (r *Registry) Get(rail, currency string) (Provider, bool) {
	p, ok := r.byRail[strings.ToLower(strings.TrimSpace(rail))]
	if !ok {
		return nil, false
	}
	c := p.Capabilities()
	if !c.Available || (currency != "" && len(c.Currencies) > 0 && !slices.Contains(c.Currencies, currency)) {
		return nil, false
	}
	return p, true
}

// Default is the rail used when a client names none.
func (r *Registry) Default() string {
	for _, rail := range []string{"mtn_momo", "sandbox"} {
		if _, ok := r.Get(rail, ""); ok {
			return rail
		}
	}
	return ""
}

// List returns every adapter, available or not, sorted by rail.
func (r *Registry) List() []Capabilities {
	out := make([]Capabilities, 0, len(r.byRail))
	for _, p := range r.byRail {
		out = append(out, p.Capabilities())
	}
	slices.SortFunc(out, func(a, b Capabilities) int { return strings.Compare(a.Rail, b.Rail) })
	return out
}

// ErrNotReceived means the provider has no trace of the reference.
var ErrNotReceived = errors.New("providers: unknown reference")
