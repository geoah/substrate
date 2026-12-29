package engine

import (
	"testing"
	"time"
)

// TestQuietAfter: a source may be silent for three times its longest pause,
// never under three days nor over thirty, and for thirty where too few days of
// items say what is usual for it.
func TestQuietAfter(t *testing.T) {
	t.Parallel()
	day := 24 * time.Hour
	for name, tc := range map[string]struct {
		pauses []int // days between the days that brought something
		want   time.Duration
	}{
		"nothing known":     {nil, 30 * day},
		"four days known":   {[]int{1, 1, 1}, 30 * day},
		"every day":         {[]int{1, 1, 1, 1, 1}, 3 * day},
		"working days":      {[]int{1, 1, 3, 1, 1}, 9 * day},
		"about every week":  {[]int{7, 6, 8, 7}, 24 * day},
		"about every month": {[]int{28, 31, 14, 14}, 30 * day},
	} {
		at := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
		var days []time.Time
		if tc.pauses != nil {
			days = append(days, at)
		}
		for _, pause := range tc.pauses {
			at = at.Add(time.Duration(pause) * day)
			days = append(days, at)
		}
		if got := quietAfter(days); got != tc.want {
			t.Errorf("%s: quietAfter = %s, want %s", name, got, tc.want)
		}
	}
}
