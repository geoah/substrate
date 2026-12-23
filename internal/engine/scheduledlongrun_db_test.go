package engine

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// askLater schedules one request of the planner that is due now, with more on
// its record.
func askLater(t *testing.T, ds *dataset, id string, more map[string]any) {
	t.Helper()
	props := map[string]any{
		"label": id, "state": schedStateScheduled, "enabled": true, "notifyPolicy": "onfailure",
		"runAt":          nowUTC().Add(-time.Minute).Format(time.RFC3339Nano),
		"createdByAgent": planner, "writes": []any{}, "heldTo": map[string]any{},
		"action": map[string]any{"followup": map[string]any{"agent": planner, "prompt": "Buy for " + id}},
	}
	maps.Copy(props, more)
	if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) error {
		tx.scheduleTool = true
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindCoreScheduledAction, ID: id, Properties: props})
		return err
	}); err != nil {
		t.Fatalf("schedule %s: %v", id, err)
	}
}

// startSchedules runs one pass and leaves the follow-ups it started under way.
func startSchedules(t *testing.T, ds *dataset, want int) {
	t.Helper()
	if n, err := ds.ProcessScheduledActions(context.Background()); err != nil || n != want {
		t.Fatalf("a pass took up %d actions (%v), want %d", n, err, want)
	}
}

// followupsEnd waits until no scheduled action is being run.
func followupsEnd(t *testing.T, ds *dataset) {
	t.Helper()
	waitFor(t, "the scheduled runs to end", func() bool {
		idle := true
		ds.runningScheduled.Range(func(any, any) bool {
			idle = false
			return false
		})
		return idle
	})
}

// held is n turns of the planner that wait for let, and the signal that each
// was asked for.
func held(t *testing.T, fake *fakeLLM, n int) (arrived []chan struct{}, let func()) {
	t.Helper()
	release := make(chan struct{})
	let = sync.OnceFunc(func() { close(release) })
	t.Cleanup(let)
	for range n {
		asked := make(chan struct{})
		arrived = append(arrived, asked)
		fake.script("cbuyer", fakeTurn{content: "Bought.", arrived: asked, release: release})
	}
	return arrived, let
}

// askedIn opens a chat with the planner, and is what stands on a schedule that
// was asked for in it.
func askedIn(t *testing.T, ds *dataset, fake *fakeLLM) (thread string, from map[string]any) {
	t.Helper()
	fake.script("cbuyer", fakeTurn{content: "I'll ask later."})
	chat, err := ds.CallAgent(context.Background(), planner, "Ask me about dinner later.")
	if err != nil {
		t.Fatalf("open the chat they come from: %v", err)
	}
	return chat.Thread, map[string]any{"originThread": vocabulary.RecordPath(typeThread, chat.Thread)}
}

// howItWent is what a schedule's record says of its runs.
func howItWent(t *testing.T, ds *dataset, id string) string {
	t.Helper()
	row := scheduleRow(t, ds, id)
	next, err := parseScheduleTime(row.Props["runAt"])
	if err != nil {
		t.Fatalf("read when %s runs: %v", id, err)
	}
	when := "past"
	if next.After(nowUTC()) {
		when = "ahead"
	}
	return fmt.Sprintf("%v, enabled %v, %d runs, %s, next %s", row.States["state"], row.Props["enabled"], intFrom(row.Props["runs"]), propString(row, "lastOutcome"), when)
}

// The context of a pass ends with it, and an agent may work for longer. The
// pass starts the run and returns, and no later one takes the run for lost.
func TestAPassDoesNotWaitForTheAgentItAsks(t *testing.T) {
	t.Parallel()
	ds, fake := openThreadTaskDataset(t)
	askLater(t, ds, "long", nil)
	arrived, let := held(t, fake, 1)
	startSchedules(t, ds, 1)
	waitArrived(t, arrived[0], "the follow-up")
	startSchedules(t, ds, 0)
	if got, want := howItWent(t, ds, "long"), "running, enabled true, 0 runs, , next past"; got != want {
		t.Errorf("under way: %s, want %s", got, want)
	}

	let()
	followupsEnd(t, ds)
	if got, want := howItWent(t, ds, "long"), "done, enabled false, 1 runs, done, next past"; got != want {
		t.Errorf("at its end: %s, want %s", got, want)
	}
	if status, props := threadStatusOf(t, ds, propRefID(scheduleRow(t, ds, "long").Props["lastThread"])); status != threadOK {
		t.Errorf("its run ended %q: %v", status, props["error"])
	}
}

// Four follow-ups of a repository are under way at once, the longest due
// first. A change to a record waits for none of them.
func TestFourFollowupsRunAtOnce(t *testing.T) {
	t.Parallel()
	ds, fake := openThreadTaskDataset(t)
	for i := range 6 {
		askLater(t, ds, fmt.Sprintf("ask-%d", i), map[string]any{"runAt": nowUTC().Add(time.Duration(i-10) * time.Minute).Format(time.RFC3339Nano)})
	}
	task, patch := followupTask(t, ds)
	storeSchedule(t, ds, "change", "writer", []any{followupTaskKind}, patch)
	arrived, let := held(t, fake, 6)

	startSchedules(t, ds, scheduleMaxFollowups+1)
	for i := range scheduleMaxFollowups {
		waitArrived(t, arrived[i], "one of the first four")
	}
	if got := followupTaskName(t, ds, task); got != "after" {
		t.Errorf("the change waited: its record reads %q", got)
	}
	startSchedules(t, ds, 0)
	for i := range 6 {
		want := schedStateRunning
		if i >= scheduleMaxFollowups {
			want = schedStateScheduled
		}
		if got := scheduleRow(t, ds, fmt.Sprintf("ask-%d", i)).States["state"]; got != want {
			t.Errorf("ask-%d is %q, want %q", i, got, want)
		}
	}

	let()
	followupsEnd(t, ds)
	fireSchedules(t, ds, 2)
	for i := range 6 {
		if got, want := howItWent(t, ds, fmt.Sprintf("ask-%d", i)), "done, enabled false, 1 runs, done, next past"; got != want {
			t.Errorf("ask-%d: %s, want %s", i, got, want)
		}
	}
}

// A follow-up holds one of the process's delivery slots. While it waits for
// one it is only due, so a pause still keeps it from running.
func TestAFollowupWaitsForADeliverySlot(t *testing.T) {
	t.Parallel()
	ds, fake := openThreadTaskDataset(t)
	askLater(t, ds, "waits", nil)
	arrived, let := held(t, fake, 1)
	var free []func()
	for range TriggerDeliverySlots {
		release, err := ds.svc.takeDeliverySlot(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		free = append(free, release)
	}
	startSchedules(t, ds, 1)
	select {
	case <-arrived[0]:
		t.Fatal("it ran with every slot taken")
	case <-time.After(300 * time.Millisecond):
	}
	due := "scheduled, enabled true, 0 runs, , next past"
	if got := howItWent(t, ds, "waits"); got != due {
		t.Errorf("while it waits: %s, want %s", got, due)
	}
	startSchedules(t, ds, 0)
	free[0]()
	waitArrived(t, arrived[0], "the follow-up")
	if taken := len(ds.svc.deliverySlots); taken != TriggerDeliverySlots {
		t.Errorf("%d slots are taken while it runs, want all %d", taken, TriggerDeliverySlots)
	}

	askLater(t, ds, "paused", nil)
	startSchedules(t, ds, 1)
	if _, err := ds.Patch(context.Background(), substrate.ActorPerson, vocabulary.KindCoreScheduledAction, "paused", substrate.PatchInput{Properties: map[string]any{"enabled": false}}); err != nil {
		t.Fatalf("pause one that waits: %v", err)
	}
	let()
	followupsEnd(t, ds)
	if got, want := howItWent(t, ds, "paused"), "scheduled, enabled false, 0 runs, , next past"; got != want {
		t.Errorf("paused while it waited: %s, want %s", got, want)
	}
	waitFor(t, "its slot to be free", func() bool { return len(ds.svc.deliverySlots) == TriggerDeliverySlots-1 })
	for _, release := range free[1:] {
		release()
	}
}

// A run the server stops in is made again once, at the first pass after the
// start. Stopped in that one too, it has failed: its chat is told, and a
// repeating schedule goes on with its next time.
func TestAFollowupTheServerStopsInRunsOnceMore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, restart := restartableDataset(t)
	importVocabulary(t, ds, "tasks")
	fake := provisionThreadTasks(t, ds)
	chat, from := askedIn(t, ds, fake)
	daily := map[string]any{
		"recurrence":  map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 20},
		"lastOutcome": "failed", "lastError": "the run of the day before",
	}
	maps.Copy(daily, from)
	askLater(t, ds, "once", from)
	askLater(t, ds, "daily", daily)
	names := []string{"once", "daily"}
	expect := func(when string, want map[string]string) {
		t.Helper()
		for _, id := range names {
			if got := howItWent(t, ds, id); got != want[id] {
				t.Errorf("%s, %s: %s, want %s", when, id, got, want[id])
			}
		}
	}
	// stopped runs one pass and stops the server while both agents work.
	stopped := func() {
		t.Helper()
		arrived, _ := held(t, fake, 2)
		startSchedules(t, ds, 2)
		waitArrived(t, arrived[0], "the first follow-up")
		waitArrived(t, arrived[1], "the second follow-up")
		ds = restart()
	}

	stopped()
	expect("after the first stop", map[string]string{
		"once":  "running, enabled true, 0 runs, , next past",
		"daily": "running, enabled true, 0 runs, failed, next past",
	})
	stopped()
	expect("after the second stop", map[string]string{
		"once":  "running, enabled true, 0 runs, rerun, next past",
		"daily": "running, enabled true, 0 runs, rerun, next past",
	})
	for _, id := range names {
		if row := scheduleRow(t, ds, id); row.Props["lastError"] != nil {
			t.Errorf("%s is made again and still says %v", id, row.Props["lastError"])
		}
	}
	if told := systemMessages(t, ds, chat); len(told) != 0 {
		t.Errorf("its chat was told %v of runs that were to be made again", told)
	}

	startSchedules(t, ds, 0)
	expect("at the next pass", map[string]string{
		"once":  "failed, enabled false, 1 runs, interrupted, next past",
		"daily": "scheduled, enabled true, 1 runs, interrupted, next ahead",
	})
	told := systemMessages(t, ds, chat)
	if len(told) != 2 {
		t.Fatalf("its chat was told %v, want one notice of each", told)
	}
	for _, notice := range told {
		if text := fmt.Sprint(notice["content"]); !strings.Contains(text, `"outcome":"interrupted"`) || !strings.Contains(text, `"ok":false`) {
			t.Errorf("its chat was told %s", text)
		}
	}

	// The next one runs as ever.
	due := map[string]any{"runAt": nowUTC().Add(-time.Second).Format(time.RFC3339Nano)}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindCoreScheduledAction, "daily", substrate.PatchInput{Properties: due}); err != nil {
		t.Fatalf("have the daily one run now: %v", err)
	}
	fake.script("cbuyer", fakeTurn{content: "Bought."})
	fireSchedules(t, ds, 1)
	if got, want := howItWent(t, ds, "daily"), "scheduled, enabled true, 2 runs, done, next ahead"; got != want {
		t.Errorf("after a run that ended: %s, want %s", got, want)
	}
	if row := scheduleRow(t, ds, "daily"); row.Props["lastError"] != nil {
		t.Errorf("after a run that ended it still says %v", row.Props["lastError"])
	}
}

// A run that was cut short and ends well the second time is one run that went
// well.
func TestAFollowupMadeAgainCountsOnce(t *testing.T) {
	t.Parallel()
	ds, restart := restartableDataset(t)
	importVocabulary(t, ds, "tasks")
	fake := provisionThreadTasks(t, ds)
	askLater(t, ds, "once", nil)
	arrived, _ := held(t, fake, 1)
	startSchedules(t, ds, 1)
	waitArrived(t, arrived[0], "the follow-up")
	ds = restart()

	fake.script("cbuyer", fakeTurn{content: "Bought."})
	fireSchedules(t, ds, 1)
	if got, want := howItWent(t, ds, "once"), "done, enabled false, 1 runs, done, next past"; got != want {
		t.Errorf("made again: %s, want %s", got, want)
	}
}

// What the owner changes while a run is under way holds once it ends.
func TestWhatIsChangedDuringARunHolds(t *testing.T) {
	t.Parallel()
	ds, fake := openThreadTaskDataset(t)
	repeats := map[string]any{"recurrence": map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 20}}
	// A rule counts in whole seconds.
	moved := nowUTC().Add(72 * time.Hour).Truncate(time.Second).Format(time.RFC3339Nano)
	cases := []struct {
		id     string
		change map[string]any
		want   string
		runAt  string
	}{
		{"paused", map[string]any{"enabled": false}, "scheduled, enabled false, 1 runs, done, next ahead", ""},
		{"moved", map[string]any{"runAt": moved}, "scheduled, enabled true, 1 runs, done, next ahead", moved},
		{"shortened", map[string]any{"recurrence": map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 1}}, "done, enabled false, 1 runs, done, next past", ""},
	}
	arrived, let := held(t, fake, len(cases))
	for _, tc := range cases {
		askLater(t, ds, tc.id, repeats)
	}
	startSchedules(t, ds, len(cases))
	for i := range cases {
		waitArrived(t, arrived[i], "a follow-up")
	}
	for _, tc := range cases {
		if _, err := ds.Patch(context.Background(), substrate.ActorPerson, vocabulary.KindCoreScheduledAction, tc.id, substrate.PatchInput{Properties: tc.change}); err != nil {
			t.Fatalf("change %s: %v", tc.id, err)
		}
	}
	let()
	followupsEnd(t, ds)
	for _, tc := range cases {
		if got := howItWent(t, ds, tc.id); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.id, got, tc.want)
		}
		if tc.runAt == "" {
			continue
		}
		got, _ := parseScheduleTime(scheduleRow(t, ds, tc.id).Props["runAt"])
		if want, _ := parseScheduleTime(tc.runAt); !got.Equal(want) {
			t.Errorf("%s runs next at %v, want %v", tc.id, got, want)
		}
	}
}

// A run that ended is recorded although the server is stopping, and once: when
// it is taken for lost after that nothing changes, and its chat is told
// nothing.
func TestARunThatEndedIsRecordedOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openThreadTaskDataset(t)
	chat, from := askedIn(t, ds, fake)
	daily := map[string]any{"recurrence": map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 20}}
	maps.Copy(daily, from)
	stopping, cancel := context.WithCancel(ctx)
	cancel()
	for _, tc := range []struct {
		id     string
		more   map[string]any
		change map[string]any
		want   string
	}{
		{"once", from, nil, "done, enabled false, 1 runs, done, next past"},
		{"daily", daily, nil, "scheduled, enabled true, 1 runs, done, next ahead"},
		{"stopped", daily, map[string]any{"state": schedStateCanceled, "enabled": false}, "canceled, enabled false, 1 runs, done, next past"},
	} {
		askLater(t, ds, tc.id, tc.more)
		claimed, err := ds.claimScheduledAction(ctx, tc.id, nowUTC())
		if err != nil || claimed == nil {
			t.Fatalf("claim %s: %v %v", tc.id, claimed, err)
		}
		if tc.change != nil {
			if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindCoreScheduledAction, tc.id, substrate.PatchInput{Properties: tc.change}); err != nil {
				t.Fatalf("change %s while it runs: %v", tc.id, err)
			}
		}
		ds.settleScheduledAction(stopping, claimed, nowUTC(), schedOutcome{nextState: schedStateDone, outcome: "done", countRun: true})
		if got := howItWent(t, ds, tc.id); got != tc.want {
			t.Errorf("%s at its end: %s, want %s", tc.id, got, tc.want)
		}
		ds.settleScheduledAction(ctx, claimed, nowUTC(), schedOutcome{nextState: schedStateFailed, outcome: schedOutcomeInterrupted, failed: true, countRun: true})
		if got := howItWent(t, ds, tc.id); got != tc.want {
			t.Errorf("%s settled again: %s, want %s", tc.id, got, tc.want)
		}
	}
	if told := systemMessages(t, ds, chat); len(told) != 0 {
		t.Errorf("their chat was told %v", told)
	}
}
