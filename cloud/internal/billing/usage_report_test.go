package billing

import (
	"testing"
	"time"
)

// A report is dated inside the month it bills: the last hours of November, queued on
// 1 December, still go to November's invoice.
func TestUsageAtKeepsTheUsageMonth(t *testing.T) {
	nov := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	inside := time.Date(2026, 11, 7, 10, 30, 0, 0, time.UTC)
	cases := []struct {
		name         string
		queued, want time.Time
	}{
		{"queued in the month", inside, inside},
		{"queued on the 1st after", time.Date(2026, 12, 1, 3, 59, 0, 0, time.UTC), time.Date(2026, 11, 30, 23, 59, 59, 0, time.UTC)},
		{"queued before the month", time.Date(2026, 10, 31, 23, 0, 0, 0, time.UTC), nov},
		{"queued in another zone", inside.In(time.FixedZone("UTC+3", 3*3600)), inside},
	}
	for _, c := range cases {
		if got := UsageAt(nov, c.queued); !got.Equal(c.want) || got.Location() != time.UTC {
			t.Errorf("%s: %v, want %v (UTC)", c.name, got, c.want)
		}
	}
	// the month may come as any time in it (a DATE scanned at midnight, or not)
	if got := UsageAt(inside, time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)); got.Month() != time.November {
		t.Errorf("month given mid-month: %v", got)
	}
}
