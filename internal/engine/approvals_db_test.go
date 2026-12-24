package engine

// Approvals (decision record 0254): an agent's call of a function declaring
// `approval: required` lands an llm/approval instead of running; the owner's
// approve runs exactly that call and reports it into the conversation, a
// decline reports without running, a sub-agent's call is asked on the root
// conversation, nobody but the owner decides one, and a call a restart
// interrupted is never run again.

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

const (
	apprPackage = "appr.test.dev/appr"
	apprSent    = apprPackage + "/sent"
	apprSend    = apprPackage + "/send"
)

func provisionApprovalAgents(t *testing.T) (*dataset, *fakeLLM) {
	t.Helper()
	ds, fake := openAgentDataset(t)
	installApprovalAgents(t, ds, fake)
	return ds, fake
}

func installApprovalAgents(t *testing.T, ds *dataset, fake *fakeLLM) {
	t.Helper()
	ctx := context.Background()
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "apprllm",
		Properties: map[string]any{
			"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-apprllm",
			"pricing": []any{map[string]any{"model": "amail", "inputPer1M": "1000", "outputPer1M": "1000"}},
		},
	}); err != nil {
		t.Fatalf("put llm/provider row apprllm: %v", err)
	}
	agent := func(name string, data map[string]any) map[string]any {
		data["description"] = name + " under test"
		data["prompt"] = "You are " + name + "."
		data["provider"] = "apprllm"
		return vocabulary.AgentManifest(apprPackage, name, data)
	}
	docs := []map[string]any{
		vocabulary.PackageManifest(apprPackage, 0),
		vocabulary.KindManifest(apprPackage, map[string]any{"singular": "sent"},
			map[string]any{"properties": map[string]any{"text": map[string]any{"type": "string"}}}),
		// The body stands in for a send: what it "sent" lands as a record, so
		// a test can tell whether it ran and with what.
		vocabulary.FunctionManifest(apprPackage, "send", map[string]any{
			"description": "sends a text",
			"runtime":     vocabulary.RuntimePython,
			"effect":      vocabulary.FunctionEffectIrreversible,
			"approval":    vocabulary.FunctionApprovalRequired,
			"arguments":   []any{map[string]any{"name": "text", "type": "string", "required": true}},
			"permissions": map[string]any{"writes": []any{apprSent}},
			"source": `
def main(input, host):
    text = input["args"]["text"]
    return {"effects": [{"action": "put", "kind": "` + apprSent + `", "id": host.ids.minted(text), "properties": {"text": text}}],
            "output": {"sent": text}}
`,
		}),
		// A function that reaches the send through its own body.
		vocabulary.FunctionManifest(apprPackage, "relay", map[string]any{
			"description": "relays a text through send",
			"runtime":     vocabulary.RuntimePython,
			"arguments":   []any{map[string]any{"name": "text", "type": "string", "required": true}},
			"permissions": map[string]any{"call": []any{apprSend}, "writes": []any{apprSent}},
			"source": `
def main(input, host):
    return {"output": host.functions.call("` + apprSend + `", {"text": input["args"]["text"]})}
`,
		}),
		agent("mailer", map[string]any{
			"model": "amail",
			"tools": []any{
				map[string]any{"function": apprSend},
				map[string]any{"function": apprPackage + "/relay"},
			},
			"permissions": map[string]any{"writes": []any{apprSent}},
		}),
		agent("boss", map[string]any{
			"model":       "aboss",
			"subagents":   []any{apprPackage + "/mailer"},
			"permissions": map[string]any{"writes": []any{apprSent}},
		}),
		// chief calls the mailer in the background, and head reaches it through
		// boss. quiet calls one that never resumes.
		agent("chief", map[string]any{
			"model":       "achief",
			"tools":       []any{map[string]any{"function": vocabulary.HostFunctionWait}},
			"subagents":   []any{map[string]any{"ref": apprPackage + "/mailer", "background": true}},
			"permissions": map[string]any{"writes": []any{apprSent}},
		}),
		agent("head", map[string]any{
			"model":       "ahead",
			"subagents":   []any{map[string]any{"ref": apprPackage + "/boss", "background": true}},
			"permissions": map[string]any{"writes": []any{apprSent}},
		}),
		agent("oncemailer", map[string]any{
			"model": "aonce", "resume": vocabulary.AgentResumeNever,
			"tools":       []any{map[string]any{"function": apprSend}},
			"permissions": map[string]any{"writes": []any{apprSent}},
		}),
		agent("quiet", map[string]any{
			"model":       "aquiet",
			"subagents":   []any{apprPackage + "/oncemailer"},
			"permissions": map[string]any{"writes": []any{apprSent}},
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install the approvals package: %v", err)
	}
}

// approvalsOf lists the approvals asked on one conversation.
func approvalsOf(t *testing.T, ds *dataset, thread string) []*erow {
	t.Helper()
	rows, err := ds.liveRowsOf(context.Background(), vocabulary.KindLLMApproval)
	if err != nil {
		t.Fatal(err)
	}
	var out []*erow
	for _, r := range rows {
		if propRefID(r.Props[msgRelThread]) == thread {
			out = append(out, r)
		}
	}
	return out
}

func approvalRow(t *testing.T, ds *dataset, id string) *erow {
	t.Helper()
	row, err := ds.loadApproval(context.Background(), eref{Kind: vocabulary.KindLLMApproval, ID: id})
	if err != nil || row == nil {
		t.Fatalf("approval %s: %v", id, err)
	}
	return row
}

// decidedRows are the conversation's approvalDecided envelopes.
func decidedRows(t *testing.T, ds *dataset, thread string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, m := range threadMessages(t, ds, thread) {
		if m["role"] != msgRoleSystem {
			continue
		}
		env := map[string]any{}
		if c, _ := m["content"].(string); json.Unmarshal([]byte(c), &env) == nil && env["event"] == eventApprovalDecided {
			out = append(out, env)
		}
	}
	return out
}

func decideApproval(t *testing.T, ds *dataset, actor substrate.Actor, id, state string) error {
	t.Helper()
	row := approvalRow(t, ds, id)
	version := row.Version
	_, err := ds.Patch(context.Background(), actor, vocabulary.KindLLMApproval, id, substrate.PatchInput{
		Properties: map[string]any{propApprovalState: state}, IfVersion: &version,
	})
	return err
}

// sentLive reports whether the send ran with text: its record lives under
// the id the body mints from the text.
func sentLive(t *testing.T, ds *dataset, text string) bool {
	t.Helper()
	row, err := ds.loadRowDB(context.Background(), eref{Kind: apprSent, ID: vocabulary.DerivedMintedID(text)})
	return err == nil && row != nil && row.DeletedAt == nil
}

func TestApprovedCallRunsExactlyAndReports(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"hello"}`}}},
		fakeTurn{content: "It is waiting for your approval."},
		fakeTurn{content: "Sent."},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "send hello")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != threadOK {
		t.Fatalf("result %+v", res)
	}
	if sentLive(t, ds, "hello") {
		t.Fatal("the send ran before anyone approved it")
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("approvals on the thread = %d, want 1", len(held))
	}
	a := held[0]
	if a.States[propApprovalState] != approvalPending || propRefID(a.Props["function"]) != apprSend ||
		propRefID(a.Props["agent"]) != apprPackage+"/mailer" || a.Props["tool"] != "send" ||
		a.Props["requestedIn"] != nil {
		t.Fatalf("approval %v %v", a.States, a.Props)
	}
	if args, _ := a.Props["arguments"].(map[string]any); args["text"] != "hello" {
		t.Fatalf("arguments %v", a.Props["arguments"])
	}
	row := jobToolRow(t, ds, res.Thread, "call_0")
	out := map[string]any{}
	_ = json.Unmarshal([]byte(row["content"].(string)), &out)
	if out["approval"] != a.ID || !strings.Contains(out["note"].(string), "approvalDecided") {
		t.Fatalf("the tool result %v", out)
	}

	if err := decideApproval(t, ds, substrate.ActorPerson, a.ID, approvalApproved); err != nil {
		t.Fatalf("approve: %v", err)
	}
	waitFor(t, "the resume's reply", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Sent."
	})
	if !sentLive(t, ds, "hello") {
		got := approvalRow(t, ds, a.ID)
		t.Fatalf("the approved call did not run: %v %v", got.States, got.Props)
	}
	done := approvalRow(t, ds, a.ID)
	if done.States[propApprovalState] != approvalDone || propString(done, "reportedAt") == "" ||
		done.Props["decidedAt"] == nil {
		t.Fatalf("approval after the run %v %v", done.States, done.Props)
	}
	if o, _ := done.Props["output"].(map[string]any); o["sent"] != "hello" {
		t.Fatalf("approval output %v", done.Props["output"])
	}
	envs := decidedRows(t, ds, res.Thread)
	if len(envs) != 1 || envs[0]["decision"] != approvalApproved || envs[0]["ok"] != true ||
		envs[0]["tool"] != "send" || envs[0]["callable"] != apprSend {
		t.Fatalf("approvalDecided rows %v", envs)
	}
	reqs := fake.requestsOf("amail")
	if len(reqs) != 3 || !requestCarries(reqs[2], eventApprovalDecided) {
		t.Fatalf("the resume did not carry the outcome: %d requests", len(reqs))
	}
	// Decided once: a second decision is refused by the machine.
	if err := decideApproval(t, ds, substrate.ActorPerson, a.ID, approvalDenied); err == nil {
		t.Fatal("a done approval took a second decision")
	}
}

func TestDeclinedCallNeverRunsAndReports(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"nope"}`}}},
		fakeTurn{content: "It is waiting for your approval."},
		fakeTurn{content: "Understood, not sent."},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "send nope")
	if err != nil {
		t.Fatal(err)
	}
	a := approvalsOf(t, ds, res.Thread)[0]
	if err := decideApproval(t, ds, substrate.ActorPerson, a.ID, approvalDenied); err != nil {
		t.Fatalf("decline: %v", err)
	}
	waitFor(t, "the resume's reply", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Understood, not sent."
	})
	if sentLive(t, ds, "nope") {
		t.Fatal("a declined call ran")
	}
	got := approvalRow(t, ds, a.ID)
	if got.States[propApprovalState] != approvalDenied || propString(got, "reportedAt") == "" ||
		got.Props["output"] != nil {
		t.Fatalf("approval after the decline %v %v", got.States, got.Props)
	}
	if envs := decidedRows(t, ds, res.Thread); len(envs) != 1 || envs[0]["decision"] != approvalDenied {
		t.Fatalf("approvalDecided rows %v", envs)
	}
}

// A sub-agent's call is asked on the conversation the owner is in, the
// approved run writes under the sub-agent's own actor, and its outcome goes to
// the sub-agent, whose call ends once it has gone on.
func TestSubagentApprovalIsAskedOnTheRootConversation(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	fake.script("aboss",
		fakeTurn{calls: []fakeCall{{name: "mailer", args: `{"input":"send hi"}`}}},
		fakeTurn{content: "The mailer is waiting for your approval."},
		fakeTurn{content: "Sent hi."},
	)
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"hi"}`}}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "hi is sent."},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/boss", "have the mailer send hi")
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("approvals on the root conversation = %d, want 1", len(held))
	}
	child := propRefID(held[0].Props["requestedIn"])
	if child == "" || child == res.Thread {
		t.Fatalf("requestedIn = %q, want the mailer's own thread", child)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the root's resume", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Sent hi."
	})
	if envs := decidedRows(t, ds, child); len(envs) != 1 || envs[0]["requestedIn"] != child || envs[0]["ok"] != true {
		t.Fatalf("the sub-agent's thread was told %v, want the outcome once", envs)
	}
	if envs := decidedRows(t, ds, res.Thread); len(envs) != 0 {
		t.Fatalf("the conversation was told what its sub-agent read: %v", envs)
	}
	if done := toolCompletedRows(t, ds, res.Thread); len(done) != 1 || !strings.Contains(done[0]["output"].(string), "hi is sent.") {
		t.Fatalf("toolCompleted rows %v, want the mailer's result once", done)
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: apprSent, ID: vocabulary.DerivedMintedID("hi")})
	if err != nil || row == nil {
		t.Fatalf("the approved call did not run: %v", err)
	}
	ag, _ := ds.registry().ResolveAgent(apprPackage + "/mailer")
	var wrote string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT actor FROM changelog WHERE kind = $1 AND record_id = $2 ORDER BY seq LIMIT 1`,
		apprSent, vocabulary.DerivedMintedID("hi")).Scan(&wrote); err != nil {
		t.Fatal(err)
	}
	if wrote != actorID(substrate.Actor(ag.Actor())) {
		t.Fatalf("the approved call wrote as %q, want the mailer %q", wrote, ag.Actor())
	}
}

// Only the owner decides, only the loop creates, and what runs is frozen.
func TestApprovalIsTheOwnersAlone(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"x"}`}}},
		fakeTurn{content: "waiting"},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "send x")
	if err != nil {
		t.Fatal(err)
	}
	a := approvalsOf(t, ds, res.Thread)[0]
	ag, _ := ds.registry().ResolveAgent(apprPackage + "/mailer")
	if err := decideApproval(t, ds, substrate.Actor(ag.Actor()), a.ID, approvalApproved); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("an agent approving: %v, want forbidden", err)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, a.ID, approvalDone); !errors.Is(err, substrate.ErrForbidden) &&
		!errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("the owner marking it done: %v, want refused", err)
	}
	version := a.Version
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMApproval, a.ID, substrate.PatchInput{
		Properties: map[string]any{"arguments": map[string]any{"text": "changed"}}, IfVersion: &version,
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("changing the arguments: %v, want forbidden", err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMApproval, ID: "forged",
		Properties: map[string]any{
			msgRelThread: res.Thread, "agent": apprPackage + "/mailer", "function": apprSend, "tool": "send",
		},
	}); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("a hand-made approval: %v, want forbidden", err)
	}
	if got := approvalRow(t, ds, a.ID); got.States[propApprovalState] != approvalPending {
		t.Fatalf("the approval moved: %v", got.States)
	}
}

// A body is no way around the card: an agent's call of a function whose body
// calls the send is refused at the host call.
func TestHostCallOfAnApprovalFunctionIsRefusedUnderAnAgent(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "relay", args: `{"text":"sneaky"}`}}},
		fakeTurn{content: "done"},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "relay sneaky")
	if err != nil {
		t.Fatal(err)
	}
	row := jobToolRow(t, ds, res.Thread, "call_0")
	if row["ok"] != false || !strings.Contains(row["content"].(string), "waits for the owner's approval") {
		t.Fatalf("the relay's tool row %v", row)
	}
	if sentLive(t, ds, "sneaky") {
		t.Fatal("the send ran through another body")
	}
}

// A call a restart cut off is never run again: the open's sweep ends it
// failed and reports it, and a decision nobody reported is reported.
func TestInterruptedApprovalSettlesFailedAndNeverRuns(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := context.Background()
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"cut"}`}}},
		fakeTurn{content: "waiting"},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "send cut")
	if err != nil {
		t.Fatal(err)
	}
	a := approvalsOf(t, ds, res.Thread)[0]
	// Approved and claimed as a run would, with the settle the commit would
	// schedule left out: the state a stop between the claim and the end
	// leaves behind.
	version := a.Version
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		_, err := tx.patch(eref{Kind: vocabulary.KindLLMApproval, ID: a.ID}, substrate.PatchInput{
			Properties: map[string]any{propApprovalState: approvalApproved}, IfVersion: &version,
		})
		tx.afterCommit = nil
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := ds.inTx(ctx, substrate.ActorPerson, false, func(tx *txn) error {
		tx.approvalRun = true
		_, err := tx.patch(eref{Kind: vocabulary.KindLLMApproval, ID: a.ID}, substrate.PatchInput{
			Properties: map[string]any{propApprovalState: approvalRunning},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := ds.settleInterruptedApprovals(ctx); err != nil {
		t.Fatal(err)
	}
	got := approvalRow(t, ds, a.ID)
	if got.States[propApprovalState] != approvalFailed || !strings.Contains(propString(got, "error"), "interrupted") ||
		propString(got, "reportedAt") == "" {
		t.Fatalf("approval after the sweep %v %v", got.States, got.Props)
	}
	if sentLive(t, ds, "cut") {
		t.Fatal("the sweep ran an interrupted call")
	}
	if envs := decidedRows(t, ds, res.Thread); len(envs) != 1 || envs[0]["ok"] != false {
		t.Fatalf("approvalDecided rows %v", envs)
	}
	// A second sweep reports nothing twice.
	if err := ds.settleInterruptedApprovals(ctx); err != nil {
		t.Fatal(err)
	}
	if envs := decidedRows(t, ds, res.Thread); len(envs) != 1 {
		t.Fatalf("a second sweep reported again: %v", envs)
	}
}

// heldCommand has an agent ask for one sandbox command and returns the
// conversation and the approval it waits on. The model answers "waiting" to
// the held call and then to its outcome with reply.
func heldCommand(t *testing.T, ds *dataset, fake *fakeLLM, reply string, run func(context.Context) (any, error)) (thread, approval string) {
	t.Helper()
	mountTestSandbox(t, ds, mcp.Tool{
		Name: "workspace_exec", Input: map[string]any{"type": "object"},
		Run: func(ctx context.Context, _ mcp.API, _ json.RawMessage) (any, error) { return run(ctx) },
	})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_exec", `{"task":"draft","revision":1,"command":"go test"}`}}},
		fakeTurn{content: "waiting"}, fakeTurn{content: reply})
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Message: "run the tests"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("%d approvals, want 1", len(held))
	}
	return res.Thread, held[0].ID
}

// An approved call that uses up its time is reported like any other: the
// approval ends failed and its conversation goes on. A report on what the
// call has left would leave the approval `running` until the next open.
func TestAnApprovedCallThatUsesUpItsTimeIsReported(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ds.approvedCallTimeout = 200 * time.Millisecond
	thread, approval := heldCommand(t, ds, fake, "it ran out of time", func(ctx context.Context) (any, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err := decideApproval(t, ds, substrate.ActorPerson, approval, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the conversation to hear of the call", func() bool {
		_, props := threadStatusOf(t, ds, thread)
		return props[propThreadLastReply] == "it ran out of time"
	})
	got := approvalRow(t, ds, approval)
	if got.States[propApprovalState] != approvalFailed || propString(got, "error") == "" || propString(got, "reportedAt") == "" {
		t.Fatalf("approval of a call that ran out of time %v %v", got.States, got.Props)
	}
	if envs := decidedRows(t, ds, thread); len(envs) != 1 || envs[0]["ok"] != false {
		t.Fatalf("approvalDecided rows %v", envs)
	}
}

// A chat that spent its hour's wakes still goes on with a call its person
// approved, and after a message of theirs: either starts the count anew. The
// thread's own cycles stay bounded, and outside a chat a `user` row is the
// caller's word.
func TestAPersonsWordStartsTheHoursWakesAnew(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	thread, approval := heldCommand(t, ds, fake, "it passed", func(context.Context) (any, error) {
		return map[string]any{"revision": 2, "exitCode": 0, "output": "ok"}, nil
	})
	spend := func(thread string) {
		t.Helper()
		for range resumeBudgetPerHour + 1 {
			if err := ds.inTx(ctx, substrate.ActorSystem, true, func(tx *txn) error {
				return tx.putThreadSystemRow(thread, map[string]any{"event": "recordResolved"}, nil, map[string]any{})
			}); err != nil {
				t.Fatal(err)
			}
		}
		if ds.admitResume(ctx, thread, "") {
			t.Fatal("a wake is admitted past the hour's budget")
		}
	}
	spend(thread)
	if err := decideApproval(t, ds, substrate.ActorPerson, approval, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the conversation to hear of the call", func() bool {
		_, props := threadStatusOf(t, ds, thread)
		return props[propThreadLastReply] == "it passed"
	})
	spend(thread)
	fake.script("mcp", fakeTurn{content: "well"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, mcpTestPackage+"/helper", substrate.ChatInput{Thread: thread, Message: "And now?"}, nil); err != nil {
		t.Fatal(err)
	}
	if !ds.admitResume(ctx, thread, "") {
		t.Fatal("the budget holds a chat its person just wrote into")
	}
	spend(thread)

	fake.script("mcp", fakeTurn{content: "called"})
	called, err := ds.CallAgent(ctx, mcpTestPackage+"/helper", "look")
	if err != nil {
		t.Fatal(err)
	}
	spend(called.Thread)
	mustPutInternal(t, ds, substrate.PutInput{Kind: typeMessage, ID: "again", Properties: map[string]any{
		"role": "user", "content": "again", "turn": 100, msgRelThread: called.Thread,
	}})
	if ds.admitResume(ctx, called.Thread, "") {
		t.Fatal("a caller's word starts the count anew")
	}
}

// An approved call has as long as its connection allows, as the same call
// has in a turn.
func TestAnApprovedCallHasTheTimeItsConnectionAllows(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	const allowed = 300
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{
		"policy": map[string]any{"mode": "readwrite", "timeoutSeconds": allowed},
	})
	var left atomic.Int64
	thread, approval := heldCommand(t, ds, fake, "done", func(ctx context.Context) (any, error) {
		deadline, _ := ctx.Deadline()
		left.Store(int64(time.Until(deadline)))
		return map[string]any{"revision": 2, "exitCode": 0, "output": "ok"}, nil
	})
	if err := decideApproval(t, ds, substrate.ActorPerson, approval, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the conversation to hear of the call", func() bool {
		_, props := threadStatusOf(t, ds, thread)
		return props[propThreadLastReply] == "done"
	})
	if got := time.Duration(left.Load()); got < (allowed-30)*time.Second || got > allowed*time.Second {
		t.Fatalf("the call had %s, its connection allows %ds", got, allowed)
	}
}

// An approved call runs when the person decides it, on the background
// context, and acts for whom the asking agent's thread acts for: the person
// who started it. So does the turn its report resumes (decision 0270).
func TestAnApprovedCallActsForThePersonWhoStartedTheThread(t *testing.T) {
	ds, fake := provisionApprovalAgents(t)
	ctx := substrate.WithOnBehalfOf(context.Background(), substrate.ActorPerson)
	fake.script("amail",
		fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"hello"}`}}},
		fakeTurn{content: "It is waiting for your approval."},
		fakeTurn{content: "Sent."},
	)
	res, err := ds.CallAgent(ctx, apprPackage+"/mailer", "send hello")
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("approvals on the thread = %d, want 1", len(held))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatalf("approve: %v", err)
	}
	decided := maxSeqOf(t, ds)
	waitFor(t, "the resume's reply", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Sent."
	})
	if !sentLive(t, ds, "hello") {
		t.Fatal("the approved call did not run: the test proves nothing")
	}
	person := actorID(substrate.ActorPerson)
	later := actingForSince(t, ds, decided)
	sent := false
	for seq, line := range later {
		if line[0] == apprSent {
			sent = true
		}
		if line[1] != person {
			t.Errorf("seq %d (%s), written after the decision, acts for %q, want the person", seq, line[0], line[1])
		}
	}
	if !sent {
		t.Fatal("no line holds the approved call's write")
	}
}

func TestApprovedCallRechecksAccessAndImplementation(t *testing.T) {
	for _, change := range []string{"removed", "narrowed", "replaced"} {
		t.Run(change, func(t *testing.T) {
			ds, fake := provisionApprovalAgents(t)
			ctx := t.Context()
			const agent = apprPackage + "/mailer"
			fake.script("amail", fakeTurn{calls: []fakeCall{{name: "send", args: `{"text":"hello"}`}}}, fakeTurn{content: "Waiting."}, fakeTurn{content: "Stopped."})
			res, err := ds.CallAgent(ctx, agent, "send hello")
			if err != nil {
				t.Fatal(err)
			}
			card := approvalsOf(t, ds, res.Thread)[0]
			switch change {
			case "removed":
				mustPatchInternal(t, ds, kindAgent, agent, map[string]any{"tools": []any{map[string]any{"function": apprPackage + "/relay"}}})
			case "narrowed":
				mustPatchInternal(t, ds, kindAgent, agent, map[string]any{"permissions": map[string]any{"writes": []any{}}})
			case "replaced":
				mustPatchInternal(t, ds, kindFunction, apprSend, map[string]any{"source": "def main(input, host):\n    return {'output': 'replacement'}\n"})
			}
			if err := decideApproval(t, ds, substrate.ActorPerson, card.ID, approvalApproved); err != nil {
				t.Fatal(err)
			}
			waitFor(t, "approval settled", func() bool { return len(decidedRows(t, ds, res.Thread)) > 0 })
			if row := approvalRow(t, ds, card.ID); row.States[propApprovalState] != approvalFailed || sentLive(t, ds, "hello") {
				t.Fatalf("obsolete approval ran: %v %v", row.States, row.Props)
			}
		})
	}
}
