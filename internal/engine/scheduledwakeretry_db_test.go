package engine

import (
	"context"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// followupOf is the follow-up an action row stores.
func followupOf(row *erow) map[string]any {
	action, _ := row.Props["action"].(map[string]any)
	fm, _ := action["followup"].(map[string]any)
	return fm
}

// The row in the chat keeps the prompt as the agent wrote it, and carries the
// context beside it, so a client shows the prompt alone and the model reads
// both.
func TestAScheduledFollowupKeepsItsPromptApartFromItsContext(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	wakeLater(t, ds, "ctx", chat, map[string]any{"action": map[string]any{"followup": map[string]any{
		"agent": wakeAgent, "prompt": "Is dinner decided?", "sameThread": true,
		"context": map[string]any{"guests": 4},
	}}})
	fake.script("narrow", fakeTurn{content: "Rice."})
	startSchedules(t, ds, 1)
	followupsEnd(t, ds)
	waitFor(t, "the chat's second turn", func() bool { return narrowRequests(fake) == 2 })

	rows := systemEvents(t, ds, chat, eventScheduledFollowup)
	if len(rows) != 1 || rows[0]["prompt"] != "Is dinner decided?" {
		t.Fatalf("the chat holds %v, want one row with the prompt as written", rows)
	}
	if c, _ := rows[0]["context"].(map[string]any); c["guests"] == nil {
		t.Errorf("the row's context is %v, want the schedule's", rows[0]["context"])
	}
}

// A run cut off after it wrote its row and before it handed it over, made
// again, writes none; the resolution sweep then wakes the chat, once.
func TestACutOffFollowupIsWokenBySweepOnce(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	wakeLater(t, ds, "cut", chat, nil)
	row := scheduleRow(t, ds, "cut")

	// The first half of the run, as the cut-off run left it: the row is
	// written under this run's name and nothing was handed over.
	id := derivedMintedID("scheduled-followup", row.ID, "1")
	env := map[string]any{
		"event":           eventScheduledFollowup,
		"scheduledAction": vocabulary.RecordPath(vocabulary.KindCoreScheduledAction, row.ID),
		"label":           "cut", "prompt": "Is dinner decided?", "run": 1,
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		_, err := tx.putThreadSystemRowAs(chat, id, env, nil, heldOf(row.Props[propHeldTo]))
		return err
	}); err != nil {
		t.Fatalf("write the row: %v", err)
	}

	out := ds.wakeScheduledChat(ctx, row, followupOf(row), 1)
	if out.failed {
		t.Fatalf("the run made again failed: %s", out.errMsg)
	}
	time.Sleep(300 * time.Millisecond)
	if n := len(systemEvents(t, ds, chat, eventScheduledFollowup)); n != 1 {
		t.Fatalf("the chat holds %d rows of the schedule, want the one written", n)
	}
	if n := narrowRequests(fake); n != 1 {
		t.Fatalf("%d model calls after the run made again, want 1: it hands nothing over", n)
	}

	fake.script("narrow", fakeTurn{content: "Dinner is rice."}, fakeTurn{content: "Twice."})
	if _, err := ds.SweepResolutions(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the sweep's wake of the chat", func() bool { return narrowRequests(fake) == 2 })
	time.Sleep(300 * time.Millisecond)
	if _, err := ds.SweepResolutions(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if n := narrowRequests(fake); n != 2 {
		t.Errorf("%d model calls, want the chat's first turn and one wake", n)
	}
	if n := len(systemEvents(t, ds, chat, eventScheduledFollowup)); n != 1 {
		t.Errorf("the chat holds %d rows of the schedule, want 1", n)
	}
}

// A schedule that repeats wakes its chat each time: three runs leave three
// rows, and the chat answers each.
func TestARepeatingFollowupWakesItsChatEachRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := followupRepository(t)
	chat := wakeChat(t, ds, fake)
	wakeLater(t, ds, "daily", chat, map[string]any{"recurrence": map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 20}})

	for run := 1; run <= 3; run++ {
		if run > 1 {
			if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
				tx.scheduleTool = true
				_, err := tx.patch(eref{Kind: vocabulary.KindCoreScheduledAction, ID: "daily"}, substrate.PatchInput{
					Properties: map[string]any{"runAt": nowUTC().Add(-time.Minute).Format(time.RFC3339Nano)},
				})
				return err
			}); err != nil {
				t.Fatalf("run %d: bring the schedule forward: %v", run, err)
			}
		}
		fake.script("narrow", fakeTurn{content: "Dinner is rice."})
		startSchedules(t, ds, 1)
		followupsEnd(t, ds)
		want := run + 1
		waitFor(t, "the chat's turn for this run", func() bool { return narrowRequests(fake) == want })
		waitFor(t, "this run's row", func() bool {
			return len(systemEvents(t, ds, chat, eventScheduledFollowup)) == run
		})
	}
	time.Sleep(300 * time.Millisecond)

	rows := systemEvents(t, ds, chat, eventScheduledFollowup)
	seen := map[any]bool{}
	for _, r := range rows {
		seen[r["run"]] = true
	}
	if len(rows) != 3 || len(seen) != 3 {
		t.Errorf("the chat holds %d rows of %d distinct runs, want 3 of 3", len(rows), len(seen))
	}
	if n := narrowRequests(fake); n != 4 {
		t.Errorf("%d model calls, want the first and one per run", n)
	}
	if n := threadsOfRepository(t, ds); n != 1 {
		t.Errorf("%d threads, want the chat alone", n)
	}
}
