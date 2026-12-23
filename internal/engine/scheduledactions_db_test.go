package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestScheduledActionsLifecycleDBFlow(t *testing.T) {
	ds := openInternalDataset(t)
	fake := newFakeLLM(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	ctx := context.Background()

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind:       typeProvider,
		ID:         "schedllm",
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-schedllm"},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	const taskKind = "samples.substrate.reamde.dev/tasks/task"
	openPut, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: taskKind,
		Properties: map[string]any{
			"name":   "Original open task",
			"status": "open",
		},
	})
	if err != nil {
		t.Fatalf("put task-open: %v", err)
	}
	openTaskID := openPut.ID
	closedPut, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: taskKind,
		Properties: map[string]any{
			"name":   "Original closed task",
			"status": "done",
		},
	})
	if err != nil {
		t.Fatalf("put task-closed: %v", err)
	}
	closedTaskID := closedPut.ID

	const pkg = "schedtest.example.dev/sched"
	docs := []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "planner", map[string]any{
			"description": "Schedule test agent",
			"prompt":      "Schedule patches cleanly.",
			"provider":    "schedllm",
			"model":       "sched",
			"tools": []any{
				map[string]any{"function": vocabulary.HostFunctionSchedule},
				map[string]any{"function": vocabulary.HostFunctionWrite},
			},
			"permissions": map[string]any{
				"reads":  map[string]any{"kinds": []any{taskKind}},
				"writes": []any{taskKind},
			},
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("apply agent manifest: %v", err)
	}

	dueRunAt := time.Now().UTC().Add(-1 * time.Second).Format(time.RFC3339)
	futureRunAt := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)

	badWriteArgs, _ := json.Marshal(map[string]any{
		"op":   "put",
		"kind": vocabulary.KindCoreScheduledAction,
		"id":   "forged-sched",
		"properties": map[string]any{
			"label": "forged",
			"runAt": dueRunAt,
		},
	})
	openPatchArgs, _ := json.Marshal(map[string]any{
		"op":    "create",
		"label": "Promote open task",
		"runAt": dueRunAt,
		"patch": map[string]any{
			"target": taskKind + "/" + openTaskID,
			"op":     "patch",
			"diff": map[string]any{
				"status": "done",
				"name":   "Updated by schedule",
			},
		},
		"stopWhen": map[string]any{"subjectClosed": true},
	})
	closedPatchArgs, _ := json.Marshal(map[string]any{
		"op":    "create",
		"label": "Skip closed task",
		"runAt": dueRunAt,
		"patch": map[string]any{
			"target": taskKind + "/" + closedTaskID,
			"op":     "patch",
			"diff": map[string]any{
				"name": "Must not overwrite closed task",
			},
		},
		"stopWhen": map[string]any{"subjectClosed": true},
	})
	cancelTargetArgs, _ := json.Marshal(map[string]any{
		"op":    "create",
		"label": "Cancelable followup",
		"runAt": futureRunAt,
		"recurrence": map[string]any{
			"rrule": "FREQ=DAILY;COUNT=3",
		},
		"followup": map[string]any{
			"prompt": "Check in later",
		},
	})

	fake.script("sched",
		fakeTurn{calls: []fakeCall{{name: "write", args: string(badWriteArgs)}}},
		fakeTurn{calls: []fakeCall{{name: "schedule", args: string(openPatchArgs)}}},
		fakeTurn{calls: []fakeCall{{name: "schedule", args: string(closedPatchArgs)}}},
		fakeTurn{calls: []fakeCall{{name: "schedule", args: string(cancelTargetArgs)}}},
		fakeTurn{calls: []fakeCall{{name: "schedule", args: `{"op":"list"}`}}},
		fakeTurn{content: "Scheduled."},
	)

	res, err := ds.CallAgent(ctx, pkg+"/planner", "schedule actions")
	if err != nil {
		t.Fatalf("CallAgent: %v", err)
	}
	if res.Status != threadOK {
		t.Fatalf("unexpected thread status: %+v", res)
	}

	writeRow := jobToolRow(t, ds, res.Thread, "call_0")
	writeContent, _ := writeRow["content"].(string)
	if !strings.Contains(writeContent, "error") {
		t.Fatalf("expected raw agent write to core/scheduledaction to be refused, got: %s", writeContent)
	}

	actions, err := ds.liveRowsOf(ctx, vocabulary.KindCoreScheduledAction)
	if err != nil {
		t.Fatalf("liveRowsOf scheduledaction: %v", err)
	}
	if len(actions) != 3 {
		t.Fatalf("expected 3 scheduled actions, got %d", len(actions))
	}
	byLabel := map[string]*erow{}
	for _, a := range actions {
		byLabel[propString(a, "label")] = a
	}

	// The agent is told after how many runs its repeating one ends.
	if answer := fmt.Sprint(toolRowsOf(t, ds, res.Thread)[3]["content"]); !strings.Contains(answer, `"maxRuns":3`) {
		t.Fatalf("a schedule of three runs is answered with %s", answer)
	}

	// Cancel the future followup via core/schedule op=cancel.
	cancelTarget := byLabel["Cancelable followup"]
	if cancelTarget == nil {
		t.Fatal("missing Cancelable followup")
	}
	cancelArgs, _ := json.Marshal(map[string]any{"op": "cancel", "actionId": cancelTarget.ID})
	fake.script("sched",
		fakeTurn{calls: []fakeCall{{name: "schedule", args: string(cancelArgs)}}},
		fakeTurn{content: "Canceled."},
	)
	cancelRes, err := ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/planner", substrate.ChatInput{
		Thread:  res.Thread,
		Message: "cancel one",
	}, nil)
	if err != nil {
		t.Fatalf("ChatAgent cancel: %v", err)
	}
	if cancelRes.Status != threadOK {
		t.Fatalf("cancel thread status: %+v", cancelRes)
	}
	canceledRow, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindCoreScheduledAction, ID: cancelTarget.ID})
	if err != nil || canceledRow.States["state"] != schedStateCanceled {
		t.Fatalf("expected canceled state, got row=%v err=%v", canceledRow, err)
	}

	// Process due scheduled actions.
	processed, err := ds.ProcessScheduledActions(ctx)
	if err != nil {
		t.Fatalf("ProcessScheduledActions: %v", err)
	}
	if processed != 2 {
		t.Fatalf("expected 2 due actions processed, got %d", processed)
	}

	openAct, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindCoreScheduledAction, ID: byLabel["Promote open task"].ID})
	if err != nil {
		t.Fatalf("load open action: %v", err)
	}
	if openAct.States["state"] != schedStateDone || propString(openAct, "lastOutcome") != schedStateDone || intFrom(openAct.Props["runs"]) != 1 {
		t.Fatalf("unexpected open action state after run: states=%v props=%v", openAct.States, openAct.Props)
	}

	openTask, err := ds.loadRowDB(ctx, eref{Kind: taskKind, ID: openTaskID})
	if err != nil {
		t.Fatalf("load task-open: %v", err)
	}
	if openTask.States["status"] != "done" || propString(openTask, "name") != "Updated by schedule" {
		t.Fatalf("task-open not patched as expected: states=%v props=%v", openTask.States, openTask.Props)
	}

	closedTask, err := ds.loadRowDB(ctx, eref{Kind: taskKind, ID: closedTaskID})
	if err != nil {
		t.Fatalf("load task-closed: %v", err)
	}
	if propString(closedTask, "name") != "Original closed task" {
		t.Fatalf("closed task should not have been patched: %v", closedTask.Props)
	}

	closedAct, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindCoreScheduledAction, ID: byLabel["Skip closed task"].ID})
	if err != nil {
		t.Fatalf("load closed action: %v", err)
	}
	if closedAct.States["state"] != schedStateSkipped || propString(closedAct, "lastOutcome") != "subjectClosed" {
		t.Fatalf("expected skipped state for closed subject, got states=%v props=%v", closedAct.States, closedAct.Props)
	}
}

// A rule that counts its runs ends the schedule at the last of them, whatever
// maxRuns an earlier version stored beside it.
func TestAScheduleEndsWhereItsRuleStopsCounting(t *testing.T) {
	t.Parallel()
	ds := openInternalDataset(t)
	_, patch := followupTask(t, ds)
	storeSchedule(t, ds, "counted", "writer", []any{followupTaskKind}, patch)
	change := func(props map[string]any) {
		t.Helper()
		if _, err := ds.Patch(context.Background(), substrate.ActorPerson, vocabulary.KindCoreScheduledAction, "counted", substrate.PatchInput{Properties: props}); err != nil {
			t.Fatalf("change the schedule to %v: %v", props, err)
		}
	}
	change(map[string]any{"recurrence": map[string]any{"rrule": "FREQ=DAILY;COUNT=3", "maxRuns": 20}})
	for run := 1; run <= 3; run++ {
		change(map[string]any{"runAt": nowUTC().Add(-time.Second).Format(time.RFC3339Nano)})
		fireSchedules(t, ds, 1)
		row, want := scheduleRow(t, ds, "counted"), schedStateScheduled
		if run == 3 {
			want = schedStateDone
		}
		if row.States["state"] != want || row.Props["enabled"] != (run < 3) || intFrom(row.Props["runs"]) != run || propString(row, "lastOutcome") != "done" {
			t.Fatalf("after run %d: state %q, enabled %v, %v runs, outcome %v, want %q", run, row.States["state"], row.Props["enabled"], row.Props["runs"], row.Props["lastOutcome"], want)
		}
	}
}

// The owner's hands on a schedule, the ones the Console's page offers: hold
// it, let it go on, and end it, also while a run of it is under way.
func TestAnOwnerPausesResumesAndStopsASchedule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := followupRepository(t)
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{followupAgent("writer", map[string]any{
		"permissions": map[string]any{"writes": []any{followupTaskKind}},
	})}); err != nil {
		t.Fatalf("add the agent that writes: %v", err)
	}
	task, patch := followupTask(t, ds)
	storeSchedule(t, ds, "daily", "writer", []any{followupTaskKind}, patch)
	storeSchedule(t, ds, "asks", "narrow", nil, map[string]any{"followup": map[string]any{"agent": followupPkg + "/reader", "prompt": "hi"}})
	change := func(id string, props map[string]any) error {
		version := scheduleRow(t, ds, id).Version
		_, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindCoreScheduledAction, id,
			substrate.PatchInput{IfVersion: &version, Properties: props})
		return err
	}
	must := func(id string, props map[string]any) {
		t.Helper()
		if err := change(id, props); err != nil {
			t.Fatalf("change %s to %v: %v", id, props, err)
		}
	}
	pause, resume := map[string]any{"enabled": false}, map[string]any{"enabled": true}
	stop := map[string]any{"state": schedStateCanceled, "enabled": false}

	must("daily", pause)
	must("asks", pause)
	fireSchedules(t, ds, 0)
	if got := followupTaskName(t, ds, task); got != "before" {
		t.Errorf("a paused schedule wrote %q", got)
	}

	// It was overdue, so it runs at the next pass, then waits for its next
	// time.
	must("daily", resume)
	fireSchedules(t, ds, 1)
	if got := followupTaskName(t, ds, task); got != "after" {
		t.Errorf("the resumed schedule wrote %q", got)
	}
	row := scheduleRow(t, ds, "daily")
	next, err := parseScheduleTime(row.Props["runAt"])
	if err != nil || !next.After(nowUTC()) || row.States["state"] != schedStateScheduled || row.Props["enabled"] != true {
		t.Errorf("after its run: state %q, enabled %v, next %v (%v), want it waiting for its next time", row.States["state"], row.Props["enabled"], next, err)
	}

	must("daily", stop)
	if err := change("daily", map[string]any{"state": schedStateScheduled, "enabled": true}); err == nil {
		t.Error("a stopped schedule was brought back")
	}
	must("daily", map[string]any{"enabled": true, "runAt": nowUTC().Add(-time.Second).Format(time.RFC3339Nano)})
	fireSchedules(t, ds, 0)

	// The run under way goes on to its end, is on the record like any other,
	// and is the last. Its chat is told so.
	fake.script("narrow", fakeTurn{content: "Scheduled."})
	chat, err := ds.CallAgent(ctx, followupPkg+"/narrow", "ask it later")
	if err != nil {
		t.Fatalf("open the chat it comes from: %v", err)
	}
	if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: vocabulary.KindCoreScheduledAction, ID: "asks"}, substrate.PatchInput{Properties: map[string]any{
			"notifyPolicy": "always", "originThread": vocabulary.RecordPath(typeThread, chat.Thread),
		}})
		return err
	}); err != nil {
		t.Fatalf("name the chat it comes from: %v", err)
	}
	due := scheduleRow(t, ds, "asks").Props["runAt"]
	arrived, release := make(chan struct{}), make(chan struct{})
	fake.script("reader", fakeTurn{content: "ok", arrived: arrived, release: release})
	must("asks", resume)
	ran := make(chan int, 1)
	go func() {
		n, _ := ds.ProcessScheduledActions(ctx)
		ran <- n
	}()
	waitArrived(t, arrived, "the follow-up")
	must("asks", stop)
	close(release)
	if n := <-ran; n != 1 {
		t.Errorf("the pass ran %d schedules, want the one under way", n)
	}
	row = scheduleRow(t, ds, "asks")
	if row.States["state"] != schedStateCanceled || row.Props["enabled"] != false || row.Props["runAt"] != due {
		t.Errorf("stopped while it ran: state %q, enabled %v, next %v, want it stopped where it was", row.States["state"], row.Props["enabled"], row.Props["runAt"])
	}
	if intFrom(row.Props["runs"]) != 1 || propString(row, "lastRunAt") == "" || propString(row, "lastOutcome") != "done" || propRefID(row.Props["lastThread"]) == "" {
		t.Errorf("the run it was stopped in left %v runs, last %v (%v) in %v", row.Props["runs"], row.Props["lastRunAt"], row.Props["lastOutcome"], row.Props["lastThread"])
	}
	if told := systemMessages(t, ds, chat.Thread); len(told) != 1 || !strings.Contains(fmt.Sprint(told[0]["content"]), `"state":"canceled"`) {
		t.Errorf("its chat was told %v, want one notice of a stopped schedule", told)
	}
	// Its agent may not start `reader` by itself. That needs nobody any more.
	if state, _, _ := scheduleAlert(t, ds, "asks"); state != "" {
		t.Errorf("a stopped schedule raised an alert, now %s", state)
	}
	fireSchedules(t, ds, 0)
}
