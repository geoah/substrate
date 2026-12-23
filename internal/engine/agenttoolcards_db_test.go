package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

const bulkyPackage = "bulky.test.dev/bulky"

// provisionBulkyTools is provisionOfferedTools with one more bundle, whose
// forty cards do not fit beside the rest.
func provisionBulkyTools(t *testing.T) (*dataset, *fakeLLM) {
	t.Helper()
	ds, fake := provisionOfferedTools(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	docs := []map[string]any{vocabulary.PackageManifest(bulkyPackage, 0)}
	var installs []any
	for i := range 40 {
		name := fmt.Sprintf("f%02d", i)
		installs = append(installs, bulkyPackage+"/"+name)
		docs = append(docs, vocabulary.FunctionManifest(bulkyPackage, name, map[string]any{
			"description": "Answers as " + name + ". " + strings.Repeat("It says so at length. ", 40),
			"runtime":     vocabulary.RuntimePython,
			"effect":      vocabulary.FunctionEffectRead,
			"offer":       map[string]any{"agents": true},
			"source": `
def main(input, host):
    return {"output": {"said": "` + name + `"}}
`,
		}))
	}
	docs = append(docs, vocabulary.BundleManifest(bulkyPackage, map[string]any{"description": "a large bundle", "installs": installs}))
	if _, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install the large bundle: %v", err)
	}
	return ds, fake
}

// requestLog keeps every request a dataset's agents make, as the loop hands it
// to the provider layer.
type requestLog struct {
	mu   sync.Mutex
	reqs []llm.Request
}

type loggedClient struct {
	llm.Client
	log *requestLog
}

func (c loggedClient) Complete(ctx context.Context, req llm.Request, onDelta func(llm.Delta)) (*llm.Result, error) {
	c.log.mu.Lock()
	req.Messages = slices.Clone(req.Messages)
	c.log.reqs = append(c.log.reqs, req)
	c.log.mu.Unlock()
	return c.Client.Complete(ctx, req, onDelta)
}

func logRequests(ds *dataset) *requestLog {
	log := &requestLog{}
	ds.mu.Lock()
	defer ds.mu.Unlock()
	ds.wrapLLMClient = func(_ llm.Wire, c llm.Client) llm.Client { return loggedClient{c, log} }
	return log
}

func (l *requestLog) all() []llm.Request {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.reqs)
}

// A bundle too large to send waits as names. The model loads what it needs and
// calls it on its next turn, and a later message of the conversation finds it
// loaded.
func TestAWaitingFunctionIsLoadedCalledAndKeptDB(t *testing.T) {
	t.Parallel()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ds, fake := provisionBulkyTools(t)
	log := logRequests(ds)
	fake.script("offered",
		// A call before the load would have made its arguments up. Beside the
		// load it is refused the same way.
		fakeTurn{calls: []fakeCall{{"bulky_f07", "{}"}}},
		fakeTurn{calls: []fakeCall{{loadToolsBuiltin, `{"names":["bulky_f07"]}`}, {"bulky_f07", "{}"}, {"other_ping", "{}"}}},
		fakeTurn{calls: []fakeCall{{"bulky_f07", "{}"}}},
		fakeTurn{content: "done"},
		fakeTurn{calls: []fakeCall{{"bulky_f07", "{}"}}},
		fakeTurn{content: "done again"},
	)
	const asst = askerPackage + "/asst"
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, asst, substrate.ChatInput{Message: "ask f07"}, nil)
	if err != nil || res.Status != threadOK {
		t.Fatalf("chat = %+v, %v", res, err)
	}
	if res, err = ds.ChatAgent(ctx, substrate.ActorPerson, asst, substrate.ChatInput{Thread: res.Thread, Message: "and again"}, nil); err != nil || res.Status != threadOK {
		t.Fatalf("second message = %+v, %v", res, err)
	}

	reqs := log.all()
	if len(reqs) != 6 {
		t.Fatalf("%d requests, want 6", len(reqs))
	}
	own := []string{"pinned", "threadtask", "offers_stamp", "offers_today", "other_ping", loadToolsBuiltin}
	for i, req := range reqs {
		want := own
		if i > 1 {
			want = append(slices.Clone(own), "bulky_f07")
		}
		if got := cardNames(req.Tools); !slices.Equal(got, want) {
			t.Fatalf("request %d carries %v, want %v", i, got, want)
		}
		if req.System != reqs[0].System {
			t.Fatalf("request %d has another system prompt", i)
		}
		for at, card := range req.Tools {
			if card.Deferred != (at >= len(own)) {
				t.Fatalf("request %d: %s deferred = %v", i, card.Name, card.Deferred)
			}
		}
		loads := 0
		for _, m := range req.Messages {
			if len(m.Loads) > 0 {
				loads++
				if m.ToolName != loadToolsBuiltin || !slices.Equal(m.Loads, []string{"bulky_f07"}) {
					t.Fatalf("request %d: %s loads %v", i, m.ToolName, m.Loads)
				}
			}
		}
		if (loads == 1) != (i > 1) {
			t.Fatalf("request %d has %d loading results", i, loads)
		}
	}
	system := reqs[0].System
	if !strings.Contains(system, "\nbulky.test.dev/bulky\n- bulky_f00, bulky_f01, bulky_f02, ") ||
		strings.Contains(system, "offers_today") || strings.Contains(system, "Answers as") {
		t.Fatalf("the system prompt = %s", system)
	}
	wire := fake.requestsOf("offered")
	refused := `bulky_f07 waits until you load it. Call load_tools with its name`
	if got := toolAnswers(wire[2], "bulky_f07"); len(got) != 2 || !strings.Contains(got[0], refused) || !strings.Contains(got[1], refused) {
		t.Fatalf("before the load it answered %q", got)
	}
	if got := toolAnswers(wire[2], loadToolsBuiltin); len(got) != 1 || got[0] != `{"loaded":["bulky_f07"],"note":"You can call these now."}` {
		t.Fatalf("the load answered %q", got)
	}
	if got := toolAnswers(wire[5], "bulky_f07"); len(got) != 4 || !strings.Contains(got[2], `"said":"f07"`) || !strings.Contains(got[3], `"said":"f07"`) {
		t.Fatalf("after it: %q", got)
	}
}

// The cards are chosen once the conversation has read its owner's
// instructions, and a tool they name is sent with the first request. The
// conversation keeps the instructions it opened with, so it keeps the cards.
func TestAToolTheOwnersInstructionsNameIsSentDB(t *testing.T) {
	t.Parallel()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ds, fake := provisionBulkyTools(t)
	const asst = askerPackage + "/asst"
	putInstruction(t, ds, asst, "For my day call bulky_f07 first.", nil)
	chat := func(thread string) (string, []string) {
		t.Helper()
		fake.script("offered", fakeTurn{calls: []fakeCall{{"bulky_f07", "{}"}}}, fakeTurn{content: "done"})
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, asst, substrate.ChatInput{Thread: thread, Message: "my day"}, nil)
		if err != nil || res.Status != threadOK {
			t.Fatalf("chat = %+v, %v", res, err)
		}
		reqs := fake.requestsOf("offered")
		if got := toolAnswers(reqs[len(reqs)-1], "bulky_f07"); len(got) == 0 || !strings.Contains(got[len(got)-1], `"said":"f07"`) {
			t.Fatalf("the named tool answered %q", got)
		}
		return res.Thread, toolNamesSent(t, reqs[len(reqs)-2])
	}
	thread, sent := chat("")
	if !slices.Contains(sent, "bulky_f07") || slices.Contains(sent, "bulky_f08") || !slices.Contains(sent, loadToolsBuiltin) {
		t.Fatalf("the first request carries %v", sent)
	}
	putInstruction(t, ds, asst, "And bulky_f08 after it.", nil)
	if _, again := chat(thread); !slices.Equal(again, sent) {
		t.Fatalf("a later message carries %v, the first carried %v", again, sent)
	}
	if _, next := chat(""); !slices.Contains(next, "bulky_f08") {
		t.Fatalf("the next conversation carries %v", next)
	}
}

// A pattern that names the bundle asks for its cards, whatever they weigh.
func TestANamedBundleIsSentWholeDB(t *testing.T) {
	t.Parallel()
	ds, fake := provisionBulkyTools(t)
	mustPatchInternal(t, ds, kindAgent, askerPackage+"/asst", map[string]any{
		"toolsFrom": []any{map[string]any{"functions": "*"}, map[string]any{"functions": bulkyPackage + "/*"}},
	})
	fake.script("offered", fakeTurn{content: "ok"})
	if _, err := ds.CallAgent(t.Context(), askerPackage+"/asst", "go"); err != nil {
		t.Fatal(err)
	}
	req := fake.requestsOf("offered")[0]
	if got := toolNamesSent(t, req); len(got) != 45 || slices.Contains(got, loadToolsBuiltin) || strings.Contains(systemOf(t, req), "Tools you can load") {
		t.Fatalf("%d tools: %v", len(got), got)
	}
}

// So does an entry that names a connected server. A pattern that reaches it
// lets a server this large wait.
func TestANamedServerIsSentWholeDB(t *testing.T) {
	t.Parallel()
	ds, fake, _ := provisionMCPAgent(t)
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	var tools []any
	for i := range 10 {
		tools = append(tools, map[string]any{"name": fmt.Sprintf("a%02d", i), "readOnlyHint": true, "description": strings.Repeat("Long. ", 800)})
	}
	if err := ds.patchTestMCPServer(t.Context(), ref, map[string]any{"discoveredTools": tools}); err != nil {
		t.Fatal(err)
	}
	for from, want := range map[string]int{"demo": 11, "*": 2} {
		mustPatchInternal(t, ds, kindAgent, mcpTestPackage+"/helper", map[string]any{"toolsFrom": []any{map[string]any{"mcp": from}}})
		fake.script("mcp", fakeTurn{content: "ok"})
		if _, err := ds.CallAgent(t.Context(), mcpTestPackage+"/helper", "go"); err != nil {
			t.Fatal(err)
		}
		reqs := fake.requestsOf("mcp")
		if got := toolNamesSent(t, reqs[len(reqs)-1]); len(got) != want || slices.Contains(got, loadToolsBuiltin) != (from == "*") {
			t.Fatalf("mcp %q sends %v", from, got)
		}
	}
}

// Waiting changes nothing about review: under ask a loaded function waits for
// its owner, and runs once approved, although the approval has no request of
// its own that carried the card.
func TestAWaitingFunctionKeepsItsReviewDB(t *testing.T) {
	t.Parallel()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ds, fake := provisionBulkyTools(t)
	fake.script("offered",
		fakeTurn{calls: []fakeCall{{loadToolsBuiltin, `{"names":["bulky_f07"]}`}}},
		fakeTurn{calls: []fakeCall{{"bulky_f07", "{}"}}},
		fakeTurn{content: "Waiting for you."},
		fakeTurn{content: "It said f07."},
	)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, askerPackage+"/asst", substrate.ChatInput{Message: "ask f07", Autonomy: autonomyAsk}, nil)
	if err != nil || res.Status != threadOK {
		t.Fatalf("chat = %+v, %v", res, err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 || propString(held[0], "tool") != "bulky_f07" {
		t.Fatalf("approvals = %v", held)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approved call's answer", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "It said f07."
	})
	if done := approvalRow(t, ds, held[0].ID); done.States[propApprovalState] != approvalDone || !strings.Contains(toolJSON(done.Props["output"]), "f07") {
		t.Fatalf("the approval ended %q with %v", done.States[propApprovalState], done.Props["output"])
	}
}

// A run that only plans gets neither the list nor the tool, and a tool an
// earlier message loaded is not in its requests.
func TestAPlanOnlyRunLoadsNothingDB(t *testing.T) {
	t.Parallel()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	ds, fake := provisionBulkyTools(t)
	log := logRequests(ds)
	fake.script("offered",
		fakeTurn{calls: []fakeCall{{loadToolsBuiltin, `{"names":["bulky_f07"]}`}}}, fakeTurn{content: "Loaded."},
		fakeTurn{calls: []fakeCall{{loadToolsBuiltin, `{"names":["bulky_f08"]}`}}}, fakeTurn{content: "Planned."},
	)
	const asst = askerPackage + "/asst"
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, asst, substrate.ChatInput{Message: "load f07"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ds.ChatAgent(ctx, substrate.ActorPerson, asst, substrate.ChatInput{Thread: res.Thread, Message: "plan it", Autonomy: autonomyPlan}, nil); err != nil {
		t.Fatal(err)
	}
	reqs := log.all()
	if len(reqs) != 4 || !strings.Contains(reqs[0].System, "Tools you can load") {
		t.Fatalf("%d requests, the first with %s", len(reqs), reqs[0].System)
	}
	for _, req := range reqs[2:] {
		if got := cardNames(req.Tools); !slices.Equal(got, []string{"threadtask"}) || strings.Contains(req.System, "Tools you can load") {
			t.Fatalf("a plan-only request carries %v and %s", got, req.System)
		}
	}
	if got := toolAnswers(fake.requestsOf("offered")[3], loadToolsBuiltin); len(got) != 2 || !strings.Contains(got[1], "Plan only") {
		t.Fatalf("the load of a plan-only run answered %q", got)
	}
}
