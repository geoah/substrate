package engine

// A tick over a repository its last passes left with nothing to do is skipped
// (idletick.go, decision 0380), and one over a repository that may have
// something due never is.

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const (
	testTick  = 5 * time.Second
	idleLater = 2 * time.Hour
)

// tick is one tick of the host's over the repository, and reports whether it
// ran the passes. It waits for what they start beside themselves.
func (ds *dataset) tick(t *testing.T) bool {
	t.Helper()
	if ds.svc.SkipIdleTick(ds.info.ID, testTick) {
		return false
	}
	if _, err := ds.ProcessWorkspaceWatches(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ProcessScheduledActions(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.DispatchTriggers(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the walks beside the pass to end", func() bool {
		return !ds.resumingWebhooks.Load() && !ds.retryingTemporary.Load() && !ds.spool.draining.Load() &&
			ds.interruptedRerun.Load() == rerunWalked
	})
	return true
}

// rest ticks until a tick is skipped.
func (ds *dataset) rest(t *testing.T) {
	t.Helper()
	for range 10 {
		if !ds.tick(t) {
			return
		}
	}
	left := []idlePart{}
	for i := range ds.idle.parts {
		if !ds.idle.parts[i].Load().holds(testTick) {
			left = append(left, idlePart(i))
		}
	}
	t.Fatalf("ten ticks over a repository nothing happens in all ran; the parts %v say they left something", left)
}

func (ds *dataset) mustExec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := ds.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
	// A test's own statement, where the engine's would have been a commit.
	ds.idle.changed()
}

func (ds *dataset) systemPut(t *testing.T, kind, id string, props map[string]any) {
	t.Helper()
	if err := ds.runRecordTx(t.Context(), substrate.ActorSystem, exemptConversation, func(tx *txn) error {
		_, err := tx.put(substrate.PutInput{Kind: kind, ID: id, Properties: props})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

var idleThread = map[string]any{
	"agent": "substrate.reamde.dev/assistant/moss", "status": threadOK, "agentDepth": 0, "mode": "chat",
	"provider": "none", "model": "none", "startedAt": "2026-01-01T00:00:00Z",
}

func putHourly(t *testing.T, ds *dataset, id string) {
	t.Helper()
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: typeTrigger, ID: id, Properties: map[string]any{
		"enabled":  true,
		"source":   map[string]any{"schedule": map[string]any{"recurrence": "FREQ=HOURLY", "timezone": "UTC"}},
		"callable": vocabulary.RecordPath(kindFunction, askMirror),
	}}); err != nil {
		t.Fatal(err)
	}
}

func mustPutWidget(t *testing.T, ds *dataset, name string) {
	t.Helper()
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: askWidget, Properties: map[string]any{"name": name}}); err != nil {
		t.Fatal(err)
	}
}

// Every part that knows a time of its own says it, and the tick before that
// time runs.
func TestATickRunsWhereSomethingFallsDueBeforeTheNext(t *testing.T) {
	t.Parallel()
	at := func(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }
	for name, tc := range map[string]struct {
		part idlePart
		put  func(t *testing.T, ds *dataset)
	}{
		"a schedule trigger's next occurrence": {idleTriggers, func(t *testing.T, ds *dataset) { putHourly(t, ds, "idle-hourly") }},
		"a scheduled action": {idleActions, func(t *testing.T, ds *dataset) {
			ds.systemPut(t, vocabulary.KindCoreScheduledAction, "idle-action", map[string]any{
				"label": "later", "runAt": at(time.Hour), "createdByAgent": map[string]any{"ref": vocabulary.RecordPath(kindAgent, "substrate.reamde.dev/assistant/moss")},
				"action": map[string]any{"followup": map[string]any{"prompt": "look again"}},
			})
		}},
		"a watch's next check": {idleWatches, func(t *testing.T, ds *dataset) {
			ds.systemPut(t, typeThread, "idle-thread", idleThread)
			ds.systemPut(t, vocabulary.KindLLMWatch, "idle-watch", map[string]any{
				"thread": "idle-thread", "rootThread": "idle-thread", "agent": "substrate.reamde.dev/assistant/moss",
				"kind": watchKindSandboxCheck, "state": watchStateActive, "remoteTask": "a", "revision": 1,
				"nextCheckAt": at(time.Hour), "expiresAt": at(24 * time.Hour),
			})
		}},
		"a watch's end": {idleWatches, func(t *testing.T, ds *dataset) {
			ds.systemPut(t, typeThread, "idle-thread", idleThread)
			ds.systemPut(t, vocabulary.KindLLMWatch, "idle-watch", map[string]any{
				"thread": "idle-thread", "rootThread": "idle-thread", "agent": "substrate.reamde.dev/assistant/moss",
				"kind": watchKindSandboxCheck, "state": watchStateActive, "remoteTask": "a", "revision": 1,
				"nextCheckAt": at(24 * time.Hour), "expiresAt": at(time.Hour),
			})
		}},
		"a temporary failure's retry": {idleRetries, func(t *testing.T, ds *dataset) {
			ds.mustExec(t, `INSERT INTO trigger_failures (id, trigger_id, seq, record_id, attempts, last_error, parked_at)
				VALUES (900001, $1, 1, 'x', $2, $3, now())`, liveTriggerIDs(t, ds)[0], len(temporaryRetryGaps), temporaryRetryMark+"later: gone")
		}},
		"a paged drain's grace": {idlePaged, func(t *testing.T, ds *dataset) {
			ds.mustExec(t, `INSERT INTO paged_cursors (chain, cursor, pages, version, effects, bytes, started_at, trigger_id, kind, identity, updated_at)
				VALUES ('idle-chain', '{}', 1, 1, 0, 0, now(), $1, 'record', '1', now())`, liveTriggerIDs(t, ds)[0])
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds := openCursorDataset(t)
			ds.rest(t)
			if !ds.idle.parts[tc.part].Load().holds(idleLater) {
				t.Fatal("the part has a time of its own before the case gave it one, so the case holds nothing")
			}
			tc.put(t, ds)
			ds.rest(t)
			if ds.idle.parts[tc.part].Load().holds(idleLater) {
				t.Errorf("the part says it has nothing to do for %s", idleLater)
			}
			if ds.svc.SkipIdleTick(ds.info.ID, idleLater) {
				t.Errorf("a tick was skipped whose next one comes %s later, past what falls due", idleLater)
			}
		})
	}
}

// What is due and cannot run now is looked at by every tick.
func TestATickRunsWhileSomethingDueIsHeldBack(t *testing.T) {
	t.Parallel()
	for name, put := range map[string]func(t *testing.T, ds *dataset, trigger string){
		"a retry of a disabled trigger": func(t *testing.T, ds *dataset, trigger string) {
			disableTriggers(t, ds)
			ds.mustExec(t, `INSERT INTO trigger_failures (id, trigger_id, seq, record_id, attempts, last_error, parked_at)
				VALUES (900001, $1, 1, 'x', 1, $2, now() - interval '1 hour')`, trigger, temporaryRetryMark+"earlier: gone")
		},
		"a webhook request of a disabled trigger": func(t *testing.T, ds *dataset, trigger string) {
			disableTriggers(t, ds)
			ds.mustExec(t, `INSERT INTO trigger_failures (id, trigger_id, seq, fire_id, record_id, attempts, last_error, parked_at)
				VALUES (900001, $1, 0, 'hook-x', '', 1, $2, now())`, trigger, pendingWebhookError)
		},
		"a trigger another walk holds": func(t *testing.T, ds *dataset, trigger string) {
			release, ok := ds.startRecordWalk(trigger)
			if !ok {
				t.Fatal("the walk is taken")
			}
			t.Cleanup(release)
			mustPutWidget(t, ds, "behind")
		},
		"an agent rerun that has not walked": func(_ *testing.T, ds *dataset, _ string) {
			ds.interruptedRerun.Store(rerunWalking)
			time.AfterFunc(50*time.Millisecond, func() { ds.interruptedRerun.Store(rerunWalked) })
		},
		"an action whose run may be lost": func(t *testing.T, ds *dataset, _ string) {
			ds.runningScheduled.Store("idle-action", true)
			ds.systemPut(t, vocabulary.KindCoreScheduledAction, "idle-action", map[string]any{
				"label": "runs", "runAt": time.Now().Add(idleLater).UTC().Format(time.RFC3339), "createdByAgent": map[string]any{"ref": vocabulary.RecordPath(kindAgent, "substrate.reamde.dev/assistant/moss")},
				"action": map[string]any{"followup": map[string]any{"prompt": "look again"}},
			})
			if err := ds.inTx(t.Context(), substrate.ActorSystem, true, func(tx *txn) error {
				_, err := tx.patch(eref{Kind: vocabulary.KindCoreScheduledAction, ID: "idle-action"}, substrate.PatchInput{Properties: map[string]any{"state": schedStateRunning}})
				return err
			}); err != nil {
				t.Fatal(err)
			}
		},
		"a request in the spool": func(t *testing.T, ds *dataset, _ string) {
			ds.spool.mu.Lock()
			ds.spool.entries["held"] = &spoolEntry{writing: true}
			ds.spool.mu.Unlock()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds := openCursorDataset(t)
			trigger := liveTriggerIDs(t, ds)[0]
			ds.rest(t)
			put(t, ds, trigger)
			ticks := 4
			if name == "an agent rerun that has not walked" {
				ticks = 1
			}
			for i := range ticks {
				if !ds.tick(t) {
					t.Fatalf("tick %d was skipped", i+1)
				}
			}
		})
	}
}

// Whatever changed what a pass reads has the next tick run, and what the
// commit made due is delivered by it.
func TestATickRunsAfterACommitThisProcessMade(t *testing.T) {
	t.Parallel()
	ds := openCursorDataset(t)
	trigger := liveTriggerIDs(t, ds)[0]
	runs := func() (n int) {
		t.Helper()
		if err := ds.db.QueryRowContext(t.Context(), `SELECT count(*) FROM records WHERE kind = $1`, typeTriggerRun).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	ds.rest(t)

	before := runs()
	mustPutWidget(t, ds, "one")
	if !ds.tick(t) || runs() != before+1 {
		t.Fatalf("the tick after a matching write left %d runs, want %d", runs(), before+1)
	}
	ds.rest(t)

	// Work that stands behind a trigger until it is on again.
	before = runs()
	if err := ds.ReplayTrigger(t.Context(), trigger, 0); err != nil {
		t.Fatal(err)
	}
	if !ds.tick(t) || runs() == before {
		t.Fatal("the tick after a replay delivered nothing")
	}
	ds.rest(t)

	if err := ds.withCompactionTx(t.Context(), true, func(*txn) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !ds.tick(t) {
		t.Error("the tick after a compaction was skipped")
	}
	ds.rest(t)

	ds.resetForRetake(false)
	if !ds.tick(t) {
		t.Error("the tick after the writer lease was lost and taken back was skipped")
	}
	ds.rest(t)

	if _, err := ds.svc.RebuildRepository(t.Context(), ds.info.ID); err != nil {
		t.Fatal(err)
	}
	if !ds.tick(t) {
		t.Error("the tick after a rebuild was skipped")
	}
}

// The failing alert comes from time alone, and the read that raises it runs at
// most once in healthReadEvery: ticks wait for the later of the two.
func TestATickRunsWhereAnAlertFallsDue(t *testing.T) {
	t.Parallel()
	clock := &TestClock{}
	ds := openCursorDataset(t, WithHealthFailingAfter(healthWindow), WithTestHealthClock(clock.Now))
	trigger := liveTriggerIDs(t, ds)[0]
	holds := func(d time.Duration) bool { return ds.idle.parts[idleHealth].Load().holds(d) }
	clock.Advance(2 * time.Minute)
	mustPutWidget(t, ds, "read")
	ds.tick(t)
	mustPutWidget(t, ds, "put off")
	ds.rest(t)
	if holds(ds.healthReadEvery()) {
		t.Error("a pass that put off the health read left no time for it")
	}

	at := time.Now().Add(time.Second).UTC().Format(time.RFC3339Nano)
	ds.systemPut(t, typeTriggerRun, "idle-parked", map[string]any{
		"trigger": vocabulary.RecordPath(typeTrigger, trigger), "mode": "record", "status": "parked", "seq": 1, "attempt": 1, "startedAt": at, "finishedAt": at,
	})
	ds.mustExec(t, `INSERT INTO trigger_failures (id, trigger_id, seq, record_id, attempts, last_error, parked_at) VALUES (900001, $1, 1, 'x', 1, 'gone', now())`, trigger)
	clock.Advance(2 * time.Minute)
	ds.rest(t)
	if !holds(healthWindow/2) || holds(healthWindow) {
		t.Fatalf("the health read holds for %s: %t, and for %s: %t", healthWindow/2, holds(healthWindow/2), healthWindow, holds(healthWindow))
	}
	clock.Advance(healthWindow)
	if !ds.tick(t) || failingAlertOf(t, ds, trigger) == nil {
		t.Error("the tick past the window raised no alert")
	}
}

// A COMMIT whose answer was lost may land at any later moment, so ticks run
// until a later transaction held the changelog lock and committed.
func TestTicksRunWhileACommitIsInDoubt(t *testing.T) {
	t.Parallel()
	ds := openCursorDataset(t)
	ds.rest(t)
	var lost atomic.Bool
	ds.svc.testCommitTx = func(commit func() error) error {
		if lost.CompareAndSwap(false, true) {
			return errors.New("the commit's answer was lost")
		}
		return commit()
	}
	_, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: askWidget, Properties: map[string]any{"name": "lost"}})
	if !errors.Is(err, substrate.ErrWriteInDoubt) {
		t.Fatalf("the write answered %v", err)
	}
	for i := range 5 {
		if !ds.tick(t) {
			t.Fatalf("tick %d after the lost answer was skipped", i+1)
		}
	}
	mustPutWidget(t, ds, "after")
	ds.rest(t)
}

// statementCount counts what the shared repository pool sends.
type statementCount struct{ n atomic.Int64 }

func (c *statementCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	c.n.Add(1)
	return ctx
}

func (c *statementCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// A skipped tick asks the database nothing and leaves what a pass leaves
// beside its reads, and after idleTicksMax of them a pass runs all the same.
func TestASkippedTickSendsNoStatement(t *testing.T) {
	t.Parallel()
	var offset atomic.Int64
	statements := &statementCount{}
	ds := openCursorDataset(t, WithTestQueryTracer(statements), WithTestScheduleClock(func() time.Time { return time.Now().Add(time.Duration(offset.Load())) }))
	trigger := liveTriggerIDs(t, ds)[0]
	putHourly(t, ds, "idle-hourly")
	ds.rest(t)

	before, _, _, _ := ds.activityOf(trigger)
	ds.spend.mu.Lock()
	ds.spend.sums = &spendSums{}
	ds.spend.mu.Unlock()
	// The open's own background work may send a statement beside one try.
	sent := int64(-1)
	for range 5 {
		was := statements.n.Load()
		if !ds.svc.SkipIdleTick(ds.info.ID, testTick) {
			t.Fatal("the tick was not skipped")
		}
		if sent = statements.n.Load() - was; sent == 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if sent != 0 {
		t.Errorf("a skipped tick sent %d statements", sent)
	}
	ds.spend.mu.Lock()
	if ds.spend.sums != nil {
		t.Error("the spend the last pass read outlives a skipped tick")
	}
	ds.spend.mu.Unlock()
	if after, _, _, _ := ds.activityOf(trigger); !after.After(before) {
		t.Errorf("the trigger's last pass stayed at %s", before)
	}

	// A clock set back, then one set past the next occurrence.
	offset.Store(int64(-time.Minute))
	if ds.svc.SkipIdleTick(ds.info.ID, testTick) {
		t.Error("a tick was skipped on a clock that stepped back")
	}
	offset.Store(0)
	ds.rest(t)
	offset.Store(int64(idleLater))
	if ds.svc.SkipIdleTick(ds.info.ID, testTick) {
		t.Error("a tick was skipped on a clock that jumped past a schedule's occurrence")
	}
	offset.Store(0)

	ds.idle.skipped.Store(0)
	n := 0
	for ds.svc.SkipIdleTick(ds.info.ID, 0) {
		n++
	}
	if n != idleTicksMax {
		t.Errorf("%d ticks in a row were skipped, want %d", n, idleTicksMax)
	}
}

// dueFrom is the moment due turns true with nothing written, for the alerts a
// skipped tick waits for.
func TestAnAlertIsDueFromWhenItSaysSo(t *testing.T) {
	t.Parallel()
	const window = time.Hour
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	for name, r := range map[string]failingRead{
		"first":                 {count: 1, standing: 1, oldest: now, newest: now},
		"repeat":                {count: 2, standing: 1, open: true, oldest: now.Add(-2 * window), newest: now, updated: now.Add(-time.Second)},
		"repeat inside window":  {count: 2, standing: 1, open: true, oldest: now, newest: now.Add(time.Second), updated: now},
		"nothing stands":        {count: 2, oldest: now, newest: now},
		"open and nothing new":  {count: 2, standing: 2, open: true, oldest: now.Add(-window), newest: now.Add(-time.Minute), updated: now},
		"no parked run counted": {standing: 1},
	} {
		from := r.dueFrom(window)
		if from.IsZero() {
			if r.due(now.Add(1000*time.Hour), window) {
				t.Errorf("%s: says never and is due later", name)
			}
			continue
		}
		if r.due(from.Add(-time.Nanosecond), window) || !r.due(from, window) {
			t.Errorf("%s: is not due from %s on", name, from)
		}
	}
	u := unfinishedRead{open: true, count: unfinishedStreak, newest: now, updated: now.Add(-time.Second)}
	if from := u.dueFrom(); u.due(from.Add(-time.Nanosecond)) || !u.due(from) {
		t.Errorf("the unfinished alert is not due from %s on", from)
	}
	u.newest = u.updated
	if !u.dueFrom().IsZero() || u.due(now.Add(1000*time.Hour)) {
		t.Error("an unfinished alert with nothing new is due again")
	}
}
