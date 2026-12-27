package engine

import (
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/vocabulary"
)

// queueRow is one stored message row of a thread, for the replay tests.
func queueRow(id, role string, turn int, more map[string]any) threadRow {
	props := map[string]any{"role": role, "turn": float64(turn), "content": id}
	for k, v := range more {
		props[k] = v
	}
	return threadRow{id: id, props: props}
}

func callsOf(ids ...string) map[string]any {
	calls := make([]any, 0, len(ids))
	for _, id := range ids {
		calls = append(calls, map[string]any{"id": id, "name": "query", "arguments": "{}"})
	}
	return map[string]any{"toolCalls": calls}
}

// replayed is what a replay of rows hands the model, as `role:content`, a
// tool result as `tool:<call id>`.
func replayed(rows []threadRow) string {
	replayOrder(rows)
	msgs, _, _ := replayView(rows, true, nil)
	out := make([]string, 0, len(msgs))
	for _, m := range msgs {
		switch {
		case m.Role == llm.RoleTool:
			out = append(out, "tool:"+m.ToolCallID)
		case len(m.ToolCalls) > 0:
			out = append(out, "assistant:calls")
		default:
			out = append(out, m.Role+":"+m.Content)
		}
	}
	return strings.Join(out, " ")
}

// A message sent while a turn runs is created at once, so creation order
// puts it before the reply that was streaming and the results of the calls
// under way. Replay reads it where the model did: behind every row created
// later under a smaller ordinal (decision 0318). Each case's rows are in
// creation order.
func TestReplayReadsAQueuedMessageWhereTheModelDid(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		rows []threadRow
		want string
	}{
		{
			// Sent while the call that asked for a tool was in flight: its
			// ordinal is past that reply's and below the result's.
			name: "sent during the call that made a tool call",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("q1", "user", 2, nil),
				queueRow("a1", "assistant", 1, callsOf("c0")),
				queueRow("t1", "tool", 3, map[string]any{"toolCallId": "c0"}),
				queueRow("a2", "assistant", 4, nil),
			},
			want: "user:m0 assistant:calls tool:c0 user:q1 assistant:a2",
		},
		{
			// Sent while the tools ran: the results' ordinals were drawn
			// before it.
			name: "sent while two calls ran",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("a1", "assistant", 1, callsOf("c0", "c1")),
				queueRow("q1", "user", 4, nil),
				queueRow("t1", "tool", 2, map[string]any{"toolCallId": "c0"}),
				queueRow("t2", "tool", 3, map[string]any{"toolCallId": "c1"}),
				queueRow("a2", "assistant", 5, nil),
			},
			want: "user:m0 assistant:calls tool:c0 tool:c1 user:q1 assistant:a2",
		},
		{
			// Sent while the final answer streamed: it starts the next turn,
			// and the conversation the next turn sends ends on it.
			name: "sent during the final answer",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("q1", "user", 2, nil),
				queueRow("a1", "assistant", 1, nil),
			},
			want: "user:m0 assistant:a1 user:q1",
		},
		{
			name: "two sent during one call keep their order",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("q1", "user", 2, nil),
				queueRow("q2", "user", 3, nil),
				queueRow("a1", "assistant", 1, nil),
				queueRow("a2", "assistant", 4, nil),
			},
			want: "user:m0 assistant:a1 user:q1 user:q2 assistant:a2",
		},
		{
			// A resolution's system row written while an assistant reply
			// streams draws a larger ordinal than the reply, so replay puts
			// it after the reply rather than leaving the assistant last.
			name: "a system row written mid-reply moves behind the reply it followed",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("s1", msgRoleSystem, 2, nil),
				queueRow("a1", "assistant", 1, nil),
			},
			want: "user:m0 assistant:a1 user:s1",
		},
		{
			// Two resolution rows committed while an assistant turn streamed
			// both stay in ordinal order after the assistant reply.
			name: "concurrent resolutions written before streaming reply preserve ordinal order",
			rows: []threadRow{
				queueRow("m0", "user", 46, nil),
				queueRow("s1", msgRoleSystem, 48, nil),
				queueRow("s2", msgRoleSystem, 49, nil),
				queueRow("a1", "assistant", 47, nil),
			},
			want: "user:m0 assistant:a1 user:s1 user:s2",
		},
		{
			name: "a thread nobody sent into mid-turn replays as stored",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("a1", "assistant", 1, callsOf("c0")),
				queueRow("t1", "tool", 2, map[string]any{"toolCallId": "c0"}),
				queueRow("a2", "assistant", 3, nil),
				queueRow("m1", "user", 4, nil),
				queueRow("a3", "assistant", 5, nil),
			},
			want: "user:m0 assistant:calls tool:c0 assistant:a2 user:m1 assistant:a3",
		},
		{
			// A message and a resolution written while a reply streamed both
			// move behind the reply in ordinal order.
			name: "a resolution written between the message and the late reply",
			rows: []threadRow{
				queueRow("m0", "user", 0, nil),
				queueRow("q1", "user", 2, nil),
				queueRow("s1", msgRoleSystem, 3, nil),
				queueRow("a1", "assistant", 1, nil),
			},
			want: "user:m0 assistant:a1 user:q1 user:s1",
		},
		{
			// Rows from before ordinals were unique, or with none: a row of
			// an equal ordinal moves nothing, and nothing moves past a row
			// that carries none.
			name: "an equal or missing ordinal stops the move",
			rows: []threadRow{
				queueRow("m0", "user", 1, nil),
				queueRow("a1", "assistant", 1, nil),
				{id: "a2", props: map[string]any{"role": "assistant", "content": "a2"}},
				queueRow("a3", "assistant", 0, nil),
			},
			want: "user:m0 assistant:a1 assistant:a2 assistant:a3",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := replayed(tc.rows); got != tc.want {
				t.Fatalf("replayed\n  %s\nwant\n  %s", got, tc.want)
			}
		})
	}
}

// A write left in doubt is settled by its row, and only by its own: the row
// under the message's id, in its thread, at the ordinal it drew, saying what
// it says. Another message that won the same id elsewhere is not it, so the
// loop is never handed text no row of its thread holds.
func TestAQueuedMessageLandedOnlyAsItsOwnRow(t *testing.T) {
	t.Parallel()
	m := &queuedMessage{id: "q1", turn: 4, message: llm.Message{Role: llm.RoleUser, Content: "only the open ones"}}
	row := func(change func(props map[string]any)) *erow {
		props := map[string]any{
			"role": "user", "content": "only the open ones", "turn": float64(4),
			msgRelThread: referenceValueOf(vocabulary.RecordPath(typeThread, "th1")),
		}
		change(props)
		return &erow{Kind: typeMessage, ID: "q1", Props: props}
	}
	if !m.landedAs(row(func(map[string]any) {}), "th1") {
		t.Fatal("the message's own row was not taken as landed")
	}
	deleted := row(func(map[string]any) {})
	now := nowUTC()
	deleted.DeletedAt = &now
	for name, other := range map[string]*erow{
		"no row":             nil,
		"a deleted row":      deleted,
		"another thread's":   row(func(p map[string]any) { p[msgRelThread] = referenceValueOf(vocabulary.RecordPath(typeThread, "th2")) }),
		"another ordinal":    row(func(p map[string]any) { p["turn"] = float64(5) }),
		"other pictures":     row(func(p map[string]any) { p["images"] = []any{"other"} }),
		"another text":       row(func(p map[string]any) { p["content"] = "something else" }),
		"not a user message": row(func(p map[string]any) { p["role"] = "assistant" }),
	} {
		if m.landedAs(other, "th1") {
			t.Errorf("%s was taken as the message's own row", name)
		}
	}
}
