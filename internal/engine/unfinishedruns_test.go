package engine

import (
	"testing"
	"time"
)

// How many runs in a row raise the alert follows how often the job runs.
func TestARareJobsUnfinishedStreakIsShorter(t *testing.T) {
	t.Parallel()
	from := time.Date(2026, 3, 2, 9, 0, 5, 0, time.UTC) // a Monday, just after a fire at nine
	for recurrence, want := range map[string]int64{
		"FREQ=MINUTELY;INTERVAL=15":          3,
		"FREQ=DAILY;BYHOUR=9;BYMINUTE=0":     3,
		"FREQ=WEEKLY;BYDAY=MO,TH":            2,
		"FREQ=WEEKLY;BYDAY=MO":               1,
		"FREQ=WEEKLY;INTERVAL=2":             1,
		"FREQ=MONTHLY;BYMONTHDAY=1":          1,
		"FREQ=WEEKLY;UNTIL=20260301T000000Z": 3, // no fire left
		"FREQ=DAILY;UNTIL=20260304T000000Z":  1,
	} {
		got, err := unfinishedStreakOf(&trigger{Schedule: &scheduleSource{Recurrence: recurrence}}, from)
		if err != nil {
			t.Fatalf("%s: %v", recurrence, err)
		}
		if got != want {
			t.Errorf("%s raises its alert after %d runs, want %d", recurrence, got, want)
		}
	}
	if got, err := unfinishedStreakOf(&trigger{}, from); err != nil || got != unfinishedStreak {
		t.Errorf("a trigger with no schedule raises it after %d runs (%v), want %d", got, err, unfinishedStreak)
	}
}
