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
	if err != nil || res.Status != threadOverBudget || res.Turns != 4 || res.ToolCalls != 4 {
		t.Fatalf("low run = %+v, error %v", res, err)
	}
	if rows := threadMessages(t, ds, res.Thread); rows[0]["effort"] != "low" || !strings.Contains(rows[0]["context"].(string), "4 model turns") {
		t.Fatalf("user row did not record the selected budget: %+v", rows[0])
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
