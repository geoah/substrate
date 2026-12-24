package engine

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func reviewedConnection(t *testing.T, ds *dataset) string {
	t.Helper()
	r, err := ds.Get(t.Context(), vocabulary.KindLLMMCPServer, "demo")
	if err != nil {
		t.Fatal(err)
	}
	binding, _ := r.Properties["grantBinding"].(string)
	if binding == "" {
		t.Fatal("managed connection missing its grant binding")
	}
	return binding
}

func provisionRecipe(t *testing.T) (*dataset, *fakeLLM, *atomic.Int32) {
	t.Helper()
	ds, fake, _ := provisionMCPAgent(t)
	var calls atomic.Int32
	mountTestSandbox(t, ds, mcp.Tool{Name: "run_script", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
		calls.Add(1)
		if strings.Contains(string(raw), "_scope") {
			t.Error("disposable script received private scope")
		}
		return map[string]any{"output": "450 g", "exitCode": 0, "truncated": false}, nil
	}})
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
		"label": "Kitchen", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "kitchen", Properties: map[string]any{
		"binding": reviewedConnection(t, ds), "provider": "demo", "agent": mcpTestPackage + "/helper", "tools": []any{"run_script"}, "automatic": []any{"run_script"},
	}}); err != nil {
		t.Fatal(err)
	}
	return ds, fake, &calls
}

func TestEnvironmentOrdinaryChat(t *testing.T) {
	ds, fake, calls := provisionRecipe(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	script := fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", `{"script":"echo $((150 * 3)) g"}`}}}
	fake.script("mcp", script, fakeTurn{content: "450 g"}, script, fakeTurn{content: "450 g"}, script, fakeTurn{content: "Waiting"}, fakeTurn{content: "Revoked"})
	in := substrate.ChatInput{Message: "Triple my recipe", MessageID: "recipe1", Autonomy: "auto"}
	first, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 || len(approvalsOf(t, ds, first.Thread)) != 0 {
		t.Fatalf("automatic script did not run once: %+v", threadMessages(t, ds, first.Thread))
	}
	in.Autonomy = "ask"
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil); !errors.Is(err, substrate.ErrMessageIDTaken) {
		t.Fatalf("changed retry: %v", err)
	}
	in = substrate.ChatInput{Message: "Check again", Thread: first.Thread}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil); err != nil {
		t.Fatal(err)
	}
	rows := func(kind string, n int) []*erow {
		t.Helper()
		r, err := ds.liveRowsOf(ctx, kind)
		if err != nil || len(r) != n {
			t.Fatalf("%s: got %d, want %d: %v; messages %v", kind, len(r), n, err, threadMessages(t, ds, first.Thread))
		}
		return r
	}
	w := rows(vocabulary.KindLLMWorkspace, 1)[0]
	if propRefID(w.Props["thread"]) != first.Thread || propRefID(w.Props["environment"]) != "demo" {
		t.Fatalf("wrong workspace: %v", w.Props)
	}
	for _, task := range rows(vocabulary.KindLLMTask, 2) {
		if propRefID(task.Props["workspace"]) != w.ID || propString(task, "phase") != "completed" {
			t.Fatal(task.Props)
		}
	}
	for _, art := range rows(vocabulary.KindLLMArtifact, 2) {
		if propString(art, "output") != "450 g" || propRefID(art.Props["task"]) == "" {
			t.Fatal(art.Props)
		}
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeThread, first.Thread, substrate.PatchInput{Properties: map[string]any{"autonomy": "ask"}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("direct change: %v", err)
	}
	in.Autonomy = "read"
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil); err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, first.Thread)
	if len(cards) != 1 || calls.Load() != 2 {
		t.Fatalf("read mode: %d cards, %d calls", len(cards), calls.Load())
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "kitchen", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "revoked grant refusal", func() bool { return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalFailed })
	if calls.Load() != 2 {
		t.Fatal("revoked operation ran")
	}
}

func TestAutonomyAppContinuationNeedsApproval(t *testing.T) {
	ds, fake, calls := provisionRecipe(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	fake.script("mcp", fakeTurn{content: "Ready."}, fakeTurn{calls: []fakeCall{{"mcp_demo_run_script", `{"script":"echo 450"}`}}}, fakeTurn{content: "Waiting."})
	first, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Message: "Plan dinner", Autonomy: "auto"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := ds.MintToken(ctx, substrate.MintTokenInput{Label: "recipe", ClientID: "https://recipe.example.test/client.json", ClientName: "recipe"})
	if err != nil {
		t.Fatal(err)
	}
	// Even if the turn carries just the token and its person, as on a
	// resumed turn, the app cannot spend the person's standing consent.
	app := substrate.WithPrincipal(ctx, token.ID)
	if _, err := ds.ChatAgent(app, substrate.ActorPerson, agent, substrate.ChatInput{Thread: first.Thread, Message: "Change review", Autonomy: "auto"}, nil); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("full-access app chose tool review: %v", err)
	}
	for _, tc := range []struct {
		kind, id string
		props    map[string]any
	}{
		{vocabulary.KindLLMMCPServer, "demo", map[string]any{"requireGrant": true}},
		{vocabulary.KindLLMEnvironment, "demo", map[string]any{"enabled": false}},
		{vocabulary.KindLLMGrant, "kitchen", map[string]any{"binding": reviewedConnection(t, ds), "automatic": []any{}}},
	} {
		if _, err := ds.Patch(app, substrate.ActorPerson, tc.kind, tc.id, substrate.PatchInput{Properties: tc.props}); !errors.Is(err, substrate.ErrForbidden) {
			t.Fatalf("app changed %s: %v", tc.kind, err)
		}
		if tc.kind != vocabulary.KindLLMMCPServer {
			if _, err := ds.Delete(app, substrate.ActorPerson, tc.kind, tc.id, substrate.DeleteInput{}); !errors.Is(err, substrate.ErrForbidden) {
				t.Fatalf("app deleted %s: %v", tc.kind, err)
			}
		}
	}
	if _, err := ds.ChatAgent(app, substrate.ActorPerson, agent, substrate.ChatInput{Thread: first.Thread, Message: "Calculate quantities"}, nil); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 0 || len(approvalsOf(t, ds, first.Thread)) != 1 {
		t.Fatalf("app used the owner's consent: %v", threadMessages(t, ds, first.Thread))
	}
	card := approvalsOf(t, ds, first.Thread)[0]
	if _, err := ds.Patch(app, substrate.ActorPerson, vocabulary.KindLLMApproval, card.ID, substrate.PatchInput{Properties: map[string]any{propApprovalState: approvalApproved}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("app decided its own approval: %v", err)
	}
	scoped := substrate.WithScopes(ctx, []string{"agents:" + agent})
	scoped = substrate.WithDecision(scoped, vocabulary.RecordPath(vocabulary.KindLLMApproval, card.ID))
	if _, err := ds.Patch(scoped, substrate.AppActor("recipe.example.test"), vocabulary.KindLLMApproval, card.ID, substrate.PatchInput{Properties: map[string]any{propApprovalState: approvalApproved}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("scoped app decided a sandbox approval: %v", err)
	}
}

func TestEnvironmentOwnerBoundaries(t *testing.T) {
	ds, _, _ := provisionRecipe(t)
	ctx := t.Context()
	patch := func(kind, id string, props map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, kind, id, substrate.PatchInput{Properties: props})
		return err
	}
	if err := patch(vocabulary.KindLLMGrant, "kitchen", map[string]any{"binding": reviewedConnection(t, ds), "automatic": []any{"workspace_publish"}}); err == nil {
		t.Fatal("enabled automatic publication")
	}
	if err := patch(vocabulary.KindLLMEnvironment, "demo", map[string]any{"lifecycle": "persistent"}); err == nil {
		t.Fatal("enabled an unimplemented host")
	}
	if _, err := ds.Patch(ctx, substrate.Actor("agent:~:test:helper"), vocabulary.KindLLMGrant, "kitchen", substrate.PatchInput{Properties: map[string]any{"tools": []any{"workspace_publish"}}}); err == nil {
		t.Fatal("agent widened own access")
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "recipe"}
	ctx = substrate.WithOnBehalfOf(ctx, substrate.ActorPerson)
	live := func() bool { _, _, err := l.liveMCPTool(ctx, "demo", "run_script"); return err == nil }
	if !live() {
		t.Fatal("registered tool missing")
	}
	previous := reviewedConnection(t, ds)
	server, err := ds.Get(ctx, vocabulary.KindLLMMCPServer, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if err := patch(vocabulary.KindLLMMCPServer, "demo", map[string]any{"url": "https://moved.example.test/mcp"}); err != nil {
		t.Fatal(err)
	}
	if live() {
		t.Fatal("changed connection inherited the grant")
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "kitchen", substrate.PatchInput{Labels: map[string]any{"owner/menu": "dinner"}}); err != nil || live() {
		t.Fatalf("unrelated patch revived grant or failed: %v", err)
	}
	if err := patch(vocabulary.KindLLMGrant, "kitchen", map[string]any{"binding": previous, "tools": []any{"run_script"}}); !errors.Is(err, substrate.ErrConflict) || live() {
		t.Fatalf("renewal with old destination: %v", err)
	}
	if err := patch(vocabulary.KindLLMMCPServer, "demo", map[string]any{"url": server.Properties["url"]}); err != nil {
		t.Fatal(err)
	}
	if previous == reviewedConnection(t, ds) || live() {
		t.Fatal("reverting the URL restored an old grant")
	}
	if err := patch(vocabulary.KindLLMMCPServer, "demo", map[string]any{"grantBinding": previous}); err == nil || live() {
		t.Fatalf("caller could replay a prior binding: %v", err)
	}
	if err := patch(vocabulary.KindLLMMCPServer, "demo", map[string]any{"authToken": "replacement"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, "demo"); err != nil || live() {
		t.Fatalf("reconnecting without a new grant: %v", err)
	}
	if err := patch(vocabulary.KindLLMGrant, "kitchen", map[string]any{"binding": reviewedConnection(t, ds)}); err != nil || !live() {
		t.Fatalf("explicit renewal: %v", err)
	}
}

func TestConnectionGrantBindingChangesWithConsent(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"requireGrant": true})
	original := reviewedConnection(t, ds)
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"label": "Updated", "authToken": "mcp-secret-token-xyz"})
	if reviewedConnection(t, ds) != original {
		t.Fatal("renaming or re-pasting the same token invalidated access")
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"authToken": "replacement"})
	if reviewedConnection(t, ds) == original {
		t.Fatal("replacing a token preserved the old grant")
	}
	refresh := func(consent, token string) string {
		t.Helper()
		if err := ds.patchTestMCPServer(t.Context(), ref, map[string]any{
			"oauthSession":     map[string]any{"grantId": consent},
			"oauthAccessToken": token,
		}); err != nil {
			t.Fatal(err)
		}
		return reviewedConnection(t, ds)
	}
	first := refresh("one", "first")
	if refresh("one", "second") != first || refresh("two", "third") == first {
		t.Fatal("routine refresh should preserve access and a new consent should invalidate it")
	}
}

func TestAutonomyHoldsNativeRead(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	mustPatchInternal(t, ds, kindAgent, mcpTestPackage+"/helper", map[string]any{
		"tools":       []any{map[string]any{"function": vocabulary.HostFunctionQuery}},
		"permissions": map[string]any{"reads": map[string]any{"kinds": []any{vocabulary.KindLLMMCPServer}, "budgets": map[string]any{"calls": 2, "rows": 10}}},
	})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"query", `{"first":5}`}, {"query", `{"first":3}`}}}, fakeTurn{content: "Waiting."}, fakeTurn{content: "Found it."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Show me the connections", Autonomy: "ask"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 2 || intFrom(cards[0].Props["readShare"]) != 5 || intFrom(cards[1].Props["readShare"]) != 5 {
		t.Fatalf("query was not held: %v", threadMessages(t, ds, res.Thread))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approved native read", func() bool { return len(decidedRows(t, ds, res.Thread)) > 0 })
	row := approvalRow(t, ds, cards[0].ID)
	if row.States[propApprovalState] != approvalDone || !strings.Contains(toolJSON(row.Props["output"]), "demo") {
		t.Fatal(row.Props)
	}
}

func TestConnectionGrantWithoutEnvironment(t *testing.T) {
	ds, fake, calls := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMMCPServer, "demo", substrate.PatchInput{Properties: map[string]any{"requireGrant": true}}); err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(agent)
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "own"}
	live := func(name string) bool { _, _, err := l.liveMCPTool(ctx, "demo", name); return err == nil }
	if live("list_issues") {
		t.Fatal("tool available without a grant")
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "support", Properties: map[string]any{
		"binding": reviewedConnection(t, ds), "provider": "demo", "agent": agent, "tools": []any{"list_issues"},
	}}); err != nil {
		t.Fatal(err)
	}
	if !live("list_issues") || live("create_issue") {
		t.Fatal("wrong granted tools")
	}
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_list_issues", `{}`}}}, fakeTurn{content: "Waiting"}, fakeTurn{content: "Done"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Message: "List issues", Autonomy: "ask"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 {
		t.Fatalf("read not held: %v", threadMessages(t, ds, res.Thread))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "connection read", func() bool { return len(decidedRows(t, ds, res.Thread)) > 0 })
	out := toolJSON(approvalRow(t, ds, cards[0].ID).Props["output"])
	if !strings.Contains(out, "ran list_issues") || strings.Contains(out, "mcp-secret-token-xyz") || calls.Load() != 0 {
		t.Fatal("wrong result or credentials in output")
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "support", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if live("list_issues") {
		t.Fatal("revoked tool remained available")
	}
}

func TestEnvironmentTaskReceipts(t *testing.T) {
	ds, _, _ := provisionRecipe(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: "planning"}
	record := func(op, content string) {
		t.Helper()
		if err := l.recordWorkspace(ctx, row, op, map[string]any{"task": "plan", "goal": "Scale the menu"}, content); err != nil {
			t.Fatal(err)
		}
	}
	record("workspace_open", `{"task":"plan","revision":1,"phase":"active"}`)
	record("workspace_checkpoint", `{"revision":2,"completed":"Scaled","next":"Check units","phase":"active"}`)
	record("workspace_check", `{"revision":3,"verified":true,"exitCode":0,"output":"Matches"}`)
	record("workspace_checkpoint", `{"revision":2,"completed":"Stale","phase":"active"}`)
	tasks, err := l.threadTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0]["phase"] != "checked" || tasks[0]["completed"] != "Scaled" || tasks[0]["artifact"] != "Matches" {
		t.Fatalf("checkpoint: %v, %v", tasks, err)
	}
	record("workspace_check", `{"revision":4,"running":true,"task":"plan"}`)
	record("workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":3,"verified":true},"lastCheck":{"output":"stale","exitCode":0}}`)
	tasks, err = l.threadTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0]["phase"] != "checking" || tasks[0]["artifact"] != nil {
		t.Fatalf("pending check: %v %v", tasks, err)
	}
	record("workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":4,"verified":true},"lastCheck":{"output":"verified","exitCode":0}}`)
	record("workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":4,"verified":true},"lastCheck":{"output":"duplicate","exitCode":1}}`)
	tasks, err = l.threadTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0]["phase"] != "checked" || tasks[0]["artifact"] != "verified" {
		t.Fatalf("settled check: %v %v", tasks, err)
	}
	// The result stays when the check no longer counts.
	record("workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":4,"verified":false},"lastCheck":{"output":"duplicate","exitCode":1}}`)
	tasks, err = l.threadTasks(ctx)
	if err != nil || len(tasks) != 1 || tasks[0]["phase"] != "edited" || tasks[0]["artifact"] != "verified" {
		t.Fatalf("a check that no longer counts: %v %v", tasks, err)
	}
	record("run_script", `{"output":"No status"}`)
	tasks, err = l.threadTasks(ctx)
	if err != nil || len(tasks) != 2 || tasks[0]["phase"] != "unknown" {
		t.Fatalf("unknown exit: %v %v", tasks, err)
	}
	record("run_script", toolJSON(map[string]any{"exitCode": 7, "output": strings.Repeat("x", 5000)}))
	tasks, err = l.threadTasks(ctx)
	if err != nil || len(tasks) != 3 || tasks[0]["truncated"] != true || tasks[0]["exitCode"] != 7 || len(tasks[0]["artifact"].(string)) != 4096 {
		t.Fatalf("lost partial result or exit status: %v %v", tasks, err)
	}
}

func TestEnvironmentTaskExecReceipts(t *testing.T) {
	ds, _, _ := provisionRecipe(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, actor: substrate.Actor(ag.Actor()), threadID: "coding"}

	if err := l.recordWorkspace(ctx, row, "workspace_open", map[string]any{"task": "plan", "goal": "Fix build"}, `{"task":"plan","revision":1,"phase":"active"}`); err != nil {
		t.Fatal(err)
	}
	if err := l.recordWorkspace(ctx, row, "workspace_check", map[string]any{"task": "plan", "revision": 2}, `{"revision":2,"verified":true,"exitCode":0,"output":"Matches"}`); err != nil {
		t.Fatal(err)
	}

	// Foreground workspace_exec records its own command task without changing the working copy task phase.
	if err := l.recordWorkspace(ctx, row, "workspace_exec", map[string]any{"task": "plan", "revision": 2, "command": "go version"}, `{"revision":3,"exitCode":0,"output":"go1.25"}`); err != nil {
		t.Fatal(err)
	}
	// Background workspace_exec records pending "checking", ignores stale status, and settles from lastExec.
	if err := l.recordWorkspace(ctx, row, "workspace_exec", map[string]any{"task": "plan", "revision": 3, "command": "go test ./...", "background": true}, `{"task":"plan","revision":4,"running":true}`); err != nil {
		t.Fatal(err)
	}
	if err := l.recordWorkspace(ctx, row, "workspace_status", map[string]any{}, `{"checkRunning":false,"checkpoint":{"task":"plan","revision":3,"verified":true},"lastExec":{"exitCode":0,"output":"stale"}}`); err != nil {
		t.Fatal(err)
	}
	tasks, err := l.threadTasks(ctx)
	if err != nil || len(tasks) != 3 {
		t.Fatalf("expected 3 tasks (open, fg exec, bg exec), got %v %v", tasks, err)
	}
	findOpPhase := func(op, wantPhase string) map[string]any {
		for _, item := range tasks {
			if item["operation"] == op && item["phase"] == wantPhase {
				return item
			}
		}
		return nil
	}
	if findOpPhase("workspace_open", "checked") == nil || findOpPhase("workspace_exec", "completed") == nil || findOpPhase("workspace_exec", "checking") == nil {
		t.Fatalf("unexpected task states before settle: %+v", tasks)
	}

	if err := l.recordWorkspace(ctx, row, "workspace_status", map[string]any{}, `{"checkRunning":false,"checkpoint":{"task":"plan","revision":4,"verified":true,"expiresAt":"2031-06-13T11:00:00Z"},"lastExec":{"exitCode":2,"output":"exec failed"}}`); err != nil {
		t.Fatal(err)
	}
	tasks, err = l.threadTasks(ctx)
	if err != nil || len(tasks) != 3 {
		t.Fatalf("after settle: %v %v", tasks, err)
	}
	rows, err := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range rows {
		if propString(task, "operation") == "workspace_open" && (intFrom(task.Props["revision"]) != 4 || !strings.HasPrefix(propString(task, "expiresAt"), "2031-06-13T11:00:00")) {
			t.Fatalf("stale working copy: %v", task.Props)
		}
	}
	scope, err := l.workerScope(ctx, row)
	if err != nil {
		t.Fatal(err)
	}
	draftID := workerTaskID(workerWorkspaceID(scope), "plan")
	failedExec := findOpPhase("workspace_exec", "failed")
	draftTask := findOpPhase("workspace_open", "checked")
	if draftTask == nil || failedExec == nil || failedExec["artifact"] != "exec failed" || failedExec["exitCode"] != 2 || failedExec["goal"] != "Run a command in the workspace" {
		t.Fatalf("unexpected settled exec/draft tasks: %+v", tasks)
	}

	// A command that kept what it changed edited the draft, in the foreground
	// as in the background, also after a check or a publication.
	for _, c := range []struct{ name, op, content, phase string }{
		{"an edit by a command", "workspace_exec", `{"revision":5,"exitCode":0,"output":"formatted","phase":"edited"}`, "edited"},
		{"a check", "workspace_check", `{"revision":6,"verified":true,"exitCode":0,"output":"ok"}`, "checked"},
		{"a command in the background", "workspace_exec", `{"task":"plan","revision":7,"running":true}`, "checked"},
		{"its edit", "workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":7,"phase":"edited","verified":false},"lastExec":{"exitCode":0,"output":"generated"}}`, "edited"},
		{"a publication", "workspace_publish", `{"revision":8,"url":"https://github.com/team/project/pull/1","number":1}`, "published"},
		{"a command after it", "workspace_exec", `{"revision":9,"exitCode":0,"output":"ok"}`, "published"},
		{"an edit after it", "workspace_exec", `{"revision":10,"exitCode":0,"output":"formatted","phase":"edited"}`, "edited"},
		// A check stops counting at the worker without a call from here.
		{"a check of that", "workspace_check", `{"revision":11,"verified":true,"exitCode":0,"output":"ok"}`, "checked"},
		{"a late look at its start", "workspace_status", `{"checkRunning":true,"checkpoint":{"task":"plan","revision":11,"phase":"check interrupted or in progress","verified":false}}`, "checked"},
		{"a look at an earlier revision", "workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":10,"phase":"edited","verified":false}}`, "checked"},
		{"a look at a draft that counts", "workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":11,"phase":"verified","verified":true}}`, "checked"},
		{"other settings", "workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":11,"phase":"edited","verified":false}}`, "edited"},
		{"another check", "workspace_check", `{"revision":12,"verified":true,"exitCode":0,"output":"ok"}`, "checked"},
		{"other settings while a command runs", "workspace_status", `{"checkRunning":true,"checkpoint":{"task":"plan","revision":12,"phase":"edited","verified":false}}`, "edited"},
		{"another publication", "workspace_publish", `{"revision":13,"url":"https://github.com/team/project/pull/1","number":1}`, "published"},
		{"a look after it", "workspace_status", `{"checkRunning":false,"checkpoint":{"task":"plan","revision":13,"phase":"published","verified":false}}`, "published"},
	} {
		// The answer says where the draft is. A call may name an earlier revision.
		if err := l.recordWorkspace(ctx, row, c.op, map[string]any{"task": "plan", "revision": 1}, c.content); err != nil {
			t.Fatal(err)
		}
		if tasks, err = l.threadTasks(ctx); err != nil {
			t.Fatal(err)
		}
		if findOpPhase("workspace_open", c.phase) == nil {
			t.Fatalf("after %s the draft is not %s: %+v", c.name, c.phase, tasks)
		}
		var said struct{ Revision int }
		_ = json.Unmarshal([]byte(c.content), &said)
		draft, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMTask, ID: draftID})
		if err != nil || said.Revision > 0 && intFrom(draft.Props["revision"]) != said.Revision {
			t.Fatalf("after %s the draft is at %v, %v", c.name, draft.Props["revision"], err)
		}
	}

	// An answer that comes late does not bring back a draft that is gone.
	for _, gone := range []string{draftClosed, draftMerged} {
		ref := eref{Kind: vocabulary.KindLLMTask, ID: draftID}
		if err := ds.runRecordTx(ctx, l.actor, exemptConversation, func(tx *txn) error {
			_, err := tx.patch(ref, substrate.PatchInput{Properties: map[string]any{"phase": gone}})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := l.recordWorkspace(ctx, row, "workspace_exec", map[string]any{"task": "plan"}, `{"revision":14,"exitCode":0,"output":"late","phase":"edited"}`); err != nil {
			t.Fatal(err)
		}
		if draft, err := ds.loadRowDB(ctx, ref); err != nil || propString(draft, "phase") != gone {
			t.Fatalf("a %s draft is now %v, %v", gone, draft.Props["phase"], err)
		}
	}
}

func TestAutonomyResumedChild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	ds, fake := openAgentDataset(t)
	const pkg = "askers.test.dev/askers"
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "leadllm",
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-leadllm"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "lead", map[string]any{
			"description": "delegates to the poller", "prompt": "You delegate.",
			"provider": "leadllm", "model": "lead", "subagents": []any{crewPackage + "/poller"},
			"permissions": map[string]any{"writes": []any{vocabulary.KindLLMInteraction}},
		}),
	}); err != nil {
		t.Fatalf("install the lead: %v", err)
	}
	fake.script("lead",
		fakeTurn{calls: []fakeCall{{"poller", `{"input":"ask them which color"}`}}},
		fakeTurn{content: "my helper has a question for you."},
	)
	fake.script("askm", fakeTurn{calls: []fakeCall{{"ask", askArgs}}}, fakeTurn{content: "asked."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/lead", substrate.ChatInput{Autonomy: "read", Message: "pick a color", MessageID: "m0"}, nil)
	if err != nil {
		t.Fatalf("the lead's turn: %v", err)
	}
	interaction := onlyInteraction(t, ds)
	sub := storedReferencePath(interaction.Properties["thread"])
	_, subThread, _ := vocabulary.SplitRecordPath(sub)
	if subThread == "" || subThread == res.Thread {
		t.Fatalf("the question's thread = %q, want the sub-agent's own", sub)
	}

	if _, err := ds.Patch(ctx, substrate.ActorPerson, typeThread, subThread, substrate.PatchInput{Properties: map[string]any{threadRelPare: "another"}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("redirected a child's approvals: %v", err)
	}
	fake.script("askm", fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"save","name":"picked","goal":"Record the choice"}`}}}, fakeTurn{content: "Finished"})
	answer(t, ds, interaction)
	waitFor(t, "resumed subagent", func() bool { return len(fake.requestsOf("askm")) >= 4 })
	tasks, e := ds.liveRowsOf(ctx, vocabulary.KindLLMTask)
	if e != nil {
		t.Fatal(e)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(tasks) != 0 || len(cards) != 1 || propRefID(cards[0].Props["requestedIn"]) != subThread {
		t.Fatalf("after child resume: %d tasks, root cards %v, child cards %v", len(tasks), cards, approvalsOf(t, ds, subThread))
	}
}

func TestEnvironmentDeletionSurvivesGC(t *testing.T) {
	ds, _, _ := provisionRecipe(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "test"}
	live := func() bool { _, _, e := l.liveMCPTool(ctx, "demo", "run_script"); return e == nil }
	if !live() {
		t.Fatal("fixture missing live tool")
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "demo", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if live() {
		t.Fatal("tool available after deletion")
	}
	n, _, err := ds.gcPass(ctx)
	if err != nil || n < 1 {
		t.Fatalf("collected %d records: %v", n, err)
	}
	if live() {
		t.Fatal("old grant restored access after collection")
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMMCPServer, "demo", substrate.PatchInput{Properties: map[string]any{"requireGrant": false}}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("removing sandbox protection: %v", err)
	}
}

func TestConnectionGrantUsesLiteralRemoteName(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	name := "issues.list." + strings.Repeat("detail", 12)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	if err := ds.patchTestMCPServer(ctx, ref, map[string]any{"discoveredTools": []any{map[string]any{"name": name, "readOnlyHint": true}}}); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"requireGrant": true})
	props := map[string]any{"agent": agent, "provider": "demo", "tools": []any{name}}
	grant := substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "support", Properties: props}
	if _, err := ds.Put(ctx, substrate.ActorPerson, grant); err == nil {
		t.Fatal("grant without a reviewed connection")
	}
	props["binding"] = reviewedConnection(t, ds)
	if _, err := ds.Put(ctx, substrate.ActorPerson, grant); err != nil {
		t.Fatal(err)
	}
	fake.script("mcp", fakeTurn{calls: []fakeCall{{mcpToolName("demo", name), "{}"}}}, fakeTurn{content: "Done"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Message: "List details"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := jobToolRow(t, ds, res.Thread, "call_0"); !strings.Contains(toolJSON(got), "ran "+name) {
		t.Fatalf("wrong remote name: %v", got)
	}
}
