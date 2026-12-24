package engine

// The triggers of agents run behind the dispatcher's pass (decision 0353). A
// pass once waited for every agent it had started, and an agent works for
// minutes, so the repository's other triggers, its scheduled actions and its
// workspace watches waited for as long.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// laneAgents installs agents that only answer, each with its own name as its
// model, and a trigger for each on the tasks that carry its name. The triggers
// have seen the changes so far.
func laneAgents(t *testing.T, ds *dataset, names ...string) *fakeLLM {
	t.Helper()
	fake := provisionThreadTasks(t, ds)
	docs := make([]map[string]any, 0, len(names))
	for _, name := range names {
		docs = append(docs, vocabulary.AgentManifest(shopPackage, name, map[string]any{
			"description": "works", "prompt": "Work.", "provider": "cataloguellm", "model": name,
		}))
	}
	if _, err := ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, docs); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		putLaneAgent(t, ds, "on-"+name, name, onTasksOf(name))
	}
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	return fake
}

func onTasksOf(name string) map[string]any {
	return map[string]any{"record": map[string]any{
		"kinds": []any{ledgerTask}, "ops": []any{"create"},
		"when": fmt.Sprintf("record != null && record.properties.name.contains(%q)", name),
	}}
}

func putLaneAgent(t *testing.T, ds *dataset, trigger, agent string, source map[string]any) {
	t.Helper()
	if !strings.Contains(agent, "/") {
		agent = shopPackage + "/" + agent
	}
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: typeTrigger, ID: trigger, Properties: map[string]any{
		"source": source, "callable": vocabulary.RecordPath(kindAgent, agent),
	}}); err != nil {
		t.Fatalf("put trigger %s: %v", trigger, err)
	}
}

// dueAgent puts a schedule trigger with one occurrence due, which is another
// one for each minutes.
func dueAgent(t *testing.T, ds *dataset, trigger, agent string, minutes int) {
	t.Helper()
	began := time.Now().UTC().Add(-3*time.Hour - time.Duration(minutes)*time.Minute)
	putLaneAgent(t, ds, trigger, agent, map[string]any{"schedule": map[string]any{
		"recurrence": "FREQ=HOURLY", "timezone": "UTC", "startsAt": began.Format(time.RFC3339),
	}})
	if _, err := ds.ensureScheduleState(t.Context(), trigger); err != nil {
		t.Fatal(err)
	}
	rewindSchedule(t, ds, trigger, began)
}

func putTaskFor(t *testing.T, ds *dataset, names string) {
	t.Helper()
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: ledgerTask, Properties: map[string]any{"name": names}}); err != nil {
		t.Fatal(err)
	}
}

// dispatches runs n passes as the server does, which hold no agent.
func dispatches(t *testing.T, ds *dataset, n int) {
	t.Helper()
	for range n {
		began := time.Now()
		if ran, err := ds.DispatchTriggers(t.Context()); err != nil || ran != 0 {
			t.Fatalf("a pass ran %d deliveries: %v", ran, err)
		}
		if took := time.Since(began); took > 10*time.Second {
			t.Fatalf("a pass took %s", took)
		}
	}
}

// heldTurns scripts one turn for each model, which holds until let runs.
func heldTurns(t *testing.T, fake *fakeLLM, models ...string) (arrived map[string]chan struct{}, let map[string]func()) {
	t.Helper()
	arrived, let = map[string]chan struct{}{}, map[string]func(){}
	for _, model := range models {
		came, release := make(chan struct{}), make(chan struct{})
		arrived[model], let[model] = came, sync.OnceFunc(func() { close(release) })
		t.Cleanup(let[model])
		fake.script(model, fakeTurn{content: "Done.", arrived: came, release: release})
	}
	return arrived, let
}

// waitingIn names the triggers of a lane that wait for their turn, in order.
func waitingIn(ds *dataset, lane *agentLane) string {
	ds.agentLanes.mu.Lock()
	defer ds.agentLanes.mu.Unlock()
	var ids []string
	for _, turn := range lane.waiting {
		ids = append(ids, turn.trigger)
	}
	return strings.Join(ids, " ")
}

// takeAll takes every slot, and answers what gives them back.
func takeAll(slots chan struct{}) func() {
	for range cap(slots) {
		slots <- struct{}{}
	}
	return func() {
		for range cap(slots) {
			<-slots
		}
	}
}

func lanesEnd(t *testing.T, ds *dataset) {
	t.Helper()
	waitFor(t, "the lanes to be empty", func() bool {
		l := &ds.agentLanes
		l.mu.Lock()
		defer l.mu.Unlock()
		return len(l.held)+l.records.workers+l.schedules.workers == 0
	})
}

func TestAPassDoesNotWaitForAnAgent(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	fake := laneAgents(t, ds, "amy", "bo")
	arrived, let := heldTurns(t, fake, "amy")
	fake.script("amy", fakeTurn{content: "Done."})
	fake.script("bo", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "amy bo")
	dispatches(t, ds, 1)
	waitArrived(t, arrived["amy"], "amy")
	waitFor(t, "bo's work beside amy's", func() bool { return len(okRuns(t, ds, "on-bo")) == 1 })
	if st := triggerStatusOf(t, ds, "on-amy"); st.InFlight != 1 || st.LastPassAt == nil {
		t.Errorf("amy at work shows as %+v", st)
	}

	// Later passes find it at work, whatever else it has to do.
	putTaskFor(t, ds, "amy")
	dispatches(t, ds, 3)
	if n := len(fake.requestsOf("amy")); n != 1 {
		t.Fatalf("amy was called %d times while at work", n)
	}
	let["amy"]()
	waitFor(t, "amy's second task", func() bool { return len(okRuns(t, ds, "on-amy")) == 2 })
	lanesEnd(t, ds)
	dispatches(t, ds, 2)
	lanesEnd(t, ds)
	if a, b := len(fake.requestsOf("amy")), len(fake.requestsOf("bo")); a != 2 || b != 1 {
		t.Errorf("two tasks for amy and one for bo took %d and %d calls", a, b)
	}
}

// Two record triggers of one agent often tell of one thing. They never have
// their turns at once, and the second keeps no other agent waiting.
func TestTwoRecordTriggersOfOneAgentTakeTurns(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	fake := laneAgents(t, ds, "amy", "bo")
	putLaneAgent(t, ds, "on-amy-too", "amy", onTasksOf("amy"))
	arrived, let := heldTurns(t, fake, "amy")
	fake.script("amy", fakeTurn{content: "Done."})
	fake.script("bo", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "amy bo")
	dispatches(t, ds, 1)
	waitArrived(t, arrived["amy"], "amy")
	waitFor(t, "bo's work", func() bool { return len(okRuns(t, ds, "on-bo")) == 1 })
	if got := waitingIn(ds, &ds.agentLanes.records); got != "on-amy-too" || len(fake.requestsOf("amy")) != 1 {
		t.Fatalf("%q waits and amy was called %d times", got, len(fake.requestsOf("amy")))
	}
	let["amy"]()
	waitFor(t, "amy's second trigger", func() bool { return len(okRuns(t, ds, "on-amy-too")) == 1 })
	lanesEnd(t, ds)
	if n := len(okRuns(t, ds, "on-amy")); n != 1 {
		t.Errorf("amy's first trigger ran %d times", n)
	}
}

// A repository keeps laneWorkers agents at work for its records, and as many
// for its schedules. The others follow in order as one ends, without a pass.
func TestAFewAgentsWorkAtOnce(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t, WithTriggerLaneWorkers(2))
	names := []string{"amy", "bo", "cy", "di"}
	fake := laneAgents(t, ds, append(names, "ed")...)
	arrived, let := heldTurns(t, fake, append(names, "ed")...)
	arrivedToo, letToo := heldTurns(t, fake, "ed")
	putTaskFor(t, ds, strings.Join(names, " "))
	dueAgent(t, ds, "at-ed", "ed", 0)
	dueAgent(t, ds, "at-ed-too", "ed", 1)
	dispatches(t, ds, 2)
	for _, name := range []string{"amy", "bo", "ed"} {
		waitArrived(t, arrived[name], name)
	}
	// Two schedules tell of two things, so one agent may be at both.
	waitArrived(t, arrivedToo["ed"], "ed's other schedule")
	if triggerStatusOf(t, ds, "at-ed").LastPassAt == nil {
		t.Error("the status does not say that a schedule had its turn")
	}
	// ed's own has the changes to look at too.
	if got := waitingIn(ds, &ds.agentLanes.records); got != "on-cy on-di on-ed" {
		t.Fatalf("%q wait behind two at work", got)
	}
	let["bo"]()
	waitArrived(t, arrived["cy"], "cy")
	if n := len(fake.requestsOf("di")); n != 0 || waitingIn(ds, &ds.agentLanes.records) != "on-di on-ed" {
		t.Fatalf("di was called %d times with two at work", n)
	}
	for _, name := range append(names, "ed") {
		let[name]()
	}
	letToo["ed"]()
	lanesEnd(t, ds)
	for _, trigger := range []string{"on-amy", "on-bo", "on-cy", "on-di", "at-ed", "at-ed-too"} {
		if n := len(okRuns(t, ds, trigger)); n != 1 {
			t.Errorf("%s ran %d times", trigger, n)
		}
	}
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	if n := len(fake.requestsOf("ed")); n != 2 {
		t.Errorf("two occurrences were fired %d times", n)
	}
}

// What has become of a trigger while it waited holds: one that is off or gone
// does not run, and one that names another agent waits for that one's turns.
func TestAWaitingAgentTriggerRunsAsItStands(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t, WithTriggerLaneWorkers(2))
	fake := laneAgents(t, ds, "amy", "bo", "cy", "di", "ed")
	arrived, let := heldTurns(t, fake, "amy", "ed")
	fake.script("ed", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "ed")
	dispatches(t, ds, 1)
	waitArrived(t, arrived["ed"], "ed")
	onlyEd := func() bool {
		ds.agentLanes.mu.Lock()
		defer ds.agentLanes.mu.Unlock()
		return len(ds.agentLanes.held) == 1 && ds.agentLanes.held["on-ed"]
	}
	waitFor(t, "the others to have looked", onlyEd)
	putTaskFor(t, ds, "amy bo cy di")
	dispatches(t, ds, 1)
	waitArrived(t, arrived["amy"], "amy")
	if got := waitingIn(ds, &ds.agentLanes.records); got != "on-bo on-cy on-di" {
		t.Fatalf("%q wait", got)
	}
	patch := func(id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Patch(t.Context(), substrate.ActorPerson, typeTrigger, id, substrate.PatchInput{Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	patch("on-bo", map[string]any{"enabled": false})
	if _, err := ds.Delete(t.Context(), substrate.ActorPerson, typeTrigger, "on-cy", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	patch("on-di", map[string]any{"callable": vocabulary.RecordPath(kindAgent, shopPackage+"/ed")})
	let["amy"]()
	waitFor(t, "every turn but ed's to end", onlyEd)
	if n := len(fake.requestsOf("ed")); n != 1 {
		t.Fatalf("ed was called %d times while at work", n)
	}
	dispatches(t, ds, 1)
	waitFor(t, "the edited trigger to wait for ed", func() bool { return waitingIn(ds, &ds.agentLanes.records) == "on-di" })
	let["ed"]()
	waitFor(t, "ed's work for it", func() bool { return len(okRuns(t, ds, "on-di")) == 1 })
	lanesEnd(t, ds)
	for _, name := range []string{"bo", "cy", "di"} {
		if n := len(fake.requestsOf(name)); n != 0 {
			t.Errorf("%s was called %d times", name, n)
		}
	}
}

// A trigger whose package is disabled while it waits stands still: it parks
// nothing, and what it owes is delivered once the package is enabled.
func TestAWaitingAgentTriggerOfADisabledPackageStandsStill(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	fake := laneAgents(t, ds, "bo")
	const pausable = "pausable.test.dev/pausable"
	if _, err := ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pausable, 0),
		vocabulary.BundleManifest(pausable, map[string]any{"description": "an agent to pause", "installs": []any{pausable + "/amy"}}),
		vocabulary.AgentManifest(pausable, "amy", map[string]any{
			"description": "works", "prompt": "Work.", "provider": "cataloguellm", "model": "amy",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	putLaneAgent(t, ds, "on-amy", pausable+"/amy", onTasksOf("amy"))
	dueAgent(t, ds, "at-amy", pausable+"/amy", 0)
	putTaskFor(t, ds, "amy")
	putTaskFor(t, ds, "amy")
	cursor, fired := triggerStatusOf(t, ds, "on-amy").Cursor, firedAtOf(t, ds, "at-amy")

	free := takeAll(ds.svc.agentSlots)
	dispatches(t, ds, 1)
	if err := ds.DisableBundle(t.Context(), pausable); err != nil {
		t.Fatal(err)
	}
	free()
	lanesEnd(t, ds)
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	if n := len(fake.requestsOf("amy")); n != 0 {
		t.Errorf("the agent of a disabled package was called %d times", n)
	}
	st := triggerStatusOf(t, ds, "on-amy")
	if st.Parked != 0 || st.Cursor != cursor {
		t.Errorf("its trigger went from %d to %d and parked %d", cursor, st.Cursor, st.Parked)
	}
	if st, at := triggerStatusOf(t, ds, "at-amy"), firedAtOf(t, ds, "at-amy"); st.Parked != 0 || !at.Equal(fired) {
		t.Errorf("its schedule went from %s to %s and parked %d", fired, at, st.Parked)
	}

	if err := ds.EnableBundle(t.Context(), pausable); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		fake.script("amy", fakeTurn{content: "Done."})
	}
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	if on, at := len(okRuns(t, ds, "on-amy")), len(okRuns(t, ds, "at-amy")); on != 2 || at != 1 {
		t.Errorf("two tasks and one occurrence ran %d and %d times", on, at)
	}
}

// The agents end with the dispatcher, which stops before the service does. The
// turn in hand is cut short, and none begins that waited.
func TestTheAgentsEndWithTheDispatcher(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t, WithTriggerLaneWorkers(1))
	fake := laneAgents(t, ds, "amy", "bo")
	arrived, _ := heldTurns(t, fake, "amy")
	putTaskFor(t, ds, "amy bo")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	if _, err := ds.DispatchTriggers(ctx); err != nil {
		t.Fatal(err)
	}
	waitArrived(t, arrived["amy"], "amy")
	stop()
	lanesEnd(t, ds)
	if n := len(fake.requestsOf("bo")); n != 0 {
		t.Fatalf("bo was called %d times after the stop", n)
	}
	fake.script("bo", fakeTurn{content: "Done."})
	dispatches(t, ds, 1)
	waitFor(t, "what bo still owed", func() bool { return len(okRuns(t, ds, "on-bo")) == 1 })
	lanesEnd(t, ds)
}

// A look later in a long pass asks with the fire states the pass began with. A
// schedule that has had its turn since is not due for another.
func TestAScheduleThatHadItsTurnIsNotQueuedAgain(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	fake := laneAgents(t, ds, "amy")
	fake.script("amy", fakeTurn{content: "Done."})
	dueAgent(t, ds, "at-amy", "amy", 0)
	pass, err := ds.readPassStart(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	triggers, err := ds.loadTriggers(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	schedules, _ := ds.dispatchable(triggers, false)
	ds.queueAgents(t.Context(), schedules, pass)
	lanesEnd(t, ds)
	if n := len(okRuns(t, ds, "at-amy")); n != 1 {
		t.Fatalf("the occurrence ran %d times", n)
	}
	free := takeAll(ds.svc.agentSlots)
	ds.queueAgents(t.Context(), schedules, pass)
	if ds.agentLanes.holds("at-amy") {
		t.Error("it waits for a turn with nothing due")
	}
	free()
	lanesEnd(t, ds)
}

// An agent trigger with nothing to do takes no place and costs no statement,
// and reads as reached.
func TestAnIdleAgentTriggerTakesNoPlace(t *testing.T) {
	t.Parallel()
	log := &statementLog{}
	ds := openInternalDataset(t, WithTestQueryTracer(log))
	laneAgents(t, ds, "amy", "bo")
	putLaneAgent(t, ds, "at-bo", "bo", map[string]any{"schedule": map[string]any{
		"recurrence": "FREQ=DAILY", "timezone": "UTC", "startsAt": time.Now().UTC().Add(-time.Minute).Format(time.RFC3339),
	}})
	for range 3 {
		dispatches(t, ds, 1)
		lanesEnd(t, ds)
	}
	before := triggerStatusOf(t, ds, "at-bo").LastPassAt
	log.take()
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	for _, q := range log.take() {
		if strings.Contains(q, "FROM trigger_cursors WHERE trigger_id") || strings.Contains(q, "FROM trigger_schedule WHERE trigger_id") {
			t.Errorf("an idle pass sent %s", q)
		}
	}
	if after := triggerStatusOf(t, ds, "at-bo").LastPassAt; before == nil || after == nil || !after.After(*before) {
		t.Errorf("the pass reached it at %v and then at %v", before, after)
	}
	// A schedule without a fire state is not idle. Its turn gives it one.
	if _, err := ds.db.ExecContext(t.Context(), `DELETE FROM trigger_schedule WHERE trigger_id = 'at-bo'`); err != nil {
		t.Fatal(err)
	}
	dispatches(t, ds, 1)
	lanesEnd(t, ds)
	firedAtOf(t, ds, "at-bo")
}

// Agents and the passes have slots of their own, so neither waits for the
// other's.
func TestAgentsAndPassesHoldTheirOwnSlots(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	fake := laneAgents(t, ds, "amy")
	arrived, let := heldTurns(t, fake, "amy")
	takeAll(ds.svc.deliverySlots)
	takeAll(ds.svc.agentSlots)
	putTaskFor(t, ds, "amy")
	dispatches(t, ds, 2)
	select {
	case <-arrived["amy"]:
		t.Fatal("amy works with every slot taken")
	case <-time.After(300 * time.Millisecond):
	}
	<-ds.svc.agentSlots
	waitArrived(t, arrived["amy"], "amy")
	let["amy"]()
	lanesEnd(t, ds)
	if n, m := len(ds.svc.agentSlots), len(ds.svc.deliverySlots); n != AgentSlots-1 || m != TriggerDeliverySlots {
		t.Errorf("%d agent slots and %d delivery slots are taken", n, m)
	}
}

// A panic in one turn ends that turn alone: its slot and its place in the lane
// are free for the next. The change it was at stays claimed, as in a pass
// (TestAnAgentDeliveryThatPanicsKeepsItsClaimAsInterrupted).
func TestAPanicInAnAgentsTurnIsContained(t *testing.T) {
	t.Parallel()
	for trigger, work := range map[string]func(t *testing.T, ds *dataset, turn int){
		"on-amy": func(t *testing.T, ds *dataset, _ int) { putTaskFor(t, ds, "amy") },
		"at-bo":  func(t *testing.T, ds *dataset, turn int) { dueAgent(t, ds, "at-bo", "bo", turn) },
	} {
		t.Run(trigger, func(t *testing.T) {
			t.Parallel()
			ds := openInternalDataset(t, WithTriggerLaneWorkers(1))
			fake := laneAgents(t, ds, "amy", "bo")
			for range 2 {
				fake.script("amy", fakeTurn{content: "Done."})
				fake.script("bo", fakeTurn{content: "Done."})
			}
			var fell sync.Once
			ds.mu.Lock()
			ds.deliveryFault = func(*txn) error {
				fell.Do(func() { panic("the turn came apart") })
				return nil
			}
			ds.mu.Unlock()
			for ran := range 2 {
				work(t, ds, ran)
				dispatches(t, ds, 1)
				lanesEnd(t, ds)
				if n := len(okRuns(t, ds, trigger)); n != ran {
					t.Fatalf("%d runs ended well after %d turns", n, ran+1)
				}
			}
			if n := len(ds.svc.agentSlots); n != 0 {
				t.Errorf("%d slots are still taken", n)
			}
		})
	}
}

// What the server stops in is made again once after its start, as in a pass
// (decision 0151).
func TestAnAgentsTurnTheServerStopsInIsMadeAgain(t *testing.T) {
	t.Parallel()
	ds, restart := restartableDataset(t)
	importVocabulary(t, ds, "tasks")
	fake := laneAgents(t, ds, "amy")
	arrived, _ := heldTurns(t, fake, "amy")
	fake.script("amy", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "amy")
	dispatches(t, ds, 1)
	waitArrived(t, arrived["amy"], "amy")

	ds = restart()
	dispatches(t, ds, 1)
	waitFor(t, "amy's work once more", func() bool { return len(okRuns(t, ds, "on-amy")) == 1 })
	dispatches(t, ds, 2)
	lanesEnd(t, ds)
	if n := len(fake.requestsOf("amy")); n != 2 {
		t.Errorf("amy was called %d times", n)
	}
}

// An occurrence that falls due while a pass works through its records starts
// at the pass's next look, an agent's as any other. The record walk is held by
// taking every delivery slot. Not parallel: it lowers the poll.
func TestAnAgentsFireDoesNotWaitForTheRecords(t *testing.T) {
	defer withScheduleLanePoll(20 * time.Millisecond)()
	var mu sync.Mutex
	now := time.Now().UTC().Truncate(time.Hour).Add(-90 * time.Minute)
	ds := openInternalDataset(t, WithTestScheduleClock(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}))
	fake := laneAgents(t, ds, "amy")
	arrived, let := heldTurns(t, fake, "amy")
	dueAgent(t, ds, "at-amy", "amy", 0)
	rewindSchedule(t, ds, "at-amy", now)
	if _, err := ds.ApplyVocabularyDocuments(t.Context(), substrate.ActorPerson, []map[string]any{
		vocabulary.FunctionManifest(shopPackage, "tidy", map[string]any{
			"description": "tidies", "runtime": vocabulary.RuntimePython, "source": "def main(input, host):\n    return {}\n",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: typeTrigger, ID: "on-tidy", Properties: map[string]any{
		"source": onTasksOf("tidy"), "callable": vocabulary.RecordPath(kindFunction, shopPackage+"/tidy"),
	}}); err != nil {
		t.Fatal(err)
	}
	free := takeAll(ds.svc.deliverySlots)
	ended := make(chan error, 1)
	go func() {
		_, err := ds.DispatchTriggers(context.WithoutCancel(t.Context()))
		ended <- err
	}()
	select {
	case <-arrived["amy"]:
		t.Fatal("amy works before the time")
	case err := <-ended:
		t.Fatalf("the pass did not wait for its records: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	mu.Lock()
	now = now.Add(time.Hour)
	mu.Unlock()
	waitArrived(t, arrived["amy"], "amy, while the pass waits,")
	let["amy"]()
	lanesEnd(t, ds)
	free()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if n := len(okRuns(t, ds, "at-amy")); n != 1 {
		t.Errorf("one occurrence ran %d times", n)
	}
}

// ProcessTriggers waits for its agents, for a caller that reads what they did.
func TestAPassThatWaitsRunsItsAgents(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	fake := laneAgents(t, ds, "amy")
	fake.script("amy", fakeTurn{content: "Done."})
	putTaskFor(t, ds, "amy")
	processOnce(t, ds)
	if n := len(okRuns(t, ds, "on-amy")); n != 1 {
		t.Errorf("amy ran %d times in the pass", n)
	}
}
