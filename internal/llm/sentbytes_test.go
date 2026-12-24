package llm

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// heavyReply is a reply as an agent's turn gets one: reasoning, a remark and
// two calls, each long enough that its own framing hardly counts.
func heavyReply(t *testing.T) Message {
	t.Helper()
	item := func(v map[string]any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	arguments := func(word string) string { return `{"text":"` + strings.Repeat(word+" ", 500) + `"}` }
	output := strings.Join([]string{
		item(map[string]any{
			"type": "reasoning", "id": "rs_1", "encrypted_content": strings.Repeat("c2VhbGVk", 400),
			"summary": []any{map[string]any{"type": "summary_text", "text": strings.Repeat("weighing ", 80)}},
		}),
		item(map[string]any{
			"type": "message", "id": "msg_1", "role": "assistant", "phase": "commentary",
			"content": []any{map[string]any{"type": "output_text", "text": strings.Repeat("remark ", 300), "annotations": []any{}}},
		}),
		item(map[string]any{"type": "function_call", "id": "fc_1", "call_id": "call_1", "name": "peek", "arguments": arguments("first")}),
		item(map[string]any{"type": "function_call", "id": "fc_2", "call_id": "call_2", "name": "poke", "arguments": arguments("second")}),
	}, ",")
	c, _ := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
		answer(w, "application/json", responsesDoc("completed", output, `"usage":`+wholeUsage))
	})
	res, _, err := askResponses(t, c, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.ToolCalls) != 2 || res.Content == "" || res.Reasoning == "" || res.ReasoningBlocks == nil {
		t.Fatalf("the reply lost a part: %+v", res)
	}
	return Message{
		Role: RoleAssistant, Content: res.Content, ToolCalls: res.ToolCalls,
		Reasoning: res.Reasoning, ReasoningBlocks: res.ReasoningBlocks,
	}
}

// What a message is weighed at is what the wire carries for it: a text, a
// call or a thought that a kept block repeats goes out once.
func TestSentBytesCountsWhatABlockRepeatsOnce(t *testing.T) {
	heavy := heavyReply(t)
	dropped := heavy
	dropped.ToolCalls = heavy.ToolCalls[:1]
	text, thought := strings.Repeat("remark ", 300), strings.Repeat("weighing ", 300)
	call := ToolCall{ID: "toolu_1", Name: "peek", Arguments: `{"text":"` + strings.Repeat("first ", 500) + `"}`}
	blocks, err := json.Marshal([]any{
		map[string]any{"type": "text", "text": text},
		map[string]any{"type": "tool_use", "id": call.ID},
		map[string]any{"type": "thinking", "thinking": thought, "signature": strings.Repeat("c2ln", 50)},
	})
	if err != nil {
		t.Fatal(err)
	}
	signed := Message{Role: RoleAssistant, Content: text, ToolCalls: []ToolCall{call}, Reasoning: thought, ReasoningBlocks: blocks}
	half := heavy
	half.ReasoningBlocks = json.RawMessage(strings.Replace(string(heavy.ReasoningBlocks), `"encrypted_content"`, `"left_out"`, 1))
	unsigned := Message{Role: RoleAssistant, Content: text, ToolCalls: []ToolCall{call}, Reasoning: thought}
	chat := func(m Message) any { out, _ := openaiMessages(Request{Messages: []Message{m}}); return out }

	for name, c := range map[string]struct {
		m    Message
		wire any
	}{
		"responses":                         {heavy, responsesInput([]Message{heavy})},
		"responses with a dropped call":     {dropped, responsesInput([]Message{dropped})},
		"responses without its sealed half": {half, responsesInput([]Message{half})},
		"anthropic":                         {signed, assistantBlocks(signed)},
		"chat completions":                  {unsigned, chat(unsigned)},
	} {
		raw, err := json.Marshal(c.wire)
		if err != nil {
			t.Fatal(err)
		}
		got, sent := c.m.SentBytes(), len(raw)
		if got > sent || got < sent*95/100 {
			t.Errorf("%s: weighed at %d bytes, and the wire carries %d", name, got, sent)
		}
	}
}
