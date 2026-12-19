package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/providersecret"
)

func TestOpenAIResponsesAlwaysStreamsStoreFalse(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			t.Errorf("path = %q, want /v1/responses", r.URL.Path)
		}
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, strings.Join([]string{
			"event: response.output_text.delta",
			`data: {"type":"response.output_text.delta","delta":"hello "}`,
			"",
			"event: response.output_text.delta",
			`data: {"type":"response.output_text.delta","delta":"world"}`,
			"",
			"event: response.completed",
			`data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":12,"output_tokens":4,"input_tokens_details":{"cached_tokens":3}}}}`,
			"",
		}, "\n"))
	}))
	defer srv.Close()

	temp := float32(0.5)
	c, err := New(WireOpenAIResponses, Config{
		BaseURL:            srv.URL + "/v1",
		APIKey:             "tok-secret-siwc",
		SubscriptionDirect: true,
		CacheKey:           true,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// Pass onDelta == nil (unattended run, compaction, title call).
	res, err := c.Complete(context.Background(), Request{
		Model:    "gpt-6.3-astra",
		System:   "You are helpful.",
		Messages: []Message{{Role: RoleUser, Content: "say hi", Context: "<ctx/>"}},
		Params:   Params{Temperature: &temp, MaxTokens: 500, ReasoningEffort: "low", ReasoningSummary: true},
		Cache:    &Cache{Key: "thread-1"},
	}, nil)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if gotAuth != "Bearer tok-secret-siwc" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody["store"] != false {
		t.Fatalf("store = %#v, want false", gotBody["store"])
	}
	if gotBody["stream"] != true {
		t.Fatalf("stream = %#v, want true", gotBody["stream"])
	}
	if gotBody["instructions"] != "You are helpful." {
		t.Fatalf("instructions = %#v", gotBody["instructions"])
	}
	for _, forbidden := range []string{"temperature", "max_output_tokens", "top_p", "metadata", "user"} {
		if _, exists := gotBody[forbidden]; exists {
			t.Fatalf("SubscriptionDirect must omit %q, got %#v", forbidden, gotBody[forbidden])
		}
	}
	if gotBody["prompt_cache_key"] != "thread-1" {
		t.Fatalf("prompt_cache_key = %#v", gotBody["prompt_cache_key"])
	}
	input, _ := gotBody["input"].([]any)
	if len(input) != 1 {
		t.Fatalf("input len = %d, want 1", len(input))
	}
	first, _ := input[0].(map[string]any)
	if first["role"] != "user" {
		t.Fatalf("first role = %#v, want user", first["role"])
	}
	if res.Content != "hello world" || res.Stop != StopEnd {
		t.Fatalf("result = %+v", res)
	}
	if res.Usage == nil || res.Usage.PromptTokens != 12 || res.Usage.CompletionTokens != 4 || res.Usage.CacheReadTokens != 3 || res.Usage.Partial {
		t.Fatalf("usage = %+v", res.Usage)
	}
}

func TestOpenAIResponsesNonSIWCSendsParams(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n")
	}))
	defer srv.Close()

	temp := float32(0.25)
	c, _ := New(WireOpenAIResponses, Config{BaseURL: srv.URL + "/v1", APIKey: "sk-key"})
	if _, err := c.Complete(context.Background(), Request{
		Model:    "gpt-5",
		Messages: []Message{{Role: RoleUser, Content: "hi"}},
		Params:   Params{Temperature: &temp, MaxTokens: 128},
	}, nil); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if gotBody["store"] != false || gotBody["stream"] != true {
		t.Fatalf("store/stream = %v/%v", gotBody["store"], gotBody["stream"])
	}
	if gotBody["temperature"] == nil || gotBody["max_output_tokens"] != float64(128) {
		t.Fatalf("expected temperature and max_output_tokens, got %+v", gotBody)
	}
}

func TestOpenAIResponsesToolCallIDsAndReplay(t *testing.T) {
	var gotInput []map[string]any
	var gotToolChoice any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input      []map[string]any `json:"input"`
			ToolChoice any              `json:"tool_choice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotInput = body.Input
		gotToolChoice = body.ToolChoice
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, strings.Join([]string{
			"event: response.reasoning_summary_text.delta",
			`data: {"type":"response.reasoning_summary_text.delta","delta":"thinking..."}`,
			"",
			"event: response.output_item.added",
			`data: {"type":"response.output_item.added","output_index":0,"item":{"id":"fc_item_1","type":"function_call","call_id":"call_abc_123","name":"read_file","arguments":""}}`,
			"",
			"event: response.function_call_arguments.delta",
			`data: {"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_item_1","delta":"{\"path\":"}`,
			"",
			"event: response.function_call_arguments.delta",
			`data: {"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_item_1","delta":"\"a.go\"}"}`,
			"",
			"event: response.output_item.done",
			`data: {"type":"response.output_item.done","output_index":0,"item":{"id":"fc_item_1","type":"function_call","call_id":"call_abc_123","name":"read_file","arguments":"{\"path\":\"a.go\"}"}}`,
			"",
			"event: response.completed",
			`data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":20,"output_tokens":10}}}`,
			"",
		}, "\n"))
	}))
	defer srv.Close()

	c, _ := New(WireOpenAIResponses, Config{BaseURL: srv.URL + "/v1", APIKey: "sk-test", SubscriptionDirect: true})
	var deltas []Delta
	res, err := c.Complete(context.Background(), Request{
		Model: "gpt-6.3-astra",
		Messages: []Message{
			{Role: RoleUser, Content: "check"},
			{Role: RoleAssistant, Content: "Let me look.", ToolCalls: []ToolCall{{ID: "call_prev_1", Name: "list", Arguments: ""}}},
			{Role: RoleTool, ToolCallID: "call_prev_1", Content: `{"ok":true}`},
		},
		Tools:        []Tool{{Name: "read_file", Description: "read", Parameters: map[string]any{"type": "object"}}},
		DisableTools: true,
	}, func(d Delta) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if gotToolChoice != "none" {
		t.Fatalf("tool_choice = %#v, want none", gotToolChoice)
	}
	// Verify replay items: user, assistant message, function_call (default "{}"), function_call_output.
	if len(gotInput) != 4 {
		t.Fatalf("replay input len = %d, got %+v", len(gotInput), gotInput)
	}
	if gotInput[2]["type"] != "function_call" || gotInput[2]["call_id"] != "call_prev_1" || gotInput[2]["arguments"] != "{}" {
		t.Fatalf("replayed function_call = %+v", gotInput[2])
	}
	if gotInput[3]["type"] != "function_call_output" || gotInput[3]["call_id"] != "call_prev_1" || gotInput[3]["output"] != `{"ok":true}` {
		t.Fatalf("replayed function_call_output = %+v", gotInput[3])
	}
	if res.Stop != StopToolCall || len(res.ToolCalls) != 1 {
		t.Fatalf("res = %+v", res)
	}
	if res.ToolCalls[0].ID != "call_abc_123" {
		t.Fatalf("tool call ID = %q, want call_abc_123 (never item id fc_item_1)", res.ToolCalls[0].ID)
	}
	if res.ToolCalls[0].Arguments != `{"path":"a.go"}` {
		t.Fatalf("tool call args = %q", res.ToolCalls[0].Arguments)
	}
	if res.Reasoning != "thinking..." || len(deltas) != 1 || deltas[0].Reasoning != "thinking..." {
		t.Fatalf("reasoning = %q deltas = %+v", res.Reasoning, deltas)
	}
}

func TestOpenAIResponsesStopReasonsAndTruncatedStream(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantStop string
		wantErr  FailureClass
	}{
		{
			name:     "refusal",
			body:     "event: response.refusal.delta\ndata: {\"type\":\"response.refusal.delta\",\"delta\":\"nope\"}\n\nevent: response.completed\ndata: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\"}}\n\n",
			wantStop: StopFilter,
		},
		{
			name:     "incomplete length",
			body:     "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"cut\"}\n\nevent: response.incomplete\ndata: {\"type\":\"response.incomplete\",\"response\":{\"incomplete_details\":{\"reason\":\"max_output_tokens\"}}}\n\n",
			wantStop: StopLength,
		},
		{
			name:    "truncated stream before completed",
			body:    "event: response.output_text.delta\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n\n",
			wantErr: FailureUnavailable,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			c, _ := New(WireOpenAIResponses, Config{BaseURL: srv.URL + "/v1", APIKey: "sk-test"})
			res, err := c.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error class %s, got nil", tc.wantErr)
				}
				if got, _ := FailureOf(err); got != tc.wantErr {
					t.Fatalf("failure class = %s, want %s (err=%v)", got, tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if res.Stop != tc.wantStop {
				t.Fatalf("stop = %q, want %q", res.Stop, tc.wantStop)
			}
		})
	}
}

func TestOpenAIResponsesAllowedHostsAndEgress(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("server must not be reached")
	}))
	defer srv.Close()

	c, _ := New(WireOpenAIResponses, Config{
		BaseURL:      srv.URL + "/v1",
		APIKey:       "sk-secret",
		AllowedHosts: []string{"api.openai.com"},
	})
	_, err := c.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
	if err == nil || !errors.Is(err, egress.ErrUnprocessed) || !strings.Contains(err.Error(), "not permitted") {
		t.Fatalf("expected host restriction error, got %v", err)
	}

	t.Setenv("SUBSTRATE_EGRESS_ALLOW", "")
	c2, _ := New(WireOpenAIResponses, Config{BaseURL: srv.URL + "/v1", APIKey: "sk-secret"})
	_, err = c2.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
	if err == nil || !strings.Contains(err.Error(), "egress blocked") {
		t.Fatalf("expected egress blocked, got %v", err)
	}
}

func TestOpenAIResponsesSIWCErrorsAndScrubbing(t *testing.T) {
	secret := "siwc-super-secret-bearer-token"
	cases := []struct {
		name        string
		status      int
		body        string
		wantClass   FailureClass
		wantRefused int
	}{
		{"quota exceeded", 429, `{"error":{"type":"billing","code":"subscription_sharing_usage_limit_exceeded","message":"cap hit"}}`, FailureBilling, 0},
		{"not eligible", 403, `{"error":{"code":"subscription_sharing_user_not_eligible","message":"plan ineligible"}}`, FailureBilling, 0},
		{"usage unavailable", 503, `{"error":{"code":"subscription_sharing_usage_unavailable","message":"try later"}}`, FailureUnavailable, 0},
		{"detail 401 scrubs token", 401, `{"detail":"invalid token ` + secret + `"}`, FailureKeyRefused, 401},
		{"detail 429 quota", 429, `{"detail":"Weekly usage limit exceeded"}`, FailureBilling, 0},
		{"detail 429 rate", 429, `{"detail":"Slow down"}`, FailureRateLimited, 0},
		{"detail 403 scope", 403, `{"detail":"missing scope chatgpt.tokens.use.direct"}`, FailureKeyRefused, 403},
		{"detail 403 not eligible", 403, `{"detail":"User is not eligible for token sharing"}`, FailureBilling, 0},
		{"detail 403 policy", 403, `{"detail":"Regional restriction"}`, FailureRejected, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			c, _ := New(WireOpenAIResponses, Config{BaseURL: srv.URL + "/v1", APIKey: secret, SubscriptionDirect: true})
			_, err := c.Complete(context.Background(), Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
			if err == nil {
				t.Fatal("expected error")
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("error leaked secret: %v", err)
			}
			if gotClass, _ := FailureOf(err); gotClass != tc.wantClass {
				t.Fatalf("class = %s, want %s (err=%v)", gotClass, tc.wantClass, err)
			}
			if gotRefused := providersecret.KeyRefusal(err); gotRefused != tc.wantRefused {
				t.Fatalf("keyRefusal = %d, want %d", gotRefused, tc.wantRefused)
			}
		})
	}
}

func TestOpenAIResponsesCancellation(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	c, _ := New(WireOpenAIResponses, Config{BaseURL: srv.URL + "/v1", APIKey: "sk-test"})
	_, err := c.Complete(ctx, Request{Model: "m", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
	if err == nil {
		t.Fatal("expected cancellation error")
	}
}

func TestDiscoverOpenAIModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q, want /v1/models", r.URL.Path)
		}
		jsonBody(w, map[string]any{
			"data": []any{
				map[string]any{"id": "gpt-6.3-astra", "display_name": "GPT-6.3 Astra", "visibility": "list", "context_window": 400000},
				map[string]any{"id": "hidden-model", "visibility": "hide"},
			},
		})
	}))
	defer srv.Close()

	models, err := DiscoverOpenAIModels(context.Background(), Config{BaseURL: srv.URL + "/v1", APIKey: "tok"})
	if err != nil {
		t.Fatalf("DiscoverOpenAIModels: %v", err)
	}
	if len(models) != 1 || models[0].ID != "gpt-6.3-astra" || models[0].ContextWindow != 400000 {
		t.Fatalf("models = %+v", models)
	}
}

func TestVerifyAnthropicKeyAndBilling429NoRetry(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/v1/models" {
			if r.Header.Get("X-Api-Key") != "sk-ant-ok" {
				w.WriteHeader(http.StatusUnauthorized)
				jsonBody(w, map[string]any{"error": map[string]any{"type": "authentication_error", "message": "bad key sk-ant-bad"}})
				return
			}
			jsonBody(w, map[string]any{
				"data": []any{
					map[string]any{"id": "claude-sonnet-5-5", "display_name": "Claude Sonnet 5.5"},
				},
			})
			return
		}
		attempts.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
		jsonBody(w, map[string]any{
			"error": map[string]any{
				"type":    "rate_limit_error",
				"message": "Your credit balance is too low to access the Anthropic API.",
			},
		})
	}))
	defer srv.Close()

	models, err := VerifyAnthropicKey(context.Background(), Config{BaseURL: srv.URL, APIKey: "sk-ant-ok"})
	if err != nil || len(models) != 1 || models[0].ID != "claude-sonnet-5-5" {
		t.Fatalf("VerifyAnthropicKey ok: models=%+v err=%v", models, err)
	}
	if _, err := VerifyAnthropicKey(context.Background(), Config{BaseURL: srv.URL, APIKey: "sk-ant-bad"}); err == nil || providersecret.KeyRefusal(err) != 401 || strings.Contains(err.Error(), "sk-ant-bad") {
		t.Fatalf("VerifyAnthropicKey bad: err=%v", err)
	}

	c, _ := New(WireAnthropic, Config{BaseURL: srv.URL, APIKey: "sk-ant-ok"})
	_, err = c.Complete(context.Background(), Request{Model: "claude-sonnet-5-5", Messages: []Message{{Role: RoleUser, Content: "hi"}}}, nil)
	if err == nil {
		t.Fatal("expected billing error")
	}
	if got := attempts.Load(); got != 1 {
		t.Fatalf("billing 429 retried: attempts = %d, want 1", got)
	}
	if class, _ := FailureOf(err); class != FailureBilling {
		t.Fatalf("class = %s, want billing", class)
	}
}
