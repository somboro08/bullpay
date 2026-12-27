package billing

import (
	"testing"
	"time"
)

func TestMonthlyDatesClampWithoutDrift(t *testing.T) {
	start := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	for n, want := range []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"} {
		if got := due(start, "monthly", n).Format(time.DateOnly); got != want {
			t.Errorf("period %d: %s, want %s", n, got, want)
		}
	}
}
