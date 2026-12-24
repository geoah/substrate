package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func mountTestSandbox(t *testing.T, ds *dataset, tools ...mcp.Tool) {
	t.Helper()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"preset": "sandbox"})
	worker := mcp.NewToolServer("worker", "1", tools)
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		input, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		status, output := worker.Handle(req.Context(), nil, input, req.Header.Get("MCP-Protocol-Version"))
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(output))}, nil
	})
	if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, ref.ID); err != nil {
		t.Fatal(err)
	}
}

func TestMCPWorkspaceApprovalBindsFullWorkerReview(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	const review = "Base main at a pinned SHA\n+ reviewed"
	var published atomic.Int32
	var scope atomic.Value
	handler := func(name string) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args struct {
				Scope  string `json:"_scope"`
				Offset int
				Review string
			}
			if json.Unmarshal(raw, &args) != nil || len(args.Scope) != 64 {
				t.Errorf("worker missing scope")
				return nil, io.ErrUnexpectedEOF
			}
			if scope.Load() == nil {
				scope.Store(args.Scope)
			}
			if scope.Load() != args.Scope {
				t.Error("scope changed between preview and execution")
			}
			if name == "workspace_publish" {
				if args.Review != review {
					t.Errorf("published review %q", args.Review)
				}
				published.Add(1)
				return map[string]int{"number": 1}, nil
			}
			if args.Offset == 0 {
				return map[string]any{"chunk": review[:6], "nextOffset": 6, "bytes": len(review)}, nil
			}
			return map[string]any{"chunk": review[6:], "bytes": len(review)}, nil
		}}
	}
	mountTestSandbox(t, ds, handler("workspace_diff"), handler("workspace_publish"))
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_publish", `{"task":"draft","revision":2,"title":"PR","body":"Fix","review":"forged"}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_publish", `{"task":"draft","revision":2,"title":"PR","body":"Fix"}`}}},
		fakeTurn{content: "Ready to review."}, fakeTurn{content: "Published."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Open a PR"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 || published.Load() != 0 {
		t.Fatalf("pending %d published %d", len(cards), published.Load())
	}
	args, _ := cards[0].Props["arguments"].(map[string]any)
	if args["review"] != review || args["_scope"] != nil {
		t.Fatal("approval must carry the whole worker review and no private scope")
	}
	if err := ds.decideApprovalFromVoice(ctx, substrate.ActorPerson, cards[0].ID, true); err == nil {
		t.Fatal("voice approved a diff")
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "reviewed pull request", func() bool { return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalDone })
	if published.Load() != 1 {
		t.Fatal("approved patch did not publish once")
	}
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	loop := agentLoop{ds: ds, ag: ag, threadID: "other"}
	other, err := loop.workerScope(ctx, row)
	if err != nil || other == scope.Load() {
		t.Fatal("different conversation shared workspace")
	}
	if _, err := loop.workerScope(t.Context(), row); err == nil {
		t.Fatal("personless job accessed workspace")
	}
	if strings.Contains(toolJSON(fake.requestsOf("mcp")), scope.Load().(string)) {
		t.Fatal("private scope in model input")
	}
}

// A publication is not put to the person while something runs on its draft: the
// worker would refuse the approved call, and the review is not final.
func TestNoPublicationIsAskedForWhileItsDraftIsBusy(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const review = "Verified false\nCheck output SHA-256 \n"
	var busy atomic.Bool
	busy.Store(true)
	tool := func(name string, run func() any) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) { return run(), nil }}
	}
	mountTestSandbox(t, ds,
		tool("workspace_diff", func() any {
			page := map[string]any{"chunk": review, "bytes": len(review)}
			if busy.Load() {
				page["running"] = true
			}
			return page
		}),
		tool("workspace_publish", func() any { return map[string]int{"number": 1} }))
	publish := fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_publish", `{"task":"draft","revision":2,"title":"PR","body":"Not checked"}`}}}
	fake.script("mcp", publish, fakeTurn{content: "It still runs."})
	in := substrate.ChatInput{Message: "Open a PR"}
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", in, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cards := approvalsOf(t, ds, res.Thread); len(cards) != 0 {
		t.Fatalf("asked %d times for a draft that is busy", len(cards))
	}
	told := fake.requestsOf("mcp")
	if last := toolJSON(told[len(told)-1:]); !strings.Contains(last, "still running on this draft") || !strings.Contains(last, "workspace_cancel") {
		t.Fatalf("the model was not told why: %.600s", last)
	}

	busy.Store(false)
	fake.script("mcp", publish, fakeTurn{content: "Ready to review."})
	in.Thread, in.Message = res.Thread, "Stop the check and open it"
	if _, err = ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", in, nil); err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 {
		t.Fatalf("%d cards for a draft at rest", len(cards))
	}
	if args, _ := cards[0].Props["arguments"].(map[string]any); args["review"] != review {
		t.Fatalf("the card shows %+v", args)
	}
}

// The worker has no review of a draft without changes, and the model is told so.
func TestADraftWithoutChangesAsksForNoPullRequest(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	tool := func(name string, err error) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) { return map[string]int{"number": 1}, err }}
	}
	mountTestSandbox(t, ds, tool("workspace_diff", agentgithub.ErrNoChanges), tool("workspace_publish", nil))
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_publish", `{"task":"draft","revision":2,"title":"PR","body":"Nothing"}`}}},
		fakeTurn{content: "Nothing to open."})
	res, err := ds.ChatAgent(substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson), substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "Open a PR"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cards := approvalsOf(t, ds, res.Thread); len(cards) != 0 {
		t.Fatalf("%d cards for a draft without changes", len(cards))
	}
	told := fake.requestsOf("mcp")
	if last := lastSent(told[len(told)-1]); !strings.Contains(last, "this draft has no changes") || !strings.Contains(last, "keep=true") {
		t.Fatalf("the model was told %s", last)
	}
}

// A publication and its recovery bring whole files for this server to publish,
// more than one answer of the connection may otherwise be.
func TestAPublicationMayBeLargerThanWhatAModelReads(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const limit = 300 << 10
	answer := map[string]int{"workspace_publish": 2 << 20, "workspace_ci": 2 << 20, "workspace_read": limit + 1<<10}
	var tools []mcp.Tool
	for name, size := range answer {
		tools = append(tools, mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return mcp.LargeResult{Value: map[string]any{"pullRequest": map[string]int{"number": 1}, "files": strings.Repeat("p", size)}}, nil
		}})
	}
	mountTestSandbox(t, ds, tools...)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"policy": map[string]any{"mode": "readwrite", "maxResultBytes": limit}})
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	loop := &agentLoop{ds: ds, ag: ag, threadID: "chat"}
	for name, size := range answer {
		content, failure, ok := loop.invokeRawMCPTool(ctx, row, &resolvedMCPTool{remoteName: name}, map[string]any{"task": "draft"})
		switch {
		case name == "workspace_read":
			if ok || !strings.Contains(failure, "response exceeded") {
				t.Errorf("%s passed the connection's limit: %v, %.200s", name, ok, failure)
			}
		case !ok || len(content) < size || !json.Valid([]byte(content)):
			t.Errorf("%s: %v, %d bytes, %.200s", name, ok, len(content), failure)
		}
	}
}

// Under a low cap on tool results the part of a guide that came along is named,
// and the call keeps its own answer. Another server's guide is data like any.
func TestAGuideGivesWayToTheResultCap(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	chunk, rules := strings.Repeat("package a\n", 50), strings.Repeat("A rule.\n", 500)
	mountTestSandbox(t, ds, mcp.Tool{
		Name: "workspace_read", Input: map[string]any{"type": "object"}, Hints: mcp.Hints{ReadOnly: true},
		Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
			return map[string]any{"chunk": chunk, "guide": map[string]any{"path": "AGENTS.md", "startLine": 7, "endLine": 506, "text": rules}}, nil
		},
	})
	read := func(limit int) string {
		t.Helper()
		mustPatchInternal(t, ds, kindAgent, agent, map[string]any{"budgets": map[string]any{"maxToolResultBytes": limit}})
		ag, err := ds.registry().ResolveAgent(agent)
		if err != nil {
			t.Fatal(err)
		}
		loop := &agentLoop{ds: ds, ag: ag, threadID: "chat"}
		if err := loop.buildTools(ctx); err != nil {
			t.Fatal(err)
		}
		out, ok := loop.dispatchMCPTool(ctx, &toolRun{}, loop.byName["mcp_demo_workspace_read"].mcp, nil)
		if !ok || len(out) > limit {
			t.Fatalf("a read under a cap of %d answers %d bytes: %.300s", limit, len(out), out)
		}
		return out
	}
	answer := func(out string) (chunk string, guide map[string]any) {
		t.Helper()
		var result struct{ Output string }
		var body struct {
			Chunk string
			Guide map[string]any
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil {
			t.Fatal(err)
		}
		_, inner, _ := strings.Cut(result.Output, "\n")
		if err := json.Unmarshal([]byte(strings.TrimSuffix(inner, "\n</mcp-tool-result>")), &body); err != nil {
			t.Fatalf("the answer was cut: %v in %.300s", err, out)
		}
		return body.Chunk, body.Guide
	}
	if own, guide := answer(read(16 << 10)); own != chunk || guide["text"] != rules || guide["note"] != nil {
		t.Errorf("an answer with room came as %d bytes with %.300v", len(own), guide)
	}
	own, guide := answer(read(2 << 10))
	note, _ := guide["note"].(string)
	if own != chunk || guide["path"] != "AGENTS.md" || guide["startLine"] != 7.0 || guide["endLine"] != 506.0 || guide["text"] != nil || !strings.Contains(note, "left out") {
		t.Errorf("a capped answer came as %d bytes with %.300v", len(own), guide)
	}
	// An answer that is over the cap by itself is cut behind the name.
	chunk = strings.Repeat("package a\n", 400)
	for _, limit := range []int{2 << 10, 1 << 10} {
		var cut struct{ Head string }
		out := read(limit)
		if err := json.Unmarshal([]byte(out), &cut); err != nil {
			t.Fatal(err)
		}
		_, inner, _ := strings.Cut(cut.Head, "\n")
		if guide := guideIn(inner); guide == nil || guide.Path != "AGENTS.md" || guide.StartLine != 7 || guide.EndLine != 506 {
			t.Errorf("under a cap of %d the answer names no guide: %s", limit, out)
		}
	}

	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{"preset": nil})
	if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, "demo"); err != nil {
		t.Fatal(err)
	}
	if out := read(2 << 10); strings.Contains(out, "left out") || !strings.Contains(out, `"truncated":true`) {
		t.Errorf("another server's guide was named: %.300s", out)
	}
}

func TestRepositoryImageGrantsAndReview(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	var reads, runs atomic.Int32
	tool := func(name string, n *atomic.Int32) mcp.Tool {
		return mcp.Tool{Name: name, Hints: mcp.Hints{ReadOnly: true}, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var a struct {
				Scope string `json:"_scope"`
			}
			if json.Unmarshal(raw, &a) != nil || len(a.Scope) != 64 {
				t.Error("missing scope")
			}
			n.Add(1)
			return map[string]any{"exitCode": 0, "output": "match"}, nil
		}}
	}
	mountTestSandbox(t, ds, tool("workspace_source", &reads), tool("workspace_run", &runs), tool("workspace_cloud", &runs))
	ag, err := ds.registry().ResolveAgent(agent)
	if err != nil {
		t.Fatal(err)
	}
	loop := agentLoop{ds: ds, ag: ag}
	for _, name := range []string{"workspace_source", "workspace_run", "workspace_cloud"} {
		if _, _, err := loop.liveMCPTool(ctx, "demo", name); err == nil {
			t.Fatal("unmanaged server gained source access")
		}
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
		"label": "Code", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "code", Properties: map[string]any{
		"binding": reviewedConnection(t, ds), "provider": "demo", "agent": agent, "tools": []any{"workspace_source", "workspace_run", "workspace_cloud"},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "code", substrate.PatchInput{Properties: map[string]any{
		"binding": reviewedConnection(t, ds), "automatic": []any{"workspace_run"},
	}}); err == nil {
		t.Fatal("granted automatic source execution")
	}
	_, cloud, err := loop.liveMCPTool(ctx, "demo", "workspace_cloud")
	if err != nil || cloud.approval != vocabulary.FunctionApprovalRequired || cloud.automatic {
		t.Fatal("cloud access bypassed review", err)
	}
	// A managed cloud-only environment still needs an explicit grant and
	// a separate review. It cannot use the worker's repository image.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironmentProvider, ID: "cloud", Properties: map[string]any{
		"label": "Cloud", "runtime": "docker", "enabled": true, "connections": []any{"demo"},
	}}); err != nil {
		t.Fatal(err)
	}
	patch := func(props map[string]any) {
		t.Helper()
		if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "demo", substrate.PatchInput{Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	patch(map[string]any{"environmentProvider": "cloud", "runtime": "docker"})
	if _, tool, err := loop.liveMCPTool(ctx, "demo", "workspace_cloud"); err != nil || tool.approval != vocabulary.FunctionApprovalRequired || tool.automatic {
		t.Fatal("managed cloud lookup lost individual review", err)
	}
	for _, name := range []string{"workspace_source", "workspace_run"} {
		if _, _, err := loop.liveMCPTool(ctx, "demo", name); err == nil {
			t.Fatal("cloud-only environment gained access to repository image")
		}
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMCodeRepository, ID: "project", Properties: map[string]any{
		"label": "Project", "repository": "example/project", "base": "main", "directory": ".",
	}}); err != nil {
		t.Fatal(err)
	}
	patch(map[string]any{"codeRepository": "project", "repository": "example/project", "base": "main", "directory": "."})
	fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_source", `{}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_run", `{"repository":"example/project","image":"pin","sha":"commit","script":"git status"}`}}},
		fakeTurn{content: "Waiting."}, fakeTurn{content: "Grant revoked."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Message: "Inspect the project", Autonomy: "auto"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 || reads.Load() != 1 || runs.Load() != 0 {
		t.Fatalf("cards %d reads %d executions %d", len(cards), reads.Load(), runs.Load())
	}
	args, _ := cards[0].Props["arguments"].(map[string]any)
	if args["image"] != "pin" || args["sha"] != "commit" || args["repository"] != "example/project" || args["script"] != "git status" || args["_scope"] != nil {
		t.Fatal("image or script missing from review")
	}
	if _, err := ds.Delete(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "code", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "revoked image approval", func() bool { return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalFailed })
	if runs.Load() != 0 {
		t.Fatal("executed after grant revocation")
	}
}

// A check in the background is reviewed as one that the chat waits for: standing
// consent covers both, and without it both wait for the owner. An app that
// writes into the person's chat has none.
func TestABackgroundCheckIsReviewedLikeAnyOther(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	var calls atomic.Int32
	mountTestSandbox(t, ds, mcp.Tool{Name: "workspace_check", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
		calls.Add(1)
		var args struct {
			Background bool
			Revision   int
		}
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		if args.Background {
			return map[string]any{"task": "first", "revision": args.Revision + 1, "running": true}, nil
		}
		return map[string]any{"task": "first", "revision": args.Revision + 1, "verified": true, "exitCode": 0}, nil
	}})
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
		"label": "Build", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "checks", Properties: map[string]any{
		"binding": reviewedConnection(t, ds), "provider": "demo", "agent": agent, "tools": []any{"workspace_check"}, "automatic": []any{"workspace_check"},
	}}); err != nil {
		t.Fatal(err)
	}
	ask := func(ctx context.Context, in substrate.ChatInput) string {
		t.Helper()
		fake.script("mcp", fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"first","revision":1}`}}},
			fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_check", `{"task":"first","revision":2,"background":true}`}}},
			fakeTurn{content: "Started."})
		in.Message = "Check the draft"
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res.Thread
	}

	thread := ask(ctx, substrate.ChatInput{Autonomy: "auto"})
	if cards := approvalsOf(t, ds, thread); len(cards) != 0 || calls.Load() != 2 {
		t.Errorf("in Auto: %d checks and %d cards, want 2 and none", calls.Load(), len(cards))
	}
	if watches := activeWatchesOf(t, ds); len(watches) != 1 || propRefID(watches[0].Props["thread"]) != thread || intFrom(watches[0].Props["revision"]) != 3 {
		t.Errorf("the background check is followed by %v, want one watch of its chat", watches)
	}

	calls.Store(0)
	asks := func(what string, ctx context.Context, in substrate.ChatInput) {
		t.Helper()
		cards := approvalsOf(t, ds, ask(ctx, in))
		if len(cards) != 2 || calls.Load() != 0 {
			t.Fatalf("%s: %d checks and %d cards, want none and 2", what, calls.Load(), len(cards))
		}
		if !slices.ContainsFunc(cards, func(card *erow) bool {
			args, _ := card.Props["arguments"].(map[string]any)
			return args["background"] == true && args["task"] == "first" && intFrom(args["revision"]) == 2
		}) {
			t.Errorf("%s: no card says that its check runs in the background", what)
		}
	}
	asks("by default", ctx, substrate.ChatInput{Autonomy: "default"})
	app, _, err := ds.MintToken(t.Context(), substrate.MintTokenInput{
		Label: "Runner", ClientID: "https://app.example/client.json", ClientName: "Runner",
	})
	if err != nil {
		t.Fatal(err)
	}
	asks("an app in the Auto chat", substrate.WithPrincipal(ctx, app.ID), substrate.ChatInput{Thread: thread})
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "checks", substrate.PatchInput{Properties: map[string]any{
		"binding": reviewedConnection(t, ds), "automatic": []any{},
	}}); err != nil {
		t.Fatal(err)
	}
	asks("in Auto without standing consent", ctx, substrate.ChatInput{Autonomy: "auto"})
}

func TestSearchAndExecRunInAutoAndConfirmIsHidden(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	var searches, execs atomic.Int32
	mountTestSandbox(t, ds,
		mcp.Tool{Name: "workspace_search", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
			searches.Add(1)
			return map[string]any{"chunk": "src/app.go:1:package app"}, nil
		}},
		mcp.Tool{Name: "workspace_exec", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			execs.Add(1)
			var args struct{ Background bool }
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			if args.Background {
				return map[string]any{"task": "first", "revision": 3, "running": true}, nil
			}
			return map[string]any{"revision": 2, "exitCode": 0, "output": "ok"}, nil
		}},
		mcp.Tool{Name: "workspace_confirm", Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
			return map[string]any{"phase": "published"}, nil
		}},
	)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
		"label": "Build", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "coding", Properties: map[string]any{
		"binding":   reviewedConnection(t, ds),
		"provider":  "demo",
		"agent":     agent,
		"tools":     []any{"workspace_search", "workspace_exec", "workspace_confirm"},
		"automatic": []any{"workspace_exec"},
	}}); err != nil {
		t.Fatal(err)
	}
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_search", `{"task":"first","revision":1,"query":"package"}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_exec", `{"task":"first","revision":1,"command":"go test"}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_exec", `{"task":"first","revision":2,"command":"go test","background":true}`}}},
		fakeTurn{content: "Waiting."},
	)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Message: "Search and run tests", Autonomy: "auto"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf("mcp")
	if len(reqs) == 0 {
		t.Fatal("missing model requests")
	}
	exposed := toolNamesSent(t, reqs[0])
	if !slices.Contains(exposed, "mcp_demo_workspace_search") || !slices.Contains(exposed, "mcp_demo_workspace_exec") {
		t.Fatalf("expected search and exec tools exposed, got %v", exposed)
	}
	if slices.Contains(exposed, "mcp_demo_workspace_confirm") {
		t.Fatalf("workspace_confirm unexpectedly exposed to model: %v", exposed)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if searches.Load() != 1 || execs.Load() != 2 || len(cards) != 0 {
		t.Fatalf("searches=%d execs=%d cards=%d, want 1, 2, 0", searches.Load(), execs.Load(), len(cards))
	}
	if watches := activeWatchesOf(t, ds); len(watches) != 1 || propString(watches[0], "kind") != watchKindSandboxExec || intFrom(watches[0].Props["revision"]) != 3 {
		t.Fatalf("the background command is followed by %v, want one watch", watches)
	}
}

// The exchange of a sandbox's worker says what it means for the call that it
// cut off. Any other connection's error stays as it is.
func TestAWorkerThatDoesNotAnswerACall(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	var refuse, elsewhere atomic.Bool
	worker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rpc struct {
			ID     any
			Method string
		}
		_ = json.NewDecoder(r.Body).Decode(&rpc)
		if rpc.Method == "tools/call" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": rpc.ID, "result": map[string]any{"protocolVersion": "2025-11-25"}})
	}))
	defer worker.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		to := worker.URL
		if refuse.Load() {
			to = gone.URL
		}
		req = req.Clone(req.Context())
		req.URL.Scheme, req.URL.Host = "http", strings.TrimPrefix(to, "http://")
		return http.DefaultTransport.RoundTrip(req)
	})
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	loop := agentLoop{ds: ds, ag: ag, threadID: "chat"}
	call := func() string {
		row := &erow{ID: "worker", Props: map[string]any{"preset": "sandbox", "url": "https://worker.example.test/mcp"}}
		if elsewhere.Load() {
			delete(row.Props, "preset")
		}
		_, text, ok := loop.invokeRawMCPTool(t.Context(), row, &resolvedMCPTool{remoteName: "run_script"}, nil)
		if ok {
			t.Fatal("a call without an answer went well")
		}
		return text
	}
	if got := call(); got != toolError(sandboxCutOff) {
		t.Errorf("a call that was cut off: %s", got)
	}
	elsewhere.Store(true)
	if got := call(); !strings.Contains(got, "HTTP 502") {
		t.Errorf("another connection: %s", got)
	}
	elsewhere.Store(false)
	refuse.Store(true)
	if got := call(); got != toolError(sandboxAway) {
		t.Errorf("a worker that is gone: %s", got)
	}
}
