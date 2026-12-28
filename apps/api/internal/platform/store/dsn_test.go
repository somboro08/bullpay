package store

import "testing"

func TestPostgresDSN(t *testing.T) {
	for in, want := range map[string]string{
		"postgresql://u:p@h:6543/db?pgbouncer=true": "postgresql://u:p@h:6543/db?default_query_exec_mode=exec",
		"postgresql://u:p@h:5432/db?":               "postgresql://u:p@h:5432/db",
		"host=h user=u":                             "host=h user=u",
	} {
		if got := PostgresDSN(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}
