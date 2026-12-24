package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const closeTestRemote = "0123456789abcdef0123456789abcdef"

type closeTestDraft struct {
	*dataset
	ctx       context.Context
	fake      *fakeLLM
	task      *erow
	thread    string
	calls     atomic.Int32
	confirmed atomic.Bool

	// What the worker says of the draft.
	revision atomic.Int32
	running  atomic.Bool
	edited   atomic.Bool // since the revision that the server knows
	stops    atomic.Bool // whether a cancel ends the run
	cancels  atomic.Int32
}

func openCloseTestDraft(t *testing.T, mode string) *closeTestDraft {
	t.Helper()
	ds, fake, _ := provisionMCPAgent(t, WithRecordSeed(mode == "helper"))
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	if mode == "policy" {
		mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{
			"policy": map[string]any{"mode": "readwrite", "deniedTools": []any{"workspace_close"}},
		})
	}
	d := &closeTestDraft{dataset: ds, ctx: ctx, fake: fake}
	d.revision.Store(3)
	properties := map[string]any{}
	if mode != "old worker" {
		properties["idleOnly"] = map[string]any{"type": "boolean"}
	}
	var scope atomic.Value
	mountTestSandbox(t, ds,
		mcp.Tool{Name: "workspace_open", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args map[string]any
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			scope.Store(args["_scope"])
			expiry := nowUTC().Add(time.Hour)
			if mode == "expired" {
				expiry = nowUTC().Add(-time.Hour)
			}
			return map[string]any{"task": closeTestRemote, "revision": 3, "phase": "opened", "evidence": "saved", "expiresAt": expiry}, nil
		}},
		mcp.Tool{Name: "workspace_status", Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{"checkRunning": d.running.Load(), "checkpoint": map[string]any{
				"task": closeTestRemote, "revision": d.revision.Load(), "phase": "check interrupted",
			}}, nil
		}},
		mcp.Tool{Name: "workspace_read", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args map[string]any
			if err := json.Unmarshal(raw, &args); err != nil || args["_scope"] != scope.Load() || args["task"] != closeTestRemote || intFrom(args["revision"]) != 3 {
				t.Errorf("the files were asked for with %v, %v", args, err)
			}
			if d.edited.Load() {
				return nil, errors.New("stale task or revision")
			}
			return map[string]any{"content": "a.txt"}, nil
		}},
		mcp.Tool{Name: "workspace_cancel", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			d.cancels.Add(1)
			var args map[string]any
			if err := json.Unmarshal(raw, &args); err != nil || args["_scope"] != scope.Load() || args["task"] != closeTestRemote || intFrom(args["revision"]) != 3 {
				t.Errorf("the run was to be canceled with %v, %v", args, err)
			}
			if d.stops.Load() {
				d.running.Store(false)
			}
			return map[string]any{"task": closeTestRemote, "revision": 3, "canceled": true, "running": d.running.Load()}, nil
		}},
		mcp.Tool{Name: "workspace_close", Input: map[string]any{"type": "object", "properties": properties}, Run: func(ctx context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			d.calls.Add(1)
			var args map[string]any
			if err := json.Unmarshal(raw, &args); err != nil || len(args) != 4 || args["_scope"] != scope.Load() || args["task"] != closeTestRemote || intFrom(args["revision"]) != int(d.revision.Load()) || args["idleOnly"] != true {
				t.Error("close did not use the original scope, task, revision and idle check")
			}
			loop := agentLoop{ds: ds, in: agentInvocation{threadID: d.thread}, actor: substrate.ActorPerson}
			if err := loop.claimThread(ctx); !errors.Is(err, substrate.ErrConflict) {
				t.Errorf("chat raced the close: %v", err)
			}
			return map[string]any{"discarded": d.confirmed.Load(), "actorCleanupPending": mode == "cleanup pending"}, nil
		}},
	)
	root, agent, model := mcpTestPackage+"/helper", mcpTestPackage+"/helper", "mcp"
	if mode == "helper" {
		root, agent, model = mossID, vocabulary.PackageAssistant+"/helper", "claude-sonnet-5-5"
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: typeProvider, ID: "anthropic", Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "demo"},
		}); err != nil {
			t.Fatal(err)
		}
		fake.script(mossModel, append(asksHelper("prepare a patch"), fakeTurn{content: "Ready."})...)
	}
	for _, in := range []substrate.PutInput{
		{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
			"label": "Coding", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
		}},
		{Kind: vocabulary.KindLLMGrant, ID: "coding", Properties: map[string]any{
			"provider": "demo", "agent": agent, "tools": []any{"workspace_open", "workspace_status"}, "automatic": []any{"workspace_open"},
		}},
	} {
		if in.Kind == vocabulary.KindLLMGrant {
			in.Properties["binding"] = reviewedConnection(t, ds)
		}
		if _, err := ds.Put(ctx, substrate.ActorPerson, in); err != nil {
			t.Fatal(err)
		}
	}
	if mode == "helper" {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindLLMGrant, ID: "parent", Properties: map[string]any{"provider": "demo", "agent": root, "binding": reviewedConnection(t, ds), "tools": []any{"workspace_status"}},
		}); err != nil {
			t.Fatal(err)
		}
	}
	fake.script(model, fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_open", `{"goal":"Write tests"}`}}}, fakeTurn{content: "Opened."})
	env := "demo"
	if mode == "unbound" {
		env = ""
	}
	result, err := ds.ChatAgent(ctx, substrate.ActorPerson, root, substrate.ChatInput{Message: "Open a draft", Environment: env, Autonomy: "auto"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.thread = result.Thread
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected a draft, got %d tasks: %v, messages %v", len(rows), err, threadMessages(t, ds, result.Thread))
	}
	d.task = rows[0]
	return d
}

func TestWorkspaceCloseOwnerOnlyAndConfirmed(t *testing.T) {
	d := openCloseTestDraft(t, "ordinary")
	ctx := d.ctx
	token, _, err := d.MintToken(ctx, substrate.MintTokenInput{Label: "client", ClientID: "https://client.example.test/app", ClientName: "client"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ctx   context.Context
		actor substrate.Actor
	}{
		{t.Context(), substrate.ActorPerson},
		{ctx, substrate.ActorSystem},
		{ctx, substrate.AgentActor("example.test", "sample", "helper")},
		{substrate.WithIdentity(ctx, "another"), substrate.ActorPerson},
		{substrate.WithScopes(ctx, []string{"agents:" + mcpTestPackage + "/helper"}), substrate.ActorPerson},
		{substrate.WithPrincipal(ctx, token.ID), substrate.ActorPerson},
	} {
		if err := d.CloseAgentWorkspace(tc.ctx, tc.actor, d.task.ID, d.task.Version); !errors.Is(err, substrate.ErrForbidden) {
			t.Fatalf("unexpected caller accepted: %s, %v", tc.actor, err)
		}
	}
	closeDraft := func() error { return d.CloseAgentWorkspace(ctx, substrate.ActorPerson, d.task.ID, d.task.Version) }
	if err := d.CloseAgentWorkspace(ctx, substrate.ActorPerson, d.task.ID, d.task.Version+1); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("stale close: %v", err)
	}
	if d.calls.Load() != 0 {
		t.Fatal("invalid request reached the worker")
	}
	if err := closeDraft(); !errors.Is(err, substrate.ErrConflict) || d.calls.Load() != 1 {
		t.Fatalf("unconfirmed close: %v", err)
	}
	// A pull request the conversation follows needs no sandbox.
	if err := d.persistWorkspaceWatch(ctx, "followedpull", false, map[string]any{
		"thread": d.thread, "rootThread": d.thread, "agent": mcpTestPackage + "/helper", "kind": watchKindGitHubCI,
		"remoteTask": strings.Repeat("c", 32), "revision": 1, "state": watchStateActive, "expiresAt": nowUTC().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatal(err)
	}
	d.confirmed.Store(true)
	if err := closeDraft(); err != nil {
		t.Fatal(err)
	}
	task, err := d.Get(ctx, vocabulary.KindLLMTask, d.task.ID)
	if err != nil || task.Properties["phase"] != "closed" || task.Properties["evidence"] != "saved" || task.Version != d.task.Version+1 {
		t.Fatalf("draft history after close: %v, %v", task, err)
	}
	if err := d.CloseAgentWorkspace(ctx, substrate.ActorPerson, d.task.ID, task.Version); !errors.Is(err, substrate.ErrConflict) || d.calls.Load() != 2 {
		t.Fatalf("repeated close: %v", err)
	}
	if n := len(d.fake.requestsOf("mcp")); n != 2 {
		t.Fatalf("closing invoked the model: %d total calls", n)
	}
	if _, pending := d.closingWorkspaces.Load(d.thread); pending {
		t.Fatal("close leaked its reservation")
	}
}

// What is published is on the pull request, and the worker keeps a draft that
// holds more than that.
func TestWorkspaceCloseOwnerCanEndAPublishedDraft(t *testing.T) {
	d := openCloseTestDraft(t, "ordinary")
	d.confirmed.Store(true)
	mustPutPhase := func(phase string) int64 {
		t.Helper()
		if err := d.runRecordTx(d.ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
			_, err := tx.patch(eref{Kind: vocabulary.KindLLMTask, ID: d.task.ID}, substrate.PatchInput{Properties: map[string]any{"phase": phase}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		task, err := d.Get(d.ctx, vocabulary.KindLLMTask, d.task.ID)
		if err != nil {
			t.Fatal(err)
		}
		return task.Version
	}
	if err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, mustPutPhase("published")); err != nil || d.calls.Load() != 1 {
		t.Fatalf("ending a published draft: %v", err)
	}
	if err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, mustPutPhase(draftMerged)); !errors.Is(err, substrate.ErrConflict) || d.calls.Load() != 1 {
		t.Fatalf("ending a draft that is gone: %v", err)
	}
}

func TestWorkspaceCloseRejectsPendingCleanup(t *testing.T) {
	d := openCloseTestDraft(t, "cleanup pending")
	d.confirmed.Store(true)
	if err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, d.task.Version); !errors.Is(err, substrate.ErrConflict) || d.calls.Load() != 1 {
		t.Fatalf("unconfirmed cleanup: %v", err)
	}
	task, err := d.Get(d.ctx, vocabulary.KindLLMTask, d.task.ID)
	if err != nil || task.Properties["phase"] != "opened" || task.Version != d.task.Version {
		t.Fatal("unconfirmed cleanup changed the saved draft")
	}
}

func TestWorkspaceCloseOwnerCanDiscardHelperDraft(t *testing.T) {
	d := openCloseTestDraft(t, "helper")
	if propRefID(d.task.Props[msgRelThread]) == d.thread || propRefID(d.task.Props["agent"]) != vocabulary.PackageAssistant+"/helper" {
		t.Fatal("expected a helper's separate draft")
	}
	d.confirmed.Store(true)
	if err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, d.task.Version); err != nil {
		t.Fatal(err)
	}
	if d.calls.Load() != 1 {
		t.Fatal("helper disposal missing")
	}
	for _, req := range d.fake.requestsOf("claude-sonnet-5-5") {
		for _, tool := range toolNamesSent(t, req) {
			if tool == "mcp_demo_workspace_close" {
				t.Fatal("helper gained access to workspace_close")
			}
		}
	}
}

// A server that restarts during a check leaves the worker one revision ahead.
func TestWorkspaceCloseOfADraftWhoseCheckWasCutOff(t *testing.T) {
	d := openCloseTestDraft(t, "helper")
	d.confirmed.Store(true)
	d.revision.Store(4)
	d.running.Store(true)
	end := func() error { return d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, d.task.Version) }
	if err := end(); !errors.Is(err, substrate.ErrConflict) || !strings.Contains(err.Error(), "still runs") || d.calls.Load() != 0 {
		t.Fatalf("ended a draft in use: %v", err)
	}
	d.running.Store(false)
	if err := end(); err != nil || d.calls.Load() != 1 {
		t.Fatalf("a draft whose check was cut off: %v", err)
	}
}

func TestWorkspaceCloseSaysThatADraftHasOtherChanges(t *testing.T) {
	d := openCloseTestDraft(t, "ordinary")
	d.confirmed.Store(true)
	d.revision.Store(5)
	d.edited.Store(true)
	err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, d.task.Version)
	if !errors.Is(err, substrate.ErrConflict) || !strings.Contains(err.Error(), "may hold changes") || d.calls.Load() != 0 {
		t.Fatalf("changes that the owner did not see: %v", err)
	}
	task, err := d.loadRowDB(d.ctx, d.task.ref())
	if err != nil || propString(task, "phase") != "edited" || intFrom(task.Props["revision"]) != 5 {
		t.Fatalf("the draft's record: %v, %v", task, err)
	}
	// The page as it was cannot decide again.
	if err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, d.task.Version); !errors.Is(err, substrate.ErrConflict) || d.calls.Load() != 0 {
		t.Fatalf("an earlier look at the draft: %v", err)
	}
	if err := d.CloseAgentWorkspace(d.ctx, substrate.ActorPerson, d.task.ID, task.Version); err != nil || d.calls.Load() != 1 {
		t.Fatalf("ending it all the same: %v", err)
	}
}

// A helper has no tool to cancel, and its person can.
func TestAHelpersRunIsCanceledOnlyOnceItStopped(t *testing.T) {
	for _, by := range []string{"its person", "a stop of the conversation"} {
		t.Run(by, func(t *testing.T) {
			t.Parallel()
			d := openCloseTestDraft(t, "helper")
			d.running.Store(true)
			if err := d.persistWorkspaceWatch(d.ctx, "check", false, map[string]any{
				"thread": propRefID(d.task.Props[msgRelThread]), "rootThread": d.thread, "agent": helperAgent, "kind": watchKindSandboxCheck,
				"server": "demo", "environment": "demo", "remoteTask": closeTestRemote, "revision": 3, "state": watchStateActive,
				"expiresAt": watchTime(nowUTC().Add(time.Hour)), "nextCheckAt": watchTime(nowUTC().Add(time.Hour)),
			}); err != nil {
				t.Fatal(err)
			}
			cancel := func() {
				t.Helper()
				if by != "its person" {
					d.cancelThreadWatches(d.ctx, d.thread)
				} else if _, err := d.Patch(d.ctx, substrate.ActorPerson, vocabulary.KindLLMWatch, "check", substrate.PatchInput{Properties: map[string]any{"cancelRequested": true}}); err != nil {
					t.Fatal(err)
				}
			}
			idle := func() bool { _, polled := d.runningWatches.Load("check"); return !polled }
			cancel()
			waitFor(t, "the watch to say that the check goes on", func() bool {
				row := watchRow(t, d.dataset, "check")
				return idle() && row.Props["cancelRequested"] == false && strings.HasPrefix(propString(row, "lastSummary"), watchNotStopped+" (")
			})
			if row := watchRow(t, d.dataset, "check"); propString(row, "state") != watchStateActive || d.cancels.Load() != 1 {
				t.Fatalf("the check goes on, and its watch is %v after %d cancels", row.Props, d.cancels.Load())
			}
			d.fake.script("claude-sonnet-5-5", fakeTurn{content: "It was canceled."})
			d.stops.Store(true)
			cancel()
			waitFor(t, "the watch to end", func() bool { return propString(watchRow(t, d.dataset, "check"), "state") == watchStateCanceled })
			if d.running.Load() || d.cancels.Load() != 2 {
				t.Fatalf("canceled while it runs, after %d cancels", d.cancels.Load())
			}
		})
	}
}

func TestWorkspaceCloseRejectsUnavailableDraft(t *testing.T) {
	for _, why := range []string{"old worker", "policy", "revoked", "changed binding", "watch", "running thread", "checking", "wrong draft", "wrong scope", "expired", "unbound", "approval"} {
		t.Run(why, func(t *testing.T) {
			t.Parallel()
			d := openCloseTestDraft(t, why)
			ctx := d.ctx
			id, version := d.task.ID, d.task.Version
			switch why {
			case "revoked":
				if _, err := d.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "coding", substrate.DeleteInput{}); err != nil {
					t.Fatal(err)
				}
			case "changed binding":
				mustPatchInternal(t, d.dataset, vocabulary.KindLLMEnvironment, "demo", map[string]any{"runtime": "docker"})
			case "approval":
				d.fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_open", `{"goal":"Reopen"}`}}}, fakeTurn{content: "Waiting."})
				_, err := d.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Thread: d.thread, Message: "Reopen", Autonomy: "ask"}, nil)
				if err != nil || len(approvalsOf(t, d.dataset, d.thread)) != 1 {
					t.Fatalf("pending approval: %v", err)
				}
			case "watch":
				if err := d.persistWorkspaceWatch(ctx, "stillchecking", false, map[string]any{
					"thread": d.thread, "rootThread": d.thread, "agent": mcpTestPackage + "/helper", "kind": watchKindSandboxExec,
					"remoteTask": closeTestRemote, "revision": 3, "state": watchStateActive, "expiresAt": nowUTC().Add(time.Hour).Format(time.RFC3339),
				}); err != nil {
					t.Fatal(err)
				}
			case "running thread":
				d.runningThreads.Store(d.thread, &agentLoop{})
				defer d.runningThreads.Delete(d.thread)
			case "checking", "wrong draft", "wrong scope":
				if err := d.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
					props := map[string]any{"phase": why}
					if why == "wrong draft" {
						props = map[string]any{"remoteId": strings.Repeat("a", 32)}
					}
					if why == "wrong scope" {
						wid := strings.Repeat("b", 64)
						if _, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMWorkspace, ID: wid, Properties: map[string]any{"thread": d.thread, "agent": mcpTestPackage + "/helper", "environment": "demo"}}); err != nil {
							return err
						}
						id = workerTaskID(wid, closeTestRemote)
						props = map[string]any{"thread": d.thread, "agent": mcpTestPackage + "/helper", "workspace": wid, "goal": "Test", "operation": "workspace_open", "phase": "opened", "revision": 3, "remoteId": closeTestRemote}
					}
					_, err := tx.put(substrate.PutInput{Kind: vocabulary.KindLLMTask, ID: id, Properties: props})
					return err
				}); err != nil {
					t.Fatal(err)
				}
				record, err := d.Get(ctx, vocabulary.KindLLMTask, id)
				if err != nil {
					t.Fatal(err)
				}
				version = record.Version
			}
			if err := d.CloseAgentWorkspace(ctx, substrate.ActorPerson, id, version); err == nil || d.calls.Load() != 0 {
				t.Fatalf("unsafe disposal: %v", err)
			}
		})
	}
}
