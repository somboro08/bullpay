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
	// Bénin : depuis fin 2024 les numéros ont 10 chiffres et commencent par 01.
	// L'ancienne écriture à 8 chiffres désigne le même abonné.
	if strings.HasPrefix(p, "+229") && len(p) == 12 {
		p = "+22901" + p[4:]
	}
	return p, nil
}
