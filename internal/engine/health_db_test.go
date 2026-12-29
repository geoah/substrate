package engine

// Trigger health (#879, decision 0152): an agent trigger whose every delivery
// fails for the window reads `failing` and opens its `trigger.failing/<id>`
// alert at the end of a pass; one ok delivery, dispatched or retried by hand,
// resolves it in its own settling transaction and writes the ok run the next
// read counts from; a failed retry is a park the read counts; a schedule
// trigger fails the same way and fails its sync; a rebuild replays the alert.
// The alert needs a park still standing (decision 0177): forgetting the last
// one resolves it, an open alert with none standing resolves at the next
// pass, and so do a deleted trigger's alerts.
//
// The window is ten minutes and the read's clock is a TestClock
// (WithTestHealthClock): a test advances it past the window instead of
// sleeping, so no assertion depends on how fast a pass runs.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

const healthWindow = 10 * time.Minute

// pastTheWindow is how far a test moves the read's clock to put every park
// so far outside the window, and the read's own once-a-minute bound behind
// it.
const pastTheWindow = healthWindow + 2*time.Minute

// healthAgentDataset opens a repository with the ten-minute window on a test
// clock, the crew agents on the fake model server, and one record trigger
// that runs the scribe agent on every widget created. With no turn queued
// for the scribe's model, every request answers 500 and the delivery parks.
func healthAgentDataset(t *testing.T, opts ...Option) (*dataset, *fakeLLM, string, *TestClock) {
	t.Helper()
	clock := &TestClock{}
	ds := openInternalDataset(t, append([]Option{WithHealthFailingAfter(healthWindow), WithTestHealthClock(clock.Now)}, opts...)...)
	fake := provisionAgents(t, ds)
	tr, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: typeTrigger,
		Properties: map[string]any{
			"source":   map[string]any{"record": map[string]any{"kinds": []any{crewPackage + "/widget"}, "ops": []any{"create"}}},
			"callable": vocabulary.RecordPath(kindAgent, crewPackage+"/scribe"),
		},
	})
	if err != nil {
		t.Fatalf("put the scribe trigger: %v", err)
	}
	return ds, fake, tr.ID, clock
}

func putCrewWidget(t *testing.T, ds *dataset, id string) {
	t.Helper()
	if _, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: id, Properties: map[string]any{"name": id},
	}); err != nil {
		t.Fatalf("put widget %s: %v", id, err)
	}
}

func healthPass(t *testing.T, ds *dataset) {
	t.Helper()
	if _, err := ds.ProcessTriggers(context.Background()); err != nil {
		t.Fatalf("process triggers: %v", err)
	}
}

// healthRun is one run row as the tests read it.
type healthRun struct {
	id     string
	mode   string
	at     time.Time
	reason string
}

// runsOf reads the trigger's runs in one status, oldest first.
func runsOf(t *testing.T, ds *dataset, triggerID, status string) []healthRun {
	t.Helper()
	rows, err := ds.db.QueryContext(context.Background(), `
		SELECT id, props->>'mode', (props->>'finishedAt')::timestamptz, coalesce(props->>'reason', '') FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND `+referencePathSQL("props", "trigger")+` = $2
		  AND props->>'status' = $3
		ORDER BY 3`,
		typeTriggerRun, vocabulary.RecordPath(typeTrigger, triggerID), status)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []healthRun
	for rows.Next() {
		var r healthRun
		if err := rows.Scan(&r.id, &r.mode, &r.at, &r.reason); err != nil {
			t.Fatal(err)
		}
		r.at = r.at.UTC()
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// failingAlertOf reads the trigger's failing alert, nil when none was ever
// written.
func failingAlertOf(t *testing.T, ds *dataset, triggerID string) *substrate.Record {
	t.Helper()
	rec, err := ds.Get(context.Background(), kindAlert, alertID(failingAlertKey(triggerID)))
	if errors.Is(err, substrate.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("the failing alert of %s: %v", triggerID, err)
	}
	return rec
}

func requireAlertState(t *testing.T, ds *dataset, triggerID, want string) *substrate.Record {
	t.Helper()
	a := failingAlertOf(t, ds, triggerID)
	if a == nil {
		t.Fatalf("no failing alert for %s, want %s", triggerID, want)
	}
	if a.Properties["state"] != want {
		t.Fatalf("the failing alert of %s is %v, want %s", triggerID, a.Properties["state"], want)
	}
	return a
}

// parkScribe parks one delivery per widget named, in one pass, and checks
// the pass read the trigger as healthy: the parks are inside the window.
func parkScribe(t *testing.T, ds *dataset, triggerID string, widgets ...string) []healthRun {
	t.Helper()
	for _, w := range widgets {
		putCrewWidget(t, ds, w)
	}
	healthPass(t, ds)
	parks := runsOf(t, ds, triggerID, runStatusParked)
	if len(parks) != len(widgets) {
		t.Fatalf("parked %d runs, want %d", len(parks), len(widgets))
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthOK || st.FailingSince != nil {
		t.Fatalf("inside the window the trigger reads %q since %v, want ok", st.Health, st.FailingSince)
	}
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("inside the window a failing alert was written: %v", a.Properties)
	}
	return parks
}

// changeTxn is the transaction (the changelog's txn) of the newest entry
// that wrote one record.
func changeTxn(t *testing.T, ds *dataset, kind, id string) int64 {
	t.Helper()
	var txn int64
	if err := ds.db.QueryRowContext(context.Background(), `
		SELECT txn FROM changelog WHERE kind = $1 AND record_id = $2 ORDER BY seq DESC LIMIT 1`,
		kind, id).Scan(&txn); err != nil {
		t.Fatalf("the newest entry of %s/%s: %v", kind, id, err)
	}
	return txn
}

// THE ISSUE'S ASK. Every delivery of an agent trigger fails for the window:
// the trigger reads failing since its first park and the alert is open,
// written under the agent's actor. One ok delivery resolves the alert in the
// transaction that writes its ok run, and the trigger reads ok again with
// lastOkAt set; the next read past the window writes nothing.
func TestATriggerWhoseEveryDeliveryFailsForTheWindowReadsFailingAndOneOkClearsIt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	parks := parkScribe(t, ds, triggerID, fid("w1"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)

	st := triggerStatusOf(t, ds, triggerID)
	if st.Health != substrate.HealthFailing || st.FailingSince == nil || !st.FailingSince.Equal(parks[0].at) {
		t.Fatalf("after the window the trigger reads %q since %v, want failing since the first park %v", st.Health, st.FailingSince, parks[0].at)
	}
	if st.LastOkAt != nil {
		t.Fatalf("lastOkAt is %v on a trigger that never delivered", st.LastOkAt)
	}
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	if a.Properties["level"] != alertLevelError || a.Properties["key"] != "trigger.failing/"+triggerID {
		t.Fatalf("the alert is %v keyed %v, want error keyed trigger.failing/%s", a.Properties["level"], a.Properties["key"], triggerID)
	}
	if detail, _ := a.Properties["detail"].(string); detail != parks[0].reason || !strings.Contains(detail, "script exhausted") {
		t.Fatalf("the detail %q is not the park's error %q", detail, parks[0].reason)
	}
	if summary, _ := a.Properties["summary"].(string); !strings.Contains(summary, triggerID) || !strings.Contains(summary, crewPackage+"/scribe") || !strings.Contains(summary, "10m") {
		t.Fatalf("the summary %q names neither the trigger, the agent nor the window", summary)
	}
	var about []string
	for _, v := range a.Properties["about"].([]any) {
		ref, _ := v.(map[string]any)
		path, _ := ref[vocabulary.ReferenceValueKey].(string)
		about = append(about, path)
	}
	want := []string{vocabulary.RecordPath(typeTrigger, triggerID), vocabulary.RecordPath(kindAgent, crewPackage+"/scribe")}
	if strings.Join(about, " ") != strings.Join(want, " ") {
		t.Fatalf("the alert is about %v, want %v", about, want)
	}
	var actor string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT actor FROM changelog WHERE kind = $1 AND record_id = $2 ORDER BY seq LIMIT 1`,
		kindAlert, a.ID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor != vocabulary.ActorID(substrate.AgentActor(vocabulary.SplitKindRef(crewPackage+"/scribe"))) {
		t.Fatalf("the alert was written by %q, want the scribe's actor", actor)
	}

	fake.script("sub", fakeTurn{content: "done"})
	putCrewWidget(t, ds, fid("w2"))
	healthPass(t, ds)
	oks := runsOf(t, ds, triggerID, runStatusOK)
	if len(oks) != 1 || oks[0].mode != "record" {
		t.Fatalf("ok runs %+v, want one dispatched", oks)
	}
	resolved := requireAlertState(t, ds, triggerID, alertStateResolved)
	if got, want := changeTxn(t, ds, kindAlert, a.ID), changeTxn(t, ds, typeTriggerRun, oks[0].id); got != want {
		t.Fatalf("the resolve committed in transaction %d, the ok run in %d: want one transaction", got, want)
	}
	st = triggerStatusOf(t, ds, triggerID)
	if st.Health != substrate.HealthOK || st.FailingSince != nil || st.LastOkAt == nil || !st.LastOkAt.Equal(oks[0].at) {
		t.Fatalf("after an ok delivery the trigger reads %q since %v, last ok %v; want ok, last ok %v", st.Health, st.FailingSince, st.LastOkAt, oks[0].at)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if again := failingAlertOf(t, ds, triggerID); again.Version != resolved.Version {
		t.Fatalf("a read after the ok delivery rewrote the alert: version %d -> %d, %v", resolved.Version, again.Version, again.Properties["state"])
	}
}

// A server's passes return while the triggers' health is read beside them, and
// none starts a second read while one runs. The pass after it raises the alert.
func TestNoTriggerWaitsForTheReadOfTheHealth(t *testing.T) {
	t.Parallel()
	gate := NewStatementGate(") AS t(id text, alert text, path text)")
	ds, _, triggerID, clock := healthAgentDataset(t, WithTestQueryTracer(gate))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pass := func() {
		t.Helper()
		if _, err := ds.DispatchTriggers(ctx); err != nil {
			t.Fatalf("a pass waited for the read of the health: %v", err)
		}
	}
	until := func(what string, done func() bool) {
		t.Helper()
		for !done() {
			if ctx.Err() != nil {
				t.Fatalf("%s: never", what)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	putCrewWidget(t, ds, fid("w1"))
	pass()
	gate.Wait(ctx)
	until("the delivery parks", func() bool { return len(runsOf(t, ds, triggerID, runStatusParked)) == 1 })
	clock.Advance(pastTheWindow)
	pass()
	if n := gate.Held(); n != 1 {
		t.Fatalf("%d reads of the health run, want one", n)
	}
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("an alert was written before the health was read: %v", a.Properties)
	}
	gate.Open()
	until("the alert opens", func() bool {
		pass()
		return failingAlertOf(t, ds, triggerID) != nil
	})
	requireAlertState(t, ds, triggerID, alertStateOpen)
}

// A retry by hand that delivers writes an ok run, mode manual, and resolves
// the open alert in the same transaction. The read past the window after it
// leaves the alert resolved although the other park still stands.
func TestASuccessfulHandRetryClearsTheFailingAlert(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"), fid("w2"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil || len(failures) != 2 {
		t.Fatalf("parked deliveries %v (%v), want 2", failures, err)
	}

	fake.script("sub", fakeTurn{content: "done"})
	if _, err := ds.RetryTriggerFailure(ctx, triggerID, failures[0].ID); err != nil {
		t.Fatalf("retry: %v", err)
	}
	oks := runsOf(t, ds, triggerID, runStatusOK)
	if len(oks) != 1 || oks[0].mode != "manual" {
		t.Fatalf("ok runs %+v, want the retry's, mode manual", oks)
	}
	requireAlertState(t, ds, triggerID, alertStateResolved)
	if got, want := changeTxn(t, ds, kindAlert, a.ID), changeTxn(t, ds, typeTriggerRun, oks[0].id); got != want {
		t.Fatalf("the resolve committed in transaction %d, the retry's run in %d: want one transaction", got, want)
	}
	st := triggerStatusOf(t, ds, triggerID)
	if st.Health != substrate.HealthOK || st.LastOkAt == nil || !st.LastOkAt.Equal(oks[0].at) || st.Parked != 1 {
		t.Fatalf("after the retry the trigger reads %q, last ok %v, parked %d; want ok, last ok %v, the other park standing", st.Health, st.LastOkAt, st.Parked, oks[0].at)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	requireAlertState(t, ds, triggerID, alertStateResolved)
}

// REPRODUCTION 1. Two deliveries park, one is retried by hand and delivers
// inside the window: past the window the alert does not open, because the
// retry's ok run ends the streak.
func TestAHandRetryThatDeliversInsideTheWindowKeepsTheAlertShut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"), fid("w2"))
	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil || len(failures) != 2 {
		t.Fatalf("parked deliveries %v (%v), want 2", failures, err)
	}
	fake.script("sub", fakeTurn{content: "done"})
	if _, err := ds.RetryTriggerFailure(ctx, triggerID, failures[1].ID); err != nil {
		t.Fatalf("retry: %v", err)
	}

	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("a retry that delivered inside the window still let the alert open: %v", a.Properties)
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthOK || st.Parked != 1 {
		t.Fatalf("the trigger reads %q with %d parked, want ok with the other park standing", st.Health, st.Parked)
	}
}

// REPRODUCTION 3. The owner resolves the open alert by hand; a retry of an
// older park then fails again, which writes a parked run, mode manual. Past
// the window from that park the alert reopens, first seen at the retry. A
// later failure refreshes the reopened alert with this episode's two parks,
// never the earlier episode's as well.
//
// Not parallel: it sets the package's alertRepeatInterval to zero so the
// refresh is not held back five wall-clock minutes, and only a sequential
// test may write a package variable other tests read.
func TestAFailedHandRetryAfterAResolveReopensTheAlert(t *testing.T) {
	prev := alertRepeatInterval
	alertRepeatInterval = 0
	t.Cleanup(func() { alertRepeatInterval = prev })
	ctx := context.Background()
	ds, _, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"), fid("w2"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	if _, err := ds.Patch(ctx, substrate.ActorPerson, kindAlert, a.ID, substrate.PatchInput{
		Properties: map[string]any{"state": alertStateResolved},
	}); err != nil {
		t.Fatalf("resolve by hand: %v", err)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	requireAlertState(t, ds, triggerID, alertStateResolved)

	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil || len(failures) != 2 {
		t.Fatalf("parked deliveries %v (%v), want 2", failures, err)
	}
	if _, err := ds.RetryTriggerFailure(ctx, triggerID, failures[0].ID); !errors.Is(err, substrate.ErrParked) {
		t.Fatalf("the retry answered %v, want it to park again", err)
	}
	parks := runsOf(t, ds, triggerID, runStatusParked)
	retried := parks[len(parks)-1]
	if len(parks) != 3 || retried.mode != "manual" || !strings.Contains(retried.reason, "script exhausted") {
		t.Fatalf("parked runs %+v, want a third, mode manual, with the retry's error", parks)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	reopened := requireAlertState(t, ds, triggerID, alertStateOpen)
	if got := reopened.Properties["firstSeenAt"]; got != retried.at.Format(time.RFC3339Nano) {
		t.Fatalf("the reopened alert was first seen at %v, want the failed retry's park %v", got, retried.at)
	}
	if n, ok := alertCount(reopened.Properties["count"]); !ok || n != 1 {
		t.Fatalf("the reopened alert counts %v parks, want the one since the resolve", reopened.Properties["count"])
	}

	putCrewWidget(t, ds, fid("w3"))
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	if parks := runsOf(t, ds, triggerID, runStatusParked); len(parks) != 4 {
		t.Fatalf("parked %d runs, want the fourth from w3", len(parks))
	}
	refreshed := requireAlertState(t, ds, triggerID, alertStateOpen)
	if refreshed.Version == reopened.Version {
		t.Fatal("a failure after the repeat interval did not refresh the open alert")
	}
	if n, ok := alertCount(refreshed.Properties["count"]); !ok || n != 2 {
		t.Fatalf("the refreshed alert counts %v parks, want this episode's 2", refreshed.Properties["count"])
	}
	if got := refreshed.Properties["firstSeenAt"]; got != retried.at.Format(time.RFC3339Nano) {
		t.Fatalf("the refresh moved firstSeenAt to %v, want the episode's first park %v", got, retried.at)
	}
}

// Parks older than an ok run are not a failing streak, however old: the
// trigger reads ok with lastOkAt set, and no alert is written.
func TestAParkBeforeANewerOkRunIsNotFailing(t *testing.T) {
	t.Parallel()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"))
	fake.script("sub", fakeTurn{content: "done"})
	putCrewWidget(t, ds, fid("w2"))
	healthPass(t, ds)
	oks := runsOf(t, ds, triggerID, runStatusOK)
	if len(oks) != 1 {
		t.Fatalf("%d ok runs, want 1", len(oks))
	}

	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("a park before an ok run opened a failing alert: %v", a.Properties)
	}
	st := triggerStatusOf(t, ds, triggerID)
	if st.Health != substrate.HealthOK || st.Parked != 1 || st.LastOkAt == nil || !st.LastOkAt.Equal(oks[0].at) {
		t.Fatalf("the trigger reads %q, parked %d, last ok %v; want ok, the old park standing, last ok %v", st.Health, st.Parked, st.LastOkAt, oks[0].at)
	}
}

// The failing alert is ordinary record writes through the changelog, so a
// rebuild replays it: same version, same state, same firstSeenAt.
func TestARebuildReproducesTheFailingAlert(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	before := requireAlertState(t, ds, triggerID, alertStateOpen)
	if _, err := ds.svc.RebuildRepository(ctx, testdb.Repository(t)); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	after := requireAlertState(t, ds, triggerID, alertStateOpen)
	if after.Version != before.Version || after.Properties["firstSeenAt"] != before.Properties["firstSeenAt"] {
		t.Fatalf("the rebuilt alert is version %d since %v, want version %d since %v",
			after.Version, after.Properties["firstSeenAt"], before.Version, before.Properties["firstSeenAt"])
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthFailing {
		t.Fatalf("after the rebuild the trigger reads %q, want failing", st.Health)
	}
}

// A SCHEDULE trigger whose fires all park opens its alert like a record
// trigger, and the sync its function runs reads failing with it; a schedule
// trigger of another function fails on its own. A fire that settles resolves
// the alert and the sync reads ok.
func TestAFailingScheduleTriggerFailsItsSync(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	clock := &TestClock{}
	s := nowUTC().Add(-90 * time.Minute).Truncate(time.Minute)
	ds := supersedeDatasetOn(t, openInternalDataset(t, WithHealthFailingAfter(healthWindow), WithTestHealthClock(clock.Now)), s, "update")
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: supersedeJob, ID: fid("inbox"), Properties: map[string]any{"name": "inbox"},
	}); err != nil {
		t.Fatalf("put job: %v", err)
	}
	rewindSchedule(t, ds, supersedeSync, s.Add(-time.Minute))
	rewindSchedule(t, ds, supersedeTool, s.Add(-time.Minute))
	healthPass(t, ds)
	if got := parkedFires(t, ds, supersedeSync); len(got) != 2 {
		t.Fatalf("%s parked %v, want both occurrences", supersedeSync, got)
	}
	if sync, _ := jobStatus(t, ds, supersedeSync); sync.Health != substrate.HealthOK {
		t.Fatalf("inside the window the sync reads %q, want ok", sync.Health)
	}

	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	requireAlertState(t, ds, supersedeSync, alertStateOpen)
	requireAlertState(t, ds, supersedeTool, alertStateOpen)
	sync, st := jobStatus(t, ds, supersedeSync)
	if st.Health != substrate.HealthFailing || sync.Health != substrate.HealthFailing || sync.FailingSince == nil || !sync.FailingSince.Equal(*st.FailingSince) {
		t.Fatalf("the schedule trigger reads %q and its sync %q since %v, want both failing since %v", st.Health, sync.Health, sync.FailingSince, st.FailingSince)
	}

	setJobSync(t, ds, supersedeOK)
	rewindSchedule(t, ds, supersedeSync, s)
	healthPass(t, ds)
	requireAlertState(t, ds, supersedeSync, alertStateResolved)
	requireAlertState(t, ds, supersedeTool, alertStateOpen)
	if sync, _ := jobStatus(t, ds, supersedeSync); sync.Health != substrate.HealthOK || sync.LastOkAt == nil {
		t.Fatalf("after a settled fire the sync reads %q, last ok %v; want ok with a last ok", sync.Health, sync.LastOkAt)
	}
}

// alertOf reads the alert keyed key, nil when none was ever written.
func alertOf(t *testing.T, ds *dataset, key string) *substrate.Record {
	t.Helper()
	rec, err := ds.Get(context.Background(), kindAlert, alertID(key))
	if errors.Is(err, substrate.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("the alert %s: %v", key, err)
	}
	return rec
}

// forgetAll forgets every parked delivery of the trigger.
func forgetAll(t *testing.T, ds *dataset, triggerID string) {
	t.Helper()
	ctx := context.Background()
	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil {
		t.Fatalf("parked deliveries of %s: %v", triggerID, err)
	}
	for _, f := range failures {
		if err := ds.ForgetTriggerFailure(ctx, triggerID, f.ID); err != nil {
			t.Fatalf("forget %d: %v", f.ID, err)
		}
	}
}

// A park forgotten inside the window is dismissed: past the window nothing
// opens, although its parked run is still the newest run. A park after it
// opens the alert counting that park alone, first seen at it (decision 0177).
func TestAParkForgottenInsideTheWindowOpensNoFailingAlert(t *testing.T) {
	t.Parallel()
	ds, _, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"))
	forgetAll(t, ds, triggerID)
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("a forgotten park opened a failing alert: %v", a.Properties)
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthOK || st.Parked != 0 {
		t.Fatalf("the trigger reads %q with %d parked, want ok with none", st.Health, st.Parked)
	}

	putCrewWidget(t, ds, fid("w2"))
	healthPass(t, ds)
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("a fresh park opened the alert inside its window, counting the forgotten one: %v", a.Properties)
	}
	parks := runsOf(t, ds, triggerID, runStatusParked)
	if len(parks) != 2 {
		t.Fatalf("parked runs %+v, want w1's and w2's", parks)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	if n, ok := alertCount(a.Properties["count"]); !ok || n != 1 {
		t.Fatalf("the alert counts %v parks, want w2's alone", a.Properties["count"])
	}
	if got := a.Properties["firstSeenAt"]; got != parks[1].at.Format(time.RFC3339Nano) {
		t.Fatalf("the alert was first seen at %v, want w2's park %v", got, parks[1].at)
	}
}

// Forgetting parks one by one leaves the alert open while one stands, and
// forgetting the last resolves it in the forget's own transaction, with the
// parked-deliveries alert. A later read past the window leaves it resolved.
func TestForgettingTheLastParkResolvesTheFailingAlert(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"), fid("w2"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil || len(failures) != 2 {
		t.Fatalf("parked deliveries %v (%v), want 2", failures, err)
	}

	if err := ds.ForgetTriggerFailure(ctx, triggerID, failures[0].ID); err != nil {
		t.Fatalf("forget: %v", err)
	}
	requireAlertState(t, ds, triggerID, alertStateOpen)
	if err := ds.ForgetTriggerFailure(ctx, triggerID, failures[1].ID); err != nil {
		t.Fatalf("forget: %v", err)
	}
	requireAlertState(t, ds, triggerID, alertStateResolved)
	parked := alertOf(t, ds, parkedAlertKey(triggerID))
	if parked == nil || parked.Properties["state"] != alertStateResolved {
		t.Fatalf("the parked-deliveries alert is %v, want resolved", parked)
	}
	if got, want := changeTxn(t, ds, kindAlert, a.ID), changeTxn(t, ds, kindAlert, parked.ID); got != want {
		t.Fatalf("the failing alert resolved in transaction %d, the parked one in %d: want the forget's one", got, want)
	}
	st := triggerStatusOf(t, ds, triggerID)
	if st.Health != substrate.HealthOK || st.FailingSince != nil || st.LastOkAt != nil || st.Parked != 0 {
		t.Fatalf("after the last forget the trigger reads %q since %v, last ok %v, %d parked; want ok, never ok, none parked", st.Health, st.FailingSince, st.LastOkAt, st.Parked)
	}
	resolved := failingAlertOf(t, ds, triggerID)
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if again := failingAlertOf(t, ds, triggerID); again.Version != resolved.Version {
		t.Fatalf("a read after the last forget rewrote the alert: version %d -> %d, %v", resolved.Version, again.Version, again.Properties["state"])
	}
}

// PRODUCTION'S SHAPE. A failing alert open with no park standing behind it,
// as the parks forgotten before the forget resolved anything left it,
// resolves at the next pass under the callable's actor; the pass after
// writes nothing.
func TestAnOpenFailingAlertWithNoStandingParkResolvesAtTheNextPass(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _, triggerID, clock := healthAgentDataset(t)
	tr, _, err := ds.triggerByID(ctx, triggerID)
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		return tx.raiseFailingAlert(tr, failingRead{count: 3, oldest: nowUTC().Add(-48 * time.Hour), reason: "upstream returned HTTP 500"}, healthWindow)
	}); err != nil {
		t.Fatalf("raise the stale alert: %v", err)
	}
	requireAlertState(t, ds, triggerID, alertStateOpen)
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthFailing {
		t.Fatalf("with the alert open the trigger reads %q, want failing", st.Health)
	}

	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	resolved := requireAlertState(t, ds, triggerID, alertStateResolved)
	var actor string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT actor FROM changelog WHERE kind = $1 AND record_id = $2 ORDER BY seq DESC LIMIT 1`,
		kindAlert, resolved.ID).Scan(&actor); err != nil {
		t.Fatal(err)
	}
	if actor != vocabulary.ActorID(substrate.AgentActor(vocabulary.SplitKindRef(crewPackage+"/scribe"))) {
		t.Fatalf("the resolve was written by %q, want the scribe's actor", actor)
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthOK || st.FailingSince != nil {
		t.Fatalf("after the pass the trigger reads %q since %v, want ok", st.Health, st.FailingSince)
	}
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	if again := failingAlertOf(t, ds, triggerID); again.Version != resolved.Version {
		t.Fatalf("the next pass rewrote the resolved alert: version %d -> %d", resolved.Version, again.Version)
	}
}

// A deleted trigger's failing and parked-deliveries alerts resolve at the
// next pass: the delete drops its parks and nothing else would.
func TestDeletingATriggerResolvesItsAlerts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	requireAlertState(t, ds, triggerID, alertStateOpen)
	if a := alertOf(t, ds, parkedAlertKey(triggerID)); a == nil || a.Properties["state"] != alertStateOpen {
		t.Fatalf("the parked-deliveries alert is %v, want open", a)
	}

	if _, err := ds.Delete(ctx, substrate.ActorPerson, typeTrigger, triggerID, substrate.DeleteInput{}); err != nil {
		t.Fatalf("delete the trigger: %v", err)
	}
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	failing := requireAlertState(t, ds, triggerID, alertStateResolved)
	parked := alertOf(t, ds, parkedAlertKey(triggerID))
	if parked == nil || parked.Properties["state"] != alertStateResolved {
		t.Fatalf("the parked-deliveries alert is %v after the delete, want resolved", parked)
	}
	// The resolves are written under the callable the alerts are about, as
	// their raises were (decision 0148), though the trigger row is gone.
	scribe := substrate.AgentActor(vocabulary.SplitKindRef(crewPackage + "/scribe"))
	for _, a := range []*substrate.Record{failing, parked} {
		if got := alertWriter(t, ds, a.ID); got != scribe {
			t.Fatalf("the alert %s was resolved by %q, want the scribe's actor %q", a.ID, got, scribe)
		}
	}
}

// alertWriter is the actor of the newest entry that wrote the alert.
func alertWriter(t *testing.T, ds *dataset, id string) substrate.Actor {
	t.Helper()
	var actor string
	if err := ds.db.QueryRowContext(context.Background(), `
		SELECT actor FROM changelog WHERE kind = $1 AND record_id = $2 ORDER BY seq DESC LIMIT 1`,
		kindAlert, id).Scan(&actor); err != nil {
		t.Fatalf("the newest entry of alert %s: %v", id, err)
	}
	// The entry links the actor record; the key behind it is the hand.
	return ds.actorKeyFor(actor)
}

// forgetRecord forgets the trigger's parked deliveries of one record.
func forgetRecord(t *testing.T, ds *dataset, triggerID, record string) {
	t.Helper()
	ctx := context.Background()
	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil {
		t.Fatalf("parked deliveries of %s: %v", triggerID, err)
	}
	n := 0
	for _, f := range failures {
		if f.RecordID != record {
			continue
		}
		if err := ds.ForgetTriggerFailure(ctx, triggerID, f.ID); err != nil {
			t.Fatalf("forget %d: %v", f.ID, err)
		}
		n++
	}
	if n == 0 {
		t.Fatalf("no parked delivery of %s to forget", record)
	}
}

// A park from before the trigger's newest ok run never holds the failing
// alert open. w1 parks and stays parked, w2 delivers ok, w3 and w4 park and
// are forgotten: past the window nothing opens, although w1's park stands.
// Then w5 parks: the alert opens past the window counting w5 alone. Forgetting
// w5 resolves it in the forget's own transaction, while w1 still stands
// (decision 0177).
func TestAForgottenParkAfterTheOkRunRaisesNothingWhileAnOlderParkStands(t *testing.T) {
	t.Parallel()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"))
	fake.script("sub", fakeTurn{content: "done"})
	putCrewWidget(t, ds, fid("w2"))
	healthPass(t, ds)
	if oks := runsOf(t, ds, triggerID, runStatusOK); len(oks) != 1 {
		t.Fatalf("%d ok runs, want w2's", len(oks))
	}
	putCrewWidget(t, ds, fid("w3"))
	putCrewWidget(t, ds, fid("w4"))
	healthPass(t, ds)
	if parks := runsOf(t, ds, triggerID, runStatusParked); len(parks) != 3 {
		t.Fatalf("parked runs %+v, want w1's, w3's and w4's", parks)
	}
	forgetRecord(t, ds, triggerID, fid("w3"))
	forgetRecord(t, ds, triggerID, fid("w4"))

	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if a := failingAlertOf(t, ds, triggerID); a != nil {
		t.Fatalf("forgotten parks opened a failing alert, held by w1's older park: %v", a.Properties)
	}
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthOK || st.Parked != 1 {
		t.Fatalf("the trigger reads %q with %d parked, want ok with w1's park", st.Health, st.Parked)
	}

	putCrewWidget(t, ds, fid("w5"))
	healthPass(t, ds)
	parks := runsOf(t, ds, triggerID, runStatusParked)
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	if n, ok := alertCount(a.Properties["count"]); !ok || n != 1 {
		t.Fatalf("the alert counts %v parks, want w5's alone", a.Properties["count"])
	}
	if got := a.Properties["firstSeenAt"]; got != parks[len(parks)-1].at.Format(time.RFC3339Nano) {
		t.Fatalf("the alert was first seen at %v, want w5's park %v", got, parks[len(parks)-1].at)
	}

	forgetRecord(t, ds, triggerID, fid("w5"))
	resolved := requireAlertState(t, ds, triggerID, alertStateResolved)
	if st := triggerStatusOf(t, ds, triggerID); st.Health != substrate.HealthOK || st.Parked != 1 {
		t.Fatalf("after the forget the trigger reads %q with %d parked, want ok with w1's park", st.Health, st.Parked)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	if again := failingAlertOf(t, ds, triggerID); again.Version != resolved.Version {
		t.Fatalf("a pass after the forget rewrote the alert: version %d -> %d, %v", resolved.Version, again.Version, again.Properties["state"])
	}
}

// A failed retry writes one more parked run of the same delivery and does
// not move the streak's start: the alert counts both runs, first seen at the
// first park.
func TestAFailedRetryKeepsTheStreaksFirstPark(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _, triggerID, clock := healthAgentDataset(t)
	first := parkScribe(t, ds, triggerID, fid("w1"))[0]
	failures, err := ds.TriggerFailures(ctx, triggerID)
	if err != nil || len(failures) != 1 {
		t.Fatalf("parked deliveries %v (%v), want 1", failures, err)
	}
	if _, err := ds.RetryTriggerFailure(ctx, triggerID, failures[0].ID); !errors.Is(err, substrate.ErrParked) {
		t.Fatalf("the retry answered %v, want it to park again", err)
	}
	if parks := runsOf(t, ds, triggerID, runStatusParked); len(parks) != 2 {
		t.Fatalf("parked runs %+v, want the dispatch's and the retry's", parks)
	}
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	a := requireAlertState(t, ds, triggerID, alertStateOpen)
	if n, ok := alertCount(a.Properties["count"]); !ok || n != 2 {
		t.Fatalf("the alert counts %v parks, want the dispatch's and the retry's", a.Properties["count"])
	}
	if got := a.Properties["firstSeenAt"]; got != first.at.Format(time.RFC3339Nano) {
		t.Fatalf("the alert was first seen at %v, want the first park %v", got, first.at)
	}
}

// A delivery that failed once does not hold its alert open while the trigger
// works: past the window, a run that settled ok after the newest park closes
// it (decision 0387). The parked delivery stays on the trigger, and the next
// park opens the alert again.
func TestAParkedAlertClosesOnceLaterRunsSucceed(t *testing.T) {
	t.Parallel()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	requireParked := func(want string) {
		t.Helper()
		a := alertOf(t, ds, parkedAlertKey(triggerID))
		if a == nil || a.Properties["state"] != want {
			t.Fatalf("the parked-deliveries alert is not %s", want)
		}
	}
	parkScribe(t, ds, triggerID, fid("w1"))
	clock.Advance(pastTheWindow)
	healthPass(t, ds)
	requireParked(alertStateOpen)

	fake.script("sub", fakeTurn{content: "done"})
	putCrewWidget(t, ds, fid("w2"))
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	requireParked(alertStateResolved)
	if st := triggerStatusOf(t, ds, triggerID); st.Parked != 1 {
		t.Fatalf("the trigger counts %d parked deliveries, want the one that still waits", st.Parked)
	}

	putCrewWidget(t, ds, fid("w3"))
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	requireParked(alertStateOpen)
}

// A run that succeeds minutes after a park leaves the alert open: a trigger
// that parks now and then has one open alert, not one opened per park.
func TestAParkedAlertStaysOpenInsideTheWindow(t *testing.T) {
	t.Parallel()
	ds, fake, triggerID, clock := healthAgentDataset(t)
	parkScribe(t, ds, triggerID, fid("w1"))
	fake.script("sub", fakeTurn{content: "done"})
	putCrewWidget(t, ds, fid("w2"))
	clock.Advance(2 * time.Minute)
	healthPass(t, ds)
	if len(runsOf(t, ds, triggerID, runStatusOK)) != 1 {
		t.Fatal("w2's run did not settle ok")
	}
	if a := alertOf(t, ds, parkedAlertKey(triggerID)); a.Properties["state"] != alertStateOpen {
		t.Fatalf("the parked-deliveries alert is %v two minutes after its park, want open", a.Properties["state"])
	}
}
