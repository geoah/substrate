package engine

// The agent loop's regressions, driven by an in-process fake
// OpenAI-compatible server with scripted tool-calling turns — deterministic,
// no live LLM (a real gateway is exercised in the live run,
// never in suites): trigger→agent dispatch end-to-end (function-tool patch
// held to the agent's emit, sub-agent child thread + parent edge, propose
// landing a recordpatchrequest, cost rolled up to the root thread), budget
// exhaustion terminating cleanly, the agentDepth cap refusing at 4 while
// causal depth stays untouched, and the chat round-trip (streaming events +
// thread continuation).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

// --- the fake OpenAI-compatible server -------------------------------------------

type fakeCall struct {
	name string
	args string
}

type fakeTurn struct {
	content string
	calls   []fakeCall
	// status, when non-zero, fails this turn with the HTTP code — the LLM
	// transport error that makes a delivery retry.
	status int
	// errBody, with status set, is the exact response body: a real provider's
	// 401 that quotes the masked bearer, where the default scripted body does
	// not. Empty means the default.
	errBody string
	// retryAfter, with status set, is the failure's Retry-After header.
	retryAfter string
	// pieces, on a streamed turn, are the content deltas as sent, in place of
	// content's two halves; content is still the one-shot reply. dropAfter,
	// when positive, closes the connection after that many pieces, with no
	// finish reason: a provider that drops the call mid-reply.
	pieces    []string
	dropAfter int
	// arrived (closed on receipt) and release (blocks the response) build
	// concurrency barriers.
	arrived chan struct{}
	release <-chan struct{}
	// hold, on a streamed turn, blocks the response after its first content
	// chunk is flushed: a turn the client has seen part of.
	hold <-chan struct{}
	// promptTokens, when non-zero, is the turn's reported prompt_tokens: the
	// context size compaction measures. Zero reports the default 10.
	promptTokens int
	// cacheReadTokens and cacheWriteTokens, when non-zero, are the parts of
	// prompt_tokens the turn reports as served from and written to the cache,
	// in usage.prompt_tokens_details the way LiteLLM writes them.
	cacheReadTokens  int
	cacheWriteTokens int
	// noUsage leaves usage out of the reply, one-shot or streamed, as a
	// gateway that reports none does.
	noUsage bool
	// noCompletionCount leaves completion_tokens and total_tokens out of the
	// usage: a reply that reported part of its usage.
	noCompletionCount bool
	// noChoices answers a one-shot request with an empty choices list beside
	// the usage, and closes a stream after its usage: a reply the client
	// refuses after the endpoint billed it.
	noChoices bool
	// finish is the turn's finish_reason; empty sends "stop". A "length"
	// turn is a reply cut off by its output ceiling.
	finish string
	// reasoning is the turn's thinking, sent the way LiteLLM sends it:
	// reasoning_content deltas ahead of the content on a stream, and
	// reasoning_content on the message of a one-shot reply.
	reasoning string
	// signature, with reasoning, signs it: LiteLLM's `thinking_blocks` then
	// carry the whole block once more with this signature, on the stream's
	// last reasoning chunk or on the one-shot message.
	signature string
}

// fakeLLM scripts /chat/completions per MODEL: each request pops the next
// turn for its model, so one server drives a whole agent chain as long as
// every loop under test names its own model id.
type fakeLLM struct {
	mu       sync.Mutex
	scripts  map[string][]fakeTurn
	requests map[string][]map[string]any
	auths    []string // every Authorization header the server saw
	headers  []http.Header
	srv      *httptest.Server
}

func newFakeLLM(t *testing.T) *fakeLLM {
	t.Helper()
	f := &fakeLLM{scripts: map[string][]fakeTurn{}, requests: map[string][]map[string]any{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeLLM) authsSeen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.auths...)
}

// headersSeen is every request's headers, in arrival order.
func (f *fakeLLM) headersSeen() []http.Header {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]http.Header(nil), f.headers...)
}

func (f *fakeLLM) script(model string, turns ...fakeTurn) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scripts[model] = append(f.scripts[model], turns...)
}

func (f *fakeLLM) requestsOf(model string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.requests[model]...)
}

func (f *fakeLLM) handle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/chat/completions" {
		http.NotFound(w, r)
		return
	}
	var req map[string]any
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	model, _ := req["model"].(string)
	f.mu.Lock()
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	f.headers = append(f.headers, r.Header.Clone())
	f.requests[model] = append(f.requests[model], req)
	queue := f.scripts[model]
	if len(queue) == 0 {
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprintf(w, `{"error":{"message":"script exhausted for model %s"}}`, model)
		return
	}
	turn := queue[0]
	f.scripts[model] = queue[1:]
	f.mu.Unlock()

	if turn.arrived != nil {
		close(turn.arrived)
	}
	if turn.release != nil {
		<-turn.release
	}
	if turn.status != 0 {
		w.Header().Set("Content-Type", "application/json")
		if turn.retryAfter != "" {
			w.Header().Set("Retry-After", turn.retryAfter)
		}
		w.WriteHeader(turn.status)
		if turn.errBody != "" {
			_, _ = fmt.Fprint(w, turn.errBody)
			return
		}
		_, _ = fmt.Fprintf(w, `{"error":{"message":"scripted failure %d"}}`, turn.status)
		return
	}

	prompt := 10
	if turn.promptTokens > 0 {
		prompt = turn.promptTokens
	}
	finish := "stop"
	if turn.finish != "" {
		finish = turn.finish
	}
	usage := map[string]any{"prompt_tokens": prompt, "completion_tokens": 5, "total_tokens": prompt + 5}
	if turn.noCompletionCount {
		delete(usage, "completion_tokens")
		delete(usage, "total_tokens")
	}
	if turn.cacheReadTokens > 0 || turn.cacheWriteTokens > 0 {
		usage["prompt_tokens_details"] = map[string]any{
			"cached_tokens": turn.cacheReadTokens, "cache_creation_tokens": turn.cacheWriteTokens,
		}
	}
	toolCalls := make([]map[string]any, 0, len(turn.calls))
	for i, c := range turn.calls {
		toolCalls = append(toolCalls, map[string]any{
			"index": i, "id": fmt.Sprintf("call_%d", i), "type": "function",
			"function": map[string]any{"name": c.name, "arguments": c.args},
		})
	}
	if stream, _ := req["stream"].(bool); !stream {
		msg := map[string]any{"role": "assistant", "content": turn.content}
		if turn.reasoning != "" {
			msg["reasoning_content"] = turn.reasoning
		}
		if turn.signature != "" {
			msg["thinking_blocks"] = []any{map[string]any{"type": "thinking", "thinking": turn.reasoning, "signature": turn.signature}}
		}
		if len(toolCalls) > 0 {
			msg["tool_calls"] = toolCalls
		}
		reply := map[string]any{
			"id": "cmpl", "object": "chat.completion",
			"choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}},
			"usage":   usage,
		}
		if turn.noUsage {
			delete(reply, "usage")
		}
		if turn.noChoices {
			reply["choices"] = []any{}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reply)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk := func(payload map[string]any) {
		buf, _ := json.Marshal(payload)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", buf)
	}
	drop := func() {
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
	}
	if turn.noChoices {
		chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{}, "usage": usage})
		drop()
		return
	}
	if turn.reasoning != "" {
		runes := []rune(turn.reasoning)
		half := len(runes) / 2
		for _, part := range []string{string(runes[:half]), string(runes[half:])} {
			if part == "" {
				continue
			}
			chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{
				map[string]any{"index": 0, "delta": map[string]any{"reasoning_content": part}},
			}})
		}
		if turn.signature != "" {
			chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{
				map[string]any{"index": 0, "delta": map[string]any{"thinking_blocks": []any{
					map[string]any{"type": "thinking", "thinking": turn.reasoning, "signature": turn.signature},
				}}},
			}})
		}
	}
	// Content streams as two deltas so the collector sees real chunking.
	if turn.content != "" || len(turn.pieces) > 0 {
		half := len(turn.content) / 2
		parts := []string{turn.content[:half], turn.content[half:]}
		if len(turn.pieces) > 0 {
			parts = turn.pieces
		}
		for i, part := range parts {
			if turn.dropAfter > 0 && i == turn.dropAfter {
				drop()
				return
			}
			if part == "" {
				continue
			}
			chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{
				map[string]any{"index": 0, "delta": map[string]any{"content": part}},
			}})
			if i == 0 && turn.hold != nil {
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				select {
				case <-turn.hold:
				case <-r.Context().Done():
					return
				}
			}
		}
	}
	for _, tc := range toolCalls {
		chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{
			map[string]any{"index": 0, "delta": map[string]any{"tool_calls": []any{tc}}},
		}})
	}
	chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{
		map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish},
	}})
	if !turn.noUsage {
		chunk(map[string]any{"object": "chat.completion.chunk", "choices": []any{}, "usage": usage})
	}
	_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
}

// --- fixtures ---------------------------------------------------------------------

const crewPackage = "crew.test.dev/crew"

// openAgentDataset provisions a repository, points a set of llm/provider rows at the fake
// server (one model id per loop under test), and installs one authority carrying
// a widget type, the annotate function tool, and every agent the tests
// exercise.
func openAgentDataset(t *testing.T) (*dataset, *fakeLLM) {
	t.Helper()
	ds := openInternalDataset(t)
	return ds, provisionAgents(t, ds)
}

// provisionAgents is openAgentDataset's fixture on a dataset the caller
// opened: the provider rows pointed at a fresh fake server, and the crew
// authority.
func provisionAgents(t *testing.T, ds *dataset) *fakeLLM {
	t.Helper()
	ctx := context.Background()
	fake := newFakeLLM(t)
	// A chat's title call would pop the next scripted turn of the chat's
	// model; the title tests (agenttitle_db_test.go) turn it back on.
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	for _, id := range []string{"rootllm", "subllm", "roguellm", "chainllm", "budgetllm", "chatllm", "wardenllm", "minionllm", "keepllm", "archllm", "editllm", "judgellm", "justicellm", "arbiterllm", "libllm", "purellm", "stoicllm", "selfllm", "askllm", "medllm", "burnllm", "vjudgellm", "namellm", "tersellm"} {
		model := strings.TrimSuffix(id, "llm")
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: typeProvider, ID: id,
			Properties: map[string]any{
				// Every row carries its own endpoint and its own key: there
				// is nothing host-wide to fall back to.
				"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-" + id,
				// pricing is a repeated object: one row per model, keyed by
				// the `model` field.
				"pricing": []any{map[string]any{"model": model, "inputPer1M": "1", "outputPer1M": "5"}},
			},
		}); err != nil {
			t.Fatalf("put llm/provider row %s: %v", id, err)
		}
	}
	// compactllm is the one row that declares a context window, so its agent
	// is the one that compacts: a window of 1000 tokens, which the compactor's
	// reserve of 200 puts the threshold at 800 under.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "compactllm",
		Properties: map[string]any{
			"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-compactllm",
			"pricing": []any{map[string]any{"model": "compact", "inputPer1M": "1", "outputPer1M": "5", "contextWindow": 1000}},
		},
	}); err != nil {
		t.Fatalf("put llm/provider row compactllm: %v", err)
	}
	agent := func(name string, data map[string]any) map[string]any {
		data["description"] = name + " under test"
		data["prompt"] = "You are " + name + "."
		return vocabulary.AgentManifest(crewPackage, name, data)
	}
	docs := []map[string]any{
		vocabulary.PackageManifest(crewPackage, 0),
		// A widget may cite the widget it was made from and may hold a
		// secret: the judge's evidence pair (#556) — under
		// `expandReferents` the referent's prose reaches the judge and its
		// secret never does.
		vocabulary.KindManifest(crewPackage, map[string]any{"singular": "widget"},
			map[string]any{"properties": map[string]any{
				"name":   map[string]any{"type": "string"},
				"source": map[string]any{"type": "reference", "kind": crewPackage + "/widget"},
				"token":  map[string]any{"type": "secret"},
			}}),
		vocabulary.FunctionManifest(crewPackage, "annotate", map[string]any{
			"description": "writes one annotated task under the id you pass, and one under each of `more`, and deletes `drop`",
			"runtime":     vocabulary.RuntimePython,
			"arguments": []any{
				map[string]any{"name": "id", "type": "string", "required": true},
				map[string]any{"name": "more", "type": "string", "repeated": true},
				map[string]any{"name": "drop", "type": "string"},
			},
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
			"source": `
def main(input, host):
    args, task = input["args"], "samples.substrate.reamde.dev/tasks/task"
    effects = [{"action": "put", "kind": task, "id": tid, "properties": {"name": "annotated"}}
               for tid in [args["id"]] + (args.get("more") or [])]
    if args.get("drop"):
        effects.append({"action": "delete", "kind": task, "id": args["drop"]})
    return {"effects": effects, "output": {"ok": True}}
`,
		}),
		// A PURE FUNCTION: it declares no emit at all, returns an output and
		// stages nothing. Legal since `emit:` stopped being required.
		vocabulary.FunctionManifest(crewPackage, "measure", map[string]any{
			"description": "measures a widget name and returns its length, writing nothing",
			"runtime":     vocabulary.RuntimePython,
			"arguments":   []any{map[string]any{"name": "name", "type": "string", "required": true}},
			"returns":     []any{map[string]any{"name": "length", "type": "int"}},
			"source": `
def main(input, host):
    return {"output": {"length": len(input["args"]["name"])}}
`,
		}),
		vocabulary.FunctionManifest(crewPackage, "keyecho", map[string]any{
			"description": "writes one task carrying the invocation's idempotency key",
			"runtime":     vocabulary.RuntimePython,
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
			"source": `
def main(input, host):
    key = input["idempotencyKey"]
    return {"effects": [{"action": "put", "kind": "samples.substrate.reamde.dev/tasks/task",
                         "id": host.ids.minted("fixture", "t-idem"), "properties": {"name": key}}],
            "output": {"key": key}}
`,
		}),
		agent("classifier", map[string]any{
			"provider": "rootllm", "model": "root",
			"tools": []any{
				map[string]any{"function": crewPackage + "/annotate"},
				map[string]any{"function": vocabulary.HostFunctionPropose},
			},
			"subagents": []any{crewPackage + "/scribe"},
			"permissions": map[string]any{
				// A proposal's target is a read (decision 0276): the agent
				// reads the widgets it proposes changes to.
				"reads":  map[string]any{"kinds": []any{crewPackage + "/widget"}},
				"writes": []any{"samples.substrate.reamde.dev/tasks/task", vocabulary.KindRecordPatchRequest},
			},
		}),
		agent("scribe", map[string]any{"provider": "subllm", "model": "sub"}),
		// stoic proposes but never resumes: the resolution row lands, the
		// continuation is withheld — the declaration's own cost knob.
		agent("stoic", map[string]any{
			"provider": "stoicllm", "model": "stoic",
			"resume": "never",
			"tools":  []any{map[string]any{"function": vocabulary.HostFunctionPropose}},
			"permissions": map[string]any{
				// A proposal's target is a read (decision 0276): the agent
				// reads the widgets it proposes changes to.
				"reads":  map[string]any{"kinds": []any{crewPackage + "/widget"}},
				"writes": []any{vocabulary.KindRecordPatchRequest},
			},
		}),
		// poller asks the user: the soft interaction's fixture.
		agent("poller", map[string]any{
			"provider": "askllm", "model": "askm",
			"tools": []any{map[string]any{"function": vocabulary.HostFunctionAsk}},
			"permissions": map[string]any{
				"writes": []any{vocabulary.KindLLMInteraction},
			},
		}),
		// meddler holds write over interactions AND the policy kind: the
		// owner-only rules' foil, twice.
		agent("meddler", map[string]any{
			"provider": "medllm", "model": "med",
			"tools": []any{map[string]any{"function": vocabulary.HostFunctionWrite}},
			"permissions": map[string]any{
				"writes": []any{vocabulary.KindLLMInteraction, vocabulary.KindRecordPatchPolicy},
			},
		}),
		// verdictor is a JUDGE: tool-less on purpose (judge.go refuses a judge
		// with hands), its whole contract the structured verdict reply.
		agent("verdictor", map[string]any{
			"provider": "vjudgellm", "model": "vjudge",
		}),
		// burn carries the author's floor: its effects are never auto-applied.
		vocabulary.FunctionManifest(crewPackage, "burn", map[string]any{
			"description":  "writes one task, but its author demands review first",
			"runtime":      vocabulary.RuntimePython,
			"confirmation": "always",
			"permissions":  map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
			"source": `
def main(input, host):
    return {"effects": [{"action": "put", "kind": "samples.substrate.reamde.dev/tasks/task",
                         "id": host.ids.minted("fixture", "t-burned"), "properties": {"name": "burned"}}],
            "output": {"ok": True}}
`,
		}),
		agent("burner", map[string]any{
			"provider": "burnllm", "model": "burn",
			"tools":       []any{map[string]any{"function": crewPackage + "/burn"}},
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
		}),
		// selfjudge can both propose and decide: the self-exclusion pair — a
		// thread's own agent resolving something never wakes that thread.
		agent("selfjudge", map[string]any{
			"provider": "selfllm", "model": "self",
			"tools": []any{
				map[string]any{"function": vocabulary.HostFunctionPropose},
				map[string]any{"function": vocabulary.HostFunctionWrite},
			},
			"permissions": map[string]any{
				// A proposal's target is a read (decision 0276): the agent
				// reads the widgets it proposes changes to.
				"reads":  map[string]any{"kinds": []any{crewPackage + "/widget"}},
				"writes": []any{vocabulary.KindRecordPatchRequest, crewPackage + "/widget"},
			},
		}),
		agent("rogue", map[string]any{
			"provider": "roguellm", "model": "rogue",
			"tools": []any{map[string]any{"function": crewPackage + "/annotate"}},
			// annotate emits tasks, but THIS agent's emit does not allow them.
		}),
		agent("budgeter", map[string]any{
			"provider": "budgetllm", "model": "budget",
			"tools":       []any{map[string]any{"function": crewPackage + "/annotate"}},
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
			"budgets":     map[string]any{"maxTurns": 2},
		}),
		agent("chatter", map[string]any{"provider": "chatllm", "model": "chat"}),
		// terse turns the engine's guidance off: the params switch.
		agent("terse", map[string]any{
			"provider": "tersellm", "model": "terse",
			"params": map[string]any{"engineGuidance": false},
		}),
		// recaller chats with a tool, so a follow-up has an exchange to replay
		// (agentreplay_db_test.go); recallerprose is the same agent declaring
		// that it replays none.
		agent("recaller", map[string]any{
			"provider": "chatllm", "model": "recall",
			"tools":       []any{map[string]any{"function": crewPackage + "/annotate"}},
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
		}),
		agent("recallerprose", map[string]any{
			"provider": "chatllm", "model": "recallprose",
			"tools":       []any{map[string]any{"function": crewPackage + "/annotate"}},
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
			"compaction":  map[string]any{"replayTools": "none"},
		}),
		// namer chats for the thread title tests (agenttitle_db_test.go).
		agent("namer", map[string]any{"provider": "namellm", "model": "name"}),
		agent("thinker", map[string]any{
			"provider": "chatllm", "model": "claude-think",
			"params": map[string]any{"reasoningEffort": "low", "reasoningSummary": true},
		}),
		// compactor chats on the one provider row with a context window, and
		// may ask: the compaction fixture, a pending ask its blocked head.
		agent("compactor", map[string]any{
			"provider": "compactllm", "model": "compact",
			"compaction": map[string]any{"reserveTokens": 200, "keepRecentTokens": 60},
			"tools":      []any{map[string]any{"function": vocabulary.HostFunctionAsk}},
			"permissions": map[string]any{
				"writes": []any{vocabulary.KindLLMInteraction},
			},
		}),
		// compactorone is compactor with ONE turn: the overflow retry must
		// still get its compacted request through on the last allowed turn.
		agent("compactorone", map[string]any{
			"provider": "compactllm", "model": "compact",
			"compaction": map[string]any{"reserveTokens": 200, "keepRecentTokens": 60},
			"budgets":    map[string]any{"maxTurns": 1},
		}),
		// warden writes NOTHING (empty emit) but delegates to minion, whose
		// own emit could write tasks — the ceiling test pair.
		agent("warden", map[string]any{
			"provider": "wardenllm", "model": "warden", "subagents": []any{crewPackage + "/minion"},
		}),
		agent("minion", map[string]any{
			"provider": "minionllm", "model": "minion",
			"tools": []any{
				map[string]any{"function": crewPackage + "/annotate"},
				map[string]any{"function": vocabulary.HostFunctionPropose},
			},
			"permissions": map[string]any{
				// A proposal's target is a read (decision 0276): the agent
				// reads the widgets it proposes changes to.
				"reads":  map[string]any{"kinds": []any{crewPackage + "/widget"}},
				"writes": []any{"samples.substrate.reamde.dev/tasks/task", vocabulary.KindRecordPatchRequest},
			},
		}),
		// keeper's keyecho tool records its idempotency key — the stable-key
		// retry test.
		agent("keeper", map[string]any{
			"provider": "keepllm", "model": "keep",
			"tools":       []any{map[string]any{"function": crewPackage + "/keyecho"}},
			"permissions": map[string]any{"writes": []any{"samples.substrate.reamde.dev/tasks/task"}},
		}),
		// archivist reads widgets through the query built-in and writes
		// nothing; editor holds both built-ins, its write gated to widgets
		// alone.
		agent("archivist", map[string]any{
			"provider": "archllm", "model": "arch",
			"tools": []any{map[string]any{"function": vocabulary.HostFunctionQuery}},
			"permissions": map[string]any{
				"reads": map[string]any{"kinds": []any{crewPackage + "/widget"}},
			},
		}),
		agent("editor", map[string]any{
			"provider": "editllm", "model": "edit",
			"tools": []any{
				map[string]any{"function": vocabulary.HostFunctionQuery},
				map[string]any{"function": vocabulary.HostFunctionWrite},
			},
			"permissions": map[string]any{
				"reads":  map[string]any{"kinds": []any{crewPackage + "/widget"}},
				"writes": []any{crewPackage + "/widget"},
			},
		}),
		// arbiter DECIDES change requests through the write tool: its emit
		// names the request kind (so it may write the decision) and widgets (so
		// the accept's transitive write is within its ceiling), and NOT tasks —
		// the confused-deputy half of the pair.
		agent("arbiter", map[string]any{
			"provider": "arbiterllm", "model": "arbiter",
			"tools": []any{map[string]any{"function": vocabulary.HostFunctionWrite}},
			"permissions": map[string]any{
				"writes": []any{vocabulary.KindRecordPatchRequest, crewPackage + "/widget"},
			},
		}),
		// librarian holds the capability-scoped read: the query built-in named by
		// identity, with the `reads:` that grants it.
		agent("librarian", map[string]any{
			"provider": "libllm", "model": "lib",
			"tools": []any{map[string]any{"function": vocabulary.HostFunctionQuery}},
			"permissions": map[string]any{
				"reads": map[string]any{"kinds": []any{crewPackage + "/widget"}},
			},
		}),
		// purist carries the PURE function as a tool: no emit anywhere, an output
		// the model reads.
		agent("purist", map[string]any{
			"provider": "purellm", "model": "pure",
			"tools": []any{map[string]any{"function": crewPackage + "/measure"}},
		}),
		// judge is hiddenFromChat: off the chat surface, still a callable and
		// still justice's sub-agent.
		agent("judge", map[string]any{
			"provider": "judgellm", "model": "judge", "hiddenFromChat": true,
		}),
		agent("justice", map[string]any{
			"provider": "justicellm", "model": "justice",
			"subagents": []any{crewPackage + "/judge"},
		}),
		agent("e", map[string]any{"provider": "chainllm", "model": "chain"}),
		agent("d", map[string]any{"provider": "chainllm", "model": "chain", "subagents": []any{crewPackage + "/e"}}),
		agent("c", map[string]any{"provider": "chainllm", "model": "chain", "subagents": []any{crewPackage + "/d"}}),
		agent("b", map[string]any{"provider": "chainllm", "model": "chain", "subagents": []any{crewPackage + "/c"}}),
		agent("a", map[string]any{"provider": "chainllm", "model": "chain", "subagents": []any{crewPackage + "/b"}}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install crew authority: %v", err)
	}
	return fake
}

func agentThreadsOf(t *testing.T, ds *dataset, agent string) []map[string]any {
	t.Helper()
	return agentThreadsIn(t, ds, crewPackage, agent)
}

// agentThreadsIn is agentThreadsOf for an agent of package pkg.
func agentThreadsIn(t *testing.T, ds *dataset, pkg, agent string) []map[string]any {
	t.Helper()
	rows, err := ds.db.QueryContext(context.Background(), `
		SELECT id, props FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND `+referencePathSQL("props", "agent")+` = $2
		ORDER BY created_at, id`, typeThread, vocabulary.RecordPath(kindAgent, pkg+"/"+agent))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []map[string]any
	for rows.Next() {
		var id string
		var raw []byte
		if err := rows.Scan(&id, &raw); err != nil {
			t.Fatal(err)
		}
		props := map[string]any{}
		_ = json.Unmarshal(raw, &props)
		props["__id"] = id
		out = append(out, props)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func threadMessages(t *testing.T, ds *dataset, threadID string) []map[string]any {
	t.Helper()
	rows, err := ds.db.QueryContext(context.Background(), `
		SELECT e.props FROM records e
		WHERE e.kind = $2 AND e.deleted_at IS NULL AND `+referencePathSQL("e.props", msgRelThread)+` = $1
		ORDER BY e.created_at, e.id`, vocabulary.RecordPath(typeThread, threadID), typeMessage)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []map[string]any
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		props := map[string]any{}
		_ = json.Unmarshal(raw, &props)
		out = append(out, props)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// threadCountOf counts live threads by FULL agent identity (agentThreadsOf
// assumes the crew authority).
func threadCountOf(t *testing.T, ds *dataset, identity string) int {
	t.Helper()
	var n int
	if err := ds.db.QueryRowContext(context.Background(), `
		SELECT count(*) FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND `+referencePathSQL("props", "agent")+` = $2`,
		typeThread, vocabulary.RecordPath(kindAgent, identity)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func intProp(m map[string]any, key string) int {
	v, _ := anyFloat(m[key])
	return int(v)
}

// --- the tests ---------------------------------------------------------------------

func TestAgentTriggerDispatch(t *testing.T) {
	t.Parallel()
	// The end-to-end chain: a widget creation fires an agent-callable
	// trigger; the loop patches through a function tool (held to the agent's
	// emit), runs a sub-agent (child thread, parent edge, own budgets),
	// proposes a recordpatchrequest, and settles with a final reply — the
	// run row lands ok, the cursor advances, and the cost tally rolls up
	// onto the root thread.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)

	// Admission: a trigger naming an unknown agent never lands.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeTrigger,
		Properties: map[string]any{
			"source":   map[string]any{"record": map[string]any{"kinds": []any{crewPackage + "/widget"}}},
			"callable": vocabulary.RecordPath("substrate.reamde.dev/core/agent", crewPackage+"/ghost"),
		},
	}); err == nil {
		t.Fatal("a trigger naming an unknown agent landed")
	}
	tr, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeTrigger,
		Properties: map[string]any{
			"source":   map[string]any{"record": map[string]any{"kinds": []any{crewPackage + "/widget"}, "ops": []any{"create"}}},
			"callable": vocabulary.RecordPath("substrate.reamde.dev/core/agent", crewPackage+"/classifier"),
		},
	})
	if err != nil {
		t.Fatalf("put agent trigger: %v", err)
	}

	fake.script("root",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-classified") + `"}`}}},
		fakeTurn{calls: []fakeCall{{"scribe", `{"input":"summarize the widget"}`}}},
		fakeTurn{calls: []fakeCall{{"propose", `{"kind":"crew.test.dev/crew/widget","target":"` + fid("w-fixed") + `","diff":{"name":"better"},"rationale":"tidy"}`}}},
		fakeTurn{content: "classified."},
	)
	fake.script("sub", fakeTurn{content: "the summary"})

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-fixed"),
		Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}
	if _, err := ds.ProcessTriggers(ctx); err != nil {
		t.Fatalf("process: %v", err)
	}

	// The function tool's effect applied, under the AGENT's actor.
	task, err := ds.Get(ctx, "samples.substrate.reamde.dev/tasks/task", fid("t-classified"))
	if err != nil {
		t.Fatalf("the annotate tool's task: %v", err)
	}
	if task.Properties["title"] != "annotated" {
		t.Fatalf("task title %v", task.Properties["title"])
	}
	var taskActor string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT actor FROM changelog WHERE record_id = $1 ORDER BY seq LIMIT 1`, fid("t-classified")).Scan(&taskActor); err != nil {
		t.Fatal(err)
	}
	if taskActor != vocabulary.ActorID(substrate.AgentActor(vocabulary.SplitKindRef(crewPackage+"/classifier"))) {
		t.Fatalf("the tool effect's actor is %q, not the agent's", taskActor)
	}

	// The propose built-in landed a recordpatchrequest targeting the widget.
	var reqID string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT id FROM records WHERE kind = $1 AND deleted_at IS NULL
		  AND props->>'rationale' = 'tidy'`, vocabulary.KindRecordPatchRequest).Scan(&reqID); err != nil {
		t.Fatalf("the proposed recordpatchrequest: %v", err)
	}
	var target string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT dst FROM refs WHERE property = 'target' AND path = '' AND src = $1`, reqID).Scan(&target); err != nil {
		t.Fatal(err)
	}
	if target != fid("w-fixed") {
		t.Fatalf("proposal targets %q", target)
	}

	// Threads: one root (mode record), one child (mode subagent) carrying
	// the parent edge; both settled ok.
	roots := agentThreadsOf(t, ds, "classifier")
	if len(roots) != 1 {
		t.Fatalf("classifier threads: %d", len(roots))
	}
	root := roots[0]
	if root["mode"] != "record" || root["status"] != threadOK {
		t.Fatalf("root thread: mode %v status %v", root["mode"], root["status"])
	}
	children := agentThreadsOf(t, ds, "scribe")
	if len(children) != 1 {
		t.Fatalf("scribe threads: %d", len(children))
	}
	child := children[0]
	if child["mode"] != agentModeSubagent || child["status"] != threadOK || intProp(child, "agentDepth") != 1 {
		t.Fatalf("child thread: %+v", child)
	}
	var parent string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT `+referencePathSQL("props", "parent")+` FROM records WHERE kind = $2 AND id = $1`,
		child["__id"], typeThread).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	if parent != vocabulary.RecordPath(typeThread, root["__id"].(string)) {
		t.Fatalf("child parent edge points at %q, root is %q", parent, root["__id"])
	}

	// Cost roll-up: the fake bills 10/5 per turn; the root ran 4 turns, the
	// sub-agent 1 — the ROOT thread carries all 5, the child only its own.
	if got := intProp(root, "promptTokens"); got != 50 {
		t.Fatalf("root promptTokens %d, want 50 (roll-up)", got)
	}
	if got := intProp(child, "promptTokens"); got != 10 {
		t.Fatalf("child promptTokens %d, want 10", got)
	}
	if cost, _ := anyFloat(root["costUSD"]); cost <= 0 {
		t.Fatalf("root costUSD %v", root["costUSD"])
	}

	// The transcript: user envelope + 4 assistant turns + 3 tool results.
	msgs := threadMessages(t, ds, root["__id"].(string))
	if len(msgs) != 8 {
		t.Fatalf("root messages: %d", len(msgs))
	}
	if msgs[0]["role"] != "user" || !strings.Contains(msgs[0]["content"].(string), fid("w-fixed")) {
		t.Fatalf("the envelope message: %+v", msgs[0])
	}

	// The run ledger: ok, with the applied-effects summary.
	var effectsRaw []byte
	if err := ds.db.QueryRowContext(ctx, `
		SELECT props->'effects' FROM records
		WHERE kind = $1 AND deleted_at IS NULL AND `+referencePathSQL("props", "trigger")+` = $2 AND props->>'status' = 'ok'`,
		typeTriggerRun, vocabulary.RecordPath(typeTrigger, tr.ID)).Scan(&effectsRaw); err != nil {
		t.Fatalf("the ok run row: %v", err)
	}
	var summary map[string]any
	_ = json.Unmarshal(effectsRaw, &summary)
	if intPropAny(summary["put"]) != 1 || intPropAny(summary["propose"]) != 1 {
		t.Fatalf("run effects summary: %v", summary)
	}

	// causalDepth is the TRIGGER chain's counter, not the agent's: the child
	// thread's creation is one caused_by hop under the widget write —
	// agentDepth 1 never touched it.
	var childSeq int64
	if err := ds.db.QueryRowContext(ctx, `
		SELECT seq FROM changelog WHERE record_id = $1 ORDER BY seq LIMIT 1`, child["__id"]).Scan(&childSeq); err != nil {
		t.Fatal(err)
	}
	depth, err := ds.causalDepth(ctx, childSeq)
	if err != nil {
		t.Fatal(err)
	}
	if depth != 1 {
		t.Fatalf("causal depth of the sub-agent's thread write: %d, want 1", depth)
	}

	// Quiet redelivery: the cursor is past the widget; a second pass calls
	// no model (the script is exhausted — a delivery would error loudly).
	before := maxSeqOf(t, ds)
	if _, err := ds.ProcessTriggers(ctx); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if got := maxSeqOf(t, ds); got != before {
		t.Fatalf("a second pass redelivered: seq %d → %d", before, got)
	}
}

func intPropAny(v any) int {
	f, _ := anyFloat(v)
	return int(f)
}

func TestAgentEmitHoldsFunctionToolEffects(t *testing.T) {
	t.Parallel()
	// A function tool's effects are held to the AGENT's emit: annotate may
	// emit tasks, but the rogue agent may not — the tool call fails as a
	// result the model sees, and nothing lands.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("rogue",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-rogue") + `"}`}}},
		fakeTurn{content: "blocked, giving up"},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/rogue", "go")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.Status != threadOK || res.Effects != 0 {
		t.Fatalf("rogue result: %+v", res)
	}
	if _, err := ds.Get(ctx, "samples.substrate.reamde.dev/tasks/task", fid("t-rogue")); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("the held-back task landed: %v", err)
	}
	msgs := threadMessages(t, ds, res.Thread)
	found := false
	for _, m := range msgs {
		if m["role"] == "tool" && strings.Contains(fmt.Sprint(m["content"]), "emit allowlist") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no tool result names the emit refusal: %+v", msgs)
	}
}

func TestAgentDepthCapRefusesAtFour(t *testing.T) {
	t.Parallel()
	// The chain a → b → c → d runs at agentDepths 0/1/2/3 — the deepest the
	// default cap (3) admits; d's call to e would sit at depth 4 and is
	// refused as a tool result d sees, no fifth loop ever opening. The
	// causal counter never moves: agentDepth is its own counter.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chain",
		fakeTurn{calls: []fakeCall{{"b", `{"input":"go"}`}}}, // a turn 1
		fakeTurn{calls: []fakeCall{{"c", `{"input":"go"}`}}}, // b turn 1
		fakeTurn{calls: []fakeCall{{"d", `{"input":"go"}`}}}, // c turn 1
		fakeTurn{calls: []fakeCall{{"e", `{"input":"go"}`}}}, // d turn 1 → REFUSED at depth 4
		fakeTurn{content: "d done"},                          // d turn 2
		fakeTurn{content: "c done"},                          // c turn 2
		fakeTurn{content: "b done"},                          // b turn 2
		fakeTurn{content: "a done"},                          // a turn 2
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/a", "start")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.Reply != "a done" {
		t.Fatalf("reply %q", res.Reply)
	}
	if got := len(agentThreadsOf(t, ds, "e")); got != 0 {
		t.Fatalf("e ran %d threads past the depth cap", got)
	}
	depths := agentThreadsOf(t, ds, "d")
	if len(depths) != 1 || intProp(depths[0], "agentDepth") != 3 {
		t.Fatalf("d threads: %+v", depths)
	}
	refused := false
	for _, m := range threadMessages(t, ds, depths[0]["__id"].(string)) {
		if m["role"] == "tool" && strings.Contains(fmt.Sprint(m["content"]), "agent depth cap") {
			refused = true
		}
	}
	if !refused {
		t.Fatal("d's transcript carries no depth-cap refusal")
	}
	// Direct invocations are causal ROOTS: nothing in the chain moved the
	// causal counter — every thread write's caused_by is NULL.
	var caused int
	if err := ds.db.QueryRowContext(ctx, `
		SELECT count(*) FROM changelog c JOIN records e ON e.id = c.record_id
		WHERE e.kind = $1 AND c.caused_by IS NOT NULL`, typeThread).Scan(&caused); err != nil {
		t.Fatal(err)
	}
	if caused != 0 {
		t.Fatalf("%d thread writes carry caused_by on a direct call", caused)
	}
}

func TestAgentBudgetExhaustionSettlesCleanly(t *testing.T) {
	t.Parallel()
	// budgeter caps maxTurns at 2; the script calls a tool on both turns, so
	// the loop ends over budget — cleanly: no error, the thread says
	// overbudget and why, and both applied effects stand.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("budget",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-b1") + `"}`}}},
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-b2") + `"}`}}},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/budgeter", "go")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if res.Status != threadOverBudget || !strings.Contains(res.Reason, "max turns") {
		t.Fatalf("result: %+v", res)
	}
	if res.Effects != 2 {
		t.Fatalf("effects %d", res.Effects)
	}
	threads := agentThreadsOf(t, ds, "budgeter")
	if len(threads) != 1 || threads[0]["status"] != threadOverBudget {
		t.Fatalf("threads: %+v", threads)
	}
	for _, id := range []string{fid("t-b1"), fid("t-b2")} {
		if _, err := ds.Get(ctx, "samples.substrate.reamde.dev/tasks/task", id); err != nil {
			t.Fatalf("task %s: %v", id, err)
		}
	}
}

// installGreeterBundle adds a bundled agent (greeter, in its own bundle
// authority) plus a host-authority caller that names it as a sub-agent — the
// lifecycle-gate fixtures.
func installGreeterBundle(t *testing.T, ds *dataset, fake *fakeLLM) {
	t.Helper()
	ctx := context.Background()
	const abPackage = "abundle.bundles.substrate.reamde.dev/abundle"
	for _, id := range []string{"greetllm", "callerllm"} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: typeProvider, ID: id,
			Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-" + id},
		}); err != nil {
			t.Fatalf("put llm/provider row %s: %v", id, err)
		}
	}
	greeter := vocabulary.AgentManifest(abPackage, "greeter", map[string]any{
		"description": "greets", "prompt": "You greet.", "provider": "greetllm", "model": "greet",
	})
	docs := []map[string]any{
		vocabulary.PackageManifest(abPackage, 0),
		vocabulary.BundleManifest(abPackage, map[string]any{
			"description": "the agent bundle",
			"installs":    []any{abPackage + "/abconfig", abPackage + "/greeter"},
		}),
		vocabulary.KindManifest(abPackage,
			map[string]any{"singular": "abconfig"},
			map[string]any{"properties": map[string]any{
				"note": map[string]any{"type": "string"},
			}}),
		greeter,
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install agent bundle: %v", err)
	}
	const hostPackage = "hostcrew.test.dev/hostcrew"
	caller := vocabulary.AgentManifest(hostPackage, "caller", map[string]any{
		"description": "delegates to greeter", "prompt": "You delegate.",
		"provider": "callerllm", "model": "caller", "subagents": []any{abPackage + "/greeter"},
	})
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(hostPackage, 0), caller,
	}); err != nil {
		t.Fatalf("install caller agent: %v", err)
	}
}

func TestBundledAgentLifecycleGate(t *testing.T) {
	t.Parallel()
	// A disabled or uninstalled bundle's agents refuse EVERY direct entry:
	// the call API, chat, and sub-agent dispatch — not just trigger loading.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	installGreeterBundle(t, ds, fake)
	const (
		abPackage = "abundle.bundles.substrate.reamde.dev/abundle"
		greeter   = abPackage + "/greeter"
	)

	// Live bundle: the agent answers.
	fake.script("greet", fakeTurn{content: "hello"})
	if res, err := ds.CallAgent(ctx, greeter, "hi"); err != nil || res.Reply != "hello" {
		t.Fatalf("live call: %v %+v", err, res)
	}

	if err := ds.DisableBundle(ctx, abPackage); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := ds.CallAgent(ctx, greeter, "hi"); !errors.Is(err, substrate.ErrGuard) {
		t.Fatalf("disabled bundle's agent answered a call: %v", err)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, greeter, substrate.ChatInput{Message: "hi"}, nil); !errors.Is(err, substrate.ErrGuard) {
		t.Fatalf("disabled bundle's agent answered a chat: %v", err)
	}
	// Sub-agent dispatch: the caller's hop is refused as a tool result — the
	// child never opens a thread or touches its model.
	fake.script("caller",
		fakeTurn{calls: []fakeCall{{"greeter", `{"input":"say hi"}`}}},
		fakeTurn{content: "gave up"},
	)
	res, err := ds.CallAgent(ctx, "hostcrew.test.dev/hostcrew/caller", "go")
	if err != nil {
		t.Fatalf("caller: %v", err)
	}
	if res.Reply != "gave up" {
		t.Fatalf("caller reply: %q", res.Reply)
	}
	if got := threadCountOf(t, ds, greeter); got != 1 {
		t.Fatalf("greeter threads after the refused hop: %d, want 1 (the live call only)", got)
	}
	refused := false
	for _, m := range threadMessages(t, ds, res.Thread) {
		if m["role"] == "tool" && strings.Contains(fmt.Sprint(m["content"]), "disabled") {
			refused = true
		}
	}
	if !refused {
		t.Fatal("the caller's transcript carries no lifecycle refusal")
	}

	// Uninstalled: the agent is gone entirely — uninstall tears the owned authority
	// down, so the agent no longer resolves and every entry 404s
	// rather than refusing with a lifecycle guard.
	if err := ds.EnableBundle(ctx, abPackage); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if err := ds.UninstallBundle(ctx, abPackage); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := ds.CallAgent(ctx, greeter, "hi"); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("uninstalled bundle's agent answered a call: %v", err)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, greeter, substrate.ChatInput{Message: "hi"}, nil); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("uninstalled bundle's agent answered a chat: %v", err)
	}
}

func TestSubAgentEmitCeiling(t *testing.T) {
	t.Parallel()
	// A parent with EMPTY emit delegates to a write-capable child: the
	// child's effective emit is the intersection — empty — so neither its
	// function tool's effects nor its propose may land. The same child
	// invoked DIRECTLY (no ceiling) still writes.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-ceiling"), Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}

	fake.script("warden",
		fakeTurn{calls: []fakeCall{{"minion", `{"input":"write the task"}`}}},
		fakeTurn{content: "warden done"},
	)
	fake.script("minion",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-ceiling") + `"}`}}},
		fakeTurn{calls: []fakeCall{{"propose", `{"kind":"crew.test.dev/crew/widget","target":"` + fid("w-ceiling") + `","diff":{"name":"better"}}`}}},
		fakeTurn{content: "minion blocked"},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/warden", "go")
	if err != nil {
		t.Fatalf("warden: %v", err)
	}
	if res.Reply != "warden done" || res.Effects != 0 {
		t.Fatalf("warden result: %+v", res)
	}
	if _, err := ds.Get(ctx, "samples.substrate.reamde.dev/tasks/task", fid("t-ceiling")); !errors.Is(err, substrate.ErrNotFound) {
		t.Fatalf("the ceilinged function-tool effect landed: %v", err)
	}
	var proposals int
	if err := ds.db.QueryRowContext(ctx, `
		SELECT count(*) FROM records WHERE kind = $1 AND deleted_at IS NULL`,
		vocabulary.KindRecordPatchRequest).Scan(&proposals); err != nil {
		t.Fatal(err)
	}
	if proposals != 0 {
		t.Fatalf("the ceilinged propose landed %d requests", proposals)
	}
	minions := agentThreadsOf(t, ds, "minion")
	if len(minions) != 1 {
		t.Fatalf("minion threads: %d", len(minions))
	}
	refusals := 0
	for _, m := range threadMessages(t, ds, minions[0]["__id"].(string)) {
		if m["role"] == "tool" && strings.Contains(fmt.Sprint(m["content"]), "effective emit") {
			refusals++
		}
	}
	if refusals != 2 {
		t.Fatalf("the minion transcript carries %d ceiling refusals, want 2", refusals)
	}

	// Control: the SAME agent called directly (no ceiling) writes fine.
	fake.script("minion",
		fakeTurn{calls: []fakeCall{{"annotate", `{"id":"` + fid("t-direct") + `"}`}}},
		fakeTurn{content: "minion wrote"},
	)
	direct, err := ds.CallAgent(ctx, crewPackage+"/minion", "go")
	if err != nil {
		t.Fatalf("direct minion: %v", err)
	}
	if direct.Effects != 1 {
		t.Fatalf("direct minion effects: %d", direct.Effects)
	}
	if _, err := ds.Get(ctx, "samples.substrate.reamde.dev/tasks/task", fid("t-direct")); err != nil {
		t.Fatalf("the direct write is missing: %v", err)
	}
}

func TestAgentRetryKeepsIdempotencyKeys(t *testing.T) {
	t.Parallel()
	// A tool effect commits, then the delivery fails at the NEXT model turn
	// and retries on a fresh thread: the retried tool call must present the
	// SAME idempotency key — keys derive from the delivery identity
	// (repository/trigger/seq), the call path and the ordinal, never from the
	// thread id.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	tr, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeTrigger,
		Properties: map[string]any{
			"source":   map[string]any{"record": map[string]any{"kinds": []any{crewPackage + "/widget"}, "ops": []any{"create"}}},
			"callable": vocabulary.RecordPath("substrate.reamde.dev/core/agent", crewPackage+"/keeper"),
		},
	})
	if err != nil {
		t.Fatalf("put trigger: %v", err)
	}
	fake.script("keep",
		fakeTurn{calls: []fakeCall{{"keyecho", `{}`}}}, // attempt 1: the tool effect commits
		fakeTurn{status: 500},                          // attempt 1: then the transport dies
		fakeTurn{calls: []fakeCall{{"keyecho", `{}`}}}, // attempt 2: the same logical call
		fakeTurn{content: "kept"},                      // attempt 2: settles
	)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-idem"), Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}
	if _, err := ds.ProcessTriggers(ctx); err != nil {
		t.Fatalf("process: %v", err)
	}

	threads := agentThreadsOf(t, ds, "keeper")
	if len(threads) != 2 {
		t.Fatalf("keeper threads: %d, want 2 (the failed attempt and the retry)", len(threads))
	}
	keyOf := func(threadID string) string {
		t.Helper()
		for _, m := range threadMessages(t, ds, threadID) {
			if m["role"] != "tool" {
				continue
			}
			var out struct {
				Output struct {
					Key string `json:"key"`
				} `json:"output"`
			}
			if err := json.Unmarshal([]byte(fmt.Sprint(m["content"])), &out); err != nil {
				t.Fatalf("tool result: %v", err)
			}
			return out.Output.Key
		}
		t.Fatalf("thread %s has no tool result", threadID)
		return ""
	}
	k1 := keyOf(threads[0]["__id"].(string))
	k2 := keyOf(threads[1]["__id"].(string))
	if k1 == "" || k1 != k2 {
		t.Fatalf("retry minted a different idempotency key: %q vs %q", k1, k2)
	}
	// The key names the delivery, never the (per-attempt) thread.
	if !strings.Contains(k1, tr.ID) {
		t.Fatalf("key %q does not carry the trigger delivery identity", k1)
	}
	for _, th := range threads {
		if strings.Contains(k1, th["__id"].(string)) {
			t.Fatalf("key %q leaks thread id %v", k1, th["__id"])
		}
	}
	// No double-apply: one task stands, and the run ledger shows the retry
	// settling ok.
	var tasks int
	if err := ds.db.QueryRowContext(ctx, `
		SELECT count(*) FROM records WHERE id = $1 AND deleted_at IS NULL`, fid("t-idem")).Scan(&tasks); err != nil {
		t.Fatal(err)
	}
	if tasks != 1 {
		t.Fatalf("t-idem rows: %d", tasks)
	}
	var okRuns int
	if err := ds.db.QueryRowContext(ctx, `
		SELECT count(*) FROM records WHERE kind = $1 AND deleted_at IS NULL
		  AND `+referencePathSQL("props", "trigger")+` = $2 AND props->>'status' = 'ok'`,
		typeTriggerRun, vocabulary.RecordPath(typeTrigger, tr.ID)).Scan(&okRuns); err != nil {
		t.Fatal(err)
	}
	if okRuns != 1 {
		t.Fatalf("ok runs: %d", okRuns)
	}
}

func TestChatThreadSingleActiveTurn(t *testing.T) {
	t.Parallel()
	// One chat thread admits ONE active continuation: a second concurrent
	// turn is rejected as a conflict while the first holds the lease, and
	// the thread's tally never loses an increment.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat", fakeTurn{content: "first"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatalf("open thread: %v", err)
	}

	arrived := make(chan struct{})
	release := make(chan struct{})
	fake.script("chat", fakeTurn{content: "second", arrived: arrived, release: release})
	done := make(chan error, 1)
	cctx, leave := context.WithCancel(ctx)
	defer leave()
	go func() {
		_, err := ds.ChatAgent(cctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "more"}, nil)
		done <- err
	}()
	<-arrived // the first continuation holds the lease, parked at the model
	// Its client leaves: the turn is detached and keeps the lease.
	leave()
	if err := <-done; !errors.Is(err, context.Canceled) {
		close(release)
		t.Fatalf("the first continuation's client: %v, want context.Canceled", err)
	}

	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "sneak"}, nil); !errors.Is(err, substrate.ErrConflict) {
		close(release)
		t.Fatalf("a second active turn was admitted: %v", err)
	}
	close(release)
	if _, err := ds.AttachAgentTurn(ctx, res.Thread, nil); err != nil && !errors.Is(err, substrate.ErrNoRunningTurn) {
		t.Fatalf("first continuation: %v", err)
	}

	// The rejected turn left NOTHING on the thread; the tally holds both
	// settled turns exactly.
	threads := agentThreadsOf(t, ds, "chatter")
	if len(threads) != 1 {
		t.Fatalf("threads: %d", len(threads))
	}
	th := threads[0]
	if th["status"] != threadOK || intProp(th, "turns") != 2 || intProp(th, "promptTokens") != 20 {
		t.Fatalf("thread tally: status %v turns %v promptTokens %v", th["status"], th["turns"], th["promptTokens"])
	}
	msgs := threadMessages(t, ds, res.Thread)
	if len(msgs) != 4 { // hi, first, more, second — never "sneak"
		t.Fatalf("messages: %d (%+v)", len(msgs), msgs)
	}

	// The settled thread admits the next turn.
	fake.script("chat", fakeTurn{content: "third"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "again"}, nil); err != nil {
		t.Fatalf("post-settle turn: %v", err)
	}
}

// A thread the owner deletes while its turn runs takes no settle: a tombstone
// refuses the patch and a collected thread has no row, so the settle skips
// both and the turn still completes instead of rolling back (#633).
func TestChatSettleSkipsADeletedThread(t *testing.T) {
	t.Parallel()
	t.Run("tombstoned", func(t *testing.T) {
		t.Parallel()
		chatWhileTheThreadIsDeleted(t, false)
	})
	t.Run("collected", func(t *testing.T) {
		t.Parallel()
		chatWhileTheThreadIsDeleted(t, true)
	})
}

// chatWhileTheThreadIsDeleted continues a chat thread and deletes the thread
// while the model turn is held, running the collector too when collect is
// set, then checks the turn completed and wrote nothing onto the thread.
func chatWhileTheThreadIsDeleted(t *testing.T, collect bool) {
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat", fakeTurn{content: "first"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatalf("open thread: %v", err)
	}

	arrived := make(chan struct{})
	release := make(chan struct{})
	fake.script("chat", fakeTurn{content: "second", arrived: arrived, release: release})
	done := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "more"}, nil)
		done <- err
	}()
	<-arrived
	if _, err := ds.Delete(ctx, substrate.ActorPerson, typeThread, res.Thread, substrate.DeleteInput{}); err != nil {
		close(release)
		t.Fatalf("delete the thread: %v", err)
	}
	if collect {
		// GC keeps a thread whose settle is inside the spend window
		// (gc.go gcPass); this one's first turn settled a moment ago, so the
		// ledger's clock moves past the window for it to be collectable.
		ds.spend.now = func() time.Time { return time.Now().Add(spendWindow + time.Hour) }
		if _, err := ds.RunGC(ctx); err != nil {
			close(release)
			t.Fatalf("gc: %v", err)
		}
	}
	gone, goneErr := ds.Get(ctx, typeThread, res.Thread)
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("the turn failed on its deleted thread: %v", err)
	}
	got, err := ds.Get(ctx, typeThread, res.Thread)
	if collect {
		if !errors.Is(goneErr, substrate.ErrNotFound) || !errors.Is(err, substrate.ErrNotFound) {
			t.Fatalf("the thread was not collected, or came back: %v, then %+v %v", goneErr, got, err)
		}
		return
	}
	if goneErr != nil || err != nil || got.DeletedAt == nil || got.Version != gone.Version {
		t.Fatalf("the settle wrote the tombstoned thread: %+v %v", got, err)
	}
}

func TestProviderRowCarriesItsOwnEndpointAndKey(t *testing.T) {
	t.Parallel()
	// The P0 boundary, now held by construction: without an operator
	// defaults file there is no server-wide gateway or key, so every row
	// names its own endpoint and its own key and nothing server-wide can
	// travel to a repository-chosen endpoint.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)

	// A custom baseURL without a row apiKey refuses to resolve at all.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "leaky",
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL},
	}); err != nil {
		t.Fatalf("put leaky llm/provider row: %v", err)
	}
	if _, err := ds.resolveProvider(ctx, "leaky"); err == nil || !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("a row-defined baseURL resolved without a row-defined apiKey: %v", err)
	}
	// The anthropic wire has an endpoint of its own but still needs a key.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "keyless-anthropic",
		Properties: map[string]any{"wire": "anthropic"},
	}); err != nil {
		t.Fatalf("put keyless anthropic row: %v", err)
	}
	if _, err := ds.resolveProvider(ctx, "keyless-anthropic"); err == nil || !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("an anthropic row resolved without its own apiKey: %v", err)
	}

	// A row with both resolves to ITS pair.
	keyed, err := ds.resolveProvider(ctx, "rootllm")
	if err != nil {
		t.Fatalf("resolve rootllm: %v", err)
	}
	if keyed.cfg.APIKey != "row-key-rootllm" || keyed.cfg.BaseURL != fake.srv.URL {
		t.Fatalf("row-defined provider resolved to %q @ %q", keyed.cfg.APIKey, keyed.cfg.BaseURL)
	}
	// An openai row with no baseURL used to mean "the host's gateway". There
	// is no host gateway, so it now refuses and says which key it wants.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "hosted",
		Properties: map[string]any{"label": "hosted", "wire": "openai", "apiKey": "row-key-hosted"},
	}); err != nil {
		t.Fatalf("put the endpointless provider row: %v", err)
	}
	if _, err := ds.resolveProvider(ctx, "hosted"); err == nil || !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("an openai row resolved with no baseURL of its own: %v", err)
	}

	// End to end: a chat against a custom-endpoint agent — the fake server
	// sees the ROW's bearer and nothing else.
	fake.script("chat", fakeTurn{content: "done"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(substrate.AgentEvent) {}); err != nil {
		t.Fatalf("chat: %v", err)
	}
	auths := fake.authsSeen()
	if len(auths) == 0 {
		t.Fatal("the fake endpoint saw no requests")
	}
	for _, a := range auths {
		if a != "Bearer row-key-chatllm" {
			t.Fatalf("unexpected bearer at the custom endpoint: %q", a)
		}
	}
}

// A row's cache block reaches the adapter config: the ttl word as the wire
// spells it, and the two openai-wire opt-ins as flags.
func TestProviderRowCacheBlockResolves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "gateway",
		Properties: map[string]any{
			"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "k",
			"cache": map[string]any{"ttl": "onehour", "key": true, "breakpoints": true},
		},
	}); err != nil {
		t.Fatalf("put: %v", err)
	}
	pc, err := ds.resolveProvider(ctx, "gateway")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if pc.cacheTTL != "1h" || !pc.cfg.CacheKey || !pc.cfg.CacheBreakpoints {
		t.Fatalf("cache = ttl %q key %v breakpoints %v", pc.cacheTTL, pc.cfg.CacheKey, pc.cfg.CacheBreakpoints)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "gateway",
		Properties: map[string]any{"cache": map[string]any{"ttl": "1h"}},
	}); err == nil {
		t.Fatal("a ttl outside the declared words was admitted")
	}
}

func TestAgentChatRoundTrip(t *testing.T) {
	t.Parallel()
	// Chat is the same loop with a live client attached: the first message
	// opens a thread and streams deltas, the second CONTINUES it — the model
	// sees the prior turns, and the thread row keeps one running tally.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	fake.script("chat", fakeTurn{content: "hello there"})

	var events []substrate.AgentEvent
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Message: "hi"}, func(ev substrate.AgentEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if res.Reply != "hello there" || res.Thread == "" {
		t.Fatalf("result: %+v", res)
	}
	if len(events) < 3 || events[0].Kind != substrate.AgentEventThread || events[len(events)-1].Kind != substrate.AgentEventDone {
		t.Fatalf("events: %+v", events)
	}
	deltas := ""
	for _, ev := range events {
		if ev.Kind == substrate.AgentEventDelta {
			deltas += ev.Text
		}
	}
	if deltas != "hello there" {
		t.Fatalf("streamed deltas %q", deltas)
	}

	fake.script("chat", fakeTurn{content: "again"})
	res2, err := ds.ChatAgent(ctx, substrate.ActorPerson, crewPackage+"/chatter", substrate.ChatInput{Thread: res.Thread, Message: "more"}, func(substrate.AgentEvent) {})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	if res2.Thread != res.Thread || res2.Reply != "again" {
		t.Fatalf("continuation: %+v", res2)
	}
	// The second request replays the history: system + hi + hello there + more.
	reqs := fake.requestsOf("chat")
	if len(reqs) != 2 {
		t.Fatalf("model calls: %d", len(reqs))
	}
	msgs, _ := reqs[1]["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("continuation history: %d messages (%v)", len(msgs), msgs)
	}
	last, _ := msgs[3].(map[string]any)
	if last["role"] != "user" || msgText(last) != "more" {
		t.Fatalf("last history message: %v", last)
	}
	prior, _ := msgs[2].(map[string]any)
	if prior["role"] != "assistant" || prior["content"] != "hello there" {
		t.Fatalf("replayed assistant turn: %v", prior)
	}

	threads := agentThreadsOf(t, ds, "chatter")
	if len(threads) != 1 {
		t.Fatalf("threads: %d", len(threads))
	}
	th := threads[0]
	if th["mode"] != agentModeChat || th["status"] != threadOK {
		t.Fatalf("thread: %+v", th)
	}
	if intProp(th, "turns") != 2 || intProp(th, "promptTokens") != 20 {
		t.Fatalf("accumulated tally: turns %v promptTokens %v", th["turns"], th["promptTokens"])
	}
	msgsRows := threadMessages(t, ds, res.Thread)
	if len(msgsRows) != 4 {
		t.Fatalf("persisted messages: %d", len(msgsRows))
	}
}

// patchRequestCount counts live recordpatchrequests — the inbox size.
func patchRequestCount(t *testing.T, ds *dataset) int {
	t.Helper()
	var n int
	if err := ds.db.QueryRowContext(context.Background(), `
		SELECT count(*) FROM records WHERE kind = $1 AND deleted_at IS NULL`,
		vocabulary.KindRecordPatchRequest).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// toolResultsContain reports whether any tool-result message on the thread
// carries the substring — how the model saw a tool error.
func toolResultsContain(t *testing.T, ds *dataset, thread, want string) bool {
	t.Helper()
	for _, m := range threadMessages(t, ds, thread) {
		if m["role"] == "tool" && strings.Contains(fmt.Sprint(m["content"]), want) {
			return true
		}
	}
	return false
}

func TestProposeRejectsMalformedDiffAtProposeTime(t *testing.T) {
	t.Parallel()
	// Issue 004: the propose tool validates/normalises the diff at PROPOSE
	// time. A wrapper-less diff naming an immutable key (`type`) and an unknown
	// key is a tool error the model sees, and NO recordpatchrequest reaches the
	// inbox — a malformed proposal never becomes a silent no-op approval.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-mal"), Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}
	fake.script("root",
		fakeTurn{calls: []fakeCall{{"propose", `{"kind":"crew.test.dev/crew/widget","target":"` + fid("w-mal") + `","diff":{"type":"article","bogus":true}}`}}},
		fakeTurn{content: "understood, giving up"},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/classifier", "go")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if n := patchRequestCount(t, ds); n != 0 {
		t.Fatalf("a malformed proposal landed %d requests", n)
	}
	if !toolResultsContain(t, ds, res.Thread, "immutable") && !toolResultsContain(t, ds, res.Thread, "not a property") {
		t.Fatalf("no tool result names the shape refusal: %+v", threadMessages(t, ds, res.Thread))
	}
}

func TestProposeDeleteRefusesADiff(t *testing.T) {
	t.Parallel()
	// A delete proposes no VALUES. The tool used to drop a supplied diff
	// silently, leaving the model believing a change it wrote was under review;
	// now it says so, and nothing lands — the same rule the engine's admission
	// and the function SDK hold.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-doomed"), Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}
	fake.script("root",
		fakeTurn{calls: []fakeCall{{"propose", `{"op":"delete","kind":"crew.test.dev/crew/widget","target":"` + fid("w-doomed") + `","diff":{"name":"why"},"rationale":"tidy"}`}}},
		// An EMPTY diff is a claim about the proposal too: presence, not content.
		fakeTurn{calls: []fakeCall{{"propose", `{"op":"delete","kind":"crew.test.dev/crew/widget","target":"` + fid("w-doomed") + `","diff":{},"rationale":"tidy"}`}}},
		fakeTurn{calls: []fakeCall{{"propose", `{"op":"delete","kind":"crew.test.dev/crew/widget","target":"` + fid("w-doomed") + `","rationale":"tidy"}`}}},
		fakeTurn{content: "proposed the delete alone"},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/classifier", "go")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	var refusals, ok int
	for _, m := range threadMessages(t, ds, res.Thread) {
		if m["role"] != "tool" {
			continue
		}
		if m["ok"] == true {
			ok++
			continue
		}
		if !strings.Contains(fmt.Sprint(m["content"]), "proposes no values") {
			t.Fatalf("a propose failed for another reason: %v", m["content"])
		}
		refusals++
	}
	if refusals != 2 || ok != 1 {
		t.Fatalf("propose results: %d refused, %d ok — want 2 refused (a diff and an empty diff), 1 ok",
			refusals, ok)
	}
	// Only the diffless delete landed.
	if n := patchRequestCount(t, ds); n != 1 {
		t.Fatalf("landed %d requests, want 1 (the diffless delete)", n)
	}
}

func TestProposeCoercesBareDiffAndCreates(t *testing.T) {
	t.Parallel()
	// Issue 004 + 005: a BARE property map (a real model's shape) is coerced to
	// the wrapper and lands a patch request; a create proposal names type + id
	// and lands an op=create request with NO target edge (the record does not
	// exist yet); on accept it mints exactly once.
	ctx := context.Background()
	ds, fake := openAgentDataset(t)
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: crewPackage + "/widget", ID: fid("w-good"), Properties: map[string]any{"name": "raw"},
	}); err != nil {
		t.Fatalf("put widget: %v", err)
	}
	fake.script("root",
		// A bare diff (no `properties` wrapper) coerces and lands.
		fakeTurn{calls: []fakeCall{{"propose", `{"kind":"crew.test.dev/crew/widget","target":"` + fid("w-good") + `","diff":{"name":"tidier"},"rationale":"cleanup"}`}}},
		// A create proposal for a brand-new widget.
		fakeTurn{calls: []fakeCall{{"propose", `{"op":"create","kind":"crew.test.dev/crew/widget","id":"` + fid("w-minted") + `","diff":{"properties":{"name":"born"}},"rationale":"the note asks for it"}`}}},
		// A create proposal with a bad shape is refused at propose.
		fakeTurn{calls: []fakeCall{{"propose", `{"op":"create","kind":"crew.test.dev/crew/widget","id":"` + fid("w-bad") + `","diff":{"nope":1}}`}}},
		fakeTurn{content: "proposed."},
	)
	res, err := ds.CallAgent(ctx, crewPackage+"/classifier", "go")
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	// Two requests landed (the bare patch + the create); the bad-shape create did not.
	if n := patchRequestCount(t, ds); n != 2 {
		t.Fatalf("landed %d requests, want 2 (bare patch + create; bad create refused)", n)
	}
	if !toolResultsContain(t, ds, res.Thread, "not a property") {
		t.Fatalf("the bad-shape create was not refused at propose: %+v", threadMessages(t, ds, res.Thread))
	}
	// Find the create request and assert its shape: op=create, no target edge.
	var createID string
	if err := ds.db.QueryRowContext(ctx, `
		SELECT id FROM records WHERE kind = $1 AND deleted_at IS NULL
		  AND props->>'op' = 'create'`, vocabulary.KindRecordPatchRequest).Scan(&createID); err != nil {
		t.Fatalf("no op=create request landed: %v", err)
	}
	var targets int
	if err := ds.db.QueryRowContext(ctx, `
		SELECT count(*) FROM refs WHERE property = 'target' AND path = '' AND src = $1`, createID).Scan(&targets); err != nil {
		t.Fatal(err)
	}
	if targets != 0 {
		t.Fatalf("a create request names a target it does not have yet")
	}
	// Accept the create request: the widget is minted exactly once.
	createEnt, err := ds.Get(ctx, vocabulary.KindRecordPatchRequest, createID)
	if err != nil {
		t.Fatalf("read create request: %v", err)
	}
	if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindRecordPatchRequest, createID, substrate.PatchInput{
		Properties: map[string]any{"decision": "accepted"}, IfVersion: &createEnt.Version,
	}); err != nil {
		t.Fatalf("accept create: %v", err)
	}
	minted, err := ds.Get(ctx, crewPackage+"/widget", fid("w-minted"))
	if err != nil {
		t.Fatalf("minted widget: %v", err)
	}
	if minted.Properties["name"] != "born" {
		t.Fatalf("minted widget wrong: %+v", minted.Properties)
	}
}

// review-p0 #4 + #5: a proposed diff is fully validated at PROPOSE time — a
// secret property is refused (its raw value must never sit in the request's
// json diff), and value coercion, nested-field and edge declaration checks run
// in a non-writing pass so a malformed proposal never reaches the inbox.
func TestProposeDiffValidation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t)
	// A gauge kind carries what the checks need in one place: a secret, an
	// object property with declared fields, and no edges.
	const gaugePackage = "gauge.example.com/gauge"
	docs := []map[string]any{
		vocabulary.PackageManifest(gaugePackage, 0),
		vocabulary.KindManifest(gaugePackage, map[string]any{"singular": "gauge"},
			map[string]any{"properties": map[string]any{
				"model":  map[string]any{"type": "string"},
				"apiKey": map[string]any{"type": "secret"},
				"pricing": map[string]any{"type": "object", "fields": map[string]any{
					"inputPer1M": "float", "outputPer1M": "float",
				}},
			}}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("install gauge authority: %v", err)
	}
	gauge, err := ds.resolveType(gaugePackage + "/gauge")
	if err != nil {
		t.Fatalf("resolve gauge kind: %v", err)
	}
	refused := func(what string, diff map[string]any, op string) {
		t.Helper()
		_, err := normalizeDiff(coercer{}, gauge, diff, op)
		if err == nil {
			t.Fatalf("%s: not refused", what)
		}
		if !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("%s: want ErrValidation, got %v", what, err)
		}
	}

	// #4: a secret-typed property is refused — on both create and patch —
	// because the request diff is a non-secret json column.
	for _, op := range []string{opCreate, opPatch} {
		diff := map[string]any{"properties": map[string]any{"apiKey": "sk-super-secret"}}
		if _, err := normalizeDiff(coercer{}, gauge, diff, op); err == nil {
			t.Fatalf("op %s: proposing a secret apiKey was not refused", op)
		} else if !errors.Is(err, substrate.ErrValidation) || !strings.Contains(err.Error(), "sensitive") {
			t.Fatalf("op %s: secret refusal unclear: %v", op, err)
		}
	}

	// #5a: a wrong-typed value — a string where the schema declares an object —
	// is refused by ordinary coercion, not left for accept time.
	refused("wrong-typed value", map[string]any{"properties": map[string]any{"pricing": "cheap"}}, opPatch)

	// #5b: an undeclared nested field inside an object property is refused.
	refused("undeclared nested field", map[string]any{"properties": map[string]any{"pricing": map[string]any{"bogusField": 1}}}, opPatch)

	// #5c: a create diff carrying the retired `edges` key is refused. A link is
	// a property now, so the key names nothing the accept could apply.
	refused("retired edges key", map[string]any{
		"properties": map[string]any{"model": "gpt"},
		"edges":      []any{map[string]any{"rel": "bogus", "to": map[string]any{"id": "x"}}},
	}, opCreate)

	// #5d: an UNDECLARED property set to null slips no longer — declaration is
	// checked before the null-cleanup exception.
	refused("undeclared null property", map[string]any{"properties": map[string]any{"bogus": nil}}, opPatch)

	// A well-formed diff still normalises.
	if _, err := normalizeDiff(coercer{}, gauge, map[string]any{
		"properties": map[string]any{"model": "claude-opus-5"},
	}, opPatch); err != nil {
		t.Fatalf("a well-formed diff was refused: %v", err)
	}
}

// A new repository is seeded with three keyless llm/provider rows. Dispatch
// refuses until the owner writes apiKey; deleting a row is not undone on the
// next open.
func TestFreshRepositoryHoldsKeylessProviders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ds := openInternalDataset(t, WithLLMProviderSeed(true))

	page, err := ds.List(ctx, substrate.Query{
		Filter: substrate.Filter{Kinds: []string{typeProvider}},
	})
	if err != nil {
		t.Fatalf("list providers: %v", err)
	}
	got := map[string]bool{}
	for _, rec := range page.Records {
		got[rec.ID] = true
		if rec.Properties["apiKey"] != nil && rec.Properties["apiKey"] != "" {
			t.Errorf("seeded llm/provider %s carries an apiKey", rec.ID)
		}
		// The accepted reasoning set belongs to the MODEL, and one row serves
		// several: gpt-5 refuses the "none" the gpt-5.6 family needs. A row
		// that defaulted the knob would break one of them at dispatch.
		if defaults, ok := rec.Properties["defaults"].(map[string]any); ok {
			if _, set := defaults["reasoningEffort"]; set {
				t.Errorf("seeded llm/provider %s defaults reasoningEffort; the model's set is not the row's", rec.ID)
			}
		}
	}
	for _, id := range []string{"openai", "anthropic", "gemini"} {
		if !got[id] {
			t.Errorf("a fresh repository is missing llm/provider %s", id)
		}
	}
	if len(page.Records) != 3 {
		t.Errorf("a fresh repository holds %d llm/provider rows, want 3", len(page.Records))
	}

	_, err = ds.resolveProvider(ctx, "openai")
	if err == nil {
		t.Fatal("resolving a keyless provider must fail")
	}
	if !strings.Contains(err.Error(), "apiKey") {
		t.Fatalf("the refusal must name the missing key, got: %v", err)
	}

	_, err = ds.resolveProvider(ctx, "default")
	if err == nil {
		t.Fatal("resolving an absent provider must fail")
	}
	if !strings.Contains(err.Error(), "create it") {
		t.Fatalf("the refusal must say what to do, got: %v", err)
	}
}

// A message insert that fails once, in a run that is neither a chat turn nor
// detached, settles the thread `error` with the insert's failure as its
// reason: the root's tool row, and a sub-agent's reply, whose caller goes on.
func TestAFailedMessageInsertSettlesTheThreadError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("root", func(t *testing.T) {
		t.Parallel()
		ds, fake := openAgentDataset(t)
		var once sync.Once
		ds.agentRowWrite = func(_ context.Context, props map[string]any) error {
			var err error
			if props["role"] == "tool" {
				once.Do(func() { err = errors.New("the insert was refused") })
			}
			return err
		}
		fake.script("root", fakeTurn{calls: []fakeCall{{"scribe", `{"input":"summarize"}`}}})
		fake.script("sub", fakeTurn{content: "the summary"})
		if _, err := ds.CallAgent(ctx, crewPackage+"/classifier", "go"); err == nil {
			t.Fatal("a run whose tool row could not be written succeeded")
		}
		roots := agentThreadsOf(t, ds, "classifier")
		if len(roots) != 1 {
			t.Fatalf("classifier threads: %d", len(roots))
		}
		reason := fmt.Sprint(roots[0]["reason"])
		if roots[0]["status"] != threadError || !strings.Contains(reason, "message write failed: the insert was refused") {
			t.Fatalf("root thread = %v (%q), want error naming the insert", roots[0]["status"], reason)
		}
	})
	t.Run("subagent", func(t *testing.T) {
		t.Parallel()
		ds, fake := openAgentDataset(t)
		var once sync.Once
		ds.agentRowWrite = func(_ context.Context, props map[string]any) error {
			var err error
			if props["role"] == "assistant" && props["content"] == "the summary" {
				once.Do(func() { err = errors.New("the insert was refused") })
			}
			return err
		}
		fake.script("root",
			fakeTurn{calls: []fakeCall{{"scribe", `{"input":"summarize"}`}}},
			fakeTurn{content: "done"},
		)
		fake.script("sub", fakeTurn{content: "the summary"})
		res, err := ds.CallAgent(ctx, crewPackage+"/classifier", "go")
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		if res.Status != threadOK {
			t.Fatalf("root = %v (%v), want ok past its sub-agent's failure", res.Status, res.Reason)
		}
		children := agentThreadsOf(t, ds, "scribe")
		if len(children) != 1 {
			t.Fatalf("scribe threads: %d", len(children))
		}
		reason := fmt.Sprint(children[0]["reason"])
		if children[0]["status"] != threadError || !strings.Contains(reason, "message write failed: the insert was refused") {
			t.Fatalf("sub-agent thread = %v (%q), want error naming the insert", children[0]["status"], reason)
		}
	})
	// The parent's deadline ends while its sub-agent's reply is being
	// written: the child's settle must not run on the context that deadline
	// ended.
	t.Run("parent deadline", func(t *testing.T) {
		t.Parallel()
		ds, fake := openAgentDataset(t)
		installHurriedAgent(t, ds)
		var once sync.Once
		ds.agentRowWrite = func(ctx context.Context, props map[string]any) error {
			var err error
			if props["role"] == "assistant" && props["content"] == "the summary" {
				once.Do(func() {
					select {
					case <-ctx.Done():
					case <-time.After(1500 * time.Millisecond):
					}
					err = errors.New("the insert was refused")
				})
			}
			return err
		}
		fake.script("root", fakeTurn{calls: []fakeCall{{"errand", `{"input":"summarize"}`}}})
		fake.script("sub", fakeTurn{content: "the summary"})
		res, err := ds.CallAgent(ctx, hurryPackage+"/hurried", "go")
		if err != nil {
			t.Fatalf("call: %v", err)
		}
		if res.Status != threadOverBudget {
			t.Fatalf("root = %v (%v), want overbudget", res.Status, res.Reason)
		}
		rows, err := ds.db.QueryContext(ctx, `
			SELECT props->>'status', coalesce(props->>'reason', '') FROM records
			WHERE kind = $1 AND deleted_at IS NULL AND `+referencePathSQL("props", "agent")+` = $2`,
			typeThread, vocabulary.RecordPath(kindAgent, hurryPackage+"/errand"))
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var n int
		for rows.Next() {
			n++
			var status, reason string
			if err := rows.Scan(&status, &reason); err != nil {
				t.Fatal(err)
			}
			if status != threadError || !strings.Contains(reason, "message write failed: the insert was refused") {
				t.Fatalf("sub-agent thread = %v (%q), want error naming the insert", status, reason)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Fatalf("errand threads: %d", n)
		}
	})
	// The parent's deadline has ended, so its loop context's error is fixed;
	// the caller's cancellation after it must still reach the sub-agent's
	// write, or the root waits out a write nobody wants.
	t.Run("caller cancel after the parent deadline", func(t *testing.T) {
		t.Parallel()
		ds, fake := openAgentDataset(t)
		installHurriedAgent(t, ds)
		writing := make(chan struct{})
		ended := make(chan error, 1)
		ds.agentRowWrite = func(ctx context.Context, props map[string]any) error {
			if props["role"] != "assistant" || props["content"] != "the summary" {
				return nil
			}
			close(writing)
			select {
			case <-ctx.Done():
				ended <- ctx.Err()
				return ctx.Err()
			case <-time.After(30 * time.Second):
				ended <- nil
				return errors.New("the write was never canceled")
			}
		}
		fake.script("root", fakeTurn{calls: []fakeCall{{"errand", `{"input":"summarize"}`}}})
		fake.script("sub", fakeTurn{content: "the summary"})
		cctx, cancel := context.WithCancel(ctx)
		defer cancel()
		started := time.Now()
		returned := make(chan struct{})
		go func() {
			defer close(returned)
			_, _ = ds.CallAgent(cctx, hurryPackage+"/hurried", "go")
		}()
		waitArrived(t, writing, "the sub-agent's reply write")
		time.Sleep(time.Until(started.Add(1500 * time.Millisecond)))
		cancel()
		select {
		case err := <-ended:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("the sub-agent's write ended with %v, want canceled", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the caller's cancellation never reached the sub-agent's write")
		}
		select {
		case <-returned:
		case <-time.After(10 * time.Second):
			t.Fatal("the root never returned")
		}
	})
	// A shutdown after the parent's deadline, while a chat turn's sub-agent
	// writes its tool row: the child settles `stopped` by the shutdown, as it
	// does before the deadline, not `overbudget`.
	t.Run("shutdown after the parent deadline", func(t *testing.T) {
		t.Parallel()
		ds, fake := openAgentDataset(t)
		installHurriedAgent(t, ds)
		writing, release := make(chan struct{}), make(chan struct{})
		ds.agentRowWrite = func(_ context.Context, props map[string]any) error {
			if props["role"] == "tool" && props["name"] == "lookup" {
				close(writing)
				<-release
			}
			return nil
		}
		fake.script("root", fakeTurn{calls: []fakeCall{{"errand", `{"input":"summarize"}`}}})
		fake.script("sub", fakeTurn{calls: []fakeCall{{"lookup", `{}`}}})
		log := newEventLog()
		started := time.Now()
		go func() {
			_, _ = ds.ChatAgent(ctx, substrate.ActorPerson, hurryPackage+"/hurried", substrate.ChatInput{Message: "go"}, log.emit)
		}()
		waitArrived(t, writing, "the sub-agent's tool row write")
		time.Sleep(time.Until(started.Add(1500 * time.Millisecond)))
		thread := log.waitFor(t, substrate.AgentEventThread).Thread
		v, ok := ds.runningThreads.Load(thread)
		if !ok {
			close(release)
			t.Fatal("the chat turn is not running")
		}
		hub := v.(*agentLoop).in.stopHub
		drained := make(chan struct{})
		go func() {
			defer close(drained)
			ds.svc.stopBackground(backgroundDrainTimeout)
		}()
		waitUntil(t, "the shutdown to end the turn", hub.ended)
		close(release)
		<-drained
		children := agentThreadsIn(t, ds, hurryPackage, "errand")
		if len(children) != 1 {
			t.Fatalf("errand threads: %d", len(children))
		}
		if got := children[0]; got["status"] != threadStopped || got["reason"] != reasonShutdown {
			t.Fatalf("sub-agent thread = %v (%v), want stopped by the shutdown", got["status"], got["reason"])
		}
	})
}

const hurryPackage = "hurry.test.dev/hurry"

// installHurriedAgent installs hurryPackage: `hurried` (provider rootllm, a
// one-second deadline) and its sub-agent `errand` (provider subllm).
func installHurriedAgent(t *testing.T, ds *dataset) {
	t.Helper()
	agent := func(name string, data map[string]any) map[string]any {
		data["description"] = name + " under test"
		data["prompt"] = "You are " + name + "."
		return vocabulary.AgentManifest(hurryPackage, name, data)
	}
	if _, err := ds.ApplyVocabularyDocuments(context.Background(), substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(hurryPackage, 0),
		agent("hurried", map[string]any{
			"provider": "rootllm", "model": "root",
			"subagents": []any{hurryPackage + "/errand"},
			"budgets":   map[string]any{"deadlineSeconds": 1},
		}),
		agent("errand", map[string]any{"provider": "subllm", "model": "sub"}),
	}); err != nil {
		t.Fatalf("install %s: %v", hurryPackage, err)
	}
}
