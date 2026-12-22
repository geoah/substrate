package engine

import (
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

// atHour is a minute of one day, whose 24th hour is the next day's first.
func atHour(hour, minute int) time.Time {
	return time.Date(2026, 12, 21, hour, minute, 0, 0, time.UTC)
}

func spentAt(entries map[time.Time]float64) hourlySpend {
	h := hourlySpend{}
	for at, usd := range entries {
		h[spendHour(at)] += usd
	}
	return h
}

// An hour's spend counts until the whole hour is a day old, so a cent counts
// for at least a day and never for more than an hour longer.
func TestHourlySpendCountsAnHourUntilItsEndIsADayOld(t *testing.T) {
	spent := spentAt(map[time.Time]float64{atHour(9, 5): 1, atHour(9, 55): 2, atHour(14, 0): 4})
	for _, tc := range []struct {
		now  time.Time
		want float64
	}{
		{atHour(14, 0), 7},
		{atHour(33, 55), 7},
		{atHour(33, 59), 7},
		{atHour(34, 0), 4},
		{atHour(38, 59), 4},
		{atHour(39, 0), 0},
	} {
		if got := spent.at(tc.now); math.Abs(got-tc.want) > spendEpsilon {
			t.Errorf("at %s: %v, want %v", tc.now.Format(time.DateTime), got, tc.want)
		}
	}
}

// A cap lets a run start again once enough of the oldest hours have left the
// window, and names no time where only another cap would.
func TestHourlySpendIsUnderACapOnceEnoughHoursLeft(t *testing.T) {
	spent := spentAt(map[time.Time]float64{atHour(9, 30): 1, atHour(11, 0): 2, atHour(12, 59): 4})
	now := atHour(13, 0)
	for _, tc := range []struct {
		name string
		cap  int
		want time.Time
	}{
		{"the first hour is enough", 601, atHour(34, 0)},
		{"what is left equals the cap, so the next hour has to go too", 600, atHour(36, 0)},
		{"everything has to go", 400, atHour(37, 0)},
		{"one cent", 1, atHour(37, 0)},
	} {
		at, ends := spent.under(tc.cap, now)
		if !ends || !at.Equal(tc.want) {
			t.Errorf("%s: %v (%v), want %v", tc.name, at, ends, tc.want)
		}
		if reachedCap(spent.at(at), tc.cap) {
			t.Errorf("%s: the cap still holds at %v", tc.name, at)
		}
		if !reachedCap(spent.at(at.Add(-time.Second)), tc.cap) {
			t.Errorf("%s: the cap held no longer a second before %v", tc.name, at)
		}
	}
	if at, ends := spent.under(0, now); ends {
		t.Errorf("a cap of 0 ends at %v, want never", at)
	}
}

// Of two holds the one that ends last is the one a person is told of.
func TestTheHoldThatEndsLastOutlastsTheOther(t *testing.T) {
	hold := func(retryAt string) spendHold {
		return spendHold{text: "held", limit: substrate.AllowanceLimit{LimitKind: substrate.LimitAgentCap, RetryAt: retryAt}}
	}
	none, forever := spendHold{}, hold("")
	early, late := hold("2026-12-22T09:00:00Z"), hold("2026-12-22T10:00:00Z")
	for _, tc := range []struct {
		name string
		a, b spendHold
		want bool
	}{
		{"a later end", late, early, true},
		{"an earlier end", early, late, false},
		{"the same end", early, early, false},
		{"no end", forever, late, true},
		{"against no end", late, forever, false},
		{"no end twice", forever, forever, false},
		{"against no hold", early, none, true},
		{"no hold", none, early, false},
		{"no hold twice", none, none, false},
	} {
		if got := tc.a.outlasts(tc.b); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// What a thread's row says of its hours: its `hourlyCost`, or its whole cost
// when it last finished where it has none.
func TestStoredHoursReadAThreadsCost(t *testing.T) {
	for _, tc := range []struct {
		name, stored, finished string
		usd                    float64
		want                   hourlySpend
	}{
		{
			"the stored hours", `[{"hour":"2026-12-21T09:00:00Z","costUSD":1.5},{"hour":"2026-12-21T11:00:00Z","costUSD":2}]`, "2026-12-21T11:10:00Z", 9,
			spentAt(map[time.Time]float64{atHour(9, 0): 1.5, atHour(11, 0): 2}),
		},
		{"every hour gone", `[]`, "2026-12-21T11:10:00Z", 9, hourlySpend{}},
		{"none stored", `null`, "2026-12-21T11:10:00.123Z", 9, spentAt(map[time.Time]float64{atHour(11, 0): 9})},
		{"none stored and no cost", `null`, "2026-12-21T11:10:00Z", 0, hourlySpend{}},
		{"none stored and still running", `null`, "", 9, hourlySpend{}},
	} {
		got, err := storedHours([]byte(tc.stored), tc.usd, tc.finished)
		if err != nil || !maps.Equal(got, tc.want) {
			t.Errorf("%s: %v (%v), want %v", tc.name, got, err, tc.want)
		}
	}
}

// The ledger adds only what the snapshot does not hold: a run that goes on
// or was lost, and a settle that came after the snapshot was read, which the
// thread's cost tells. It never adds what the thread cost before.
func TestSpendLedgerAddsWhatTheSnapshotDoesNotHold(t *testing.T) {
	now := atHour(12, 30)
	const agent = "a.example.com/a/agent"
	for _, tc := range []struct {
		name     string
		run      spendRun
		snapshot map[string]float64
		want     hourlySpend
	}{
		{
			"a run going on a new thread",
			spendRun{charge: 2},
			nil, spentAt(map[time.Time]float64{now: 2}),
		},
		{
			"a run going on a thread the snapshot holds",
			spendRun{charge: 2},
			map[string]float64{"t": 5},
			spentAt(map[time.Time]float64{now: 2}),
		},
		{
			"a committed run the snapshot holds",
			spendRun{charge: 2, state: spendCommitted, total: 7, at: now},
			map[string]float64{"t": 7},
			hourlySpend{},
		},
		{
			"a committed run on a thread that cost more since",
			spendRun{charge: 2, state: spendCommitted, total: 7, at: now},
			map[string]float64{"t": 7.5},
			hourlySpend{},
		},
		{
			"a committed run the snapshot was read before",
			spendRun{charge: 2, state: spendCommitted, total: 7, at: atHour(11, 59)},
			map[string]float64{"t": 5},
			spentAt(map[time.Time]float64{atHour(11, 0): 2}),
		},
		{
			"a committed run on a thread the snapshot lacks",
			spendRun{charge: 2, state: spendCommitted, total: 7, at: now},
			nil, spentAt(map[time.Time]float64{now: 2}),
		},
		{
			"a lost run",
			spendRun{charge: 2, state: spendLost, at: atHour(3, 0)},
			map[string]float64{"t": 9},
			spentAt(map[time.Time]float64{atHour(3, 0): 2}),
		},
	} {
		run := tc.run
		run.agent, run.thread = agent, "t"
		l := spendLedger{runs: []*spendRun{&run}}
		byAgent, all := l.unsettled(&spendSums{threads: tc.snapshot}, now)
		if !maps.Equal(all, tc.want) || !maps.Equal(byAgent[agent], tc.want) && len(tc.want) > 0 {
			t.Errorf("%s: added %v (agent %v), want %v", tc.name, all, byAgent[agent], tc.want)
		}
	}

	// Runs on one thread add up: a turn that settled after the snapshot, and
	// the title and the next turn that charge beside it.
	l := spendLedger{runs: []*spendRun{
		{agent: agent, thread: "t", charge: 1, state: spendCommitted, total: 6, at: now},
		{agent: agent, thread: "t", charge: 2},
		{agent: agent, thread: "t", charge: 4},
	}}
	if _, all := l.unsettled(&spendSums{threads: map[string]float64{"t": 5}}, now); math.Abs(all.at(now)-7) > spendEpsilon {
		t.Errorf("a settled turn and two runs going: added %v, want 7", all)
	}
}

// prune keeps a commit only while a snapshot in use may predate it, and a
// lost run until its hour leaves the window.
func TestSpendLedgerPrunesWhatNoSnapshotNeeds(t *testing.T) {
	now := atHour(12, 30)
	l := spendLedger{runs: []*spendRun{
		{thread: "old-commit", state: spendCommitted, at: now.Add(-2 * spendViewMaxAge)},
		{thread: "new-commit", state: spendCommitted, at: now.Add(-2*spendViewMaxAge + time.Second)},
		{thread: "gone-lost", charge: 1, state: spendLost, at: atHour(11, 59).AddDate(0, 0, -1)},
		{thread: "leaving-lost", charge: 1, state: spendLost, at: atHour(12, 0).AddDate(0, 0, -1)},
		{thread: "new-lost", charge: 1, state: spendLost, at: now},
		{thread: "free-lost", state: spendLost, at: now},
	}}
	l.now = func() time.Time { return now }
	going := l.open("a", "going")
	committed := l.open("a", "committed")
	l.charge(committed, 1)
	l.commit(committed, 1)
	lost := l.open("a", "lost")
	l.charge(lost, 1)
	l.finish(committed)
	l.finish(lost)
	var kept []string
	for _, r := range l.runs {
		kept = append(kept, r.thread)
	}
	if want := []string{"new-commit", "leaving-lost", "new-lost", "going", "committed", "lost"}; !slices.Equal(kept, want) {
		t.Fatalf("kept %v, want %v", kept, want)
	}
	if going.state != spendRunning || committed.state != spendCommitted || lost.state != spendLost {
		t.Fatalf("states: going %v, committed %v, lost %v", going.state, committed.state, lost.state)
	}
}

// A background function job has no spend run, and its shutdown paths finish
// it anyway: finish takes nil as charge and commit do.
func TestSpendFinishNilRunReturns(t *testing.T) {
	var s spendLedger
	s.finish(nil)
}

// A cap is a whole number of cents up to the largest integer an `int`
// property holds exactly; anything past it, or past what strconv can hold at
// all, is refused rather than wrapped into a smaller cap.
func TestParseSpendCentsRefusesPastTheBound(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int64
		ok   bool
	}{
		{"0", 0, true},
		{"1500", 1500, true},
		{"9007199254740991", 1<<53 - 1, true},
		{"9007199254740992", 0, false},
		{"9223372036854775807", 0, false},
		{"9223372036854775808", 0, false},
		{"99999999999999999999", 0, false},
		{"-1", 0, false},
		{"1.5", 0, false},
		{"", 0, false},
	} {
		got, ok := parseSpendCents(tc.in)
		if int64(got) != tc.want || ok != tc.ok {
			t.Errorf("parseSpendCents(%q) = %d, %v; want %d, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
