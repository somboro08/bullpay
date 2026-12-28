// Package phone gives every module the same spelling of a phone number.
package phone

import (
	"regexp"
	"strings"

	"github.com/bullpay/api/internal/platform/apperr"
)

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)

// Normalize removes separators and validates an E.164 number.
func Normalize(raw string) (string, error) {
	p := strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "").Replace(strings.TrimSpace(raw))
	if !e164.MatchString(p) {
		return "", apperr.Invalid("numéro invalide, format attendu : +2290102030405")
	}
	return p, nil
}
