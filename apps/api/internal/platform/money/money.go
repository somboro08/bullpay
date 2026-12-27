// Package money validates amounts expressed in integer minor units.
package money

import (
	"slices"
	"strings"

	"github.com/bullpay/api/internal/platform/apperr"
)

// MaxMinor bounds any single amount and keeps fee arithmetic free of overflow.
const MaxMinor int64 = 1_000_000_000_000

// decimals is the ISO 4217 exponent of each currency BullPay knows about.
var decimals = map[string]int{"XOF": 0, "XAF": 0, "NGN": 2, "GHS": 2, "EUR": 2, "USD": 2}

// Rules restricts which currencies are accepted.
type Rules struct{ Allowed []string }

// Check normalizes the currency and validates the amount.
func (r Rules) Check(amountMinor int64, currency string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(currency))
	if _, known := decimals[c]; !known || (len(r.Allowed) > 0 && !slices.Contains(r.Allowed, c)) {
		return "", apperr.Invalid("devise non prise en charge : " + c)
	}
	if amountMinor <= 0 || amountMinor > MaxMinor {
		return "", apperr.Invalid("montant invalide")
	}
	return c, nil
}

// Decimals returns the exponent of a currency.
func Decimals(currency string) int { return decimals[currency] }

// Fee computes a fee in basis points, rounded down.
func Fee(amountMinor, bps int64) int64 {
	if amountMinor <= 0 || bps <= 0 {
		return 0
	}
	return amountMinor * bps / 10_000
}
