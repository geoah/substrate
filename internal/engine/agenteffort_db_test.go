package engine

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestChatEffortBoundsOneRunAndTravelsWithTheSend(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	ds, fake, _ := provisionMCPAgent(t)
	const agent = mcpTestPackage + "/helper"
	input := substrate.ChatInput{Message: "Check issues", MessageID: "check-widgets", Effort: "low"}
	query := fakeTurn{calls: []fakeCall{{"mcp_demo_list_issues", "{}"}}}
	fake.script("mcp", query, query, query, query, fakeTurn{content: "done"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, input, nil)
	if err != nil || res.Status != threadOverBudget || res.Turns != 4 || res.ToolCalls != 3 {
		t.Fatalf("low run = %+v, error %v", res, err)
	}
	if rows := threadMessages(t, ds, res.Thread); rows[0]["effort"] != "low" || !strings.Contains(rows[0]["context"].(string), "4 model turns") {
		t.Fatalf("user row did not record the selected budget: %+v", rows[0])
	}
	if rows := toolRowsOf(t, ds, res.Thread); len(rows) != 4 || rows[3]["ok"] != false || !strings.Contains(rows[3]["content"].(string), "turn limit") {
		t.Fatalf("provider ignored tool choice, expected a refusal: %+v", rows)
	}
	input.Effort = "high"
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, input, nil); !errors.Is(err, substrate.ErrMessageIDTaken) {
		t.Fatalf("reused message ID with a different effort: %v", err)
	}
	next, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Thread: res.Thread, Message: "finish"}, nil)
	if err != nil || next.Reply != "done" {
		t.Fatalf("default continuation = %+v, error %v", next, err)
	}
	moss, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil || moss.Budgets.MaxTurns != 16 || moss.Budgets.HighEffortMaxTurns != 64 || moss.Budgets.HighEffortMaxToolCalls != 256 {
		t.Fatalf("Moss = %+v, error %v", moss, err)
	}
}

func TestChatEffortHighUsesOnlyTheDeclaredExtraTurns(t *testing.T) {
	t.Parallel()
	ds, fake, _ := provisionMCPAgent(t)
	const agent = mcpTestPackage + "/helper"
	mustPatchInternal(t, ds, kindAgent, agent, map[string]any{"budgets": map[string]any{
		"maxTurns": 2, "maxToolCalls": 1, "highEffortMaxTurns": 3, "highEffortMaxToolCalls": 2,
	}})
	query := fakeTurn{calls: []fakeCall{{"mcp_demo_list_issues", "{}"}}}
	fake.script("mcp", query, query, fakeTurn{content: "verified"}, query, query)
	run := func(effort string) *substrate.AgentResult {
		t.Helper()
		res, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, agent, substrate.ChatInput{Message: "Verify issues", Effort: effort}, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	if res := run("high"); res.Reply != "verified" || res.Turns != 3 || res.ToolCalls != 2 {
		t.Fatalf("extended chat = %+v", res)
	}
	if res := run(""); res.Status != threadOverBudget || res.Turns != 2 || res.ToolCalls != 1 {
		t.Fatalf("subsequent ordinary chat = %+v", res)
	}
}

// Work in a sandbox takes the high-effort limits, whoever chose the sandbox
// and whatever starts the run. An effort its person chose stays a ceiling.
func TestAChatInASandboxTakesTheHighLimits(t *testing.T) {
	t.Parallel()
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	mustPatchInternal(t, ds, kindAgent, leadAgent, map[string]any{"budgets": map[string]any{
		"maxTurns": 5, "maxToolCalls": 4, "highEffortMaxTurns": 8, "highEffortMaxToolCalls": 7,
	}})
	look := fakeTurn{calls: []fakeCall{{envATool, `{}`}}}
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	run := func(t *testing.T, in substrate.ChatInput, script ...fakeTurn) *substrate.AgentResult {
		t.Helper()
		in.Message = "Fix the parser"
		fake.script(leadModel, append(script, fakeTurn{content: "Fixed."})...)
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	looks := func(n int) []fakeTurn { return slices.Repeat([]fakeTurn{look}, n) }

	if res := run(t, substrate.ChatInput{Environment: "env-a"}, looks(7)...); res.Status != threadOK || res.Turns != 8 || res.ToolCalls != 7 {
		t.Fatalf("a chat opened in a sandbox = %+v", res)
	}
	// The run that opens the sandbox works in it from then on.
	chose := run(t, substrate.ChatInput{}, append([]fakeTurn{chooseTurn("env-a")}, looks(6)...)...)
	if chose.Status != threadOK || chose.Turns != 8 || chose.ToolCalls != 7 {
		t.Fatalf("a chat that opened a sandbox = %+v", chose)
	}
	if res := run(t, substrate.ChatInput{Thread: chose.Thread}, looks(7)...); res.Status != threadOK || res.Turns != 8 {
		t.Fatalf("its next message = %+v", res)
	}
	// One that opens it with the last of its tools is told that it has more.
	before := len(fake.requestsOf(leadModel))
	lists := fakeTurn{calls: []fakeCall{{"threadtask", `{"op":"list"}`}}}
	if res := run(t, substrate.ChatInput{}, lists, lists, lists, chooseTurn("env-a"), look, look); res.Status != threadOK || res.Turns != 7 {
		t.Fatalf("a chat that opened a sandbox on its last turn with tools = %+v", res)
	}
	reqs := fake.requestsOf(leadModel)[before:]
	if !strings.HasPrefix(lastMessageText(reqs[3]), chatBudgetNudge) || lastMessageText(reqs[4]) != moreTurns || lastMessageText(reqs[5]) == moreTurns {
		t.Fatalf("it was told %q, then %q, then %q", lastMessageText(reqs[3]), lastMessageText(reqs[4]), lastMessageText(reqs[5]))
	}
	extends(t, reqs[4], reqs[5])
	// A report and Continue resume the request with the effort it was given.
	// The model asks for tools as long as it may.
	for effort, turns := range map[string]int{"": 8, "high": 8, "medium": 5, "low": 5} {
		res := run(t, substrate.ChatInput{Environment: "env-a", Effort: effort})
		fake.script(leadModel, looks(turns)...)
		tellThread(t, ds, res.Thread)
		if _, err := ds.SweepResolutions(t.Context()); err != nil {
			t.Fatal(err)
		}
		waitUntil(t, "the resumed run to settle", func() bool {
			_, live := ds.runningThreads.Load(res.Thread)
			return !live && threadProps(t, ds, res.Thread)["status"] != threadOK
		})
		if props := threadProps(t, ds, res.Thread); props["status"] != threadOverBudget || intProp(props, "turns") != 1+turns {
			t.Fatalf("a request of effort %q resumed for %d turns and settled %v, want %d", effort, intProp(props, "turns")-1, props["status"], turns)
		}
	}
	fake.script(leadModel, looks(4+5)...)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, leadAgent, substrate.ChatInput{Environment: "env-a", Effort: "low", Message: "Fix the parser"}, nil)
	if err != nil || res.Status != threadOverBudget || res.Turns != 4 {
		t.Fatalf("a request of low effort = %+v, %v", res, err)
	}
	if res, err = ds.ContinueAgentTurn(ctx, substrate.ActorPerson, res.Thread, nil); err != nil || res.Status != threadOverBudget || res.Turns != 5 {
		t.Fatalf("its person's Continue = %+v, %v", res, err)
	}
	helper := agentLoop{in: agentInvocation{mode: agentModeSubagent, environmentBinding: "env-a"}, limits: vocabulary.AgentBudgets{MaxTurns: 5, HighEffortMaxTurns: 8}}
	if helper.sandboxLimits(); helper.limits.MaxTurns != 5 {
		t.Fatal("a helper takes the limits of its caller's chat")
	}
	if res := run(t, substrate.ChatInput{Environment: noSandbox}, slices.Repeat([]fakeTurn{{calls: []fakeCall{{"threadtask", `{"op":"list"}`}}}}, 4)...); res.Turns != 5 {
		t.Fatalf("a chat without a sandbox = %+v", res)
	}
}

func TestChatReservesAnAnswerAfterTools(t *testing.T) {
	t.Parallel()
	ds, fake, _ := provisionMCPAgent(t)
	const agent = mcpTestPackage + "/helper"
	query := fakeTurn{calls: []fakeCall{{"mcp_demo_list_issues", "{}"}}}
	fake.script("mcp", query, query, query, fakeTurn{content: "Which project?"})
	res, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, agent, substrate.ChatInput{Message: "Find it", Effort: "low"}, nil)
	if err != nil || res.Status != threadOK || res.Turns != 4 || res.ToolCalls != 3 || res.Reply != "Which project?" {
		t.Fatalf("chat = %+v, error %v", res, err)
	}
	reqs := fake.requestsOf("mcp")
	if len(reqs) != 4 || reqs[2]["tool_choice"] != nil || reqs[3]["tool_choice"] != "none" || reqs[3]["tools"] == nil {
		t.Fatal("expected tools through turn three and replay with tool choice disabled on turn four")
	}
	wantConversation(t, "warning", reqs[2], "user:Find it", "assistant", "tool", "assistant", "tool", "user:"+chatBudgetNudge)
	// The warning stays where the turn after it read it: a provider refuses
	// signed thinking whose earlier messages changed.
	wantConversation(t, "answer", reqs[3], "user:Find it", "assistant", "tool", "assistant", "tool", "user:"+chatBudgetNudge, "assistant", "tool", "user:"+chatAnswerNudge)
	if rows := rolesByTurn(t, ds, res.Thread); len(rows) != 8 {
		t.Fatalf("budget notices leaked into history: %v", rows)
	}
}
