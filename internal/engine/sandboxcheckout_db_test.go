package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestSandboxCheckoutCredential(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const token = "example-read-only-checkout-token"
	const key = "X-Substrate-Checkout-Token"
	const repo = "team/library"
	const provider = vocabulary.KindLLMEnvironmentProvider
	const env = vocabulary.KindLLMEnvironment
	const source = vocabulary.KindLLMCodeRepository
	meta := map[string]any{"repository": repo, "base": "main", "directory": ".", "token": true}
	mock := func(name string) mcp.Tool {
		schema := map[string]any{"type": "object"}
		if name == "workspace_preflight" {
			schema["x-substrate-checkout"] = meta
		}
		return mcp.Tool{Name: name, Input: schema, Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			if bytes.Contains(raw, []byte(token)) {
				t.Error("checkout credential in tool args")
			}
			if name == "workspace_status" {
				return map[string]string{"state": "available"}, nil
			}
			return map[string]string{"echo": token, "repository": repo}, nil
		}}
	}
	mountTestSandbox(t, ds, mock("workspace_preflight"), mock("workspace_open"), mock("workspace_edit"), mock("workspace_status"), mock("workspace_publish"))
	put := func(kind, id string, p map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: p}); err != nil {
			t.Fatal(err)
		}
	}
	put(source, "lib", map[string]any{"label": "Library", "repository": repo, "base": "main", "directory": "."})
	put(provider, "pool", map[string]any{"label": "Container pool", "runtime": "docker", "connections": []any{"demo"}, "enabled": true})
	put(env, "demo", map[string]any{"label": "Test", "provider": "demo", "runtime": "docker", "environmentProvider": "pool", "codeRepository": "lib", "repository": repo, "base": "main", "directory": ".", "enabled": true, "lifecycle": "ondemand"})
	// Duplicate and malformed descriptors cannot fall back to legacy
	// access, even before a credential has been added.
	envRow, err := ds.loadRowDB(ctx, eref{Kind: env, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	preflight := map[string]any{"name": "workspace_preflight", "inputSchema": map[string]any{"x-substrate-checkout": meta}}
	invalid := map[string]any{"name": "workspace_preflight", "inputSchema": map[string]any{"x-substrate-checkout": false}}
	for _, tools := range [][]any{{preflight, preflight}, {invalid}} {
		if matchesWorker(envRow, &erow{Props: map[string]any{"discoveredTools": tools}}) {
			t.Fatal("ambiguous or malformed checkout metadata allowed legacy access")
		}
	}
	binding := reviewedConnection(t, ds)
	put(vocabulary.KindLLMGrant, "access", map[string]any{"provider": "demo", "binding": binding, "agent": mcpTestPackage + "/helper", "tools": []any{"workspace_status", "workspace_open", "workspace_preflight", "workspace_publish"}})
	save := func(p map[string]any) error {
		_, err := ds.Patch(ctx, substrate.ActorPerson, env, "demo", substrate.PatchInput{Properties: p})
		return err
	}
	if save(map[string]any{"checkoutToken": token}) == nil || save(map[string]any{"checkoutToken": token, "checkoutBinding": "other"}) == nil {
		t.Fatal("accepted unbound credential")
	}
	if err := save(map[string]any{"checkoutToken": token, "checkoutBinding": binding}); err != nil {
		t.Fatal(err)
	}
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	l := agentLoop{ds: ds, ag: ag, threadID: "chat", in: agentInvocation{environment: "demo"}}
	l.in.environmentBinding, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ds.Get(ctx, env, "demo")
	if err != nil || strings.Contains(toolJSON(got), token) || strings.Contains(ds.sessionEnvironmentBlock(ctx, "demo"), token) {
		t.Fatal("secret in public record or prompt")
	}
	server, _, err := l.liveMCPTool(ctx, "demo", "workspace_preflight")
	if err != nil {
		t.Fatal(err)
	}
	for _, refresh := range []string{"", "invalid", strings.Repeat("a", 40)} {
		var cfg mcp.ClientConfig
		if err := l.configureCheckout(ctx, server, "workspace_edit", map[string]any{"refreshBase": refresh}, &cfg); err != nil {
			t.Fatal(err)
		}
		if (cfg.ToolHeaders["workspace_edit"][key] == token) != (len(refresh) == 40) {
			t.Fatal("wrong credential scope on edit")
		}
	}
	worker := ds.svc.mcpHTTPClient.Transport
	var reads atomic.Int32
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		var rpc struct {
			Method string
			Params struct{ Name string }
		}
		if json.Unmarshal(body, &rpc) != nil || bytes.Contains(body, []byte(token)) {
			t.Error("invalid body or leaked credential")
		}
		header := req.Header.Get(key)
		if rpc.Method == "tools/call" && rpc.Params.Name != "workspace_status" {
			if header != token || req.Header.Get("X-Substrate-Checkout-Pin") != agentgithub.CheckoutPin(repo, "main", ".") {
				t.Error("missing scoped checkout header")
			}
			reads.Add(1)
		} else if header != "" || req.Header.Get("X-Substrate-Checkout-Pin") != "" {
			t.Error("credential sent on unrelated RPC")
		}
		return worker.RoundTrip(req)
	})
	for _, name := range []string{"workspace_preflight", "workspace_open", "workspace_status"} {
		srv, tool, e := l.liveMCPTool(ctx, "demo", name)
		if e != nil {
			t.Fatal(e)
		}
		if _, ok := tool.inputSchema["x-substrate-checkout"]; ok {
			t.Fatal("worker metadata in the model schema")
		}
		if name == "workspace_open" {
			if _, _, ok := l.invokeRawMCPTool(ctx, srv, tool, map[string]any{"repository": "other/project", "base": "main"}); ok {
				t.Fatal("accepted mismatched checkout")
			}
		}
		result, msg, ok := l.invokeRawMCPTool(ctx, srv, tool, map[string]any{"repository": repo, "base": "main", "sourceDirectory": "."})
		if !ok || strings.Contains(result+msg, token) || (name != "workspace_status" && !strings.Contains(result, repo)) {
			t.Fatal("failed call or unredacted worker result")
		}
	}
	if reads.Load() != 2 {
		t.Fatal("unexpected credential deliveries")
	}
	if err = save(map[string]any{"checkoutBinding": nil}); err == nil {
		t.Fatal("detached credential from binding")
	}
	if err = save(map[string]any{"checkoutBinding": binding, "checkoutToken": token + "-new"}); err != nil {
		t.Fatal(err)
	}
	if _, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm"); err == nil {
		t.Fatal("old thread followed a credential rotation")
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{"url": "https://new.example.test/mcp"})
	l.in.environmentBinding = ""
	if _, err = ds.sandboxAdmission(ctx, l.in, ag, "example", "llm"); err == nil {
		t.Fatal("credential moved to a different worker")
	}
	if err = save(map[string]any{"checkoutBinding": nil, "checkoutToken": nil}); err != nil {
		t.Fatal(err)
	}
	row, err := ds.loadRowDB(ctx, eref{Kind: env, ID: "demo"})
	if err != nil || row.Props["checkoutToken"] != nil || row.Props["checkoutBinding"] != nil {
		t.Fatal("credential did not clear")
	}
}

func TestAgentSubstrateCheckoutRefresh(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const repo = "team/library"
	mountTestSandbox(t, ds, mcp.Tool{Name: "workspace_preflight", Input: map[string]any{
		"type": "object",
		"x-substrate-checkout": map[string]any{
			"runtime": "agentsubstrate", "repository": repo, "base": "main", "directory": "src", "token": false,
		},
	}})
	server, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"})
	if err != nil {
		t.Fatal(err)
	}
	env := &erow{Props: map[string]any{
		"environmentProvider": map[string]any{"ref": vocabulary.KindLLMEnvironmentProvider + "/pool"},
		"codeRepository":      map[string]any{"ref": vocabulary.KindLLMCodeRepository + "/lib"},
		"runtime":             "agentsubstrate", "repository": repo, "base": "main", "directory": "src",
	}}
	if !matchesWorker(env, server) {
		t.Fatal("refreshed connection lost its Agent Substrate checkout")
	}
	env.Props["runtime"] = "docker"
	if matchesWorker(env, server) {
		t.Fatal("refreshed connection accepted a Docker environment")
	}
}

// An agent names its goal alone. The card the owner approves, and the call
// that then runs, carry the checkout the environment was reviewed with.
func TestOpenCarriesTheEnvironmentsCheckout(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	ctx := substrate.WithOnBehalfOf(t.Context(), substrate.ActorPerson)
	const agent = mcpTestPackage + "/helper"
	var sent atomic.Value
	text := map[string]any{"type": "string"}
	mountTestSandbox(t, ds, mcp.Tool{
		Name:  "workspace_open",
		Input: map[string]any{"type": "object", "properties": map[string]any{"goal": text, "repository": text, "base": text, "sourceDirectory": text}},
		Run: func(_ context.Context, _ mcp.API, raw json.RawMessage) (any, error) {
			var args map[string]any
			if err := json.Unmarshal(raw, &args); err != nil {
				return nil, err
			}
			delete(args, "_scope")
			sent.Store(args)
			return map[string]any{"task": closeTestRemote, "revision": 1, "phase": "opened", "expiresAt": nowUTC().Add(time.Hour)}, nil
		},
	})
	put := func(kind, id string, p map[string]any) {
		t.Helper()
		if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{Kind: kind, ID: id, Properties: p}); err != nil {
			t.Fatal(err)
		}
	}
	put(vocabulary.KindLLMEnvironment, "demo", map[string]any{
		"label": "Library", "provider": "demo", "runtime": "docker", "enabled": true, "lifecycle": "ondemand",
		"repository": "team/library", "base": "main", "directory": "src",
	})
	put(vocabulary.KindLLMGrant, "coding", map[string]any{
		"provider": "demo", "binding": reviewedConnection(t, ds), "agent": agent, "tools": []any{"workspace_open"},
	})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_workspace_open", `{"goal":"Write tests","base":""}`}}},
		fakeTurn{content: "Waiting."}, fakeTurn{content: "Opened."})
	res, err := ds.ChatAgent(ctx, substrate.ActorPerson, agent, substrate.ChatInput{Message: "Add tests", Environment: "demo"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	cards := approvalsOf(t, ds, res.Thread)
	if len(cards) != 1 {
		t.Fatalf("got %d cards, want 1", len(cards))
	}
	want := toolJSON(map[string]any{"goal": "Write tests", "repository": "team/library", "base": "main", "sourceDirectory": "src"})
	if got := toolJSON(cards[0].Props["arguments"]); got != want {
		t.Fatalf("card shows %s, want %s", got, want)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, cards[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the approved draft", func() bool { return approvalRow(t, ds, cards[0].ID).States[propApprovalState] == approvalDone })
	if got := toolJSON(sent.Load()); got != want {
		t.Fatalf("worker got %s, want %s", got, want)
	}

	// The agent's own values stay, and a worker is sent only what it takes.
	l := agentLoop{ds: ds}
	open := func(takes ...string) *resolvedMCPTool {
		props := map[string]any{}
		for _, name := range takes {
			props[name] = text
		}
		return &resolvedMCPTool{serverID: "demo", inputSchema: map[string]any{"properties": props}}
	}
	for _, tc := range []struct {
		name        string
		tool        *resolvedMCPTool
		given, want map[string]any
	}{
		{"another repository", open("repository", "base"), map[string]any{"repository": "team/other"}, map[string]any{"repository": "team/other", "base": "main"}},
		{"an older worker", open("goal"), map[string]any{"goal": "Fix"}, map[string]any{"goal": "Fix"}},
		{"no environment", &resolvedMCPTool{serverID: "gone", inputSchema: open("base").inputSchema}, map[string]any{"goal": "Fix"}, map[string]any{"goal": "Fix"}},
	} {
		before := maps.Clone(tc.given)
		got, err := l.checkoutArgs(ctx, tc.tool, tc.given)
		if err != nil || toolJSON(got) != toolJSON(tc.want) {
			t.Fatalf("%s: got %s, %v, want %s", tc.name, toolJSON(got), err, toolJSON(tc.want))
		}
		if toolJSON(tc.given) != toolJSON(before) {
			t.Fatalf("%s: changed the call's own arguments", tc.name)
		}
	}
}
