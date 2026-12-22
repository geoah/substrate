package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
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
