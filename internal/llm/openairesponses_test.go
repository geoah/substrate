package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

// The Responses half of the openai adapter against a server that speaks that
// API: the request it puts on the wire and the result it reads back.

const responsesKey = "zq-responses-key-fixture"

// responsesClientAt is an openai-wire client that speaks Responses to baseURL,
// which the host rule would send to Chat Completions.
func responsesClientAt(t *testing.T, baseURL string, cfg Config) Client {
	t.Helper()
	cfg.BaseURL = baseURL
	if cfg.APIKey == "" {
		cfg.APIKey = responsesKey
	}
	c := newOpenAI(cfg, false)
	c.responses = true
	return c
}

// responsesAt answers every request with respond and returns a client of it.
func responsesAt(t *testing.T, respond func(w http.ResponseWriter, req map[string]any)) (Client, *openaiServer) {
	t.Helper()
	srv := newOpenAIServer(t, respond)
	return responsesClientAt(t, srv.srv.URL+"/v1", Config{}), srv
}

// responsesStream is a streamed reply of the given events, each one JSON.
func responsesStream(events ...string) string {
	var b strings.Builder
	for _, e := range events {
		var head struct {
			Type string `json:"type"`
		}
		_ = json.Unmarshal([]byte(e), &head)
		fmt.Fprintf(&b, "event: %s\ndata: %s\n\n", head.Type, e)
	}
	return b.String()
}

const (
	reasoningItem = `{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"thinking"}],"encrypted_content":"sealed"}`
	messageItem   = `{"type":"message","id":"msg_1","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"Look","annotations":[]},{"type":"output_text","text":"ing."}]}`
	firstCall     = `{"type":"function_call","id":"fc_1","call_id":"call_1","name":"peek","arguments":"{\"id\":\"x\"}"}`
	secondCall    = `{"type":"function_call","id":"fc_2","call_id":"call_2","name":"poke","arguments":"{}"}`
	wholeUsage    = `{"input_tokens":100,"input_tokens_details":{"cached_tokens":60,"cache_write_tokens":30},"output_tokens":7}`
)

func responsesDoc(status, output, rest string) string {
	doc := `{"object":"response","status":"` + status + `","output":[` + output + `]`
	if rest != "" {
		doc += "," + rest
	}
	return doc + "}"
}

func askResponses(t *testing.T, c Client, stream bool) (*Result, []Delta, error) {
	t.Helper()
	var deltas []Delta
	var onDelta func(Delta)
	if stream {
		onDelta = func(d Delta) { deltas = append(deltas, d) }
	}
	res, err := c.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
	}, onDelta)
	return res, deltas, err
}

func TestTheHostAloneChoosesTheResponsesAPI(t *testing.T) {
	for base, want := range map[string]bool{
		"https://api.openai.com/v1":                   true,
		"https://API.OpenAI.com:443/v1/":              true,
		"https://eu.api.openai.com/v1":                true,
		"https://openai.com/v1":                       false,
		"https://api.openai.com.example.com/v1":       false,
		"https://notapi.openai.com/v1":                false,
		"https://gateway.example.com/api.openai.com":  false,
		"https://openrouter.example.com/api/v1":       false,
		"http://127.0.0.1:4000/v1":                    false,
		"https://api.openai.com@gateway.example.com/": false,
	} {
		if got := responsesEndpoint(base); got != want {
			t.Errorf("responsesEndpoint(%q) = %v, want %v", base, got, want)
		}
	}
	for name, c := range map[string]struct {
		client *openaiClient
		want   bool
	}{
		"own":     {newOpenAI(Config{BaseURL: "https://api.openai.com/v1"}, false), true},
		"default": {newOpenAI(Config{}, false), true},
		"gateway": {newOpenAI(Config{BaseURL: "https://gateway.example.com/v1"}, false), false},
		"azure":   {newOpenAI(Config{BaseURL: "https://eu.api.openai.com/v1"}, true), false},
	} {
		if c.client.responses != c.want {
			t.Errorf("%s: responses = %v, want %v", name, c.client.responses, c.want)
		}
	}
}

func TestARowOnAnotherHostStillCallsChatCompletions(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		answer(w, "application/json", openaiOneShot(openaiUsageJSON))
	})
	c, err := New(WireOpenAI, Config{BaseURL: srv.srv.URL + "/v1", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := askResponses(t, c, false); err != nil {
		t.Fatal(err)
	}
	if srv.path != "/v1/chat/completions" {
		t.Fatalf("path = %q", srv.path)
	}
}

func TestResponsesRequestBody(t *testing.T) {
	c, srv := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
		answer(w, "application/json", responsesDoc("completed", messageItem, ""))
	})
	c.(*openaiClient).cacheKey = true
	zero := float32(0)
	blocks := `[{"type":"thinking","thinking":"another wire's","signature":"s"},` +
		reasoningItem + "," + messageItem + "," + firstCall + "," + secondCall + "]"
	req := Request{
		Model: "gpt-x", System: "be brief",
		Messages: []Message{
			{Role: RoleUser, Content: "go", Context: "today"},
			{Role: RoleAssistant, Content: "Earlier.", ToolCalls: []ToolCall{{ID: "old_1", Name: "peek", Arguments: "{}"}}},
			{Role: RoleTool, ToolCallID: "old_1", ToolName: "peek", Content: "seen"},
			{Role: RoleUser, Context: "only context"},
			// The engine dropped call_2 and holds a call no item does.
			{
				Role: RoleAssistant, Content: "Looking.", ReasoningBlocks: json.RawMessage(blocks),
				ToolCalls: []ToolCall{{ID: "call_1", Name: "peek", Arguments: `{"id":"x"}`}, {ID: "call_3", Name: "peek", Arguments: "{}"}},
			},
			{Role: RoleTool, ToolCallID: "call_1", Content: ""},
		},
		Tools: []Tool{
			{Name: "peek", Description: "look", Parameters: map[string]any{"type": "object"}},
			{Name: "poke", Parameters: map[string]any{"type": "object"}, Deferred: true},
		},
		DisableTools: true,
		Params:       Params{Temperature: &zero, MaxTokens: 16000, ReasoningEffort: "low", ReasoningSummary: true},
		Cache:        &Cache{Key: "thread-1", TTL: CacheTTL1h, Ends: []int{0}},
	}
	if _, err := c.Complete(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	want := `{
	 "model": "gpt-x",
	 "instructions": "be brief",
	 "input": [
	  {"role":"user","content":[{"type":"input_text","text":"go"},{"type":"input_text","text":"today"}]},
	  {"role":"assistant","content":"Earlier."},
	  {"type":"function_call","call_id":"old_1","name":"peek","arguments":"{}"},
	  {"type":"function_call_output","call_id":"old_1","output":"seen"},
	  {"role":"user","content":[{"type":"input_text","text":"only context"}]},
	  ` + reasoningItem + `,
	  ` + messageItem + `,
	  ` + firstCall + `,
	  {"type":"function_call","call_id":"call_3","name":"peek","arguments":"{}"},
	  {"type":"function_call_output","call_id":"call_1","output":""}
	 ],
	 "tools": [
	  {"type":"function","name":"peek","description":"look","parameters":{"type":"object"},"strict":false},
	  {"type":"function","name":"poke","parameters":{"type":"object"},"strict":false}
	 ],
	 "tool_choice": "none",
	 "max_output_tokens": 16000,
	 "temperature": 0,
	 "reasoning": {"effort":"low"},
	 "prompt_cache_key": "thread-1",
	 "store": false
	}`
	sameDoc(t, srv.last, want)
	if srv.path != "/v1/responses" || srv.auth != "Bearer "+responsesKey {
		t.Fatalf("path %q, authorization %q", srv.path, srv.auth)
	}

	// Nothing unset goes out, and a row that did not opt in sends no cache key.
	c.(*openaiClient).cacheKey = false
	if _, err := c.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		DisableTools: true, Cache: &Cache{Key: "thread-1"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	sameDoc(t, srv.last, `{"model":"m","input":[{"role":"user","content":[{"type":"input_text","text":"hi"}]}],"store":false}`)

	// Tools a call may use say nothing about the choice.
	if _, err := c.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Tools: []Tool{{Name: "peek", Parameters: map[string]any{"type": "object"}}},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if choice, sent := srv.last["tool_choice"]; sent {
		t.Fatalf("tool_choice = %v", choice)
	}
}

func sameDoc(t *testing.T, got map[string]any, want string) {
	t.Helper()
	var w map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, w) {
		g, _ := json.Marshal(got)
		n, _ := json.Marshal(w)
		t.Fatalf("request body:\n got %s\nwant %s", g, n)
	}
}

// Blocks with no message item leave the turn's text to the plain form.
func TestResponsesAddsTheTextNoItemHolds(t *testing.T) {
	got, _ := json.Marshal(responsesInput([]Message{{
		Role: RoleAssistant, Content: "text",
		ReasoningBlocks: json.RawMessage("[" + reasoningItem + "]"),
	}}))
	want := "[" + reasoningItem + `,{"role":"assistant","content":"text"}]`
	if string(got) != want {
		t.Fatalf("input = %s", got)
	}
}

// A reasoning item without its encrypted half names something OpenAI did not
// store, so no item of that turn goes out.
func TestResponsesSendsNoHalfReasoning(t *testing.T) {
	half := `{"type":"reasoning","id":"rs_2","summary":[],"status":"incomplete"}`
	got, _ := json.Marshal(responsesInput([]Message{{
		Role: RoleAssistant, Content: "Looking.", ToolCalls: []ToolCall{{ID: "call_1", Name: "peek", Arguments: "{}"}},
		ReasoningBlocks: json.RawMessage("[" + reasoningItem + "," + messageItem + "," + half + "," + firstCall + "]"),
	}}))
	want := `[{"role":"assistant","content":"Looking."},{"type":"function_call","call_id":"call_1","name":"peek","arguments":"{}"}]`
	if string(got) != want {
		t.Fatalf("input = %s", got)
	}
}

func TestResponsesReadsAReplyOneShotAndStreamed(t *testing.T) {
	output := reasoningItem + "," + messageItem + "," + firstCall + "," + secondCall
	done := func(i int, item string) string {
		return fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":%s}`, i, item)
	}
	events := func(finalOutput string) string {
		return responsesStream(
			`{"type":"response.created","response":{"status":"in_progress","usage":null}}`,
			`{"type":"response.reasoning_summary_text.delta","delta":"thinking"}`,
			// An event the adapter ignores, shaped unlike the ones it reads.
			`{"type":"response.audio.delta","delta":{"not":"a string"}}`,
			`{"type":"response.output_text.delta","delta":"Look"}`,
			`{"type":"response.output_text.delta","delta":"ing."}`,
			done(1, messageItem), done(0, reasoningItem), done(2, firstCall), done(3, secondCall),
			`{"type":"response.completed","response":`+responsesDoc("completed", finalOutput, `"usage":`+wholeUsage)+`}`,
		)
	}
	for name, c := range map[string]struct {
		stream bool
		body   string
	}{
		"one-shot":           {false, responsesDoc("completed", output, `"usage":`+wholeUsage)},
		"streamed":           {true, events(output)},
		"streamed from done": {true, events("")},
	} {
		t.Run(name, func(t *testing.T) {
			client, srv := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
				contentType := "application/json"
				if c.stream {
					contentType = "text/event-stream"
				}
				answer(w, contentType, c.body)
			})
			res, deltas, err := askResponses(t, client, c.stream)
			if err != nil {
				t.Fatal(err)
			}
			if sent := srv.last["stream"] == true; sent != c.stream {
				t.Fatalf("stream = %v", srv.last["stream"])
			}
			want := []ToolCall{{ID: "call_1", Name: "peek", Arguments: `{"id":"x"}`}, {ID: "call_2", Name: "poke", Arguments: "{}"}}
			if res.Content != "Looking." || res.Reasoning != "thinking" || res.Stop != StopToolCall || !reflect.DeepEqual(res.ToolCalls, want) {
				t.Fatalf("result = %+v", res)
			}
			if !sameUsage(res.Usage, &Usage{PromptTokens: 100, CompletionTokens: 7, CacheReadTokens: 60, CacheWriteTokens: 30}) {
				t.Fatalf("usage = %+v", res.Usage)
			}
			var blocks, items []any
			if err := json.Unmarshal(res.ReasoningBlocks, &blocks); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte("["+output+"]"), &items); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(blocks, items) {
				t.Fatalf("blocks = %s", res.ReasoningBlocks)
			}
			wantDeltas := []Delta{{Reasoning: "thinking"}, {Text: "Look"}, {Text: "ing."}}
			if c.stream && !reflect.DeepEqual(deltas, wantDeltas) {
				t.Fatalf("deltas = %+v", deltas)
			}
		})
	}
}

// A reply may hold a remark and then the answer, each a message of its own.
func TestResponsesKeepsTwoMessagesApart(t *testing.T) {
	message := func(text string) string {
		return `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"` + text + `"}]}`
	}
	whole := responsesDoc("completed", message("One moment.")+","+message("")+","+reasoningItem+","+message("Done."), "")
	for _, stream := range []bool{false, true} {
		client, _ := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
			if !stream {
				answer(w, "application/json", whole)
				return
			}
			answer(w, "text/event-stream", responsesStream(
				`{"type":"response.output_text.delta","output_index":0,"delta":"One "}`,
				`{"type":"response.output_text.delta","output_index":0,"delta":"moment."}`,
				`{"type":"response.output_text.delta","output_index":1,"delta":""}`,
				`{"type":"response.output_text.delta","output_index":3,"delta":"Done."}`,
				`{"type":"response.completed","response":`+whole+`}`))
		})
		res, deltas, err := askResponses(t, client, stream)
		if err != nil {
			t.Fatal(err)
		}
		if want := "One moment.\n\nDone."; res.Content != want {
			t.Fatalf("streamed %v: content = %q", stream, res.Content)
		}
		streamed := ""
		for _, d := range deltas {
			streamed += d.Text
		}
		if stream && streamed != res.Content {
			t.Fatalf("streamed %q, and the reply is %q", streamed, res.Content)
		}
	}
}

func TestResponsesStops(t *testing.T) {
	incomplete := func(reason string) string { return `"incomplete_details":{"reason":"` + reason + `"}` }
	refusal := `{"type":"message","role":"assistant","content":[{"type":"refusal","refusal":"No."}]}`
	for name, c := range map[string]struct {
		status, output, rest, stop, content string
	}{
		"end":      {"completed", messageItem, "", StopEnd, "Looking."},
		"calls":    {"completed", firstCall, "", StopToolCall, ""},
		"length":   {"incomplete", messageItem, incomplete("max_output_tokens"), StopLength, "Looking."},
		"filter":   {"incomplete", messageItem, incomplete("content_filter"), StopFilter, "Looking."},
		"other":    {"incomplete", messageItem, incomplete("max_messages"), StopOther, "Looking."},
		"refusal":  {"completed", refusal, "", StopFilter, "No."},
		"unknown":  {"queued", "", "", StopOther, ""},
		"no items": {"completed", "", "", StopEnd, ""},
	} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/streamed=%v", name, stream), func(t *testing.T) {
				if stream && name == "unknown" {
					t.Skip("a stream has no such end")
				}
				client, _ := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
					doc := responsesDoc(c.status, c.output, c.rest)
					if stream {
						answer(w, "text/event-stream", responsesStream(
							`{"type":"response.refusal.delta","delta":"d"}`,
							`{"type":"response.`+c.status+`","response":`+doc+`}`))
						return
					}
					answer(w, "application/json", doc)
				})
				res, deltas, err := askResponses(t, client, stream)
				if err != nil {
					t.Fatal(err)
				}
				if res.Stop != c.stop || res.Content != c.content {
					t.Fatalf("stop %q content %q, want %q %q", res.Stop, res.Content, c.stop, c.content)
				}
				// Only reasoning and a message's phase go back as they came.
				if exact := strings.Contains(c.output, `"phase"`); exact != (res.ReasoningBlocks != nil) || res.Usage != nil {
					t.Fatalf("blocks %s, usage %+v", res.ReasoningBlocks, res.Usage)
				}
				if stream && !reflect.DeepEqual(deltas, []Delta{{Text: "d"}}) {
					t.Fatalf("deltas = %+v", deltas)
				}
			})
		}
	}
}

func TestResponsesUsage(t *testing.T) {
	for name, c := range map[string]struct {
		usage string
		want  *Usage
	}{
		"none":          {"null", nil},
		"empty":         {"{}", nil},
		"whole":         {`{"input_tokens":3,"output_tokens":2}`, &Usage{PromptTokens: 3, CompletionTokens: 2}},
		"no output":     {`{"input_tokens":3}`, &Usage{PromptTokens: 3, Partial: true}},
		"no input":      {`{"output_tokens":2}`, &Usage{CompletionTokens: 2, Partial: true}},
		"cache":         {wholeUsage, &Usage{PromptTokens: 100, CompletionTokens: 7, CacheReadTokens: 60, CacheWriteTokens: 30}},
		"cache outside": {`{"input_tokens":10,"input_tokens_details":{"cached_tokens":60},"output_tokens":1}`, &Usage{PromptTokens: 70, CompletionTokens: 1, CacheReadTokens: 60}},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
				answer(w, "application/json", responsesDoc("completed", messageItem, `"usage":`+c.usage))
			})
			res, _, err := askResponses(t, client, false)
			if err != nil {
				t.Fatal(err)
			}
			if !sameUsage(res.Usage, c.want) {
				t.Fatalf("usage = %+v, want %+v", res.Usage, c.want)
			}
		})
	}
}

func TestResponsesFailures(t *testing.T) {
	status := func(code int, body, retryAfter string) func(http.ResponseWriter, map[string]any) {
		return func(w http.ResponseWriter, _ map[string]any) {
			w.Header().Set("Content-Type", "application/json")
			if retryAfter != "" {
				w.Header().Set("Retry-After", retryAfter)
			}
			w.WriteHeader(code)
			_, _ = w.Write([]byte(body))
		}
	}
	events := func(events ...string) func(http.ResponseWriter, map[string]any) {
		return func(w http.ResponseWriter, _ map[string]any) {
			answer(w, "text/event-stream", responsesStream(events...))
		}
	}
	quoted := func(code, message string) string {
		return `{"code":"` + code + `","message":"` + message + " " + responsesKey + `"}`
	}
	failedDoc := responsesDoc("failed", "", `"error":`+quoted("rate_limit_exceeded", "slow down")+`,"usage":`+wholeUsage)
	for name, c := range map[string]struct {
		respond     func(http.ResponseWriter, map[string]any)
		stream      bool
		class       FailureClass
		wait        time.Duration
		unprocessed bool
		billed      bool
		says        string
	}{
		"refused key": {
			respond: status(401, `{"error":{"type":"invalid_request_error","code":"invalid_api_key","message":"Incorrect API key `+responsesKey+`"}}`, ""),
			class:   FailureKeyRefused, unprocessed: true, says: "error, status code: 401, status: 401 Unauthorized, message: Incorrect API key",
		},
		"rate limit": {
			respond: status(429, `{"error":{"code":"rate_limit_exceeded","message":"slow down `+responsesKey+`"}}`, "7"),
			stream:  true, class: FailureRateLimited, wait: 7 * time.Second, unprocessed: true, says: "slow down",
		},
		"context overflow": {
			respond: status(400, `{"error":{"code":"context_length_exceeded","message":"Your input exceeds the context window of this model."}}`, ""),
			class:   FailureContextTooLong, unprocessed: true, says: "context window",
		},
		"not an error body": {
			respond: status(502, "bad gateway "+responsesKey, ""),
			class:   FailureUnavailable, says: "bad gateway",
		},
		"failed reply": {
			respond: func(w http.ResponseWriter, _ map[string]any) { answer(w, "application/json", failedDoc) },
			class:   FailureRateLimited, billed: true, says: "error, slow down",
		},
		"response.failed": {
			respond: events(`{"type":"response.failed","response":` + failedDoc + `}`),
			stream:  true, class: FailureRateLimited, billed: true, says: "slow down",
		},
		"overflow in a stream": {
			respond: events(`{"type":"response.failed","response":` + responsesDoc("failed", "",
				`"error":`+quoted("context_length_exceeded", "Your input exceeds the context window of this model.")) + `}`),
			stream: true, class: FailureContextTooLong, says: "context window",
		},
		"error event": {
			respond: events(`{"type":"error","code":"server_error","message":"broke ` + responsesKey + `"}`),
			stream:  true, class: FailureUnavailable, says: "broke",
		},
		"nested error event": {
			respond: events(`{"type":"error","error":` + quoted("insufficient_quota", "no credit") + `}`),
			stream:  true, class: FailureBilling, says: "no credit",
		},
		"refused content": {
			respond: events(`{"type":"response.failed","response":` + responsesDoc("failed", "",
				`"error":`+quoted("invalid_prompt", "flagged")+`,"usage":`+wholeUsage) + `}`),
			stream: true, class: FailureRejected, billed: true, says: "flagged",
		},
		"key refused in a stream": {
			respond: events(`{"type":"error","code":"invalid_api_key","message":"refused ` + responsesKey + `"}`),
			stream:  true, class: FailureKeyRefused, says: "refused",
		},
		"stream ends early": {
			respond: events(`{"type":"response.output_text.delta","delta":"par"}`),
			stream:  true, class: FailureUnavailable, says: "ended before",
		},
		"stream cut off": {
			respond: func(w http.ResponseWriter, _ map[string]any) {
				cutOff(w, "text/event-stream", responsesStream(`{"type":"response.output_text.delta","delta":"par"}`))
			},
			stream: true, class: FailureUnavailable, says: "unexpected EOF",
		},
		"no status": {
			respond: func(w http.ResponseWriter, _ map[string]any) { answer(w, "application/json", "{}") },
			class:   FailureUnavailable, says: "empty response",
		},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := responsesAt(t, c.respond)
			res, _, err := askResponses(t, client, c.stream)
			if err == nil {
				t.Fatal("no error")
			}
			class, wait := FailureOf(err)
			if class != c.class || wait != c.wait {
				t.Fatalf("FailureOf = %q after %v, want %q after %v: %v", class, wait, c.class, c.wait, err)
			}
			if got := errors.Is(err, egress.ErrUnprocessed); got != c.unprocessed {
				t.Fatalf("unprocessed = %v: %v", got, err)
			}
			if c.class == FailureContextTooLong && !errors.Is(err, ErrContextTooLong) {
				t.Fatalf("lost the mark the loop compacts on: %v", err)
			}
			if c.class == FailureKeyRefused && providersecret.KeyRefusal(err) != http.StatusUnauthorized {
				t.Fatalf("KeyRefusal = %d: %v", providersecret.KeyRefusal(err), err)
			}
			if c.billed != (res != nil && res.Usage != nil) {
				t.Fatalf("result = %+v", res)
			}
			if !strings.Contains(err.Error(), c.says) {
				t.Fatalf("error = %v, want %q in it", err, c.says)
			}
			if strings.Contains(err.Error(), responsesKey) {
				t.Fatalf("the error carries the key: %v", err)
			}
		})
	}
}

func TestResponsesIsBounded(t *testing.T) {
	// Each piece is under the line bound and the whole is past the size bound.
	piece := strings.Repeat("a", maxStreamLine/2)
	over := func(event func(i int) string) string {
		var events []string
		for i := 0; i <= maxResponseBytes/len(piece); i++ {
			events = append(events, event(i))
		}
		return responsesStream(append(events, `{"type":"response.completed","response":{}}`)...)
	}
	calls := make([]string, maxToolCalls+1)
	for i := range calls {
		calls[i] = fmt.Sprintf(`{"type":"function_call","call_id":"c%d","name":"peek","arguments":"{}"}`, i)
	}
	for name, c := range map[string]struct {
		stream     bool
		body, says string
	}{
		"deltas": {true, over(func(int) string {
			return `{"type":"response.output_text.delta","delta":"` + piece + `"}`
		}), "streamed response exceeds"},
		"items": {true, over(func(i int) string {
			return fmt.Sprintf(`{"type":"response.output_item.done","output_index":%d,"item":{"type":"reasoning","encrypted_content":%q}}`, i, piece)
		}), "streamed response exceeds"},
		"one line": {true, "data: " + strings.Repeat("a", maxStreamLine+1), "stream line exceeds"},
		"one body": {false, strings.Repeat(" ", maxResponseBytes+1), "response body exceeds"},
		"calls":    {false, responsesDoc("completed", strings.Join(calls, ","), ""), "tool calls"},
	} {
		t.Run(name, func(t *testing.T) {
			client, _ := responsesAt(t, func(w http.ResponseWriter, _ map[string]any) {
				// A type the SDK's doer does not bound, so the adapter's own
				// bounds are what hold.
				answer(w, "application/octet-stream", c.body)
			})
			if _, _, err := askResponses(t, client, c.stream); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Fatalf("error = %.200v, want %q", err, c.says)
			}
		})
	}
}

// The row's headers ride beside the adapter's own and never replace them.
func TestResponsesCarriesTheRowsHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		answer(w, "application/json", responsesDoc("completed", messageItem, ""))
	}))
	t.Cleanup(srv.Close)
	c := responsesClientAt(t, srv.URL, Config{Headers: map[string]string{"X-Org": "acme", "Authorization": "Bearer other"}})
	if _, _, err := askResponses(t, c, false); err != nil {
		t.Fatal(err)
	}
	if got.Get("X-Org") != "acme" || got.Get("Authorization") != "Bearer "+responsesKey {
		t.Fatalf("headers = %v", got)
	}
}
