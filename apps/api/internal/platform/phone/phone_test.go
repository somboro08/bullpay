package phone

import "testing"

func TestBeninFormsAreTheSameNumber(t *testing.T) {
	for _, in := range []string{"+229 97 00 00 01", "+229 01 97 00 00 01"} {
		if got, err := Normalize(in); err != nil || got != "+2290197000001" {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
}
