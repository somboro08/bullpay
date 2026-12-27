package providers

import (
	"context"
	"strings"
)

// Sandbox simulates a provider. It moves no money and is disabled in production.
// A phone ending in 0000 fails; one ending in 9999 stays pending until the next
// status check.
type Sandbox struct{ Enabled bool }

// Capabilities implements Provider.
func (s Sandbox) Capabilities() Capabilities {
	return Capabilities{Rail: "sandbox", Name: "Simulateur BullPay", Collect: true, Available: s.Enabled,
		Note: "Aucun argent réel. Désactivé en production."}
}

// Collect implements Provider.
func (s Sandbox) Collect(_ context.Context, req CollectRequest) (Result, error) {
	switch {
	case strings.HasSuffix(req.Phone, "0000"):
		return Result{State: Failed, Reason: "simulated_failure"}, nil
	case strings.HasSuffix(req.Phone, "9999"):
		return Result{State: Pending}, nil
	}
	return Result{State: Succeeded}, nil
}

// Status implements Provider.
func (s Sandbox) Status(_ context.Context, req CollectRequest) (Result, error) {
	if strings.HasSuffix(req.Phone, "0000") {
		return Result{State: Failed, Reason: "simulated_failure"}, nil
	}
	return Result{State: Succeeded}, nil
}

// Unavailable documents a candidate provider that is not integrated.
type Unavailable struct{ Rail, Name, Note string }

// Capabilities implements Provider.
func (u Unavailable) Capabilities() Capabilities {
	return Capabilities{Rail: u.Rail, Name: u.Name, Note: u.Note}
}

// Collect is never reachable: the registry refuses unavailable rails.
func (u Unavailable) Collect(context.Context, CollectRequest) (Result, error) {
	return Result{State: Failed, Reason: "unavailable"}, nil
}

// Status implements Provider.
func (u Unavailable) Status(context.Context, CollectRequest) (Result, error) {
	return Result{State: Pending}, nil
}
