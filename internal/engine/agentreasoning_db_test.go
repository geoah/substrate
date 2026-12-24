package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/geoah/substrate/internal/substrate"
)

// The model's reasoning: streamed as its own event ahead of the text, kept
// on the assistant row as a bounded summary with the time spent, and never
// sent back to a model.

func assistantRows(t *testing.T, ds *dataset, thread string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, row := range threadMessages(t, ds, thread) {
		if row["role"] == "assistant" {
			out = append(out, row)
		}
	}
	return out
}

func TestAReasoningModelStreamsItsThinkingAndTheRowKeepsASummary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat",
		fakeTurn{reasoning: "I should look it up first.", signature: "sig-1", content: "Checking.", calls: []fakeCall{{name: "nosuch", args: `{}`}}, finish: "tool_calls"},
		fakeTurn{reasoning: "The lookup failed, so I answer plainly.", content: "hello there"},
	)
	var events []substrate.AgentEvent
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(ev substrate.AgentEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	// Per completion: every reasoning event comes before that completion's
	// first delta, and the pieces add up to the scripted thinking.
	var reasoning, text []string
	cur, curText, sawDelta := "", "", false
	flush := func() {
		if cur != "" || curText != "" {
			reasoning, text = append(reasoning, cur), append(text, curText)
		}
		cur, curText, sawDelta = "", "", false
	}
	for _, ev := range events {
		switch ev.Kind {
		case substrate.AgentEventReasoning:
			if sawDelta {
				t.Fatalf("a reasoning event after the turn's text began: %+v", events)
			}
			cur += ev.Text
		case substrate.AgentEventDelta:
			sawDelta = true
			curText += ev.Text
		case substrate.AgentEventToolStarted:
			flush()
		}
	}
	flush()
	if strings.Join(reasoning, "|") != "I should look it up first.|The lookup failed, so I answer plainly." ||
		strings.Join(text, "|") != "Checking.|hello there" {
		t.Fatalf("reasoning %q, text %q", reasoning, text)
	}
	rows := assistantRows(t, ds, res.Thread)
	if len(rows) != 2 {
		t.Fatalf("assistant rows: %d", len(rows))
	}
	for i, want := range []string{"I should look it up first.", "The lookup failed, so I answer plainly."} {
		if rows[i]["reasoning"] != want {
			t.Fatalf("row %d reasoning = %v", i, rows[i]["reasoning"])
		}
		if _, ok := rows[i]["reasoningMillis"]; !ok || intProp(rows[i], "reasoningMillis") < 0 {
			t.Fatalf("row %d reasoningMillis = %v", i, rows[i]["reasoningMillis"])
		}
	}
	// Within the run, the tool round trip carries the signed block back on
	// the assistant message that called the tool, and nowhere else.
	reqs := fake.requestsOf("chat")
	echo, _ := json.Marshal(reqs[1]["messages"])
	if strings.Count(string(echo), `"thinking_blocks"`) != 1 || !strings.Contains(string(echo), `"signature":"sig-1"`) {
		t.Fatalf("the tool round trip did not echo the signed block: %s", echo)
	}
	for _, row := range threadMessages(t, ds, res.Thread) {
		raw, _ := json.Marshal(row)
		if strings.Contains(string(raw), "sig-1") {
			t.Fatalf("a row kept the signed block: %s", raw)
		}
	}
	// A continuation replays the thread, and no reasoning reaches the model.
	fake.script("chat", fakeTurn{content: "again"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "more"}, nil); err != nil {
		t.Fatalf("continue: %v", err)
	}
	reqs = fake.requestsOf("chat")
	for i, req := range reqs {
		if i == 1 {
			continue
		}
		raw, _ := json.Marshal(req["messages"])
		if strings.Contains(string(raw), "look it up") || strings.Contains(string(raw), "lookup failed") ||
			strings.Contains(string(raw), "reasoning") {
			t.Fatalf("request %d replayed reasoning: %s", i, raw)
		}
	}
}

// refusesThinking is a provider's refusal of signed thinking whose conversation
// changed, as a gateway passes it on.
var refusesThinking = fakeTurn{status: 400, errBody: `{"error":{"message":"messages.1.content.0: Invalid signature in thinking block. The block is bound to a different conversation.","type":"invalid_request_error","code":"400"}}`}

// thinks is the turn with signed thinking before it.
func thinks(thought string, turn fakeTurn) fakeTurn {
	turn.reasoning, turn.signature = thought, "signed"
	return turn
}

// A run that changed what came before its own thinking goes on without it, as
// often as that happens, and the refused calls take none of its turns.
func TestARunGoesOnWithoutTheThinkingItsProviderRefuses(t *testing.T) {
	t.Parallel()
	ds, fake := openShopper(t)
	mustPatchInternal(t, ds, kindAgent, planner, map[string]any{"budgets": map[string]any{"maxTurns": 4}})
	fake.script("cbuyer",
		thinks("one", looksUp), thinks("two", looksUp), refusesThinking,
		thinks("three", looksUp), refusesThinking, says("Rice."))
	res := tells(t, ds, substrate.ChatInput{Message: "What is for dinner?"})
	if res.Status != threadOK || res.Reply != "Rice." || res.Turns != 4 || res.ToolCalls != 3 {
		t.Fatalf("the run ended as %+v", res)
	}
	var thoughts, rest []string
	for _, req := range fake.requestsOf("cbuyer") {
		thought := ""
		for _, m := range requestMessages(req) {
			if blocks, ok := m["thinking_blocks"].([]any); ok {
				thought += blocks[0].(map[string]any)["thinking"].(string) + " "
				delete(m, "thinking_blocks")
			}
		}
		thoughts, rest = append(thoughts, thought), append(rest, toolJSON(req["messages"]))
	}
	if !slices.Equal(thoughts, []string{"", "one ", "one two ", "", "three ", ""}) {
		t.Fatalf("the calls carried the thinking %q", thoughts)
	}
	if rest[3] != rest[2] || rest[5] != rest[4] {
		t.Fatalf("a call made again differs in more than its thinking:\n%s", strings.Join(rest, "\n"))
	}

	// With no thinking to leave out, the refusal ends the run like any other.
	fake.script("cbuyer", refusesThinking)
	if _, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, planner, substrate.ChatInput{Thread: res.Thread, Message: "And tomorrow?"}, nil); err == nil {
		t.Fatal("a refusal the run cannot help did not fail it")
	}
	if props := threadProps(t, ds, res.Thread); props["status"] != threadError || props["cause"] != substrate.CauseProviderRejected {
		t.Fatalf("the thread ended as %v, cause %v", props["status"], props["cause"])
	}
}

func TestAOneShotReasoningKeepsTheTextWithoutATime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat", fakeTurn{reasoning: "Short thought.", content: "done"})
	// A call streams to no client, so its completion is one-shot; a chat
	// turn always streams, into its hub.
	res, err := ds.CallAgent(ctx, crewPackage+"/chatter", "hi")
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	rows := assistantRows(t, ds, res.Thread)
	if len(rows) != 1 || rows[0]["reasoning"] != "Short thought." {
		t.Fatalf("assistant rows: %+v", rows)
	}
	if _, ok := rows[0]["reasoningMillis"]; ok {
		t.Fatalf("a one-shot completion recorded a thinking time: %+v", rows[0])
	}
}

func TestAModelWithoutReasoningWritesNoReasoningFields(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat", fakeTurn{content: "hello there"})
	var kinds []string
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(ev substrate.AgentEvent) {
		kinds = append(kinds, ev.Kind)
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	for _, k := range kinds {
		if k == substrate.AgentEventReasoning {
			t.Fatalf("a reasoning event from a model that streamed none: %v", kinds)
		}
	}
	for _, row := range assistantRows(t, ds, res.Thread) {
		if _, ok := row["reasoning"]; ok {
			t.Fatalf("row carries reasoning: %+v", row)
		}
		if _, ok := row["reasoningMillis"]; ok {
			t.Fatalf("row carries reasoningMillis: %+v", row)
		}
	}
}

func TestReasoningIsBoundedOnTheRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	long := strings.Repeat("é", 6000) + strings.Repeat("z", 4000)
	fake.script("chat", fakeTurn{reasoning: long, content: "done"})
	var streamed int
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(ev substrate.AgentEvent) {
		if ev.Kind == substrate.AgentEventReasoning {
			streamed += utf8.RuneCountInString(ev.Text)
		}
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	// The live stream carries every word; the row keeps the first 4000 runes.
	if streamed != 10000 {
		t.Fatalf("streamed %d runes of reasoning", streamed)
	}
	rows := assistantRows(t, ds, res.Thread)
	kept, _ := rows[0]["reasoning"].(string)
	if utf8.RuneCountInString(kept) != agentReasoningRunes || kept != strings.Repeat("é", agentReasoningRunes) {
		t.Fatalf("kept %d runes", utf8.RuneCountInString(kept))
	}
}

func TestAnAgentAskingForAReasoningSummarySendsTheThinkingKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("claude-think", fakeTurn{reasoning: "Summarized.", content: "done"})
	fake.script("chat", fakeTurn{content: "done"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/thinker", substrate.ChatInput{Message: "hi"}, func(substrate.AgentEvent) {}); err != nil {
		t.Fatalf("chat thinker: %v", err)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(substrate.AgentEvent) {}); err != nil {
		t.Fatalf("chat chatter: %v", err)
	}
	asked := fake.requestsOf("claude-think")[0]
	thinking, _ := asked["thinking"].(map[string]any)
	if thinking["type"] != "adaptive" || thinking["display"] != "summarized" || asked["reasoning_effort"] != "low" {
		t.Fatalf("request = %v", asked)
	}
	if _, sent := fake.requestsOf("chat")[0]["thinking"]; sent {
		t.Fatalf("an agent that did not ask sent thinking: %v", fake.requestsOf("chat")[0])
	}
}

func TestAnUnsignedReasoningModelEchoesReasoningContentAcrossToolTurns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat",
		fakeTurn{reasoning: "I should look it up first.", content: "", calls: []fakeCall{{name: "nosuch", args: `{}`}}, finish: "tool_calls"},
		fakeTurn{reasoning: "Got the tool answer.", content: "done"},
	)
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(substrate.AgentEvent) {})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	reqs := fake.requestsOf("chat")
	echo, _ := json.Marshal(reqs[1]["messages"])
	if !strings.Contains(string(echo), `"reasoning_content":"I should look it up first."`) {
		t.Fatalf("the tool round trip did not echo reasoning_content: %s", echo)
	}
	if strings.Contains(string(echo), `"thinking_blocks"`) {
		t.Fatalf("the unsigned round trip unexpectedly echoed thinking_blocks: %s", echo)
	}

	// A later continuation replays the thread without prior reasoning.
	fake.script("chat", fakeTurn{content: "again"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "more"}, nil); err != nil {
		t.Fatalf("continue: %v", err)
	}
	contMsgs, _ := json.Marshal(fake.requestsOf("chat")[2]["messages"])
	if strings.Contains(string(contMsgs), "look it up") || strings.Contains(string(contMsgs), "reasoning") {
		t.Fatalf("continuation replayed reasoning: %s", contMsgs)
	}
}
