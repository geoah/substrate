package engine

// A commit asks the host for a dispatcher pass when it appended a change a
// record trigger may deliver (triggerwork.go), so the delivery does not wait
// for the host's tick.

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// passAsks counts the passes commits asked for.
type passAsks struct {
	mu    sync.Mutex
	repos []string
}

func (a *passAsks) ask(repository string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.repos = append(a.repos, repository)
}

func (a *passAsks) take() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := len(a.repos)
	a.repos = nil
	return n
}

const (
	askWidget = "widgets.test.dev/widgets/widget"
	askMirror = "widgets.test.dev/widgets/mirror"
)

func putAskTrigger(t *testing.T, ds *dataset, id string, enabled bool, record map[string]any) {
	t.Helper()
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: typeTrigger, ID: id, Properties: map[string]any{
		"enabled": enabled, "source": map[string]any{"record": record}, "callable": vocabulary.RecordPath(kindFunction, askMirror),
	}}); err != nil {
		t.Fatalf("put trigger %s: %v", id, err)
	}
}

func TestACommitAsksForAPassWhereATriggerMayDeliverIt(t *testing.T) {
	t.Parallel()
	asks := &passAsks{}
	ds := openCursorDataset(t, WithTriggerWork(asks.ask))
	ctx := t.Context()
	pass := func() {
		t.Helper()
		if _, err := ds.DispatchRecordTriggers(ctx); err != nil {
			t.Fatal(err)
		}
		asks.take()
	}
	put := func(actor substrate.Actor, kind, id string, props map[string]any) string {
		t.Helper()
		rec, err := ds.Put(ctx, actor, substrate.PutInput{Kind: kind, ID: id, Properties: props})
		if err != nil {
			t.Fatalf("put %s: %v", kind, err)
		}
		return rec.ID
	}
	want := func(what string, n int) {
		t.Helper()
		if got := asks.take(); got != n {
			t.Errorf("%s asked for %d passes, want %d", what, got, n)
		}
	}
	// Every trigger of the closure off, so each case below has its own.
	disableTriggers(t, ds)
	pass()

	put(substrate.ActorPerson, askWidget, "", map[string]any{"name": "nobody"})
	want("a write no trigger matches", 0)

	putAskTrigger(t, ds, "ask-off", false, map[string]any{"kinds": []any{askWidget}})
	pass()
	put(substrate.ActorPerson, askWidget, "", map[string]any{"name": "off"})
	want("a write a disabled trigger matches", 0)

	// A trigger written and not yet loaded by a pass: its own write asks.
	putAskTrigger(t, ds, "ask-create", true, map[string]any{"kinds": []any{askWidget}, "ops": []any{"create"}})
	want("a new trigger", 1)
	pass()
	id := put(substrate.ActorPerson, askWidget, "", map[string]any{"name": "one"})
	want("a create", 1)
	put(substrate.ActorPerson, askWidget, id, map[string]any{"name": "two"})
	want("an update the trigger's ops leave out", 0)
	if _, err := ds.Delete(ctx, substrate.ActorPerson, askWidget, id, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	want("a delete the trigger's ops leave out", 0)
	put(substrate.Actor(ds.mustFunctionActor(t, askMirror)), askWidget, "", map[string]any{"name": "own"})
	want("the callable's own write", 0)
	put(substrate.ActorSystem, askWidget, "", map[string]any{"name": "engine"})
	want("a write of the engine that no change caused", 0)

	// A package glob, and a pass's own delivery: the run it writes is no work.
	putAskTrigger(t, ds, "ask-create", false, map[string]any{"kinds": []any{askWidget}})
	putAskTrigger(t, ds, "ask-glob", true, map[string]any{"kinds": []any{"widgets.test.dev/widgets/*"}})
	pass()
	put(substrate.ActorPerson, askWidget, "", map[string]any{"name": "glob"})
	want("a write a glob matches", 1)
	if n, err := ds.DispatchRecordTriggers(ctx); err != nil || n != 1 {
		t.Fatalf("the asked pass ran %d deliveries: %v", n, err)
	}
	want("the delivery itself", 0)
}

// The pass a commit asks for runs the record triggers and leaves to the tick
// what the tick paces: a schedule in arrears fires ten occurrences a tick and
// not ten for each write.
func TestAnAskedPassFiresNoSchedule(t *testing.T) {
	t.Parallel()
	ds := openCursorDataset(t)
	ctx := t.Context()
	disableTriggers(t, ds)
	began := time.Now().UTC().Add(-3 * time.Hour)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeTrigger, ID: "ask-hourly", Properties: map[string]any{
		"source":   map[string]any{"schedule": map[string]any{"recurrence": "FREQ=HOURLY", "timezone": "UTC", "startsAt": began.Format(time.RFC3339)}},
		"callable": vocabulary.RecordPath(kindFunction, askMirror),
	}}); err != nil {
		t.Fatal(err)
	}
	rewindSchedule(t, ds, "ask-hourly", began)
	putAskTrigger(t, ds, "ask-create", true, map[string]any{"kinds": []any{askWidget}})
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: askWidget, Properties: map[string]any{"name": "one"}}); err != nil {
		t.Fatal(err)
	}
	if n, err := ds.DispatchRecordTriggers(ctx); err != nil || n != 1 {
		t.Fatalf("the asked pass ran %d deliveries (%v), want the record's alone", n, err)
	}
	if at := ds.mustFiredAt(t, "ask-hourly"); !at.Equal(began.Truncate(time.Microsecond)) {
		t.Fatalf("the asked pass moved the schedule from %s to %s", began, at)
	}
}

// The tick waits for a pass a commit asked for, and the scheduled actions, the
// watches and the retries wait with it, so such a pass leaves a backlog to the
// tick's own. NOT PARALLEL: it lowers a package-level budget.
func TestAnAskedPassLeavesABacklogToTheTick(t *testing.T) {
	prev := askedPassBudget
	askedPassBudget = time.Nanosecond
	defer func() { askedPassBudget = prev }()
	ds := openCursorDataset(t)
	ctx := t.Context()
	disableTriggers(t, ds)
	for _, id := range []string{"ask-a", "ask-b"} {
		putAskTrigger(t, ds, id, true, map[string]any{"kinds": []any{askWidget}})
	}
	if _, err := ds.DispatchTriggers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two", "three"} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: askWidget, Properties: map[string]any{"name": name}}); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := ds.DispatchRecordTriggers(ctx); err != nil || n != 1 {
		t.Fatalf("the asked pass ran %d deliveries past its budget (%v), want the one in hand", n, err)
	}
	if n, err := ds.DispatchTriggers(ctx); err != nil || n != 5 {
		t.Fatalf("the tick's pass ran %d deliveries (%v), want the 5 left", n, err)
	}
}

// An agent's trigger that coalesces has its changes collapse until the tick:
// a run for each save of a record that is being typed is a model paid for
// each. One that does not coalesce runs for every change anyway, so it asks.
func TestAnAgentsCoalescingTriggerWaitsForTheTick(t *testing.T) {
	t.Parallel()
	asks := &passAsks{}
	ds := openInternalDataset(t, WithTriggerWork(asks.ask))
	fake := laneAgents(t, ds, "typist")
	source := onTasksOf("typist")
	source["record"].(map[string]any)["coalesce"] = true
	putLaneAgent(t, ds, "on-typist", "typist", source)
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	asks.take()

	fake.script("typist", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "typist")
	if n := asks.take(); n != 0 {
		t.Fatalf("a change a coalescing agent matches asked for %d passes, want 0", n)
	}
	if _, err := ds.DispatchRecordTriggers(t.Context()); err != nil {
		t.Fatal(err)
	}
	if ds.agentLanes.holds("on-typist") {
		t.Fatal("a pass another change asked for queued the coalescing agent")
	}
	dispatches(t, ds, 1)
	lanesEnd(t, ds)

	putLaneAgent(t, ds, "on-typist", "typist", onTasksOf("typist"))
	dispatches(t, ds, 1)
	asks.take()
	fake.script("typist", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "typist")
	if n := asks.take(); n == 0 {
		t.Fatal("a change an agent matches asked for no pass")
	}
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
}

func liveTriggerIDs(t *testing.T, ds *dataset) []string {
	t.Helper()
	triggers, err := ds.loadTriggers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(triggers))
	for _, lt := range triggers {
		ids = append(ids, lt.ID)
	}
	return ids
}

func disableTriggers(t *testing.T, ds *dataset) {
	t.Helper()
	for _, id := range liveTriggerIDs(t, ds) {
		if _, err := ds.Patch(t.Context(), substrate.ActorPerson, typeTrigger, id, substrate.PatchInput{Properties: map[string]any{"enabled": false}}); err != nil {
			t.Fatal(err)
		}
	}
}

func (ds *dataset) mustFunctionActor(t *testing.T, id string) string {
	t.Helper()
	fn, err := ds.registry().ResolveFunction(id)
	if err != nil {
		t.Fatal(err)
	}
	return fn.Actor()
}

func (ds *dataset) mustFiredAt(t *testing.T, id string) time.Time {
	t.Helper()
	at, err := ds.ensureScheduleState(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return at
}
