package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The OpenAI-wire adapter against a server that speaks that wire: the request
// shape it puts on the wire, and the result it reads back — one-shot and
// streamed, text-only and with tool calls.

// openaiServer records the last request body and answers with a canned body.
type openaiServer struct {
	srv  *httptest.Server
	last map[string]any
	path string
	auth string
	hdr  http.Header
}

func newOpenAIServer(t *testing.T, respond func(w http.ResponseWriter, req map[string]any)) *openaiServer {
	t.Helper()
	s := &openaiServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.last, s.path, s.auth, s.hdr = req, r.URL.Path, r.Header.Get("Authorization"), r.Header.Clone()
		respond(w, req)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func jsonBody(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// An explicit temperature of 0 must REACH the wire. The SDK tags the field
// `omitempty`, so a true zero marshals away and the endpoint samples at its
// own default instead — the agent's declared determinism silently lost.
func TestOpenAISendsAnExplicitZeroTemperature(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "ok"}}},
			"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1},
		})
	})
	client, err := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	zero := float32(0)
	if _, err := client.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Params: Params{Temperature: &zero},
	}, nil); err != nil {
		t.Fatalf("complete: %v", err)
	}
	sent, ok := srv.last["temperature"].(float64)
	if !ok {
		t.Fatalf("temperature never reached the wire: %v", srv.last)
	}
	// Indistinguishable from 0 to the sampler; the point is only that the key
	// travels at all.
	if sent > 1e-30 {
		t.Fatalf("temperature = %v, want an effective zero", sent)
	}
	// A nil Temperature still sends nothing: "do not send one" is not zero.
	if _, err := client.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
	}, nil); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, sent := srv.last["temperature"]; sent {
		t.Fatalf("temperature was sent unasked: %v", srv.last["temperature"])
	}
}

// A named reasoning effort must reach the wire beside the tools, because on
// this wire that combination is the whole point: the gpt-5.6 family reasons by
// default and refuses function tools for any effort but `none`, so a request
// carrying tools and no effort is one the endpoint 400s. Absent still sends
// nothing — "do not name one" is not `none`.
func TestOpenAISendsAReasoningEffortBesideTools(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "ok"}}},
			"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1},
		})
	})
	client, err := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	req := Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Tools:  []Tool{{Name: "peek", Parameters: map[string]any{"type": "object"}}},
		Params: Params{ReasoningEffort: "none"},
	}
	if _, err := client.Complete(context.Background(), req, nil); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if srv.last["reasoning_effort"] != "none" {
		t.Fatalf("reasoning_effort = %v", srv.last["reasoning_effort"])
	}
	req.Params = Params{}
	if _, err := client.Complete(context.Background(), req, nil); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if _, sent := srv.last["reasoning_effort"]; sent {
		t.Fatalf("reasoning_effort was sent unasked: %v", srv.last["reasoning_effort"])
	}
}

func TestOpenAIOneShotCarriesSystemToolsAndUsage(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"role": "assistant", "content": "hello back",
			}}},
			"usage": map[string]any{"prompt_tokens": 11, "completion_tokens": 7},
		})
	})
	client, err := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	temp := float32(0.25)
	res, err := client.Complete(context.Background(), Request{
		Model: "m", System: "you are a test",
		Messages: []Message{{Role: RoleUser, Content: "hello"}},
		Tools:    []Tool{{Name: "peek", Description: "look", Parameters: map[string]any{"type": "object"}}},
		Params:   Params{Temperature: &temp, MaxTokens: 64},
	}, nil)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if res.Content != "hello back" || len(res.ToolCalls) != 0 {
		t.Fatalf("result = %+v", res)
	}
	if res.Usage == nil || *res.Usage != (Usage{PromptTokens: 11, CompletionTokens: 7}) {
		t.Fatalf("usage = %+v", res.Usage)
	}
	if srv.auth != "Bearer k" {
		t.Fatalf("authorization = %q", srv.auth)
	}
	// The system prompt leads the messages on this wire.
	messages, _ := srv.last["messages"].([]any)
	if len(messages) != 2 {
		t.Fatalf("messages = %v", srv.last["messages"])
	}
	first, _ := messages[0].(map[string]any)
	if first["role"] != "system" || first["content"] != "you are a test" {
		t.Fatalf("first message = %v", first)
	}
	if srv.last["temperature"] != 0.25 || srv.last["max_completion_tokens"] != float64(64) {
		t.Fatalf("params = %v / %v", srv.last["temperature"], srv.last["max_completion_tokens"])
	}
	tools, _ := srv.last["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %v", srv.last["tools"])
	}
}

func TestOpenAIOneShotReadsToolCalls(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{
			"choices": []any{map[string]any{"message": map[string]any{
				"role": "assistant",
				"tool_calls": []any{map[string]any{
					"id": "call_0", "type": "function",
					"function": map[string]any{"name": "peek", "arguments": `{"id":"x"}`},
				}},
			}}},
			"usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 2},
		})
	})
	client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	res, err := client.Complete(context.Background(), Request{
		Model: "m",
		Messages: []Message{
			{Role: RoleUser, Content: "go"},
			{Role: RoleAssistant, ToolCalls: []ToolCall{{ID: "call_prev", Name: "peek", Arguments: "{}"}}},
			{Role: RoleTool, ToolCallID: "call_prev", ToolName: "peek", Content: "{}"},
		},
	}, nil)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].ID != "call_0" || res.ToolCalls[0].Name != "peek" {
		t.Fatalf("tool calls = %+v", res.ToolCalls)
	}
	if res.ToolCalls[0].Arguments != `{"id":"x"}` {
		t.Fatalf("arguments = %q", res.ToolCalls[0].Arguments)
	}
	// The prior turns map onto the wire's roles 1:1, tool answers included.
	messages, _ := srv.last["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("messages = %v", srv.last["messages"])
	}
	toolMsg, _ := messages[2].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_prev" {
		t.Fatalf("tool message = %v", toolMsg)
	}
}

func TestOpenAIStreamsDeltasAndAccumulatesToolCalls(t *testing.T) {
	chunks := []string{
		`{"choices":[{"delta":{"content":"he"}}]}`,
		`{"choices":[{"delta":{"content":"llo"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_0","type":"function","function":{"name":"peek","arguments":"{\"id\":"}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]}}]}`,
		`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		`{"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":9}}`,
	}
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		for _, c := range chunks {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", c)
			flusher.Flush()
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
	})
	client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
	var deltas []string
	res, err := client.Complete(context.Background(), Request{
		Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
	}, func(d Delta) { deltas = append(deltas, d.Text) })
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if strings.Join(deltas, "") != "hello" || res.Content != "hello" {
		t.Fatalf("deltas = %v, content = %q", deltas, res.Content)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Arguments != `{"id":"x"}` {
		t.Fatalf("tool calls = %+v", res.ToolCalls)
	}
	if res.Usage == nil || res.Usage.PromptTokens != 5 || res.Usage.CompletionTokens != 9 || res.Usage.CacheReadTokens != 0 || res.Usage.CacheWriteTokens != 0 {
		t.Fatalf("usage = %+v", res.Usage)
	}
	// The finish reason rides a chunk before the usage chunk, which carries
	// none, and the stream keeps the last one it saw.
	if res.Stop != StopToolCall {
		t.Fatalf("stop = %q", res.Stop)
	}
	// The usage tally only rides a stream that asked for it.
	opts, _ := srv.last["stream_options"].(map[string]any)
	if opts == nil || opts["include_usage"] != true {
		t.Fatalf("stream_options = %v", srv.last["stream_options"])
	}
}

func TestOpenAICustomHeadersRide(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}}}})
	})
	client, _ := New(WireOpenAI, Config{
		BaseURL: srv.srv.URL, APIKey: "k",
		Headers: map[string]string{"HTTP-Referer": "https://example.com", "X-Title": "substrate"},
	})
	if _, err := client.Complete(context.Background(), Request{Model: "m"}, nil); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if srv.hdr.Get("HTTP-Referer") != "https://example.com" || srv.hdr.Get("X-Title") != "substrate" {
		t.Fatalf("headers = %v", srv.hdr)
	}
	if srv.auth != "Bearer k" {
		t.Fatalf("the extra headers displaced the bearer: %q", srv.auth)
	}
}

// Azure is the same wire under a different client configuration: a
// deployment-shaped path, the api-key header, and an api-version query.
func TestAzureUsesTheAzureClientConfig(t *testing.T) {
	srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
		jsonBody(w, map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}}}})
	})
	client, err := New(WireAzure, Config{BaseURL: srv.srv.URL, APIKey: "azure-key"})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, err := client.Complete(context.Background(), Request{Model: "gpt-4o"}, nil); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if !strings.Contains(srv.path, "/deployments/gpt-4o/") {
		t.Fatalf("path = %q", srv.path)
	}
	if srv.hdr.Get("api-key") != "azure-key" {
		t.Fatalf("api-key = %q", srv.hdr.Get("api-key"))
	}
}

func TestUnknownWireRefuses(t *testing.T) {
	_, err := New(Wire("openrouter"), Config{})
	if err == nil || !strings.Contains(err.Error(), "openai, openairesponses, anthropic, azure") {
		t.Fatalf("err = %v", err)
	}
}

// A 401 quotes the bearer it refused, and under the per-repository provider
// model that bearer is a repository's own key. The error the adapter returns
// is the string the agent loop writes into a thread record and joins into the
// sweep log, so no fragment of the key may survive in it. The masked shape is
// the one that matters: a real provider stars out the middle and returns the
// leading and trailing fragments, which an exact-match scrub does not touch.
func TestOpenAICompletionErrorDoesNotCarryTheKey(t *testing.T) {
	// Fragments of one synthetic key; no real key appears in this tree.
	const key = "sk-proj-notarealkey000000000000000000000000000cdef"
	prefix, suffix := key[:8], key[len(key)-4:]
	for name, oneShot := range map[string]bool{"one-shot": true, "streamed": false} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				// The live 401's own shape: prefix, asterisks, last four.
				masked := prefix + strings.Repeat("*", 32) + suffix
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key provided: ` + masked +
					`. You can find your API key at https://example.com/account/api-keys.","type":"invalid_request_error"}}`))
			}))
			t.Cleanup(srv.Close)

			client, err := New(WireOpenAI, Config{BaseURL: srv.URL, APIKey: key})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			var onDelta func(Delta)
			if !oneShot {
				onDelta = func(Delta) {}
			}
			_, err = client.Complete(context.Background(), Request{
				Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
			}, onDelta)
			if err == nil {
				t.Fatal("a 401 was not reported as an error")
			}
			got := err.Error()
			if strings.Contains(got, key) {
				t.Fatalf("the error carries the row's key whole: %v", got)
			}
			if strings.Contains(got, prefix) || strings.Contains(got, suffix) {
				t.Fatalf("the error carries a fragment of the row's key: %v", got)
			}
			if !strings.Contains(got, "Incorrect API key provided") {
				t.Fatalf("the scrub ate the endpoint's message: %v", got)
			}
		})
	}
}

// The wire's finish_reason maps onto the neutral set, and prompt_tokens is the
// whole input, since it already counts cache.
func TestOpenAIMapsFinishReasonAndPromptTokens(t *testing.T) {
	for reason, want := range map[string]string{
		"stop":           StopEnd,
		"length":         StopLength,
		"tool_calls":     StopToolCall,
		"function_call":  StopToolCall,
		"content_filter": StopFilter,
	} {
		t.Run(reason, func(t *testing.T) {
			srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
				jsonBody(w, map[string]any{
					"choices": []any{map[string]any{"message": map[string]any{"content": "x"}, "finish_reason": reason}},
					"usage":   map[string]any{"prompt_tokens": 70, "completion_tokens": 3},
				})
			})
			client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
			res, err := client.Complete(context.Background(), Request{
				Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
			}, nil)
			if err != nil {
				t.Fatalf("complete: %v", err)
			}
			if res.Stop != want {
				t.Fatalf("stop = %q, want %q", res.Stop, want)
			}
			if *res.Usage != (Usage{PromptTokens: 70, CompletionTokens: 3}) {
				t.Fatalf("usage = %+v", res.Usage)
			}
		})
	}
}

// The cache counts the SDK does not parse are read from the raw reply on
// both paths: LiteLLM's details form wins and its top-level twin is never
// added to it, the top-level form alone still counts, OpenAI's cached_tokens
// alone is a read with no write, counts past prompt_tokens clamp, and a null
// or negative count reads as none.
func TestOpenAIReadsCacheCountsFromUsage(t *testing.T) {
	for name, tc := range map[string]struct {
		usage string
		want  Usage
	}{
		"litellm details and top level": {
			usage: `{"prompt_tokens":378,"completion_tokens":51,"total_tokens":429,` +
				`"prompt_tokens_details":{"cached_tokens":300,"text_tokens":38,"cache_creation_tokens":40},` +
				`"cache_creation_input_tokens":40,"cache_read_input_tokens":300}`,
			want: Usage{PromptTokens: 378, CompletionTokens: 51, CacheReadTokens: 300, CacheWriteTokens: 40},
		},
		"top level only": {
			usage: `{"prompt_tokens":378,"completion_tokens":51,"cache_creation_input_tokens":40,"cache_read_input_tokens":300}`,
			want:  Usage{PromptTokens: 378, CompletionTokens: 51, CacheReadTokens: 300, CacheWriteTokens: 40},
		},
		"openai cached tokens only": {
			usage: `{"prompt_tokens":378,"completion_tokens":51,"prompt_tokens_details":{"cached_tokens":256}}`,
			want:  Usage{PromptTokens: 378, CompletionTokens: 51, CacheReadTokens: 256},
		},
		"counts past prompt tokens are added to it": {
			usage: `{"prompt_tokens":10,"completion_tokens":1,"cache_read_input_tokens":300,"cache_creation_input_tokens":40}`,
			want:  Usage{PromptTokens: 350, CompletionTokens: 1, CacheReadTokens: 300, CacheWriteTokens: 40},
		},
		"odd counts are ignored": {
			usage: `{"prompt_tokens":100,"completion_tokens":1,"prompt_tokens_details":{"cache_creation_tokens":null},"cache_read_input_tokens":-5}`,
			want:  Usage{PromptTokens: 100, CompletionTokens: 1},
		},
	} {
		for _, streamed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%v", name, streamed), func(t *testing.T) {
				srv := newOpenAIServer(t, func(w http.ResponseWriter, _ map[string]any) {
					if !streamed {
						w.Header().Set("Content-Type", "application/json")
						_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"role":"assistant","content":"x"},"finish_reason":"stop"}],"usage":%s}`, tc.usage)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"x\"},\"finish_reason\":\"stop\"}]}\n\n")
					_, _ = fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":%s}\n\n", tc.usage)
					_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				})
				client, _ := New(WireOpenAI, Config{BaseURL: srv.srv.URL, APIKey: "k"})
				var onDelta func(Delta)
				if streamed {
					onDelta = func(Delta) {}
				}
				res, err := client.Complete(context.Background(), Request{
					Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
				}, onDelta)
				if err != nil {
					t.Fatalf("complete: %v", err)
				}
				if res.Usage == nil || *res.Usage != tc.want {
					t.Fatalf("usage = %+v, want %+v", res.Usage, tc.want)
				}
				if got, want := res.Usage.UncachedPromptTokens(), tc.want.PromptTokens-tc.want.CacheReadTokens-tc.want.CacheWriteTokens; got != want {
					t.Fatalf("uncached = %d, want %d", got, want)
				}
			})
		}
	}
}

// A context overflow wraps ErrContextTooLong on both paths; a rate-limit
// refusal that shares its words does not, nor does any other error, and the
// key is scrubbed before the text is read.
func TestOpenAIClassifiesAContextOverflow(t *testing.T) {
	const key = "sk-proj-notarealkey000000000000000000000000000cdef"
	for name, tc := range map[string]struct {
		status   int
		body     string
		overflow bool
	}{
		"maximum context length": {400, `{"error":{"message":"This model's maximum context length is 1000 tokens. However, your messages resulted in 1200 tokens.","type":"invalid_request_error","code":"context_length_exceeded"}}`, true},
		"exceeds the window":     {400, `{"error":{"message":"Input exceeds the context window of this model","type":"invalid_request_error"}}`, true},
		"rate limit":             {429, `{"error":{"message":"Rate limit reached: too many tokens per min","type":"tokens"}}`, false},
		"throttled":              {400, `{"error":{"message":"Request too large, throttled","type":"invalid_request_error"}}`, false},
		"unrelated":              {400, `{"error":{"message":"Incorrect API key provided: ` + key + `","type":"invalid_request_error"}}`, false},
	} {
		for mode, oneShot := range map[string]bool{"one-shot": true, "streamed": false} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(tc.status)
					_, _ = w.Write([]byte(tc.body))
				}))
				t.Cleanup(srv.Close)
				client, _ := New(WireOpenAI, Config{BaseURL: srv.URL, APIKey: key})
				var onDelta func(Delta)
				if !oneShot {
					onDelta = func(Delta) {}
				}
				_, err := client.Complete(context.Background(), Request{
					Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}},
				}, onDelta)
				if err == nil {
					t.Fatal("no error")
				}
				if got := errors.Is(err, ErrContextTooLong); got != tc.overflow {
					t.Fatalf("errors.Is(ErrContextTooLong) = %v, want %v: %v", got, tc.overflow, err)
				}
				if strings.Contains(err.Error(), key) {
					t.Fatalf("the error carries the key: %v", err)
				}
			})
		}
	}
}
