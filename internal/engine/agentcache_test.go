package engine

import (
	"fmt"
	"slices"
	"testing"

	"github.com/geoah/substrate/internal/llm"
)

// spelled is a conversation of one message for each letter: u for what a
// person or the substrate said, c for a turn that calls a tool, t for the
// tool's answer, r for a reply and w for the row that starts a run whose work
// went on. p is a block a run was shown and no row holds.
func spelled(letters string) []llm.Message {
	var out []llm.Message
	for i, letter := range letters {
		m := llm.Message{Role: llm.RoleUser, Content: fmt.Sprint(i)}
		switch letter {
		case 'c':
			m = llm.Message{Role: llm.RoleAssistant, ToolCalls: []llm.ToolCall{{ID: m.Content, Name: "query", Arguments: "{}"}}}
		case 't':
			m = llm.Message{Role: llm.RoleTool, ToolCallID: fmt.Sprint(i - 1), ToolName: "query", Content: m.Content}
		case 'r':
			m.Role = llm.RoleAssistant
		case 'w':
			m.Content = toolJSON((&nextRun{openSteps: i}).envelope(""))
		}
		out = append(out, m)
	}
	return out
}

// Every request names the last message a later run is sent again as it is. A
// run's first request names where the run before set out from beside it, and
// the others their own last message.
func TestARunNamesWhereALaterRequestRepeatsTheConversationUpTo(t *testing.T) {
	for name, tc := range map[string]struct {
		messages string
		stored   int
		want     []int
	}{
		"a thread's first request":           {"u", 1, []int{-1, 0}},
		"its next ones":                      {"uctct", 1, []int{0, 4}},
		"a second message":                   {"uctru", 5, []int{0, 4}},
		"a resumed run shown its plan":       {"uctrup", 5, []int{0, 4}},
		"its next request":                   {"uctrupct", 5, []int{4, 7}},
		"a plan before the message":          {"uctrpu", 4, []int{0, 3}},
		"a run after two others":             {"uctuructru", 10, []int{5, 9}},
		"two messages between two runs":      {"ructruuctru", 11, []int{6, 10}},
		"two messages that start this one":   {"uctructruu", 10, []int{4, 9}},
		"what joined a run that was going":   {"uctuctuctru", 11, []int{0, 10}},
		"what joined the run before":         {"uctructuctru", 12, []int{4, 11}},
		"work that went on without a reply":  {"uctwctuctw", 10, []int{3, 9}},
		"a message beside such a row":        {"uctwuctru", 9, []int{4, 8}},
		"a notice after the turn's messages": {"uu", 1, []int{-1, 0}},
		"no history left of a compaction":    {"uct", 0, []int{-1, 2}},
	} {
		t.Run(name, func(t *testing.T) {
			l := &agentLoop{stored: tc.stored}
			if got := l.cacheEnds(spelled(tc.messages)); !slices.Equal(got, tc.want) {
				t.Fatalf("%s after %d stored ends at %v, want %v", tc.messages, tc.stored, got, tc.want)
			}
		})
	}
}

// The plan a run is shown has no row, so what the thread holds ends before it.
func TestThePlanARunIsShownIsNoPartOfWhatIsStored(t *testing.T) {
	for name, tc := range map[string]struct {
		in                 agentInvocation
		block              string
		historyLen, stored int
		at, want           int
	}{
		"after what resumed the run":  {agentInvocation{resume: true}, "the plan", 5, 5, 5, 5},
		"after a nudge no row holds":  {agentInvocation{continued: true}, "the plan", 4, 4, 5, 4},
		"before a person's message":   {agentInvocation{}, "the plan", 4, 5, 4, 4},
		"no plan":                     {agentInvocation{}, "", 4, 5, -1, 5},
		"a run that answers what was": {agentInvocation{resume: true, unanswered: true}, "the plan", 5, 5, 5, 5},
	} {
		t.Run(name, func(t *testing.T) {
			messages := spelled("uctru")
			l := &agentLoop{
				in: tc.in, planBlock: tc.block, historyLen: tc.historyLen, stored: tc.stored,
				plans: []map[string]any{{"name": "trip", "steps": []any{}}},
			}
			shown := l.showPlans(messages)
			at := slices.IndexFunc(shown, func(m llm.Message) bool { return m.Content == "the plan" })
			if at != tc.at || l.stored != tc.want {
				t.Fatalf("the plan is at %d and %d messages are stored, want %d and %d", at, l.stored, tc.at, tc.want)
			}
		})
	}
}
