package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/llm"
	"github.com/geoah/substrate/internal/operatordefaults"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestClaudePlanCreditsIsolationAndCeiling(t *testing.T) {
	var workCalls, apiCalls atomic.Int32
	personalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/models") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{{"id": "claude-sonnet-4", "display_name": "Claude Sonnet 4"}},
			})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fl, _ := w.(http.Flusher)
		send := func(ev, data string) {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, data)
			if fl != nil {
				fl.Flush()
			}
		}
		send("message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":10000,"output_tokens":0}}}`)
		send("content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
		send("content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Plan credit reply"}}`)
		send("content_block_stop", `{"type":"content_block_stop","index":0}`)
		send("message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":10000}}`)
		send("message_stop", `{"type":"message_stop"}`)
	}))
	t.Cleanup(personalSrv.Close)
	workSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		workCalls.Add(1)
		http.Error(w, "should not fall back to work org", http.StatusInternalServerError)
	}))
	t.Cleanup(workSrv.Close)
	paidSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiCalls.Add(1)
		http.Error(w, "should not fall back to paid key", http.StatusInternalServerError)
	}))
	t.Cleanup(paidSrv.Close)

	ds := openInternalDataset(t)
	ctx := context.Background()

	for name, props := range map[string]map[string]any{
		"neither a ceiling nor the accepted charge": {"wire": "anthropic", "billingMode": "plancredits"},
		"a wire nothing counts":                     {"wire": "openai", "baseURL": "https://api.example.com", "billingMode": "plancredits", "creditCeilingCents": 100},
		"live voice":                                {"wire": "anthropic", "billingMode": "plancredits", "creditCeilingCents": 100, "liveWire": "geminilive"},
		"a ceiling on an ordinary key":              {"wire": "anthropic", "apiKey": "sk", "creditCeilingCents": 100},
	} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeProvider, ID: "claude-bad", Properties: props}); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s: err = %v, want ErrValidation", name, err)
		}
	}

	// Create personal (1 cent ceiling) and work org rows + paid fallback row.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "claude-personal",
		Properties: map[string]any{
			"label": "Claude Personal", "wire": "anthropic", "billingMode": "plancredits",
			"organization": "Personal Org", "baseURL": personalSrv.URL, "apiKey": "sk-ant-personal",
			"creditCeilingCents": 1, "creditWindowDays": 30, "allowExtraUsage": false,
			"pricing": []any{map[string]any{"model": "claude-sonnet-4", "inputPer1M": "3", "outputPer1M": "15"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "claude-work",
		Properties: map[string]any{
			"label": "Claude Work", "wire": "anthropic", "billingMode": "plancredits",
			"organization": "Work Org", "baseURL": workSrv.URL, "apiKey": "sk-ant-work", "allowExtraUsage": true,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "anthropic",
		Properties: map[string]any{"wire": "anthropic", "baseURL": paidSrv.URL, "apiKey": "sk-ant-paid"},
	}); err != nil {
		t.Fatal(err)
	}

	// Preflight verification checks models and emits auto-reload warning.
	ver, err := ds.VerifyLLMProvider(ctx, substrate.ActorPerson, "claude-personal", substrate.LLMProviderVerifyInput{SyncModels: true})
	if err != nil || !ver.OK || len(ver.Warnings) == 0 || len(ver.Models) != 1 {
		t.Fatalf("VerifyLLMProvider = (%+v, %v)", ver, err)
	}

	// Repository API spend cap = 0 cents must NOT block plancredits row.
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID,
		Properties: map[string]any{"type": "int", propSettingValue: "0"},
	}); err != nil {
		t.Fatal(err)
	}

	const pkg = "test.substrate.reamde.dev/claudecredits"
	agentID := pkg + "/helper"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "helper", map[string]any{
			"description": "plancredits helper", "prompt": "Help.",
			"provider": "claude-personal", "model": "claude-sonnet-4",
		}),
	}); err != nil {
		t.Fatal(err)
	}

	// First turn succeeds (10k in * $3/1M + 10k out * $15/1M = $0.18 > $0.01 ceiling).
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agentID, substrate.ChatInput{Message: "first"}, nil)
	if err != nil {
		t.Fatalf("first plancredits turn: %v", err)
	}
	if res.BillingMode != billingModePlanCredits || res.PlanCreditCostUSD <= 0 || res.CostUSD != 0 {
		t.Fatalf("unexpected plancredits result: %+v", res)
	}

	// Second turn is refused at the credit ceiling with zero fallback.
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, agentID, substrate.ChatInput{Message: "second"}, nil)
	if err == nil || !errors.Is(err, substrate.ErrGuard) {
		t.Fatalf("second turn err = %v, want ErrGuard credit ceiling refusal", err)
	}
	if workCalls.Load() != 0 || apiCalls.Load() != 0 {
		t.Fatalf("fallback called: work=%d paid=%d", workCalls.Load(), apiCalls.Load())
	}
}

func TestAPlanCreditCeilingCountsEveryCall(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := context.Background()
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "credits",
		Properties: map[string]any{
			"wire": "anthropic", "billingMode": "plancredits", "apiKey": "sk-ant-credits", "creditCeilingCents": 100,
			"pricing": []any{map[string]any{"model": "priced", "inputPer1M": "1", "outputPer1M": "1"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	for id, extra := range map[string]map[string]any{
		"running":  {"status": "running"},
		"finished": {"status": "ok", "finishedAt": nowUTC().Format(time.RFC3339Nano)},
		"subagent": {"status": "ok", "agentDepth": 1},
		"another":  {"status": "ok", "provider": "anthropic"},
	} {
		props := map[string]any{
			"agent":       map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath("substrate.reamde.dev/core/agent", "test.substrate.reamde.dev/x/y")},
			"provider":    "credits",
			"model":       "priced",
			"mode":        "chat",
			"agentDepth":  0,
			"startedAt":   nowUTC().Format(time.RFC3339Nano),
			"billingMode": "plancredits", "planCreditCostUSD": 0.25,
		}
		maps.Copy(props, extra)
		if err := ds.inTx(ctx, substrate.ActorSystem, true, func(t *txn) error {
			_, err := t.put(substrate.PutInput{Kind: typeThread, ID: id, Properties: props})
			return err
		}); err != nil {
			t.Fatalf("thread %s: %v", id, err)
		}
	}
	if used, err := ds.providerCreditUsedUSD(ctx, "credits", 30); err != nil || used != 0.75 {
		t.Fatalf("used = %v, %v, want 0.75 of three threads", used, err)
	}
	provider, err := ds.resolveProvider(ctx, "credits")
	if err != nil {
		t.Fatal(err)
	}
	inner := &countingLLM{usage: &llm.Usage{PromptTokens: 250_000}}
	client := &creditCeilingClient{ds: ds, provider: provider, inner: inner}
	if _, err := client.Complete(ctx, llm.Request{Model: "unpriced"}, nil); err == nil || !strings.Contains(err.Error(), "no price") || inner.calls != 0 {
		t.Fatalf("an unpriced model under a ceiling: err = %v after %d calls", err, inner.calls)
	}
	if _, err := client.Complete(ctx, llm.Request{Model: "priced"}, nil); err != nil {
		t.Fatalf("a call below the ceiling: %v", err)
	}
	// No thread stores that call yet, and it reached the ceiling.
	_, err = client.Complete(ctx, llm.Request{Model: "priced"}, nil)
	if fail, _, ok := planFailure(err); !ok || fail.cause != substrate.CauseProviderBilling || inner.calls != 1 {
		t.Fatalf("a call at the ceiling: err = %v after %d calls", err, inner.calls)
	}
	ds.creditSpend.settle("credits", 0.25)
	if got := ds.creditSpend.get("credits"); got != 0 {
		t.Fatalf("%v still pending once a thread stored it", got)
	}
}

type countingLLM struct {
	usage *llm.Usage
	calls int
}

func (c *countingLLM) Complete(context.Context, llm.Request, func(llm.Delta)) (*llm.Result, error) {
	c.calls++
	return &llm.Result{Content: "ok", Usage: c.usage}, nil
}

// A repository that connected nothing: its rows, its threads and its results
// say what they said before any of this, and its caps hold.
func TestNoPlanLeavesAKeyRunAsItWas(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, `data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"hi"},"finish_reason":"stop"}]}`+"\n\n"+
			`data: {"choices":[],"usage":{"prompt_tokens":100000,"completion_tokens":0,"total_tokens":100000}}`+"\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	t.Setenv("SUBSTRATE_EGRESS_ALLOW", "127.0.0.0/8,::1/128")
	ds := openModelsDataset(t)
	ctx := context.Background()
	added := []string{"authType", "billingMode", "creditCeilingCents", "creditWindowDays", "allowExtraUsage", "verifiedAt", "planCreditCostUSD"}
	absent := func(kind, id string) {
		t.Helper()
		rec, err := ds.Get(ctx, kind, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range added {
			if v, ok := rec.Properties[name]; ok {
				t.Errorf("%s/%s carries %s = %v", kind, id, name, v)
			}
		}
	}
	for _, id := range []string{"openai", "anthropic", "gemini"} {
		absent(typeProvider, id)
	}

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider, ID: "openai",
		Properties: map[string]any{
			"wire": "openai", "baseURL": srv.URL, "apiKey": "sk-own",
			"pricing": []any{map[string]any{"model": "m", "inputPer1M": "1", "outputPer1M": "1"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	const pkg = "test.substrate.reamde.dev/keyrun"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "helper", map[string]any{"description": "on a key", "prompt": "Help.", "provider": "openai", "model": "m"}),
	}); err != nil {
		t.Fatal(err)
	}
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/helper", substrate.ChatInput{Message: "hi"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.CostUSD != 0.1 || res.BillingMode != "" || res.PlanCreditCostUSD != 0 {
		t.Fatalf("result = %+v, want $0.10 and no plan", res)
	}
	absent(typeProvider, "openai")
	absent(typeThread, res.Thread)
	if used, err := ds.providerCreditUsedUSD(ctx, "openai", 30); err != nil || used != 0 || len(ds.creditSpend.pending) != 0 {
		t.Fatalf("a key's run was counted as credit: %v, %v", used, err)
	}
	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: kindSetting, ID: spendSettingID, Properties: map[string]any{"type": "int", propSettingValue: "5"},
	}); err != nil {
		t.Fatal(err)
	}
	before := calls.Load()
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/helper", substrate.ChatInput{Message: "more"}, nil)
	var refusal *planRefusal
	if !errors.Is(err, substrate.ErrGuard) || errors.As(err, &refusal) || calls.Load() != before {
		t.Fatalf("a run past the repository's cap: err = %v after %d calls", err, calls.Load()-before)
	}
}

// Work on a plan's credits stays there: not a sub-agent's, a continued
// chat's or a title's calls, and not a run the plan cannot take, go to a key,
// the owner's or the operator's.
func TestPlanCreditsNeverMoveToAKey(t *testing.T) {
	const model = "claude-sonnet-4"
	var planCalls, paidCalls atomic.Int32
	var refuse atomic.Bool
	plan := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		planCalls.Add(1)
		var req struct {
			Stream bool `json:"stream"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if refuse.Load() {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API."}}`)
			return
		}
		if !req.Stream {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"Reply"}],"stop_reason":"end_turn","usage":{"input_tokens":1000,"output_tokens":1000}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, ev := range [][2]string{
			{"message_start", `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"usage":{"input_tokens":1000,"output_tokens":0}}}`},
			{"content_block_start", `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`},
			{"content_block_delta", `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Reply"}}`},
			{"content_block_stop", `{"type":"content_block_stop","index":0}`},
			{"message_delta", `{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1000}}`},
			{"message_stop", `{"type":"message_stop"}`},
		} {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev[0], ev[1])
		}
	}))
	t.Cleanup(plan.Close)
	paid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		paidCalls.Add(1)
		http.Error(w, "a key was charged", http.StatusInternalServerError)
	}))
	t.Cleanup(paid.Close)

	t.Setenv("SUBSTRATE_EGRESS_ALLOW", "127.0.0.0/8,::1/128")
	operator := &operatordefaults.Config{LLM: map[string]*operatordefaults.LLM{
		"credits": {
			ID: "credits", Wire: "anthropic", BaseURL: paid.URL, APIKey: operatordefaults.NewSecret("op-key"),
			Models: []operatordefaults.Model{{Model: model, InputPer1M: "3", OutputPer1M: "15"}},
		},
	}}
	ds := openModelsDataset(t, WithOperatorDefaults(operator, "TestHost"))
	ctx := context.Background()
	put := func(kind, id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: props}); err != nil {
			t.Fatalf("%s/%s: %v", kind, id, err)
		}
	}
	ref := func(kind, id string) map[string]any {
		return map[string]any{vocabulary.ReferenceValueKey: vocabulary.RecordPath(kind, id)}
	}
	put(typeProvider, "credits", map[string]any{
		"wire": "anthropic", "billingMode": billingModePlanCredits, "baseURL": plan.URL, "apiKey": "sk-ant-plan", "creditCeilingCents": 10_000,
	})
	put(typeProvider, "paid", map[string]any{"wire": "anthropic", "baseURL": paid.URL, "apiKey": "sk-ant-paid"})
	for _, row := range []string{"credits", "paid"} {
		put(typeModel, row+":m", map[string]any{
			"provider": ref(typeProvider, row), "model": model, "pricing": map[string]any{"inputPer1M": "3", "outputPer1M": "15"},
		})
	}
	const pkg = "test.substrate.reamde.dev/plancredits"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "planned", map[string]any{"description": "the plan first, then a key", "prompt": "Help.", "runsOn": []any{"credits:m", "paid:m"}}),
		vocabulary.AgentManifest(pkg, "keyed", map[string]any{"description": "on a key", "prompt": "Help.", "runsOn": []any{"paid:m"}}),
	}); err != nil {
		t.Fatal(err)
	}

	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/planned", substrate.ChatInput{Message: "hello"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.BillingMode != billingModePlanCredits || res.CostUSD != 0 || res.PlanCreditCostUSD <= 0 {
		t.Fatalf("result = %+v", res)
	}
	// The title's call is counted beside the turn's, and costs no key.
	titled := waitThread(t, ds, res.Thread, func(rec *substrate.Record) bool {
		return anyFloat2(rec.Properties["planCreditCostUSD"]) > 1.5*res.PlanCreditCostUSD
	})
	if anyFloat2(titled.Properties["costUSD"]) != 0 {
		t.Fatalf("a thread on the plan cost a key $%v", titled.Properties["costUSD"])
	}
	thread, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: res.Thread})
	if err != nil {
		t.Fatal(err)
	}
	pin := threadBillingPin(thread)
	if pin != (billingPin{provider: "credits", model: model, mode: billingModePlanCredits}) {
		t.Fatalf("the thread's pin = %+v", pin)
	}
	keyed, err := ds.registry().ResolveAgent(pkg + "/keyed")
	if err != nil {
		t.Fatal(err)
	}
	// An agent on a key, called from work on the plan.
	child, err := ds.runAgent(withBillingPin(ctx, pin), keyed, agentInvocation{mode: agentModeSubagent, user: "hello"})
	if err != nil {
		t.Fatalf("a sub-agent on the plan: %v", err)
	}
	if child.BillingMode != billingModePlanCredits || child.CostUSD != 0 {
		t.Fatalf("a sub-agent's result = %+v", child)
	}
	// A thread on the plan whose agent the owner has since put on a key.
	if on, _, err := ds.resolveAgentProvider(withBillingPin(ctx, pin), keyed, res.Thread); err != nil || on.id != "credits" {
		t.Fatalf("a plan's thread under an agent on a key runs on %+v, %v", on, err)
	}

	// The vendor says the credits are spent.
	refuse.Store(true)
	_, err = ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/planned", substrate.ChatInput{Thread: res.Thread, Message: "more"}, nil)
	var failure *substrate.AgentFailure
	if !errors.As(err, &failure) || failure.Cause != substrate.CauseProviderBilling {
		t.Fatalf("spent credits: err = %v, want %s", err, substrate.CauseProviderBilling)
	}

	// The row loses its key. The operator lists its id, the agent lists a key
	// after it, and the owner chose it for the agent on a key.
	before := planCalls.Load()
	put(typeProvider, "credits", map[string]any{"apiKey": ""})
	put(vocabulary.KindLLMAgentOverride, "keyed", map[string]any{
		"agent": ref("substrate.reamde.dev/core/agent", pkg+"/keyed"), "model": ref(typeModel, "credits:m"),
	})
	for _, in := range []struct{ agent, thread string }{{"planned", ""}, {"planned", res.Thread}, {"keyed", ""}} {
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, pkg+"/"+in.agent, substrate.ChatInput{Thread: in.thread, Message: "again"}, nil); !errors.Is(err, substrate.ErrValidation) {
			t.Errorf("%s on thread %q with no key: err = %v, want a refusal", in.agent, in.thread, err)
		}
	}
	if paidCalls.Load() != 0 || planCalls.Load() != before {
		t.Fatalf("a key was called %d times, and the keyless row %d", paidCalls.Load(), planCalls.Load()-before)
	}
}

func TestVerifyChecksOnlyPlanCreditRows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("X-Api-Key") != "sk-ant-plan" {
			http.Error(w, "refused", http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"claude-new","display_name":"Claude New"}]}`)
	}))
	t.Cleanup(srv.Close)
	ds := openInternalDataset(t)
	ctx := context.Background()
	put := func(id string, props map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: typeProvider, ID: id, Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	put("credits", map[string]any{"wire": "anthropic", "billingMode": "plancredits", "baseURL": srv.URL, "apiKey": "sk-ant-plan", "creditCeilingCents": 100})
	put("key", map[string]any{"wire": "anthropic", "baseURL": srv.URL, "apiKey": "sk-ant-plan"})

	if _, err := ds.VerifyLLMProvider(ctx, substrate.ActorPerson, "key", substrate.LLMProviderVerifyInput{}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("a key's row: err = %v, want ErrValidation", err)
	}
	for _, sync := range []bool{false, true} {
		out, err := ds.VerifyLLMProvider(ctx, substrate.ActorPerson, "credits", substrate.LLMProviderVerifyInput{SyncModels: sync})
		if err != nil || !out.OK || len(out.Models) != 1 || (out.Models[0].RecordID != "") != sync {
			t.Fatalf("sync %v: %+v, %v", sync, out, err)
		}
	}
	put("credits", map[string]any{"apiKey": "sk-ant-wrong"})
	out, err := ds.VerifyLLMProvider(ctx, substrate.ActorPerson, "credits", substrate.LLMProviderVerifyInput{})
	if err != nil || out.OK || out.Error != "Anthropic refused the key (401)" {
		t.Fatalf("a refused key: %+v, %v", out, err)
	}
	// The refusal stands as a call's would, until the key is another one.
	keyStatus := func() int {
		t.Helper()
		provider, err := ds.resolveProvider(ctx, "credits")
		if err != nil {
			t.Fatal(err)
		}
		return ds.keyStatus(provider.key)
	}
	if got := keyStatus(); got != http.StatusUnauthorized {
		t.Fatalf("the refused key's status = %d, want 401", got)
	}
	rec, err := ds.Get(ctx, typeProvider, "credits")
	if err != nil {
		t.Fatal(err)
	}
	if note, _ := rec.Properties["verificationNote"].(string); !strings.HasPrefix(note, "Verification failed") || rec.Properties["verifiedAt"] == nil {
		t.Fatalf("the row says %q at %v", note, rec.Properties["verifiedAt"])
	}
	put("credits", map[string]any{"apiKey": "sk-ant-plan"})
	if got := keyStatus(); got != 0 {
		t.Fatalf("a new key's status = %d, want none", got)
	}
	// The check says when the row has stopped for its ceiling.
	put("credits", map[string]any{"creditCeilingCents": 0})
	out, err = ds.VerifyLLMProvider(ctx, substrate.ActorPerson, "credits", substrate.LLMProviderVerifyInput{})
	if err != nil || !out.OK || !strings.Contains(strings.Join(out.Warnings, "\n"), "The ceiling is reached") {
		t.Fatalf("a row at its ceiling: %+v, %v", out, err)
	}
}
