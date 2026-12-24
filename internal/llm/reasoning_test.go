package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
)

// The fixtures under testdata/ are LiteLLM's openai-wire replies for
// anthropic/claude-haiku-5-5, recorded on 2026-10-17 with ids, timestamps and
// signatures redacted. A thinking model streams its text in
// delta.reasoning_content ahead of the content, and repeats it with the
// signature in delta.thinking_blocks; with reasoning_effort alone the thinking
// text is empty and only the signed block arrives.

func fixtureServer(t *testing.T, name, contentType string) *httptest.Server {
	t.Helper()
	body, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func fixtureClient(t *testing.T, name, contentType string) Client {
	t.Helper()
	client, err := New(WireOpenAI, Config{BaseURL: fixtureServer(t, name, contentType).URL, APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestOpenAIStreamsReasoningBeforeTheToolCall(t *testing.T) {
	client := fixtureClient(t, "litellm-thinking-tool-call.sse", "text/event-stream")
	var got []Delta
	res, err := client.Complete(context.Background(), Request{
		Model: "anthropic/claude-haiku-5-5", Messages: []Message{{Role: RoleUser, Content: "weather?"}},
	}, func(d Delta) {
		if (d.Text == "") == (d.Reasoning == "") {
			t.Fatalf("a delta must set exactly one of Text and Reasoning: %+v", d)
		}
		got = append(got, d)
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	const wantReasoning = "Germany's capital shifted from Bonn to Berlin after reunification, so I should get the weather for Berlin.\n\n"
	if res.Reasoning != wantReasoning {
		t.Fatalf("reasoning = %q", res.Reasoning)
	}
	var reasoning, text strings.Builder
	sawText := false
	for _, d := range got {
		if d.Reasoning != "" {
			if sawText {
				t.Fatalf("a reasoning delta after the text began: %+v", got)
			}
			reasoning.WriteString(d.Reasoning)
		}
		if d.Text != "" {
			sawText = true
			text.WriteString(d.Text)
		}
	}
	// The final thinking_blocks chunk repeats the whole text with the
	// signature: it must not be counted twice.
	if reasoning.String() != res.Reasoning {
		t.Fatalf("streamed reasoning %q, result %q", reasoning.String(), res.Reasoning)
	}
	if text.String() != res.Content || !strings.HasPrefix(res.Content, "The country is Germany.") {
		t.Fatalf("streamed text %q, content %q", text.String(), res.Content)
	}
	if strings.Contains(res.Content, "reunification, so I should") {
		t.Fatalf("the reasoning leaked into the content: %q", res.Content)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "get_weather" || res.ToolCalls[0].Arguments != `{"city": "Berlin"}` {
		t.Fatalf("tool calls = %+v", res.ToolCalls)
	}
	if res.Stop != StopToolCall {
		t.Fatalf("stop = %q", res.Stop)
	}
}

func TestOpenAIEffortWithoutThinkingTextStreamsNoReasoning(t *testing.T) {
	client := fixtureClient(t, "litellm-effort-only.sse", "text/event-stream")
	res, err := client.Complete(context.Background(), Request{
		Model: "anthropic/claude-haiku-5-5", Messages: []Message{{Role: RoleUser, Content: "37*43-17?"}},
	}, func(d Delta) {
		if d.Reasoning != "" {
			t.Fatalf("a reasoning delta from a stream with no thinking text: %+v", d)
		}
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Reasoning != "" || res.Content != "1574" {
		t.Fatalf("result = %+v", res)
	}
}

func TestOpenAIOneShotReadsReasoningContent(t *testing.T) {
	client := fixtureClient(t, "litellm-thinking-oneshot.json", "application/json")
	res, err := client.Complete(context.Background(), Request{
		Model: "anthropic/claude-haiku-5-5", Messages: []Message{{Role: RoleUser, Content: "37*43-17?"}},
	}, nil)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Content != "1574" || !strings.HasPrefix(res.Reasoning, "37*43=1591, minus 17 gives 1574.") {
		t.Fatalf("result = %+v", res)
	}
}

// The native Messages wire streams a thinking block as thinking_delta
// fragments and a signature_delta before the block stops; a
// redacted_thinking block arrives whole, with opaque data and no text.
var anthropicThinkingEvents = []string{
	`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`,
	`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Bonn moved, "}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"so Berlin."}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-part-1"}}`,
	`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-part-2"}}`,
	`{"type":"content_block_stop","index":0}`,
	`{"type":"content_block_start","index":1,"content_block":{"type":"redacted_thinking","data":"opaque-data"}}`,
	`{"type":"content_block_stop","index":1}`,
	`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Checking "}}`,
	`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Berlin."}}`,
	`{"type":"content_block_stop","index":2}`,
	`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"toolu_0","name":"get_weather","input":{}}}`,
	`{"type":"content_block_delta","index":3,"delta":{"type":"input_json_delta","partial_json":"{\"city\":\"Berlin\"}"}}`,
	`{"type":"content_block_stop","index":3}`,
	`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
	`{"type":"message_stop"}`,
}

func anthropicEventServer(t *testing.T, events []string) *anthropicServer {
	t.Helper()
	return newAnthropicServer(t, func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, e := range events {
			var typed struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal([]byte(e), &typed)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typed.Type, e)
		}
	})
}

func TestAnthropicStreamsThinkingBeforeTextAndKeepsTheSignature(t *testing.T) {
	srv := anthropicEventServer(t, anthropicThinkingEvents)
	var got []Delta
	client := newAnthropic(Config{BaseURL: srv.srv.URL, APIKey: "sk-test"})
	msg, _, err := client.complete(context.Background(), anthropicParams(Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "weather?"}},
	}), func(d Delta) { got = append(got, d) })
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	want := []Delta{{Reasoning: "Bonn moved, "}, {Reasoning: "so Berlin."}, {Text: "Checking "}, {Text: "Berlin."}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("deltas = %+v, want %+v", got, want)
	}
	thinking, redacted := msg.Content[0], msg.Content[1]
	if thinking.Type != "thinking" || thinking.Thinking != "Bonn moved, so Berlin." || thinking.Signature != "sig-part-1sig-part-2" || thinking.Text != "" {
		t.Fatalf("thinking block = %+v", thinking)
	}
	if redacted.Type != "redacted_thinking" || redacted.Data != "opaque-data" || redacted.Thinking != "" {
		t.Fatalf("redacted block = %+v", redacted)
	}
	res := anthropicResult(msg)
	if res.Reasoning != "Bonn moved, so Berlin." || res.Content != "Checking Berlin." {
		t.Fatalf("result = %+v", res)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Arguments != `{"city":"Berlin"}` || res.Stop != StopToolCall {
		t.Fatalf("tool calls = %+v, stop %q", res.ToolCalls, res.Stop)
	}
}

func TestAnthropicOneShotReadsThinkingBlocks(t *testing.T) {
	srv := newAnthropicServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "m",
			"content": []any{
				map[string]any{"type": "thinking", "thinking": "add them", "signature": "sig"},
				map[string]any{"type": "redacted_thinking", "data": "opaque"},
				map[string]any{"type": "text", "text": "4"},
			},
			"stop_reason": "end_turn",
			"usage":       map[string]any{"input_tokens": 3, "output_tokens": 2},
		})
	})
	res, err := srv.client(t, nil).Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "2+2"}},
	}, nil)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Reasoning != "add them" || res.Content != "4" {
		t.Fatalf("result = %+v", res)
	}
}

func TestAnthropicStreamWithoutThinkingCallsNoReasoningDelta(t *testing.T) {
	srv := anthropicEventServer(t, []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"usage":{"input_tokens":5,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}`,
		`{"type":"message_stop"}`,
	})
	res, err := srv.client(t, nil).Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
	}, func(d Delta) {
		if d.Reasoning != "" {
			t.Fatalf("a reasoning delta from a stream with no thinking: %+v", d)
		}
	})
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Reasoning != "" || res.Content != "hi" {
		t.Fatalf("result = %+v", res)
	}
}

// ReasoningSummary is the same `thinking` object on every wire: a request key
// on anthropic, an extra body key on openai (streamed and one-shot alike).
// Unset sends nothing.
func TestReasoningSummarySendsTheThinkingKey(t *testing.T) {
	want := `{"display":"summarized","type":"adaptive"}`
	asJSON := func(v any) string {
		b, _ := json.Marshal(v)
		return string(b)
	}
	oa := newOpenAIServer(t, func(w http.ResponseWriter, req map[string]any) {
		if req["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		jsonBody(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}}}})
	})
	openaiClient, _ := New(WireOpenAI, Config{BaseURL: oa.srv.URL, APIKey: "k", Headers: map[string]string{"X-Title": "substrate"}})
	req := Request{
		Model: "anthropic/claude-opus-5-5", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Params: Params{ReasoningEffort: "low", ReasoningSummary: true},
	}
	for _, onDelta := range []func(Delta){nil, func(Delta) {}} {
		if _, err := openaiClient.Complete(context.Background(), req, onDelta); err != nil {
			t.Fatalf("openai complete: %v", err)
		}
		if got := asJSON(oa.last["thinking"]); got != want {
			t.Fatalf("openai thinking = %s (streamed %v)", got, onDelta != nil)
		}
		if oa.last["reasoning_effort"] != "low" || oa.hdr.Get("X-Title") != "substrate" {
			t.Fatalf("the extra key displaced the rest of the request: %v %v", oa.last, oa.hdr)
		}
	}
	nonClaude := req
	nonClaude.Model = "Beam-1.0-501B-A23B"
	if _, err := openaiClient.Complete(context.Background(), nonClaude, nil); err != nil {
		t.Fatalf("openai complete (Beam): %v", err)
	}
	if _, sent := oa.last["thinking"]; sent {
		t.Fatalf("openai thinking sent for non-Claude model: %v", oa.last["thinking"])
	}
	plain := req
	plain.Params = Params{ReasoningEffort: "low"}
	if _, err := openaiClient.Complete(context.Background(), plain, nil); err != nil {
		t.Fatalf("openai complete: %v", err)
	}
	if _, sent := oa.last["thinking"]; sent {
		t.Fatalf("openai thinking sent unasked: %v", oa.last["thinking"])
	}

	an := newAnthropicServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "m",
			"content": []any{}, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
	})
	if _, err := an.client(t, nil).Complete(context.Background(), req, nil); err != nil {
		t.Fatalf("anthropic complete: %v", err)
	}
	cfg, _ := an.last["output_config"].(map[string]any)
	if got := asJSON(an.last["thinking"]); got != want || cfg["effort"] != "low" {
		t.Fatalf("anthropic thinking = %s, output_config = %v", got, an.last["output_config"])
	}
	if _, err := an.client(t, nil).Complete(context.Background(), plain, nil); err != nil {
		t.Fatalf("anthropic complete: %v", err)
	}
	if _, sent := an.last["thinking"]; sent {
		t.Fatalf("anthropic thinking sent unasked: %v", an.last["thinking"])
	}
}

// A tool round trip on the native wire: the second request carries the
// first reply's thinking and redacted_thinking blocks back unchanged, ahead
// of the text and the tool_use, signature and data intact.
func TestAnthropicEchoesSignedThinkingOnTheToolRoundTrip(t *testing.T) {
	var bodies []map[string]any
	srv := newAnthropicServer(t, func(w http.ResponseWriter, req map[string]any) {
		bodies = append(bodies, req)
		if len(bodies) == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, e := range anthropicThinkingEvents {
				var typed struct {
					Type string `json:"type"`
				}
				_ = json.Unmarshal([]byte(e), &typed)
				_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typed.Type, e)
			}
			return
		}
		jsonBody(w, map[string]any{
			"id": "msg_2", "type": "message", "role": "assistant", "model": "m",
			"content":     []any{map[string]any{"type": "text", "text": "12C"}},
			"stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
	})
	client := srv.client(t, nil)
	user := Message{Role: RoleUser, Content: "weather?"}
	first, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{user}}, func(Delta) {})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{
		user,
		{Role: RoleAssistant, Content: first.Content, ToolCalls: first.ToolCalls, ReasoningBlocks: first.ReasoningBlocks},
		{Role: RoleTool, ToolCallID: "toolu_0", ToolName: "get_weather", Content: "12C"},
	}}, nil); err != nil {
		t.Fatalf("second: %v", err)
	}
	messages, _ := bodies[1]["messages"].([]any)
	assistant, _ := messages[1].(map[string]any)
	blocks, _ := assistant["content"].([]any)
	got := make([]string, 0, len(blocks))
	for _, b := range blocks {
		raw, _ := json.Marshal(b)
		got = append(got, string(raw))
	}
	want := []string{
		`{"signature":"sig-part-1sig-part-2","thinking":"Bonn moved, so Berlin.","type":"thinking"}`,
		`{"data":"opaque-data","type":"redacted_thinking"}`,
		`{"text":"Checking Berlin.","type":"text"}`,
		`{"id":"toolu_0","input":{"city":"Berlin"},"name":"get_weather","type":"tool_use"}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("echoed assistant turn:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// A turn with no blocks echoes none.
	if _, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{
		user, {Role: RoleAssistant, Content: "hi"}, {Role: RoleUser, Content: "more"},
	}}, nil); err != nil {
		t.Fatalf("third: %v", err)
	}
	plain, _ := bodies[2]["messages"].([]any)
	if raw, _ := json.Marshal(plain[1]); string(raw) != `{"content":[{"text":"hi","type":"text"}],"role":"assistant"}` {
		t.Fatalf("plain assistant turn = %s", raw)
	}
}

// A reply can think again after it said or called something. Signed thinking is
// refused out of its place, so each text and call before it keeps its own.
func TestAnthropicSendsAReplyBackInTheOrderItCame(t *testing.T) {
	reply := []any{
		map[string]any{"type": "thinking", "thinking": "", "signature": "one"},
		map[string]any{"type": "text", "text": "Berlin first. "},
		map[string]any{"type": "tool_use", "id": "toolu_0", "name": "get_weather", "input": map[string]any{"city": "Berlin"}},
		map[string]any{"type": "text", "text": ""},
		map[string]any{"type": "redacted_thinking", "data": "two"},
		map[string]any{"type": "text", "text": "Then Bonn. "},
		map[string]any{"type": "thinking", "thinking": "And Köln?", "signature": "three"},
		map[string]any{"type": "text", "text": "And Köln."},
		map[string]any{"type": "tool_use", "id": "toolu_1", "name": "get_weather", "input": map[string]any{"city": "Bonn"}},
		map[string]any{"type": "tool_use", "id": "toolu_2", "name": "get_weather", "input": map[string]any{"city": "Köln"}},
	}
	srv := newAnthropicServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"id": "msg_1", "type": "message", "role": "assistant", "model": "m",
			"content": reply, "stop_reason": "tool_use", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
		})
	})
	res, err := srv.client(t, nil).Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "weather?"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Content != "Berlin first. Then Bonn. And Köln." || res.Reasoning != "And Köln?" || len(res.ToolCalls) != 3 {
		t.Fatalf("result = %+v", res)
	}
	told := Message{Role: RoleAssistant, Content: res.Content, ToolCalls: res.ToolCalls, ReasoningBlocks: res.ReasoningBlocks}
	sent := func(m Message) string {
		_, blocks := anthropicBlocks(m)
		var plain []any
		if err := json.Unmarshal([]byte(mustJSON(blocks)), &plain); err != nil {
			t.Fatal(err)
		}
		return mustJSON(plain)
	}
	// The empty text is left out: a request must not hold one.
	want := slices.Delete(slices.Clone(reply), 3, 4)
	if got := sent(told); got != mustJSON(want) {
		t.Fatalf("sent back\n%s\nwant\n%s", got, mustJSON(want))
	}

	// What the turn no longer says is not said for it, and what the blocks do
	// not know goes last.
	edited := told
	edited.Content = "Never mind."
	edited.ToolCalls = []ToolCall{{ID: "toolu_9", Name: "find", Arguments: "{}"}, res.ToolCalls[1]}
	if got, want := sent(edited), mustJSON([]any{
		want[0], want[3], want[5],
		map[string]any{"type": "text", "text": "Never mind."},
		map[string]any{"type": "tool_use", "id": "toolu_9", "name": "find", "input": map[string]any{}},
		want[7],
	}); got != want {
		t.Fatalf("sent back\n%s\nwant\n%s", got, want)
	}
	if len(told.ToolCalls) != 3 || told.ToolCalls[0].ID != "toolu_0" {
		t.Fatalf("the caller's own calls were changed: %+v", told.ToolCalls)
	}
}

// The openai wire keeps the signed blocks LiteLLM sends as `thinking_blocks`
// (the unsigned pieces drop) and sends them back on the assistant message.
func TestOpenAIEchoesThinkingBlocksOnTheToolRoundTrip(t *testing.T) {
	stream, err := os.ReadFile("testdata/litellm-thinking-tool-call.sse")
	if err != nil {
		t.Fatal(err)
	}
	oneShot, err := os.ReadFile("testdata/litellm-thinking-oneshot.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := newOpenAIServer(t, func(w http.ResponseWriter, req map[string]any) {
		if req["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write(stream)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(oneShot)
	})
	client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	user := Message{Role: RoleUser, Content: "weather?"}
	first, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{user}}, func(Delta) {})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	var blocks []map[string]any
	if err := json.Unmarshal(first.ReasoningBlocks, &blocks); err != nil || len(blocks) != 1 ||
		blocks[0]["signature"] != "REDACTED-SIGNATURE" || !strings.HasPrefix(blocks[0]["thinking"].(string), "Germany's capital") {
		t.Fatalf("reasoning blocks = %s (%v)", first.ReasoningBlocks, err)
	}
	second, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{
		user,
		{Role: RoleAssistant, Content: first.Content, ToolCalls: first.ToolCalls, ReasoningBlocks: first.ReasoningBlocks},
		{Role: RoleTool, ToolCallID: first.ToolCalls[0].ID, ToolName: "get_weather", Content: "12C"},
	}}, nil)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	messages, _ := srv.last["messages"].([]any)
	assistant, _ := messages[1].(map[string]any)
	var sent any
	_ = json.Unmarshal(first.ReasoningBlocks, &sent)
	echoed, _ := json.Marshal(assistant["thinking_blocks"])
	want, _ := json.Marshal(sent)
	if string(echoed) != string(want) || assistant["role"] != "assistant" || assistant["tool_calls"] == nil {
		t.Fatalf("echoed assistant message = %v", assistant)
	}
	if _, ok := messages[0].(map[string]any)["thinking_blocks"]; ok {
		t.Fatalf("the user message carried thinking_blocks: %v", messages[0])
	}
	// The one-shot reply's blocks are read off the message.
	if !strings.Contains(string(second.ReasoningBlocks), "REDACTED-SIGNATURE") {
		t.Fatalf("one-shot reasoning blocks = %s", second.ReasoningBlocks)
	}
}

// OpenAI-compatible reasoning models that stream `reasoning_content` without
// signed `thinking_blocks` receive `reasoning_content` back on assistant tool
// turns, while requests carrying `thinking_blocks` omit `reasoning_content`.
func TestOpenAIEchoesUnsignedReasoningContentWhenBlocksAreAbsent(t *testing.T) {
	var turn int
	srv := newOpenAIServer(t, func(w http.ResponseWriter, req map[string]any) {
		turn++
		if turn == 1 {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w,
				"data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"reasoning_content\":\"Need echo first.\"}}]}\n\n"+
					"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"echo\",\"arguments\":\"{\\\"x\\\":\\\"hi\\\"}\"}}]},\"finish_reason\":\"tool_calls\"}]}\n\n"+
					"data: [DONE]\n\n")
			return
		}
		jsonBody(w, map[string]any{
			"id": "cmpl_2", "object": "chat.completion", "choices": []any{
				map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "ok"}},
			},
		})
	})
	client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	user := Message{Role: RoleUser, Content: "hi"}
	first, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{user}}, func(Delta) {})
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	if first.Reasoning != "Need echo first." || len(first.ReasoningBlocks) != 0 {
		t.Fatalf("unexpected first result: reasoning=%q blocks=%s", first.Reasoning, first.ReasoningBlocks)
	}
	if _, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{
		user,
		{Role: RoleAssistant, Content: first.Content, ToolCalls: first.ToolCalls, Reasoning: first.Reasoning, ReasoningBlocks: first.ReasoningBlocks},
		{Role: RoleTool, ToolCallID: first.ToolCalls[0].ID, ToolName: "echo", Content: "\"ok\""},
	}}, nil); err != nil {
		t.Fatalf("second unsigned: %v", err)
	}
	messages, _ := srv.last["messages"].([]any)
	assistant, _ := messages[1].(map[string]any)
	if assistant["reasoning_content"] != "Need echo first." {
		t.Fatalf("unsigned tool turn reasoning_content = %v", assistant)
	}
	if _, hasBlocks := assistant["thinking_blocks"]; hasBlocks {
		t.Fatalf("unsigned tool turn unexpectedly set thinking_blocks = %v", assistant)
	}

	// When signed blocks are present, only thinking_blocks is echoed.
	blocks := json.RawMessage(`[{"signature":"sig-1","thinking":"Signed thought.","type":"thinking"}]`)
	if _, err := client.Complete(context.Background(), Request{Model: "m", Messages: []Message{
		user,
		{Role: RoleAssistant, ToolCalls: first.ToolCalls, Reasoning: "Signed thought.", ReasoningBlocks: blocks},
		{Role: RoleTool, ToolCallID: first.ToolCalls[0].ID, ToolName: "echo", Content: "\"ok\""},
	}}, nil); err != nil {
		t.Fatalf("third signed: %v", err)
	}
	signedMsgs, _ := srv.last["messages"].([]any)
	signedAssistant, _ := signedMsgs[1].(map[string]any)
	if _, hasReas := signedAssistant["reasoning_content"]; hasReas {
		t.Fatalf("signed tool turn unexpectedly set reasoning_content = %v", signedAssistant)
	}
	if _, hasBlocks := signedAssistant["thinking_blocks"]; !hasBlocks {
		t.Fatalf("signed tool turn omitted thinking_blocks = %v", signedAssistant)
	}
}

func TestBeamAcceptsReplayedHistoryWithoutReasoning(t *testing.T) {
	const header = "Reflection-Missing-Reasoning-Strategy"
	srv := newOpenAIServer(t, func(w http.ResponseWriter, req map[string]any) {
		if req["stream"] == true {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		jsonBody(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "ok"}}}})
	})
	user := Message{Role: RoleUser, Content: "hello"}
	reply := Message{Role: RoleAssistant, Content: "hi"}
	call := Message{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "one", Name: "echo", Arguments: "{}"}}}
	result := Message{Role: RoleTool, ToolCallID: "one", ToolName: "echo", Content: "ok"}
	thought := call
	thought.Reasoning = "Check first."
	const beam = "Beam-1.0-501B-A23B"
	for _, tc := range []struct {
		name, model      string
		messages         []Message
		configured, want string
	}{
		{"first", beam, []Message{user}, "", ""},
		{"follow-up", beam, []Message{user, reply, user}, "", "auto"},
		{"gateway", "reflection/" + beam, []Message{user, reply, user}, "", "auto"},
		{"tool without reasoning", beam, []Message{user, call, result}, "", "auto"},
		{"tool with reasoning", beam, []Message{user, thought, result}, "", ""},
		{"mixed", beam, []Message{user, reply, user, thought, result}, "", "auto"},
		{"unrelated", "sunbeam-1", []Message{user, reply, user}, "", ""},
		{"configured", beam, []Message{user, reply, user}, "custom", "custom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := Config{BaseURL: srv.srv.URL, APIKey: "k"}
			if tc.configured != "" {
				cfg.Headers = map[string]string{header: tc.configured}
			}
			client, err := New(WireOpenAI, cfg)
			if err != nil {
				t.Fatal(err)
			}
			for _, stream := range []func(Delta){nil, func(Delta) {}} {
				if _, err := client.Complete(t.Context(), Request{Model: tc.model, Messages: tc.messages}, stream); err != nil {
					t.Fatal(err)
				}
				if got := srv.hdr.Get(header); got != tc.want {
					t.Fatalf("header = %q, want %q", got, tc.want)
				}
				msgs := srv.last["messages"].([]any)
				for i, m := range tc.messages {
					got, present := msgs[i].(map[string]any)["reasoning_content"]
					if present != (m.Reasoning != "") || present && got != m.Reasoning {
						t.Fatalf("message %d reasoning_content = %v, want %q", i, got, m.Reasoning)
					}
				}
			}
		})
	}
}

// A stream whose reasoning alone passes the cumulative bound is cut off
// with an error rather than held in memory.
func TestOpenAIStreamIsBoundedIncludingReasoning(t *testing.T) {
	piece := strings.Repeat("x", 1<<20)
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		for range 17 {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%q}}]}\n\n", piece)
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	})
	client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	_, err := client.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
	}, func(Delta) {})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("an oversized reasoning stream: %v", err)
	}
}

// Every field a streamed tool call keeps counts against the bound, and an
// endpoint cannot open tool calls without end by choosing new indexes.
func TestOpenAIStreamBoundsToolCalls(t *testing.T) {
	stream := func(chunks func(w http.ResponseWriter)) error {
		srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
			w.Header().Set("Content-Type", "text/event-stream")
			chunks(w)
			_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		})
		client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
		_, err := client.Complete(context.Background(), Request{
			Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		}, func(Delta) {})
		return err
	}
	id := strings.Repeat("i", 1<<20)
	err := stream(func(w http.ResponseWriter) {
		for i := range 17 {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":%q,\"type\":\"function\",\"function\":{\"name\":\"n\"}}]}}]}\n\n", i, id)
		}
	})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("17 MiB of tool call ids: %v", err)
	}
	err = stream(func(w http.ResponseWriter) {
		for i := range maxToolCalls + 1 {
			_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":\"c\",\"type\":\"function\",\"function\":{\"name\":\"n\"}}]}}]}\n\n", i*1000)
		}
	})
	if err == nil || !strings.Contains(err.Error(), "tool calls") {
		t.Fatalf("%d tool calls: %v", maxToolCalls+1, err)
	}
}

// One event line past the bound fails the read before the SDK can buffer
// it whole, terminated or not.
func TestOpenAIStreamBoundsOneLine(t *testing.T) {
	for _, terminated := range []bool{true, false} {
		srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"")
			chunk := strings.Repeat("x", 64<<10)
			for range (maxStreamLine / len(chunk)) + 2 {
				_, _ = fmt.Fprint(w, chunk)
			}
			if terminated {
				_, _ = fmt.Fprint(w, "\"}}]}\n\ndata: [DONE]\n\n")
			}
		})
		client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
		_, err := client.Complete(context.Background(), Request{
			Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		}, func(Delta) {})
		if err == nil || !strings.Contains(err.Error(), "stream line exceeds") {
			t.Fatalf("an oversized line (terminated %v): %v", terminated, err)
		}
	}
}
