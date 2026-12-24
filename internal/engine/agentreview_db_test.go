package engine

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// reviewModel is the model the shipped reviewer runs on here, as the shipped
// helper does.
const reviewModel = "claude-sonnet-5-5"

const reviewTestPackage = "kitchen.example.com/review"

// draftCall is a call a worker got: its tool, and the draft it was for.
type draftCall struct{ tool, scope string }

// reviewedDraft is a chat with Moss that opened a draft. Only Moss has a grant
// of the sandbox.
type reviewedDraft struct {
	*dataset
	ctx         context.Context
	fake        *fakeLLM
	environment string // "" in a chat that chose no sandbox
	thread      string

	mu    sync.Mutex
	calls []draftCall
}

func (d *reviewedDraft) seen() []draftCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

// scopeOf is the draft that the last call of a tool was for.
func (d *reviewedDraft) scopeOf(t *testing.T, tool string) string {
	t.Helper()
	calls := d.seen()
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].tool == tool {
			return calls[i].scope
		}
	}
	t.Fatalf("the worker got no %s, only %v", tool, calls)
	return ""
}

func (d *reviewedDraft) say(t *testing.T, message, autonomy string) {
	t.Helper()
	in := substrate.ChatInput{Thread: d.thread, Message: message, Autonomy: autonomy}
	if d.thread == "" {
		in.Environment = d.environment
	}
	res, err := d.ChatAgent(d.ctx, substrate.ActorPerson, mossID, in, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.thread = res.Thread
}

// draft is the one row of the conversation's sandbox history.
func (d *reviewedDraft) draft(t *testing.T) *erow {
	t.Helper()
	rows, err := d.liveRowsOf(d.ctx, vocabulary.KindLLMTask)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%d rows of history, %v; want the draft alone", len(rows), err)
	}
	return rows[0]
}

func openReviewedDraft(t *testing.T, environment string, granted ...any) *reviewedDraft {
	t.Helper()
	ds, fake, _ := provisionMCPAgent(t, WithRecordSeed(true))
	d := &reviewedDraft{dataset: ds, fake: fake, environment: environment, ctx: substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)}
	tool := func(name, answer string) mcp.Tool {
		return mcp.Tool{Name: name, Input: map[string]any{"type": "object"}, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args struct {
				Scope string `json:"_scope"`
			}
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			d.mu.Lock()
			d.calls = append(d.calls, draftCall{name, args.Scope})
			d.mu.Unlock()
			return json.RawMessage(answer), nil
		}}
	}
	mountTestSandbox(t, ds,
		tool("workspace_open", `{"task":"`+closeTestRemote+`","revision":3,"phase":"opened","evidence":"saved","expiresAt":"2031-06-13T10:00:00Z"}`),
		tool("workspace_status", `{"checkRunning":false,"checkpoint":{"task":"`+closeTestRemote+`","revision":4,"phase":"verified","verified":true},"lastCheck":{"exitCode":0,"output":"all passed"}}`),
		tool("workspace_diff", `{"chunk":"-Add salt.","bytes":10}`),
		tool("workspace_read", `{"chunk":"1: Boil the rice."}`),
		tool("workspace_search", `{"matches":[]}`),
		tool("workspace_edit", `{"task":"`+closeTestRemote+`","revision":5}`),
		tool("workspace_check", `{"task":"`+closeTestRemote+`","revision":6,"verified":true,"exitCode":0}`),
	)
	for _, in := range []substrate.PutInput{
		{Kind: typeProvider, ID: "anthropic", Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "demo"}},
		{Kind: vocabulary.KindLLMEnvironment, ID: "demo", Properties: map[string]any{
			"label": "Recipes", "provider": "demo", "enabled": true, "lifecycle": "ondemand",
		}},
		{Kind: vocabulary.KindLLMGrant, ID: "recipes", Properties: map[string]any{
			"provider": "demo", "agent": mossID, "tools": granted, "automatic": []any{"workspace_open"},
		}},
	} {
		if in.Kind == vocabulary.KindLLMGrant {
			in.Properties["binding"] = reviewedConnection(t, ds)
		}
		if _, err := ds.Put(d.ctx, substrate.ActorPerson, in); err != nil {
			t.Fatal(err)
		}
	}
	fake.script(mossModel, fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_open", `{"goal":"Shorten the recipe"}`}}}, fakeTurn{content: "Opened."})
	d.say(t, "Shorten the recipe", "auto")
	return d
}

// run is the thread of another agent, which opened no draft.
func (d *reviewedDraft) run(t *testing.T, agent, model string) string {
	t.Helper()
	d.fake.script(model, fakeTurn{content: "Hello."})
	res, err := d.CallAgent(d.ctx, agent, "Hello")
	if err != nil {
		t.Fatal(err)
	}
	return res.Thread
}

// reviewLoop is a run of the shipped reviewer that a thread's agent called.
func (d *reviewedDraft) reviewLoop(t *testing.T, caller string) *agentLoop {
	t.Helper()
	ag, err := d.registry().ResolveAgent(reviewerAgent)
	if err != nil {
		t.Fatal(err)
	}
	return &agentLoop{ds: d.dataset, ag: ag, threadID: "review", in: agentInvocation{root: d.thread, parent: caller, environment: d.environment}}
}

// may says whether a run holds a tool of the sandbox.
func (d *reviewedDraft) may(l *agentLoop, tool string) bool {
	_, _, err := l.liveMCPTool(d.ctx, "demo", tool)
	return err == nil
}

// A reviewer that is told of a change sees what its caller chose to quote. In
// a sandbox it reads the draft itself: the one its caller works on, with
// nothing that could change it, and without a grant of its own.
func TestAReviewReadsTheDraftOfItsCaller(t *testing.T) {
	t.Parallel()
	// An agent may open a draft without choosing a sandbox where one needs no
	// choosing.
	for name, environment := range map[string]string{"in a chosen sandbox": "demo", "in a chat that chose none": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			all := []any{"workspace_open", "workspace_status", "workspace_diff", "workspace_read", "workspace_search", "workspace_edit", "workspace_check"}
			d := openReviewedDraft(t, environment, all...)
			// A check of the draft runs in the background. The first status read after
			// it ended writes its outcome into the history, as that of the reader.
			if err := d.runRecordTx(d.ctx, substrate.ActorSystem, exemptConversation, func(tx *txn) error {
				_, err := tx.patch(eref{Kind: vocabulary.KindLLMTask, ID: d.draft(t).ID}, substrate.PatchInput{Properties: map[string]any{"phase": "checking", "revision": 4}})
				return err
			}); err != nil {
				t.Fatal(err)
			}
			before := d.draft(t)

			at := `{"task":"` + closeTestRemote + `","revision":4}`
			d.fake.script(mossModel, fakeTurn{calls: []fakeCall{{"reviewer", `{"input":"Goal: a shorter recipe."}`}}}, fakeTurn{content: "Reviewed."})
			d.fake.script(reviewModel,
				fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_status", `{}`}, {"mcp_demo_workspace_diff", at}}},
				fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_read", at}, {"mcp_demo_workspace_search", at}}},
				fakeTurn{content: "The recipe lost its salt."})
			d.say(t, "Have it reviewed", "auto")

			reqs := d.fake.requestsOf(reviewModel)
			if len(reqs) != 3 {
				t.Fatalf("the review made %d requests, want 3", len(reqs))
			}
			// Every agent that has a tool has its own plan.
			want := []string{vocabulary.AgentToolThreadTask}
			for _, tool := range reviewerTools {
				want = append(want, "mcp_demo_"+tool)
			}
			got := toolNamesSent(t, reqs[0])
			slices.Sort(got)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Errorf("the reviewer is offered %v, want %v", got, want)
			}
			if first := unescapedJSON(reqs[0]); strings.Contains(first, "in a private draft of it that the workspace_ tools open") {
				t.Error("the reviewer is told how to work on a draft of its own")
			}
			if last := unescapedJSON(reqs[2]); !strings.Contains(last, "-Add salt.") || !strings.Contains(last, "Boil the rice.") {
				t.Errorf("the reviewer did not see the draft: %s", last)
			}
			opened := d.scopeOf(t, "workspace_open")
			for _, tool := range reviewerTools {
				if got := d.scopeOf(t, tool); got != opened {
					t.Errorf("%s was for draft %.8s, want the caller's %.8s", tool, got, opened)
				}
			}
			if after := d.draft(t); after.Version != before.Version {
				t.Errorf("a review left its mark on the draft's history: %v, was %v", after.Props, before.Props)
			}
			rows := toolRows(t, d.dataset, d.thread)
			if !strings.Contains(toolJSON(rows[len(rows)-1]), "The recipe lost its salt.") {
				t.Error("the caller did not hear the review")
			}

			d.fake.script(mossModel, fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_status", `{}`}}}, fakeTurn{content: "It passed."})
			d.say(t, "And the check?", "auto")
			if after := d.draft(t); propString(after, "phase") != "checked" || propRefID(after.Props["agent"]) != mossID {
				t.Errorf("after its own agent read the status, the draft is %v", after.Props)
			}
		})
	}
}

// What the reviewer holds there is what its caller holds, for as long.
func TestAReviewHoldsWhatItsCallerHolds(t *testing.T) {
	t.Parallel()
	d := openReviewedDraft(t, "demo", "workspace_open", "workspace_status", "workspace_diff", "workspace_edit")
	l := d.reviewLoop(t, d.thread)
	for _, tool := range []string{"workspace_status", "workspace_diff"} {
		if !d.may(l, tool) {
			t.Errorf("%s, which the caller holds, is refused", tool)
		}
	}
	for _, tool := range []string{"workspace_read", "workspace_search", "workspace_edit", "workspace_open"} {
		if d.may(l, tool) {
			t.Errorf("%s is allowed", tool)
		}
	}
	if d.may(d.reviewLoop(t, ""), "workspace_status") {
		t.Error("a review that no agent asked for reads a draft")
	}

	// This agent declares less than its grant would allow.
	narrow := reviewTestPackage + "/taster"
	if _, err := d.ApplyVocabularyDocuments(d.ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(reviewTestPackage, 0),
		vocabulary.AgentManifest(reviewTestPackage, "taster", map[string]any{
			"description": "Follows a draft", "prompt": "Say how the draft stands.", "provider": "mcpllm", "model": "taster",
			"toolsFrom": []any{map[string]any{"mcp": "demo", "tools": []any{"workspace_status"}}},
		}),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Put(d.ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMGrant, ID: "taster", Properties: map[string]any{
		"provider": "demo", "agent": narrow, "tools": []any{"workspace_status", "workspace_diff"}, "binding": reviewedConnection(t, d.dataset),
	}}); err != nil {
		t.Fatal(err)
	}
	if l = d.reviewLoop(t, d.run(t, narrow, "taster")); !d.may(l, "workspace_status") || d.may(l, "workspace_diff") {
		t.Error("a review does not hold what its caller declares, or holds more")
	}
	if d.may(d.reviewLoop(t, d.run(t, reviewerAgent, reviewModel)), "workspace_status") {
		t.Error("a reviewer has a draft to review")
	}

	unchosen := d.reviewLoop(t, d.thread)
	unchosen.in.environment = ""
	if !d.may(unchosen, "workspace_status") {
		t.Error("in a chat that chose no sandbox a review holds less than its caller")
	}
	// A sandbox that names its models has to be chosen.
	if _, err := d.Patch(d.ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "demo", substrate.PatchInput{
		Properties: map[string]any{"allowedModels": []any{"anthropic:" + mossModel}},
	}); err != nil {
		t.Fatal(err)
	}
	if d.may(unchosen, "workspace_status") {
		t.Error("a review reaches a sandbox that its caller has yet to choose")
	}

	first := d.thread
	d.thread = ""
	d.fake.script(mossModel, fakeTurn{content: "Hello."})
	d.say(t, "Hello", "auto")
	if _, err := d.Delete(d.ctx, substrate.ActorPerson, typeThread, first, substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if d.may(d.reviewLoop(t, first), "workspace_status") {
		t.Error("a review outlives the conversation that asked for it")
	}
	if l = d.reviewLoop(t, d.thread); !d.may(l, "workspace_status") {
		t.Error("a review in another conversation is refused")
	}
	if _, err := d.Delete(d.ctx, substrate.ActorPerson, vocabulary.KindLLMGrant, "recipes", substrate.DeleteInput{}); err != nil {
		t.Fatal(err)
	}
	if d.may(l, "workspace_status") {
		t.Error("a review outlives its caller's grant")
	}
}

// The declaration names four tools that read. The engine holds the reviewer to
// them too: whatever else reached the worker would act on its caller's draft.
func TestAReviewOnlyReads(t *testing.T) {
	t.Parallel()
	d := openReviewedDraft(t, "demo", "workspace_open", "workspace_status")
	row, err := d.loadRowDB(d.ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	l := d.reviewLoop(t, d.thread)
	if server, err := d.reviewLoop(t, "").executionServer(d.ctx, row, l.ag, nil); err != nil || len(server.entries) != 0 {
		t.Errorf("a review that no agent asked for: %v, %v; want a run without tools", server.entries, err)
	}
	for _, tool := range mcpDiscoveredToolsOf(row) {
		args, err := l.workerArgs(d.ctx, row, tool.Name, map[string]any{})
		if reads := slices.Contains(reviewerTools, tool.Name); reads != (err == nil) {
			t.Errorf("%s with %v: %v", tool.Name, args, err)
		}
	}
	if _, err := d.reviewLoop(t, "").workerArgs(d.ctx, row, "workspace_status", map[string]any{}); !errors.Is(err, errNoCaller) {
		t.Errorf("a review that no agent asked for: %v, want %v", err, errNoCaller)
	}
}

// In a conversation where every call waits, the approved one runs in a loop of
// its own that no agent called. It is still for the caller's draft.
func TestAnApprovedReadOfAReviewIsForTheCallersDraft(t *testing.T) {
	t.Parallel()
	d := openReviewedDraft(t, "demo", "workspace_open", "workspace_status")
	d.fake.script(mossModel, fakeTurn{calls: []fakeCall{{"reviewer", `{"input":"Goal: a shorter recipe."}`}}}, fakeTurn{content: "It waits."})
	d.fake.script(reviewModel, fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_status", `{}`}}}, fakeTurn{content: "It waits."}, fakeTurn{content: "Checked."})
	d.say(t, "Have it reviewed", "ask")
	cards := approvalsOf(t, d.dataset, d.thread)
	if len(cards) != 1 || len(d.seen()) != 1 {
		t.Fatalf("%d approvals, and the worker got %v; want one approval and only the opening", len(cards), d.seen())
	}
	if err := decideApproval(t, d.dataset, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approved read", func() bool { return len(d.seen()) == 2 })
	if got, opened := d.scopeOf(t, "workspace_status"), d.scopeOf(t, "workspace_open"); got != opened {
		t.Errorf("the approved read was for draft %.8s, want the caller's %.8s", got, opened)
	}
}

// Each helper works on a draft of its own, so a review a helper asks for is of
// that one.
func TestAReviewForAHelperReadsTheHelpersDraft(t *testing.T) {
	t.Parallel()
	h := openCloseTestDraft(t, "helper")
	d := &reviewedDraft{dataset: h.dataset, ctx: h.ctx, environment: "demo", thread: h.thread}
	row, err := d.loadRowDB(d.ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	helper := propRefID(h.task.Props[msgRelThread])
	scope := func(caller string) string {
		t.Helper()
		s, err := d.reviewLoop(t, caller).workerScope(d.ctx, row)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	if got := workerWorkspaceID(scope(helper)); got != propRefID(h.task.Props["workspace"]) {
		t.Errorf("the review is of workspace %.8s, want the helper's", got)
	}
	if scope(helper) == scope(d.thread) {
		t.Error("the helper's draft and its conversation's are one")
	}
}
