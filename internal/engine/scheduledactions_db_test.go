package engine

import (
	"context"
	"encoding/json"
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
