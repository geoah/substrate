package engine

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// storeSchedule lands a daily action that is due now, as core/schedule wrote
// it when agent was allowed to.
func storeSchedule(t *testing.T, ds *dataset, id, agent string, writes []any, action map[string]any) {
	t.Helper()
	if err := ds.inTx(context.Background(), substrate.ActorSystem, true, func(tx *txn) error {
		tx.scheduleTool = true
		_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindCoreScheduledAction, ID: id, Properties: map[string]any{
			"label": "Daily " + id, "state": schedStateScheduled, "enabled": true, "notifyPolicy": "silent",
			"runAt":          nowUTC().Add(-time.Second).Format(time.RFC3339Nano),
			"recurrence":     map[string]any{"rrule": "FREQ=DAILY", "maxRuns": 20},
			"createdByAgent": followupPkg + "/" + agent, "writes": writes, "heldTo": map[string]any{}, "action": action,
		}})
		return err
	}); err != nil {
		t.Fatalf("store schedule %s: %v", id, err)
	}
}

func fireSchedules(t *testing.T, ds *dataset, want int) {
	t.Helper()
	if n, err := ds.ProcessScheduledActions(context.Background()); err != nil || n != want {
		t.Fatalf("processed %d actions (%v), want %d", n, err, want)
	}
}

func scheduleRow(t *testing.T, ds *dataset, id string) *erow {
	t.Helper()
	row, err := ds.loadRowDB(context.Background(), eref{Kind: vocabulary.KindCoreScheduledAction, ID: id})
	if err != nil || row == nil {
		t.Fatalf("read schedule %s: %v", id, err)
	}
	return row
}

// scheduleAlert is the action's permission alert as its state and level, ""
// when none was ever raised.
func scheduleAlert(t *testing.T, ds *dataset, id string) (state, level, detail string) {
	t.Helper()
	row, err := ds.loadRowDB(context.Background(), eref{Kind: kindAlert, ID: alertID(alertKeySchedulePermission + id)})
	if err != nil {
		t.Fatalf("read the alert of %s: %v", id, err)
	}
	if row == nil {
		return "", "", ""
	}
	return propString(row, "state"), propString(row, "level"), propString(row, "detail")
}

func followupTask(t *testing.T, ds *dataset) (id string, patch map[string]any) {
	t.Helper()
	r, err := ds.Put(context.Background(), substrate.ActorPerson, substrate.PutInput{
		Kind: followupTaskKind, Properties: map[string]any{"name": "before", "status": "open"},
	})
	if err != nil {
		t.Fatalf("put task: %v", err)
	}
	return r.ID, map[string]any{"patch": map[string]any{
		"target": vocabulary.RecordPath(followupTaskKind, r.ID), "op": opPatch,
		"diff": map[string]any{"properties": map[string]any{"name": "after"}},
	}}
}

func followupTaskName(t *testing.T, ds *dataset, id string) string {
	t.Helper()
	row, err := ds.loadRowDB(context.Background(), eref{Kind: followupTaskKind, ID: id})
	if err != nil {
		t.Fatal(err)
	}
	return propString(row, "name")
}

func followupAgent(name string, more map[string]any) map[string]any {
	data := map[string]any{"description": "The " + name + " agent", "prompt": "You are " + name + ".", "provider": "followupllm", "model": name}
	for k, v := range more {
		data[k] = v
	}
	return vocabulary.AgentManifest(followupPkg, name, data)
}

// The default changes no schedule: one whose agent is gone still runs, and
// its owner reads in an alert what enforcement would do.
func TestALapsedScheduleStillRunsWhileOnlyReported(t *testing.T) {
	t.Parallel()
	ds, fake := followupRepository(t)
	task, patch := followupTask(t, ds)
	storeSchedule(t, ds, "gone", "deleted", []any{followupTaskKind}, patch)
	storeSchedule(t, ds, "wide", "narrow", nil, map[string]any{"followup": map[string]any{"agent": followupPkg + "/reader", "prompt": "hi"}})
	storeSchedule(t, ds, "fine", "narrow", nil, map[string]any{"followup": map[string]any{"agent": followupPkg + "/declared", "prompt": "hi"}})
	fake.script("reader", fakeTurn{content: "ok"})
	fake.script("declared", fakeTurn{content: "ok"})
	fireSchedules(t, ds, 3)
	if got := followupTaskName(t, ds, task); got != "after" {
		t.Errorf("the schedule of a deleted agent wrote %q, want it still running", got)
	}
	for _, id := range []string{"gone", "wide", "fine"} {
		if row := scheduleRow(t, ds, id); row.States["state"] != schedStateScheduled || row.Props["enabled"] != true || propString(row, "lastOutcome") != schedStateDone {
			t.Errorf("%s = state %q, enabled %v, outcome %q, want it run and rescheduled", id, row.States["state"], row.Props["enabled"], propString(row, "lastOutcome"))
		}
	}
	for _, id := range []string{"gone", "wide"} {
		if state, level, detail := scheduleAlert(t, ds, id); state != alertStateOpen || level != alertLevelWarning || !strings.Contains(detail, "It still runs") {
			t.Errorf("%s alert = %q %q %q, want an open warning", id, state, level, detail)
		}
	}
	if state, _, _ := scheduleAlert(t, ds, "fine"); state != "" {
		t.Errorf("a schedule that lost nothing raised an alert: %q", state)
	}
}

// Enforcement pauses, it never ends: the schedule keeps its place, says why
// where a silent notifyPolicy cannot hide it, and runs once its owner brought
// back what it lost and enabled it.
func TestAnEnforcedLapsePausesAndResumes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := followupRepository(t, WithSchedulePermissions(true))
	task, patch := followupTask(t, ds)
	storeSchedule(t, ds, "gone", "late", []any{followupTaskKind}, patch)
	storeSchedule(t, ds, "wide", "narrow", nil, map[string]any{"followup": map[string]any{"agent": followupPkg + "/reader", "prompt": "hi"}})
	fireSchedules(t, ds, 2)
	if got := followupTaskName(t, ds, task); got != "before" {
		t.Errorf("a held schedule wrote %q", got)
	}
	for id, want := range map[string]string{"gone": "is no longer in this repository", "wide": "Add " + followupPkg + "/reader to the subagents"} {
		row := scheduleRow(t, ds, id)
		if row.States["state"] != schedStateScheduled || row.Props["enabled"] != false || propString(row, "lastOutcome") != "permissionHeld" || intFrom(row.Props["runs"]) != 0 {
			t.Errorf("%s = state %q, enabled %v, outcome %q, want it paused", id, row.States["state"], row.Props["enabled"], propString(row, "lastOutcome"))
		}
		if state, level, detail := scheduleAlert(t, ds, id); state != alertStateOpen || level != alertLevelError || !strings.Contains(detail, want) {
			t.Errorf("%s alert = %q %q %q, want an open error saying %q", id, state, level, detail, want)
		}
	}
	fireSchedules(t, ds, 0)

	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{followupAgent("late", map[string]any{
		"permissions": map[string]any{"writes": []any{followupTaskKind}},
	})}); err != nil {
		t.Fatalf("bring the agent back: %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindCoreScheduledAction, "gone",
		substrate.PatchInput{Properties: map[string]any{"enabled": true}}); err != nil {
		t.Fatalf("enable the schedule: %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindCoreScheduledAction, "wide",
		substrate.PatchInput{Properties: map[string]any{"state": schedStateCanceled}}); err != nil {
		t.Fatalf("cancel the schedule: %v", err)
	}
	fireSchedules(t, ds, 1)
	if got := followupTaskName(t, ds, task); got != "after" {
		t.Errorf("the schedule its owner enabled wrote %q", got)
	}
	for _, id := range []string{"gone", "wide"} {
		if state, _, _ := scheduleAlert(t, ds, id); state != alertStateResolved {
			t.Errorf("%s alert is %q after its owner acted, want it resolved", id, state)
		}
	}
}

// A sub-agent's follow-up keeps running with the writes its caller has left.
func TestAScheduleRunsWithoutTheWritesItsAgentLost(t *testing.T) {
	t.Parallel()
	for name, enforce := range map[string]bool{"report": false, "enforce": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, fake := followupRepository(t, WithSchedulePermissions(enforce))
			task, _ := followupTask(t, ds)
			if _, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, []map[string]any{
				followupAgent("writer", map[string]any{
					"tools":       []any{map[string]any{"function": vocabulary.HostFunctionWrite}},
					"permissions": map[string]any{"writes": []any{followupTaskKind}},
				}),
				followupAgent("lead", map[string]any{"subagents": []any{followupPkg + "/writer"}}),
			}); err != nil {
				t.Fatalf("apply: %v", err)
			}
			storeSchedule(t, ds, "lost", "lead", []any{followupTaskKind}, map[string]any{"followup": map[string]any{"agent": followupPkg + "/writer", "prompt": "hi"}})
			fake.script("writer",
				fakeTurn{calls: []fakeCall{{name: "write", args: `{"op":"patch","kind":"` + followupTaskKind + `","id":"` + task + `","input":{"properties":{"name":"after"}}}`}}},
				fakeTurn{content: "done"})
			fireSchedules(t, ds, 1)
			want := map[bool]string{false: "after", true: "before"}[enforce]
			if got := followupTaskName(t, ds, task); got != want {
				t.Errorf("the task reads %q, want %q", got, want)
			}
			if row := scheduleRow(t, ds, "lost"); row.Props["enabled"] != true {
				t.Error("a schedule that only lost a write was paused")
			}
			if state, level, detail := scheduleAlert(t, ds, "lost"); state != alertStateOpen || level != alertLevelWarning || !strings.Contains(detail, "may no longer write "+followupTaskKind) {
				t.Errorf("alert = %q %q %q, want an open warning naming the write", state, level, detail)
			}
		})
	}
}

// Revoking an app stops what it scheduled, as it always has, and now says so
// where its owner looks.
func TestARevokedTokensScheduleRaisesAnAlert(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, _ := followupRepository(t)
	_, patch := followupTask(t, ds)
	storeSchedule(t, ds, "revoked", "narrow", []any{followupTaskKind}, patch)
	tok, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "app"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: vocabulary.KindCoreScheduledAction, ID: "revoked"},
			substrate.PatchInput{Properties: map[string]any{propHeldTo: holders{tokens: []string{tok.ID}}.value()}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, kindToken, tok.ID, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	fireSchedules(t, ds, 1)
	if row := scheduleRow(t, ds, "revoked"); row.States["state"] != schedStateFailed {
		t.Errorf("state = %q, want failed", row.States["state"])
	}
	fireSchedules(t, ds, 0)
	if state, level, _ := scheduleAlert(t, ds, "revoked"); state != alertStateOpen || level != alertLevelError {
		t.Errorf("alert = %q %q, want an open error", state, level)
	}
}
