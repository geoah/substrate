package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func unescapedJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return b.String()
}

func setupSessionBase(t *testing.T, fake *fakeLLM) *dataset {
	t.Helper()
	ds := openInternalDataset(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	for _, p := range []struct {
		id, key string
	}{
		{"alpha", "key-alpha"},
		{"beta", "key-beta"},
	} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind:       typeProvider,
			ID:         p.id,
			Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": p.key},
		}); err != nil {
			t.Fatalf("put provider %s: %v", p.id, err)
		}
	}
	for _, m := range []struct {
		id, provider, model string
		live                bool
	}{
		{"m-alpha", "alpha", "model-a", false},
		{"m-beta", "beta", "model-b", false},
		{"m-live", "alpha", "model-live", true},
	} {
		props := map[string]any{"provider": m.provider, "model": m.model}
		if m.live {
			props["live"] = true
		}
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind:       typeModel,
			ID:         m.id,
			Properties: props,
		}); err != nil {
			t.Fatalf("put model %s: %v", m.id, err)
		}
	}
	return ds
}

func TestMossChatLeavesTheOutputLimitToTheModel(t *testing.T) {
	t.Parallel()
	ds, fake, _ := openMossDataset(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	mustPutInternal(t, ds, substrate.PutInput{
		Kind: typeProvider, ID: "reflection",
		Properties: map[string]any{
			"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-reflection",
			"defaults": map[string]any{"maxTokens": 16000, "temperature": 0.25},
		},
	})
	const beam = "Beam-1.0-501B-A23B"
	putModelRecord(t, ds, "reflection:beam-1-0-501b-a23b", map[string]any{"provider": "reflection", "model": beam})
	putModelRecord(t, ds, "reflection:deepseek", map[string]any{"provider": "reflection", "model": "DeepSeek"})

	// Beam is first on Moss's runsOn. DeepSeek is a session pin outside it.
	for _, tc := range []struct{ model, pin string }{{beam, ""}, {"DeepSeek", "reflection:deepseek"}} {
		fake.script(tc.model, fakeTurn{content: "part", finish: "length"}, fakeTurn{content: "rest"}, fakeTurn{content: "done"})
		res, err := ds.ChatAgent(ctx, substrate.ActorPerson, mossID, substrate.ChatInput{Message: "start", Model: tc.pin}, nil)
		if err != nil || res.Status != threadOK {
			t.Fatalf("%s open: %+v, %v", tc.model, res, err)
		}
		if cont, err := ds.ContinueAgentTurn(ctx, substrate.ActorPerson, res.Thread, nil); err != nil || cont.Reply != "rest" {
			t.Fatalf("%s continue: %+v, %v", tc.model, cont, err)
		}
		if next, err := ds.ChatAgent(ctx, substrate.ActorPerson, mossID, substrate.ChatInput{Thread: res.Thread, Message: "again"}, nil); err != nil || next.Reply != "done" {
			t.Fatalf("%s follow-up: %+v, %v", tc.model, next, err)
		}
		reqs := fake.requestsOf(tc.model)
		if len(reqs) != 3 {
			t.Fatalf("%s got %d requests, want 3", tc.model, len(reqs))
		}
		for i, req := range reqs {
			for _, key := range []string{"max_completion_tokens", "max_tokens"} {
				if v, set := req[key]; set {
					t.Errorf("%s request %d sent %s = %v", tc.model, i, key, v)
				}
			}
			if req["temperature"] != 0.25 || req["reasoning_effort"] != "low" {
				t.Errorf("%s request %d: temperature %v, effort %v", tc.model, i, req["temperature"], req["reasoning_effort"])
			}
		}
	}
}

func TestSessionModelAndReasoningEffortOverride(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionBase(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	const sessPkg = "sesstest.example.dev/model"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(sessPkg, 0),
		vocabulary.AgentManifest(sessPkg, "worker", map[string]any{
			"description": "Session model test agent",
			"prompt":      "Be concise.",
			"runsOn":      []any{"m-alpha"},
			"params":      map[string]any{"reasoningEffort": "low"},
		}),
	}); err != nil {
		t.Fatal(err)
	}

	// Non-person actors and live audio models are refused.
	if _, err := ds.ChatAgent(context.Background(), substrate.Actor("machine:cron"), sessPkg+"/worker", substrate.ChatInput{
		Message: "hi", Model: "m-beta",
	}, nil); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-person Model override, got %v", err)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Message: "hi", Model: "m-live",
	}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("expected ErrValidation for live model, got %v", err)
	}

	// New thread overriding Model to m-beta (outside ag.RunsOn) and ReasoningEffort to high.
	fake.script("model-b", fakeTurn{content: "turn1"})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Message:         "first",
		MessageID:       "msg-open-1",
		Model:           "m-beta",
		ReasoningEffort: "high",
	}, nil)
	if err != nil {
		t.Fatalf("open chat with Model override: %v", err)
	}
	if reqs := fake.requestsOf("model-b"); len(reqs) != 1 || reqs[0]["reasoning_effort"] != "high" {
		t.Fatalf("expected model-b request with reasoning_effort=high, got %+v", reqs)
	}
	trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: res.Thread})
	if err != nil {
		t.Fatal(err)
	}
	if propString(trow, "modelRecord") != "m-beta" || propString(trow, "reasoningEffort") != "high" {
		t.Fatalf("thread not stamped with modelRecord/reasoningEffort: %+v", trow.Props)
	}

	// Idempotent retry of the opening message succeeds with identical fields.
	var retryOpenThread string
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Message:         "first",
		MessageID:       "msg-open-1",
		Model:           "m-beta",
		ReasoningEffort: "high",
	}, func(ev substrate.AgentEvent) {
		if ev.Thread != "" {
			retryOpenThread = ev.Thread
		}
	}); err != nil || retryOpenThread != res.Thread {
		t.Fatalf("idempotent opening retry failed: thread=%q err=%v", retryOpenThread, err)
	}

	// Changing Model on continuation between idle turns works and sticks;
	// so does changing ReasoningEffort.
	fake.script("model-a", fakeTurn{content: "turn-alpha"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Thread:  res.Thread,
		Message: "switch model",
		Model:   "m-alpha",
	}, nil); err != nil {
		t.Fatalf("switching Model on existing thread: %v", err)
	}
	if len(fake.requestsOf("model-a")) != 1 {
		t.Fatalf("expected the switched turn on model-a, got %d requests", len(fake.requestsOf("model-a")))
	}
	if trow, err = ds.loadRowDB(ctx, eref{Kind: typeThread, ID: res.Thread}); err != nil || propString(trow, "modelRecord") != "m-alpha" {
		t.Fatalf("thread not moved to m-alpha: %v %+v", err, trow)
	}

	fake.script("model-b", fakeTurn{content: "turn-beta"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Thread:  res.Thread,
		Message: "switch back",
		Model:   "m-beta",
	}, nil); err != nil {
		t.Fatalf("switching Model back: %v", err)
	}

	fake.script("model-b", fakeTurn{content: "turn2"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Thread:          res.Thread,
		Message:         "second",
		MessageID:       "msg-cont-1",
		ReasoningEffort: "minimal",
	}, nil); err != nil {
		t.Fatalf("continue thread updating reasoningEffort: %v", err)
	}
	if reqs := fake.requestsOf("model-b"); len(reqs) != 3 || reqs[2]["reasoning_effort"] != "minimal" {
		t.Fatalf("expected second request with reasoning_effort=minimal, got %+v", reqs)
	}
	// Idempotent retry on continued thread omitting optional fields succeeds.
	var retryContThread string
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
		Thread:    res.Thread,
		Message:   "second",
		MessageID: "msg-cont-1",
	}, func(ev substrate.AgentEvent) {
		if ev.Thread != "" {
			retryContThread = ev.Thread
		}
	}); err != nil || retryContThread != res.Thread {
		t.Fatalf("idempotent continued retry without optional fields failed: thread=%q err=%v", retryContThread, err)
	}

	// A change of the reasoning effort or the tool review while a turn runs is
	// a conflict.
	arrived := make(chan struct{})
	release := make(chan struct{})
	fake.script("model-b", fakeTurn{content: "turn3", arrived: arrived, release: release})
	doneCh := make(chan error, 1)
	go func() {
		_, err := ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", substrate.ChatInput{
			Thread:  res.Thread,
			Message: "hold",
		}, nil)
		doneCh <- err
	}()
	<-arrived
	busy := map[string]error{}
	for name, in := range map[string]substrate.ChatInput{"reasoning effort": {ReasoningEffort: "max"}, "tool review": {Autonomy: "auto"}} {
		in.Thread, in.Message, in.MessageID = res.Thread, "steer", "msg-steer-bad"
		_, busy[name] = ds.ChatAgent(ctx, substrate.ActorPerson, sessPkg+"/worker", in, nil)
	}
	close(release)
	if err := <-doneCh; err != nil {
		t.Fatal(err)
	}
	for name, err := range busy {
		if !errors.Is(err, substrate.ErrThreadBusy) || !errors.Is(err, substrate.ErrConflict) {
			t.Fatalf("another %s in a running turn = %v, want a conflict with ErrThreadBusy", name, err)
		}
	}
}

const envPkg = "sesstest.example.dev/env"

// setupSessionSandboxes registers four sandboxes and an agent with a helper:
// both agents hold a grant on env-a and env-b, nobody holds one on
// env-ungranted, and env-paused is switched off. env-a has a scoped skill.
func setupSessionSandboxes(t *testing.T, fake *fakeLLM) *dataset {
	t.Helper()
	ds := setupSessionBase(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	workerTool := func(tag string) mcp.Tool {
		return mcp.Tool{
			Name:  "workspace_status",
			Hints: mcp.Hints{ReadOnly: true},
			Input: map[string]any{"type": "object"},
			Run: func(context.Context, mcp.API, json.RawMessage) (any, error) {
				return map[string]any{"env": tag}, nil
			},
		}
	}
	srvA := mcp.NewToolServer("env-a", "1", []mcp.Tool{workerTool("A")})
	srvB := mcp.NewToolServer("env-b", "1", []mcp.Tool{workerTool("B")})
	ds.svc.mcpHTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			raw, _ := io.ReadAll(r.Body)
			var status int
			var body []byte
			if strings.Contains(r.URL.Host, "env-a") {
				status, body = srvA.Handle(r.Context(), nil, raw, "")
			} else {
				status, body = srvB.Handle(r.Context(), nil, raw, "")
			}
			hdr := http.Header{"Content-Type": {"application/json"}, "MCP-Session-Id": {"s1"}}
			return &http.Response{StatusCode: status, Header: hdr, Body: io.NopCloser(bytes.NewReader(body)), Request: r}, nil
		}),
	}

	for _, id := range []string{"env-a", "env-b", "env-ungranted", "env-paused"} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindLLMMCPServer,
			ID:   id,
			Properties: map[string]any{
				"label":      id,
				"preset":     "sandbox",
				"enabled":    true,
				"transport":  "streamablehttp",
				"url":        "https://" + id + ".example.test/mcp",
				"toolPrefix": strings.ReplaceAll(id, "-", "_"),
				"auth":       map[string]any{"type": "none"},
				"policy":     map[string]any{"mode": "readwrite", "trustReadOnlyHint": true},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, id); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(envPkg, 0),
		vocabulary.AgentManifest(envPkg, "child", map[string]any{
			"description": "Child helper",
			"prompt":      "Check sandbox.",
			"provider":    "beta",
			"model":       "model-b",
			"toolsFrom":   []any{map[string]any{"mcp": "*"}},
		}),
		vocabulary.AgentManifest(envPkg, "lead", map[string]any{
			"description": "Lead coder",
			"prompt":      "Inspect environment and ask child.",
			"provider":    "alpha",
			"model":       "model-a",
			"subagents":   []any{envPkg + "/child"},
			"toolsFrom":   []any{map[string]any{"mcp": "*"}},
		}),
	}); err != nil {
		t.Fatal(err)
	}

	for _, spec := range []struct {
		id, repo, base, dir, rt string
		enabled, grantBoth      bool
	}{
		{"env-a", "team/repo-a", "main", "svc", "agentsubstrate", true, true},
		{"env-b", "team/repo-b", "dev", ".", "docker", true, true},
		{"env-ungranted", "team/repo-c", "main", ".", "docker", true, false},
		{"env-paused", "team/repo-d", "main", ".", "docker", false, false},
	} {
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
			Kind: vocabulary.KindLLMEnvironment,
			ID:   spec.id,
			Properties: map[string]any{
				"label": spec.id, "provider": spec.id, "lifecycle": "ondemand", "enabled": spec.enabled,
				"repository": spec.repo, "base": spec.base, "directory": spec.dir, "runtime": spec.rt,
			},
		}); err != nil {
			t.Fatal(err)
		}
		srv, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: spec.id})
		if err != nil {
			t.Fatal(err)
		}
		binding := propString(srv, "grantBinding")
		if spec.grantBoth {
			for _, agName := range []string{"lead", "child"} {
				if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
					Kind: vocabulary.KindLLMGrant,
					ID:   spec.id + "-" + agName,
					Properties: map[string]any{
						"binding": binding, "provider": spec.id, "agent": envPkg + "/" + agName,
						"tools": []any{"workspace_status"},
					},
				}); err != nil {
					t.Fatal(err)
				}
			}
		}
	}

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: vocabulary.KindLLMInstruction, ID: fid("scoped-skill"), Properties: map[string]any{
		"agent": vocabulary.RecordPath(kindAgent, envPkg+"/lead"), "environment": "env-a", "skill": "Review team A", "text": "Inspect their checklist.",
	}}); err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestSessionEnvironmentScoping(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionSandboxes(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	// Disabled and ungranted environments are refused.
	for _, badEnv := range []string{"env-ungranted", "env-paused"} {
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{
			Message: "hi", Environment: badEnv,
		}, nil); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("expected ErrValidation for environment %s, got %v", badEnv, err)
		}
	}

	fake.script("model-a",
		fakeTurn{calls: []fakeCall{{name: "child", args: `{"input":"check"}`}}},
		fakeTurn{content: "Done."})
	fake.script("model-b", fakeTurn{content: "Child checked."})

	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{
		Message:     "Work in env-a",
		Environment: "env-a",
	}, nil)
	if err != nil {
		t.Fatalf("ChatAgent with Environment: %v", err)
	}

	leadReqs := fake.requestsOf("model-a")
	leadTools := toolNamesSent(t, leadReqs[0])
	if !slices.Contains(leadTools, "mcp_env_a_workspace_status") || slices.Contains(leadTools, "mcp_env_b_workspace_status") {
		t.Fatalf("lead tools not scoped to env-a: %v", leadTools)
	}
	if !strings.Contains(unescapedJSON(leadReqs[0]), `<session_environment`) || !strings.Contains(unescapedJSON(leadReqs[0]), `team/repo-a`) {
		t.Fatalf("missing <session_environment> block in lead turn context: %s", unescapedJSON(leadReqs[0]))
	}

	childReqs := fake.requestsOf("model-b")
	childTools := toolNamesSent(t, childReqs[0])
	if !slices.Contains(childTools, "mcp_env_a_workspace_status") || slices.Contains(childTools, "mcp_env_b_workspace_status") {
		t.Fatalf("child subagent tools not scoped to env-a: %v", childTools)
	}

	leadAg, _ := ds.registry().ResolveAgent(envPkg + "/lead")
	scopedLoop := agentLoop{ds: ds, ag: leadAg, in: agentInvocation{environment: "env-a"}}
	for _, scope := range []string{"env-a", "env-b", "", noSandbox} {
		index, e := ds.takeInstructions(ctx, leadAg, scope)
		if e != nil || strings.Contains(index, "Review team A") != (scope == "env-a") || strings.Contains(index, "Inspect their checklist") {
			t.Fatalf("wrong skill index for %q: %s %v", scope, index, e)
		}
		loop := agentLoop{ds: ds, ag: leadAg, in: agentInvocation{environment: scope}}
		result, ok := loop.readSkill(ctx, fid("scoped-skill"))
		if ok != (scope == "env-a") || strings.Contains(result, "Inspect their checklist") != ok {
			t.Fatalf("wrong skill access for %q: %s", scope, result)
		}
	}
	if _, _, err := scopedLoop.liveMCPTool(ctx, "env-b", "workspace_status"); err == nil {
		t.Fatal("liveMCPTool allowed env-b outside session environment")
	}
	if _, _, err := scopedLoop.liveMCPTool(ctx, "env-a", "workspace_status"); err != nil {
		t.Fatalf("liveMCPTool refused selected env-a: %v", err)
	}

	// No sandbox is a restriction, not an empty selection. It must survive
	// delegation, resumption, and live revalidation of a previously seen tool.
	fake.script("model-a", fakeTurn{calls: []fakeCall{{name: "child", args: `{"input":"check"}`}}}, fakeTurn{content: "done"}, fakeTurn{content: "again"})
	fake.script("model-b", fakeTurn{content: "done"})
	restricted, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{Message: "No workspace", Environment: noSandbox}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{Thread: restricted.Thread, Message: "again"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"model-a", "model-b"} {
		reqs := fake.requestsOf(key)
		if key == "model-a" {
			reqs = reqs[len(leadReqs):]
		} else {
			reqs = reqs[len(childReqs):]
		}
		if len(reqs) == 0 {
			t.Fatalf("missing %s requests", key)
		}
		for _, req := range reqs {
			for _, tool := range toolNamesSent(t, req) {
				if strings.HasPrefix(tool, "mcp_env_") {
					t.Fatalf("sandbox tool %s offered in no-sandbox chat", tool)
				}
			}
		}
	}
	scopedLoop.in.environment = noSandbox
	if _, _, err := scopedLoop.liveMCPTool(ctx, "env-a", "workspace_status"); err == nil {
		t.Fatal("no-sandbox chat could execute env-a")
	}
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{Thread: restricted.Thread, Message: "switch", Environment: "env-a"}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("changed disabled sandbox: %v", err)
	}

	// Continuation locks environment.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{
		Thread: res.Thread, Message: "switch", Environment: "env-b",
	}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("expected ErrValidation switching environment on continuation, got %v", err)
	}
	// Changing the destination under a stored ID must fail before the
	// previous transcript or any new message reaches a provider.
	before := len(fake.requestsOf("model-a"))
	patchEnv := func(props map[string]any) {
		t.Helper()
		if _, err := ds.Patch(ctx, substrate.ActorPerson, vocabulary.KindLLMEnvironment, "env-a", substrate.PatchInput{Properties: props}); err != nil {
			t.Fatal(err)
		}
	}
	patchEnv(map[string]any{"repository": "team/changed"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{Thread: res.Thread, Message: "private"}, nil); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("retargeted continuation: %v", err)
	}
	patchEnv(map[string]any{"repository": "team/repo-a", "allowedModels": []any{"beta:model-b"}})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{Environment: "env-a", Message: "private"}, nil); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("wrong model: %v", err)
	}
	if len(fake.requestsOf("model-a")) != before {
		t.Fatal("content reached unauthorized provider")
	}
	scopedLoop.in.environment = ""
	if _, _, err := scopedLoop.liveMCPTool(ctx, "env-a", "workspace_status"); err == nil {
		t.Fatal("restricted sandbox available through default selection")
	}
	fake.script("model-b", fakeTurn{content: "permitted"})
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, envPkg+"/lead", substrate.ChatInput{Environment: "env-a", Model: "m-beta", Message: "selected"}, nil); err != nil {
		t.Fatalf("allowed model: %v", err)
	}
}

func TestSessionAccountsAllowlist(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionBase(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	const (
		auth     = "accttest.example.com"
		acctPkg  = auth + "/acct"
		agentPkg = "sesstest.example.dev/acctagents"
		acctK    = acctPkg + "/account"
		noteK    = acctPkg + "/note"
		fnRead   = acctPkg + "/readaccounts"
		fnRelay  = acctPkg + "/relayread"
		fnAppr   = acctPkg + "/approvedread"
	)

	docs := []map[string]any{
		vocabulary.PackageManifest(acctPkg, 1),
		vocabulary.BundleManifest(acctPkg, map[string]any{"installs": []any{acctK, noteK, fnRead, fnRelay, fnAppr}}),
		vocabulary.KindManifest(acctPkg, map[string]any{"singular": "account"}, map[string]any{
			"traits": []any{vocabulary.TraitAccountConfigCore},
			"properties": map[string]any{
				"label":         map[string]any{"type": "string"},
				"tokenRef":      map[string]any{"type": "secret", "writer": "system"},
				"tokenStatus":   map[string]any{"type": "string", "writer": "system"},
				"grantedScopes": map[string]any{"type": "string", "repeated": true, "writer": "system"},
			},
		}),
		vocabulary.KindManifest(acctPkg, map[string]any{"singular": "note"}, map[string]any{
			"properties": map[string]any{"seen": map[string]any{"type": "string"}},
		}),
		vocabulary.FunctionManifest(acctPkg, "readaccounts", map[string]any{
			"description": "reads injected accounts",
			"runtime":     vocabulary.RuntimePython,
			"effect":      vocabulary.FunctionEffectRead,
			"offer":       map[string]any{"agents": true},
			"source": `
def main(input, host):
    ids = sorted([a["id"] for a in (input.get("config", {}).get("accounts") or [])])
    return {"output": {"ids": ids}}
`,
		}),
		vocabulary.FunctionManifest(acctPkg, "relayread", map[string]any{
			"description": "calls readaccounts via host.functions.call",
			"runtime":     vocabulary.RuntimePython,
			"effect":      vocabulary.FunctionEffectRead,
			"offer":       map[string]any{"agents": true},
			"permissions": map[string]any{"call": []any{fnRead}},
			"source": `
def main(input, host):
    res = host.functions.call("` + fnRead + `", {})
    return {"output": res}
`,
		}),
		vocabulary.FunctionManifest(acctPkg, "approvedread", map[string]any{
			"description": "writes injected accounts after approval",
			"runtime":     vocabulary.RuntimePython,
			"offer":       map[string]any{"agents": true},
			"effect":      vocabulary.FunctionEffectIrreversible,
			"approval":    vocabulary.FunctionApprovalRequired,
			"permissions": map[string]any{"writes": []any{noteK}},
			"source": `
def main(input, host):
    ids = ",".join(sorted([a["id"] for a in (input.get("config", {}).get("accounts") or [])]))
    return {"effects": [{"action": "put", "kind": "` + noteK + `", "id": host.ids.minted("acct", "approved"), "properties": {"seen": ids}}],
            "output": {"ids": ids}}
`,
		}),
	}
	if _, err := ds.InstallBundleClosure(ctx, substrate.BundleActor(auth, "acct"), docs, nil, substrate.BundleInstall{Published: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(agentPkg, 0),
		vocabulary.AgentManifest(agentPkg, "helper", map[string]any{
			"description": "subagent reading accounts",
			"prompt":      "Call acct_readaccounts.",
			"provider":    "beta",
			"model":       "model-b",
			"toolsFrom":   []any{map[string]any{"functions": acctPkg + "/*"}},
		}),
		vocabulary.AgentManifest(agentPkg, "boss", map[string]any{
			"description": "parent agent",
			"prompt":      "Test account allowlist.",
			"provider":    "alpha",
			"model":       "model-a",
			"toolsFrom":   []any{map[string]any{"functions": acctPkg + "/*"}},
			"subagents":   []any{agentPkg + "/helper"},
			"permissions": map[string]any{"writes": []any{noteK}},
		}),
	}); err != nil {
		t.Fatal(err)
	}
	acctA, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: acctK, Properties: map[string]any{"label": "acct-a"},
	})
	if err != nil {
		t.Fatal(err)
	}
	acctB, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: acctK, Properties: map[string]any{"label": "acct-b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	notAcct, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: noteK, Properties: map[string]any{"seen": "x"},
	})
	if err != nil {
		t.Fatal(err)
	}

	pathA := vocabulary.RecordPath(acctK, acctA.ID)
	for _, bad := range [][]string{{noteK + "/" + notAcct.ID}, {acctK + "/missing"}} {
		if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, agentPkg+"/boss", substrate.ChatInput{
			Message: "hi", Accounts: bad,
		}, nil); !errors.Is(err, substrate.ErrValidation) {
			t.Fatalf("expected ErrValidation for invalid Accounts %v, got %v", bad, err)
		}
	}

	fake.script("model-a",
		fakeTurn{calls: []fakeCall{
			{name: "acct_readaccounts", args: `{}`},
			{name: "acct_relayread", args: `{}`},
			{name: "helper", args: `{"input":"check accounts"}`},
			{name: "acct_approvedread", args: `{}`},
		}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "Done."})
	fake.script("model-b",
		fakeTurn{calls: []fakeCall{{name: "acct_readaccounts", args: `{}`}}},
		fakeTurn{content: "Sub done."})

	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agentPkg+"/boss", substrate.ChatInput{
		Message:  "Check allowed accounts",
		Accounts: []string{pathA},
	}, nil)
	if err != nil {
		t.Fatalf("ChatAgent with Accounts allowlist: %v", err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 {
		t.Fatalf("expected 1 approval card, got %d", len(cards))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approvedread completion", func() bool {
		return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalDone
	})

	notes, err := ds.List(ctx, substrate.Query{Filter: substrate.Filter{Kinds: []string{noteK}}, First: 10})
	if err != nil {
		t.Fatal(err)
	}
	var approvedSeen string
	var approvedCount int
	for _, n := range notes.Records {
		if n.ID != notAcct.ID {
			approvedCount++
			approvedSeen, _ = n.Properties["seen"].(string)
		}
	}
	if approvedCount != 1 || approvedSeen != acctA.ID {
		t.Fatalf("approved call saw wrong accounts: count=%d seen=%q want=%q", approvedCount, approvedSeen, acctA.ID)
	}

	toolResults := func(reqs []map[string]any) map[string]string {
		if len(reqs) == 0 {
			t.Fatal("expected completion requests")
		}
		msgs, _ := reqs[len(reqs)-1]["messages"].([]any)
		namesByCallID := map[string]string{}
		results := map[string]string{}
		for _, mv := range msgs {
			m, _ := mv.(map[string]any)
			if tcs, _ := m["tool_calls"].([]any); len(tcs) > 0 {
				for _, tcv := range tcs {
					tc, _ := tcv.(map[string]any)
					fn, _ := tc["function"].(map[string]any)
					if id, _ := tc["id"].(string); id != "" {
						namesByCallID[id], _ = fn["name"].(string)
					}
				}
			}
			if m["role"] == "tool" {
				if id, _ := m["tool_call_id"].(string); id != "" {
					if name := namesByCallID[id]; name != "" {
						results[name], _ = m["content"].(string)
					}
				}
			}
		}
		return results
	}

	parentResults := toolResults(fake.requestsOf("model-a"))
	for _, toolName := range []string{"acct_readaccounts", "acct_relayread"} {
		got, ok := parentResults[toolName]
		if !ok || !strings.Contains(got, acctA.ID) || strings.Contains(got, acctB.ID) || strings.Contains(strings.ToLower(got), "error") {
			t.Fatalf("parent %s tool result = %q (present=%v), want %s without %s or error", toolName, got, ok, acctA.ID, acctB.ID)
		}
	}
	childResults := toolResults(fake.requestsOf("model-b"))
	if got, ok := childResults["acct_readaccounts"]; !ok || !strings.Contains(got, acctA.ID) || strings.Contains(got, acctB.ID) || strings.Contains(strings.ToLower(got), "error") {
		t.Fatalf("child acct_readaccounts tool result = %q (present=%v), want %s without %s or error", got, ok, acctA.ID, acctB.ID)
	}

	parentReqs := unescapedJSON(fake.requestsOf("model-a"))
	childReqs := unescapedJSON(fake.requestsOf("model-b"))
	if strings.Contains(parentReqs, acctB.ID) || strings.Contains(childReqs, acctB.ID) {
		t.Fatalf("%s leaked into scoped session requests:\nparent=%s\nchild=%s", acctB.ID, parentReqs, childReqs)
	}
	if !strings.Contains(parentReqs, acctA.ID) || !strings.Contains(childReqs, acctA.ID) {
		t.Fatalf("%s missing from scoped session requests", acctA.ID)
	}

	// Continuation rejects altering Accounts.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, agentPkg+"/boss", substrate.ChatInput{
		Thread: res.Thread, Message: "change accounts", Accounts: []string{vocabulary.RecordPath(acctK, acctB.ID)},
	}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("expected ErrValidation switching Accounts on continuation, got %v", err)
	}
}

func TestSessionHandoffFrom(t *testing.T) {
	fake := newFakeLLM(t)
	ds := setupSessionBase(t, fake)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)

	fake.script("model-a", fakeTurn{content: "Investigated auth bug in parser."})

	const handPkg = "sesstest.example.dev/handoff"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(handPkg, 0),
		vocabulary.AgentManifest(handPkg, "planner", map[string]any{
			"description": "Planner", "prompt": "Plan.", "provider": "alpha", "model": "model-a",
		}),
		vocabulary.AgentManifest(handPkg, "coder", map[string]any{
			"description": "Coder", "prompt": "Implement.", "provider": "beta", "model": "model-b",
		}),
	}); err != nil {
		t.Fatal(err)
	}

	srcRes, err := ds.ChatAgent(ctx, substrate.ActorPerson, handPkg+"/planner", substrate.ChatInput{
		Message: "Trace the parser bug.",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Seed a workspace task attached to source thread so handoff renders both messages and tasks.
	if err := ds.runRecordTx(ctx, substrate.ActorSystem, exemptConversation, func(t *txn) error {
		_, err := t.put(substrate.PutInput{
			Kind: vocabulary.KindLLMTask,
			ID:   "task-handoff-1",
			Properties: map[string]any{
				"thread":    srcRes.Thread,
				"agent":     handPkg + "/planner",
				"operation": "workspace_check",
				"phase":     "verified",
				"goal":      "Fix parser edge case",
				"evidence":  "unit test passed",
			},
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// heldReads blocks HandoffFrom when an app token's scopes omit read on llm/message.
	tokInfo, _, err := ds.MintToken(ctx, substrate.MintTokenInput{
		Label:      "handoff-app",
		Scopes:     []string{"agents:" + handPkg + "/*", "read:" + typeThread},
		ClientID:   "https://handoff.example/client.json",
		ClientName: "handoff",
	})
	if err != nil {
		t.Fatal(err)
	}
	scopedNoMsgs := substrate.WithPrincipal(ctx, tokInfo.ID)
	if _, err := ds.ChatAgent(scopedNoMsgs, substrate.Actor("app:handoff.example"), handPkg+"/coder", substrate.ChatInput{
		Message: "Continue implementing.", HandoffFrom: srcRes.Thread,
	}, nil); !errors.Is(err, substrate.ErrForbidden) {
		t.Fatalf("expected ErrForbidden when token cannot read llm/message, got %v", err)
	}

	// Open new coder thread handing off from planner's thread.
	fake.script("model-b", fakeTurn{content: "Implementing fix."})
	dstRes, err := ds.ChatAgent(ctx, substrate.ActorPerson, handPkg+"/coder", substrate.ChatInput{
		Message:     "Implement it.",
		HandoffFrom: srcRes.Thread,
	}, nil)
	if err != nil {
		t.Fatalf("ChatAgent with HandoffFrom: %v", err)
	}
	trow, err := ds.loadRowDB(ctx, eref{Kind: typeThread, ID: dstRes.Thread})
	if err != nil {
		t.Fatal(err)
	}
	if propRefID(trow.Props["handedOffFrom"]) != srcRes.Thread {
		t.Fatalf("expected handedOffFrom=%s, got %+v", srcRes.Thread, trow.Props["handedOffFrom"])
	}
	coderReq := unescapedJSON(fake.requestsOf("model-b"))
	for _, want := range []string{`<handoff_context`, srcRes.Thread, "Investigated auth bug in parser.", "Fix parser edge case"} {
		if !strings.Contains(coderReq, want) {
			t.Fatalf("expected handoff prompt context to contain %q, got %s", want, coderReq)
		}
	}

	// HandoffFrom is refused when continuing an existing thread.
	if _, err := ds.ChatAgent(ctx, substrate.ActorPerson, handPkg+"/coder", substrate.ChatInput{
		Thread: dstRes.Thread, Message: "again", HandoffFrom: srcRes.Thread,
	}, nil); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("expected ErrValidation for HandoffFrom with Thread != \"\", got %v", err)
	}
}
