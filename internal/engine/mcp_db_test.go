package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/engine/enginetest"
	"github.com/geoah/substrate/internal/oauthflow"
	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/testdb"
	"github.com/geoah/substrate/internal/vocabulary"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

const mcpTestPackage = "mcptest.example.dev/mcp"

func (ds *dataset) patchTestMCPServer(ctx context.Context, ref eref, props map[string]any) error {
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		return err
	}
	return ds.patchMCPServerSystem(ctx, row, props)
}

func provisionMCPAgent(t *testing.T, opts ...Option) (*dataset, *fakeLLM, *atomic.Int32) {
	t.Helper()
	ds := openInternalDataset(t, opts...)
	fake := newFakeLLM(t)
	ds.mu.Lock()
	ds.skipThreadTitles = true
	ds.mu.Unlock()
	ctx := context.Background()

	var createCalls atomic.Int32
	ds.svc.mcpHTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if got := r.Header.Get("Authorization"); got != "Bearer mcp-secret-token-xyz" {
				t.Fatalf("unexpected Authorization header: %q", got)
			}
			body, _ := io.ReadAll(r.Body)
			var req struct {
				ID     any            `json:"id"`
				Method string         `json:"method"`
				Params map[string]any `json:"params"`
			}
			_ = json.Unmarshal(body, &req)
			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{
					"protocolVersion": "2025-03-26",
					"serverInfo":      map[string]any{"name": "demo-mock", "version": "1.0.0"},
					"capabilities":    map[string]any{"tools": map[string]any{}},
				}
			case "tools/list":
				result = map[string]any{
					"tools": []map[string]any{
						{
							"name":        "list_issues",
							"description": "List open issues",
							"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
							"annotations": map[string]any{"readOnlyHint": true},
						},
						{
							"name":        "create_issue",
							"description": "Create an issue",
							"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}}},
							"annotations": map[string]any{"readOnlyHint": false},
						},
					},
				}
			case "tools/call":
				name, _ := req.Params["name"].(string)
				if name == "create_issue" {
					createCalls.Add(1)
				}
				result = map[string]any{
					"isError": false,
					"content": []map[string]any{
						{"type": "text", "text": "ran " + name + " token=mcp-secret-token-xyz"},
					},
				}
			default:
				result = map[string]any{}
			}
			payload, _ := json.Marshal(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  result,
			})
			hdr := make(http.Header)
			hdr.Set("Content-Type", "application/json")
			hdr.Set("MCP-Session-Id", "sess-demo-1")
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     hdr,
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	}

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind:       typeProvider,
		ID:         "mcpllm",
		Properties: map[string]any{"wire": "openai", "baseURL": fake.srv.URL, "apiKey": "row-key-mcpllm"},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer,
		ID:   "demo",
		Properties: map[string]any{
			"label":      "Demo MCP",
			"preset":     "custom",
			"enabled":    true,
			"transport":  "streamablehttp",
			"url":        "https://mcp.example.test/mcp",
			"toolPrefix": "demo",
			"auth":       map[string]any{"type": "bearer"},
			"authToken":  "mcp-secret-token-xyz",
			"policy": map[string]any{
				"mode":              "readwrite",
				"trustReadOnlyHint": true,
			},
		},
	}); err != nil {
		t.Fatalf("put mcpserver: %v", err)
	}

	refreshed, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, "demo")
	if err != nil {
		t.Fatalf("RefreshMCPServer: %v", err)
	}
	if refreshed.Status != mcpStatusConnected || refreshed.ToolCount != 2 {
		t.Fatalf("unexpected refresh summary: %+v", refreshed)
	}

	docs := []map[string]any{
		vocabulary.PackageManifest(mcpTestPackage, 0),
		vocabulary.AgentManifest(mcpTestPackage, "helper", map[string]any{
			"description": "MCP test agent",
			"prompt":      "Use demo MCP tools.",
			"provider":    "mcpllm",
			"model":       "mcp",
			"toolsFrom": []any{
				map[string]any{"mcp": "demo"},
			},
		}),
	}
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, docs); err != nil {
		t.Fatalf("apply agent manifest: %v", err)
	}

	return ds, fake, &createCalls
}

func TestMCPServerRefreshAndApprovalDBFlow(t *testing.T) {
	ds, fake, createCalls := provisionMCPAgent(t)
	ctx := context.Background()
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{name: "mcp_demo_list_issues", args: `{}`}}},
		fakeTurn{calls: []fakeCall{{name: "mcp_demo_create_issue", args: `{"title":"Bug"}`}}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "Issue created."},
	)

	res, err := ds.CallAgent(ctx, mcpTestPackage+"/helper", "list and create")
	if err != nil {
		t.Fatalf("CallAgent: %v", err)
	}
	if res.Status != threadOK {
		t.Fatalf("unexpected thread status: %+v", res)
	}
	if createCalls.Load() != 0 {
		t.Fatalf("expected create_issue not to run before approval, ran %d times", createCalls.Load())
	}

	readRow := jobToolRow(t, ds, res.Thread, "call_0")
	readRaw, _ := readRow["content"].(string)
	var readParsed struct {
		Output string `json:"output"`
	}
	if err := json.Unmarshal([]byte(readRaw), &readParsed); err != nil {
		t.Fatalf("unmarshal MCP tool row content %q: %v", readRaw, err)
	}
	if !strings.Contains(readParsed.Output, "<mcp-tool-result") || strings.Contains(readParsed.Output, "mcp-secret-token-xyz") || !strings.Contains(readParsed.Output, "[redacted]") {
		t.Fatalf("unexpected wrapped/scrubbed MCP read output: %q", readParsed.Output)
	}

	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("expected 1 MCP approval, got %d", len(held))
	}
	if mcpObj, _ := held[0].Props["mcp"].(map[string]any); mcpObj["tool"] != "create_issue" {
		t.Fatalf("unexpected mcp target on approval: %v", held[0].Props["mcp"])
	}
	if got, want := lineOfProps(held[0].Props["line"]), sameForms("tool", "Create issue: “Bug”"); got != want {
		t.Fatalf("the approval reads %+v, want %+v", got, want)
	}

	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatalf("decideApproval: %v", err)
	}
	waitFor(t, "approved MCP call resume", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Issue created."
	})

	if createCalls.Load() != 1 {
		t.Fatalf("expected create_issue to run exactly once after approval, ran %d times", createCalls.Load())
	}
	done := approvalRow(t, ds, held[0].ID)
	if done.States[propApprovalState] != approvalDone {
		t.Fatalf("expected done approval state, got %q", done.States[propApprovalState])
	}
	outJSON, _ := json.Marshal(done.Props["output"])
	if strings.Contains(string(outJSON), "mcp-secret-token-xyz") {
		t.Fatalf("secret leaked in approval output: %s", outJSON)
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalDenied); err == nil {
		t.Fatal("expected second decision on done approval to fail")
	}
}

// A server with more tools than a request carries waits whole, although the
// agent names it. Its tools are loaded by name, called on the next turn, and
// keep their review.
func TestLoadedRemoteToolsKeepTheirReviewDB(t *testing.T) {
	ds, fake, createCalls := provisionMCPAgent(t)
	ctx := context.Background()
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "demo"}
	row, err := ds.loadRowDB(ctx, ref)
	if err != nil {
		t.Fatal(err)
	}
	tools := mcpAnySlice(row.Props["discoveredTools"])
	for i := range vocabulary.MaxAgentMCPTools {
		tools = append(tools, map[string]any{"name": fmt.Sprintf("a%02d", i), "readOnlyHint": true})
	}
	tools = append(tools, map[string]any{"name": "forbidden_issue", "readOnlyHint": true})
	if err := ds.patchTestMCPServer(ctx, ref, map[string]any{"discoveredTools": tools}); err != nil {
		t.Fatal(err)
	}
	mustPatchInternal(t, ds, ref.Kind, ref.ID, map[string]any{"policy": map[string]any{
		"mode": "readwrite", "trustReadOnlyHint": true, "deniedTools": []any{"forbidden_issue"},
	}})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{
			{name: loadToolsBuiltin, args: `{"names":["mcp_demo_create_issue","mcp_demo_list_issues"]}`},
			{name: "mcp_demo_list_issues", args: `{}`},
		}},
		fakeTurn{calls: []fakeCall{
			{name: "mcp_demo_list_issues", args: `{}`},
			{name: "mcp_demo_create_issue", args: `{"title":"Bug"}`},
		}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "Issue created."},
	)
	res, err := ds.CallAgent(ctx, mcpTestPackage+"/helper", "list and create")
	if err != nil {
		t.Fatal(err)
	}
	reqs := fake.requestsOf("mcp")
	if res.Status != threadOK || len(reqs) != 3 {
		t.Fatalf("agent = %+v, got %d requests", res, len(reqs))
	}
	if got := toolNamesSent(t, reqs[0]); !slices.Equal(got, []string{"threadtask", loadToolsBuiltin}) {
		t.Fatalf("initial tools = %v", got)
	}
	if system := systemOf(t, reqs[0]); !strings.Contains(system, "\nConnected server \"Demo MCP\"\n- mcp_demo_a00, mcp_demo_a01, ") || !strings.Contains(system, ", mcp_demo_a31, mcp_demo_create_issue, mcp_demo_list_issues\n") ||
		strings.Contains(system, "forbidden_issue") {
		t.Fatalf("the system prompt = %s", system)
	}
	want := []string{"threadtask", loadToolsBuiltin, "mcp_demo_create_issue", "mcp_demo_list_issues"}
	if got := toolNamesSent(t, reqs[1]); !slices.Equal(got, want) {
		t.Fatalf("tools after the load = %v, want %v", got, want)
	}
	cards := objectRows(reqs[1]["tools"])
	create, _ := cards[2]["function"].(map[string]any)
	params, _ := create["parameters"].(map[string]any)
	props, _ := params["properties"].(map[string]any)
	if props["title"] == nil {
		t.Fatalf("missing typed arguments in %v", create)
	}
	for i, want := range []string{"mcp_demo_list_issues waits until you load it", "ran list_issues token=[redacted]"} {
		transcript := toolJSON(reqs[i+1]["messages"])
		if !strings.Contains(transcript, want) || strings.Contains(transcript, "forbidden_issue") {
			t.Fatalf("request %d transcript = %s", i+1, transcript)
		}
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 || createCalls.Load() != 0 {
		t.Fatalf("pending approvals = %d, writes = %d", len(held), createCalls.Load())
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approved result", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Issue created."
	})
	reqs = fake.requestsOf("mcp")
	if got := toolNamesSent(t, reqs[len(reqs)-1]); !slices.Equal(got, want) || createCalls.Load() != 1 {
		t.Fatalf("resumed with tools %v, writes = %d, want the loaded ones still", got, createCalls.Load())
	}
}

func TestMCPDispatchRechecksLiveAccessDB(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := context.Background()
	ag, err := ds.registry().ResolveAgent(mcpTestPackage + "/helper")
	if err != nil {
		t.Fatal(err)
	}
	loop := &agentLoop{ds: ds, ag: ag, byName: map[string]agentTool{}}
	if err := loop.addMCPTools(ctx); err != nil {
		t.Fatal(err)
	}
	offered := loop.byName["mcp_demo_list_issues"].mcp
	if offered == nil {
		t.Fatal("list_issues not offered")
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{
		"policy": map[string]any{"mode": "readwrite", "trustReadOnlyHint": false},
	})
	if out, ok := loop.dispatchMCPTool(ctx, &toolRun{}, offered, nil); ok || !strings.Contains(out, "policy changed") {
		t.Fatalf("tool reclassified during run = %q, %v", out, ok)
	}
	mustPatchInternal(t, ds, kindAgent, ag.Identity(), map[string]any{
		"toolsFrom": []any{map[string]any{"mcp": "another"}},
	})
	if out, ok := loop.dispatchMCPTool(ctx, &toolRun{}, offered, nil); ok || !strings.Contains(out, "blocked by policy") {
		t.Fatalf("tool after selector removed = %q, %v", out, ok)
	}
}

func TestMCPGitHubSearchAcrossServers(t *testing.T) {
	ds, fake, writes := provisionMCPAgent(t)
	const agent = mcpTestPackage + "/helper"
	mustPatchInternal(t, ds, kindAgent, agent, map[string]any{
		"toolsFrom": []any{map[string]any{"mcp": "*", "effect": []any{"read"}}},
	})
	preset, _ := catalog.FindMCPPreset("github")
	_, err := ds.Put(t.Context(), substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer, ID: "source",
		Properties: map[string]any{
			"preset": preset.ID, "url": preset.DefaultURL, "toolPrefix": preset.ToolPrefix,
			"auth": map[string]any{"type": preset.AuthType}, "authToken": "mock-source-token",
			"policy": presetServer(t, "github").policy,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := eref{Kind: vocabulary.KindLLMMCPServer, ID: "source"}
	if err := ds.patchTestMCPServer(t.Context(), ref, map[string]any{
		"status": mcpStatusConnected,
		"discoveredTools": []any{
			map[string]any{"name": "search_code"},
			map[string]any{"name": "get_file_contents"},
			map[string]any{"name": "push_files", "readOnlyHint": true},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// The issue tracker and GitHub must each receive only their own token.
	tracker := ds.svc.mcpHTTPClient.Transport
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != preset.DefaultURL {
			return tracker.RoundTrip(r)
		}
		if r.Header.Get("Authorization") != "Bearer mock-source-token" {
			return nil, errors.New("wrong GitHub credential")
		}
		var req struct {
			ID     any
			Method string
			Params struct {
				Name      string
				Arguments map[string]any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			return nil, err
		}
		result := map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{}}
		if req.Method == "tools/call" {
			var data string
			switch req.Params.Name {
			case "search_code":
				data = fmt.Sprintf("code page %v", req.Params.Arguments["page"])
			case "get_file_contents":
				data = "matched function"
			default:
				return nil, errors.New("unexpected GitHub operation")
			}
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": data}}}
		}
		body := toolJSON(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{"mcp_demo_list_issues", "{}"}}},
		fakeTurn{calls: []fakeCall{{"mcp_github_search_code", `{"query":"timeout repo:team/api","page":1}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_github_search_code", `{"query":"timeout repo:team/api","page":2}`}}},
		fakeTurn{calls: []fakeCall{{"mcp_github_get_file_contents", `{"owner":"team","repo":"api","path":"handler.go"}`}}},
		fakeTurn{content: "Checked the issue against handler.go."},
	)
	res, err := ds.ChatAgent(t.Context(), substrate.ActorPerson, agent, substrate.ChatInput{Message: "Trace the timeout", Effort: "medium"}, nil)
	if err != nil || res.ToolCalls != 4 || writes.Load() != 0 {
		t.Fatalf("cross-server research = %+v, %v", res, err)
	}
	requests := fake.requestsOf("mcp")
	last := toolJSON(requests[len(requests)-1])
	for _, want := range []string{"ran list_issues", "code page 1", "code page 2", "matched function"} {
		if !strings.Contains(last, want) {
			t.Errorf("missing evidence %q", want)
		}
	}
	for _, forbidden := range []string{"push_files", "create_issue", "mock-source-token", "mcp-secret-token-xyz"} {
		if strings.Contains(last, forbidden) {
			t.Errorf("exposed a blocked tool or credential %q", forbidden)
		}
	}
}

func TestMCPOAuthResourceURLAlignmentDB(t *testing.T) {
	ds := openOAuthServer(t)
	ctx, err := enginetest.OAuthSession(ds)
	if err != nil {
		t.Fatal(err)
	}

	oauthTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		jsonResp := func(status int, body string, headers ...string) *http.Response {
			h := http.Header{"Content-Type": []string{"application/json"}}
			for i := 0; i+1 < len(headers); i += 2 {
				h.Set(headers[i], headers[i+1])
			}
			return &http.Response{
				StatusCode: status,
				Header:     h,
				Body:       io.NopCloser(strings.NewReader(body)),
			}
		}
		switch r.URL.String() {
		case "https://mcp.ashbyhq.com/mcp",
			"https://mcp.ashbyhq.com/.well-known/oauth-protected-resource/mcp":
			return jsonResp(http.StatusNotFound, "Not Found"), nil
		case "https://mcp.ashbyhq.com/.well-known/oauth-protected-resource":
			return jsonResp(http.StatusOK, `{"resource":"https://mcp.ashbyhq.com/mcp/v1","authorization_servers":["https://auth.ashby.test"]}`), nil
		case "https://auth.ashby.test/.well-known/oauth-authorization-server":
			return jsonResp(http.StatusOK, `{"issuer":"https://auth.ashby.test","authorization_endpoint":"https://auth.ashby.test/authorize","token_endpoint":"https://auth.ashby.test/token","registration_endpoint":"https://auth.ashby.test/register","scopes_supported":["candidates:read"]}`), nil
		case "https://auth.ashby.test/register":
			return jsonResp(http.StatusCreated, `{"client_id":"ashby-dyn-client","client_secret":"ashby-dyn-secret"}`), nil
		case "https://auth.ashby.test/token":
			return jsonResp(http.StatusOK, `{"access_token":"ashby-access-tok","refresh_token":"ashby-refresh-tok","token_type":"Bearer","expires_in":3600}`), nil
		default:
			t.Fatalf("unexpected OAuth HTTP call to %s", r.URL.String())
			return nil, nil
		}
	})
	ds.svc.oauth = &oauthflow.Client{
		StateKey:    []byte("test-mcp-oauth-resource-key"),
		CallbackURL: "https://substrate.example/api/v1/substrate.reamde.dev/core/oauth/callback",
		HTTP:        &http.Client{Transport: oauthTransport},
	}

	var mcpPaths []string
	ds.svc.mcpHTTPClient = &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mcpPaths = append(mcpPaths, r.URL.String())
			if r.URL.String() == "https://mcp.ashbyhq.com/mcp" {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Header:     http.Header{"Content-Type": []string{"text/html"}},
					Body:       io.NopCloser(strings.NewReader("Cannot POST /mcp")),
				}, nil
			}
			if r.URL.String() != "https://mcp.ashbyhq.com/mcp/v1" {
				t.Fatalf("unexpected MCP request URL: %s", r.URL.String())
			}
			body, _ := io.ReadAll(r.Body)
			var req struct {
				ID     any    `json:"id"`
				Method string `json:"method"`
			}
			_ = json.Unmarshal(body, &req)
			var result any
			switch req.Method {
			case "initialize":
				result = map[string]any{
					"protocolVersion": "2025-03-26",
					"serverInfo":      map[string]any{"name": "ashby-mcp", "version": "1.0.0"},
					"capabilities":    map[string]any{"tools": map[string]any{}},
				}
			case "tools/list":
				result = map[string]any{
					"tools": []map[string]any{
						{
							"name":        "search_candidates",
							"description": "Search candidates",
							"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
							"annotations": map[string]any{"readOnlyHint": true},
						},
					},
				}
			default:
				result = map[string]any{}
			}
			payload, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewReader(payload)),
			}, nil
		}),
	}

	srv, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer,
		ID:   "ashby-test",
		Properties: map[string]any{
			"label":     "Ashby",
			"preset":    "ashby",
			"transport": "streamablehttp",
			"url":       "https://mcp.ashbyhq.com/mcp",
			"enabled":   true,
			"auth":      map[string]any{"type": "oauth2"},
		},
	})
	if err != nil {
		t.Fatalf("put mcpserver: %v", err)
	}

	startOut, err := ds.StartMCPOAuth(ctx, substrate.ActorPerson, srv.ID)
	if err != nil {
		t.Fatalf("StartMCPOAuth: %v", err)
	}
	parsedAuth, err := url.Parse(startOut.AuthorizeURL)
	if err != nil {
		t.Fatalf("parse authorizeURL: %v", err)
	}
	if _, err := enginetest.ConfirmOAuth(ctx, ds.svc, ds, parsedAuth.Query().Get("state"), "auth-code-xyz"); err != nil {
		t.Fatalf("confirm MCP OAuth: %v", err)
	}

	updated, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: srv.ID})
	if err != nil {
		t.Fatalf("reload mcpserver: %v", err)
	}
	if got := propString(updated, "url"); got != "https://mcp.ashbyhq.com/mcp/v1" {
		t.Fatalf("aligned stored url = %q, want https://mcp.ashbyhq.com/mcp/v1", got)
	}
	if session, _ := updated.Props["oauthSession"].(map[string]any); session["grantId"] == nil {
		t.Fatal("OAuth consent is missing its grant id")
	}
	if got := propString(updated, "status"); got != mcpStatusConnected {
		t.Fatalf("status = %q, want %q (lastError=%q)", got, mcpStatusConnected, propString(updated, "lastError"))
	}
	if len(mcpPaths) == 0 {
		t.Fatal("expected post-OAuth discovery request to hit /mcp/v1")
	}
	for _, p := range mcpPaths {
		if p != "https://mcp.ashbyhq.com/mcp/v1" {
			t.Fatalf("unexpected MCP call target %q; should have used /mcp/v1", p)
		}
	}

	// Pre-fix Notion-style row with root PRM resource keeps its /mcp path intact.
	notionSrv, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer,
		ID:   "srv-notion",
		Properties: map[string]any{
			"label":     "Notion",
			"preset":    "notion",
			"url":       "https://mcp.notion.com/mcp",
			"transport": "streamablehttp",
			"enabled":   true,
			"auth":      map[string]any{"type": "oauth2"},
		},
	})
	if err != nil {
		t.Fatalf("put notion mcpserver: %v", err)
	}
	if _, err := ds.patchMCPOAuthSystem(ctx, &erow{Kind: vocabulary.KindLLMMCPServer, ID: notionSrv.ID, Version: notionSrv.Version}, map[string]any{
		"oauthSession": map[string]any{
			"resource":  "https://mcp.notion.com",
			"expiresAt": "2099-01-01T00:00:00Z",
		},
		"oauthAccessToken": "notion-tok-123",
	}); err != nil {
		t.Fatalf("patch notion oauth: %v", err)
	}
	notionRow, err := ds.loadRowDB(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: notionSrv.ID})
	if err != nil {
		t.Fatalf("load notion mcpserver: %v", err)
	}
	cfg, _, err := ds.buildMCPClientConfig(ctx, notionRow, ds.svc.mcpHTTPClient)
	if err != nil {
		t.Fatalf("buildMCPClientConfig(notion): %v", err)
	}
	if cfg.URL != "https://mcp.notion.com/mcp" {
		t.Fatalf("notion cfg.URL = %q, want https://mcp.notion.com/mcp", cfg.URL)
	}
}

func TestAgentPatchToolsFromDB(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := context.Background()

	if _, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: typeProvider,
		ID:   "openai",
		Properties: map[string]any{
			"wire":   "openai",
			"apiKey": "sk-test-toolsfrom",
		},
	}); err != nil {
		t.Fatalf("put provider: %v", err)
	}

	pkg := testdb.Repository(t) + "/crew"
	agentID := pkg + "/helper"
	if _, err := ds.ApplyVocabularyDocuments(ctx, substrate.ActorPerson, []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "helper", map[string]any{
			"description": "Helper agent",
			"prompt":      "Help.",
			"provider":    "openai",
			"model":       "gpt-5",
			"toolsFrom":   []any{map[string]any{"functions": "*"}},
		}),
	}); err != nil {
		t.Fatalf("declare agent: %v", err)
	}

	rec, err := ds.Get(ctx, kindAgent, agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}
	v1 := rec.Version

	// Grant read-only access to an MCP server while preserving {functions: "*"}.
	patched, err := ds.Patch(ctx, substrate.ActorPerson, kindAgent, agentID, substrate.PatchInput{
		Properties: map[string]any{
			"toolsFrom": []any{
				map[string]any{"functions": "*"},
				map[string]any{"mcp": "demo", "effect": []any{"read"}},
			},
		},
		IfVersion: &v1,
	})
	if err != nil {
		t.Fatalf("patch toolsFrom add mcp: %v", err)
	}
	ag, err := ds.registry().ResolveAgent(agentID)
	if err != nil {
		t.Fatalf("resolve agent: %v", err)
	}
	if len(ag.ToolsFrom) != 1 || ag.ToolsFrom[0] != "*" {
		t.Fatalf("ToolsFrom = %v, want [*]", ag.ToolsFrom)
	}
	if len(ag.MCPFrom) != 1 || ag.MCPFrom[0].MCP != "demo" || len(ag.MCPFrom[0].Effect) != 1 || ag.MCPFrom[0].Effect[0] != "read" {
		t.Fatalf("MCPFrom = %+v, want [{MCP: demo, Effect: [read]}]", ag.MCPFrom)
	}

	// Stale IfVersion conflicts instead of clobbering.
	if _, err := ds.Patch(ctx, substrate.ActorPerson, kindAgent, agentID, substrate.PatchInput{
		Properties: map[string]any{
			"toolsFrom": []any{map[string]any{"functions": "*"}},
		},
		IfVersion: &v1,
	}); !errors.Is(err, substrate.ErrConflict) {
		t.Fatalf("stale IfVersion err = %v, want ErrConflict", err)
	}

	// Invalid toolsFrom entry (naming both functions and mcp) fails validation.
	v2 := patched.Version
	if _, err := ds.Patch(ctx, substrate.ActorPerson, kindAgent, agentID, substrate.PatchInput{
		Properties: map[string]any{
			"toolsFrom": []any{map[string]any{"functions": "*", "mcp": "*"}},
		},
		IfVersion: &v2,
	}); !errors.Is(err, substrate.ErrValidation) {
		t.Fatalf("invalid toolsFrom err = %v, want ErrValidation", err)
	}

	// Switch from read-only to full server policy, then revoke back to functions only.
	if patched, err = ds.Patch(ctx, substrate.ActorPerson, kindAgent, agentID, substrate.PatchInput{
		Properties: map[string]any{
			"toolsFrom": []any{
				map[string]any{"functions": "*"},
				map[string]any{"mcp": "demo"},
			},
		},
		IfVersion: &v2,
	}); err != nil {
		t.Fatalf("patch toolsFrom full policy: %v", err)
	}
	ag, err = ds.registry().ResolveAgent(agentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ag.MCPFrom) != 1 || len(ag.MCPFrom[0].Effect) != 0 {
		t.Fatalf("MCPFrom after clearing effect = %+v", ag.MCPFrom)
	}

	v3 := patched.Version
	if _, err := ds.Patch(ctx, substrate.ActorPerson, kindAgent, agentID, substrate.PatchInput{
		Properties: map[string]any{
			"toolsFrom": []any{map[string]any{"functions": "*"}},
		},
		IfVersion: &v3,
	}); err != nil {
		t.Fatalf("patch toolsFrom revoke mcp: %v", err)
	}
	ag, err = ds.registry().ResolveAgent(agentID)
	if err != nil {
		t.Fatal(err)
	}
	if len(ag.MCPFrom) != 0 || len(ag.ToolsFrom) != 1 || ag.ToolsFrom[0] != "*" {
		t.Fatalf("after revoke: ToolsFrom=%v MCPFrom=%+v", ag.ToolsFrom, ag.MCPFrom)
	}
}

func TestMossReceivesConnectedMCPToolsDB(t *testing.T) {
	ds := openInternalDataset(t)
	ctx := context.Background()

	srv, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer,
		ID:   "srv-linear-moss",
		Properties: map[string]any{
			"label":      "Linear",
			"preset":     "linear",
			"toolPrefix": "linear",
			"url":        "https://mcp.linear.app/mcp",
			"transport":  "streamablehttp",
			"enabled":    true,
			"auth":       map[string]any{"type": "oauth2"},
			"policy": map[string]any{
				"mode":              "readonly",
				"trustReadOnlyHint": true,
				"allowedTools":      []any{"list_*"},
			},
		},
	})
	if err != nil {
		t.Fatalf("put mcpserver: %v", err)
	}
	if err := ds.patchTestMCPServer(ctx, eref{Kind: vocabulary.KindLLMMCPServer, ID: srv.ID}, map[string]any{
		"status": mcpStatusConnected,
		"discoveredTools": []any{
			map[string]any{
				"name":         "list_issues",
				"description":  "List issues",
				"readOnlyHint": true,
			},
			map[string]any{
				"name":            "create_issue",
				"description":     "Create an issue",
				"destructiveHint": false,
			},
		},
	}); err != nil {
		t.Fatalf("mark mcpserver connected: %v", err)
	}

	moss, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/moss")
	if err != nil {
		t.Fatalf("resolve moss: %v", err)
	}
	if len(moss.MCPFrom) != 1 || moss.MCPFrom[0].MCP != "*" {
		t.Fatalf("moss MCPFrom = %+v, want [{MCP: *}]", moss.MCPFrom)
	}
	loop := &agentLoop{
		ds:     ds,
		ag:     moss,
		byName: map[string]agentTool{},
	}
	if err := loop.addMCPTools(ctx); err != nil {
		t.Fatalf("moss addMCPTools: %v", err)
	}
	if _, ok := loop.byName["mcp_linear_list_issues"]; !ok {
		t.Fatalf("expected moss to receive mcp_linear_list_issues; got keys=%v", sortedMapKeys(loop.byName))
	}
	if _, ok := loop.byName["mcp_linear_create_issue"]; ok {
		t.Fatalf("did not expect moss to expose blocked create_issue under readonly policy")
	}

	secretary, err := ds.registry().ResolveAgent("substrate.reamde.dev/assistant/secretary")
	if err != nil {
		t.Fatalf("resolve secretary: %v", err)
	}
	if len(secretary.MCPFrom) != 1 || secretary.MCPFrom[0].MCP != "*" || len(secretary.MCPFrom[0].Effect) != 1 || secretary.MCPFrom[0].Effect[0] != "read" {
		t.Fatalf("secretary MCPFrom = %+v, want [{MCP: *, Effect: [read]}]", secretary.MCPFrom)
	}
}

func sortedMapKeys(m map[string]agentTool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestMCPApprovalCannotChangeDestination(t *testing.T) {
	for field, value := range map[string]string{"url": "https://changed.example.com/mcp", "authToken": "another-account"} {
		t.Run(field, func(t *testing.T) {
			checkMCPApprovalTarget(t, field, value)
		})
	}
}

func checkMCPApprovalTarget(t *testing.T, field, value string) {
	t.Helper()
	ds, fake, calls := provisionMCPAgent(t)
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{name: "mcp_demo_create_issue", args: `{"title":"Bug"}`}}},
		fakeTurn{content: "Waiting for approval."}, fakeTurn{content: "Connection changed."},
	)
	ctx := t.Context()
	res, err := ds.CallAgent(ctx, mcpTestPackage+"/helper", "create an issue")
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("expected one approval, got %d", len(held))
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{field: value})
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approval refused after a destination change", func() bool {
		return approvalRow(t, ds, held[0].ID).States[propApprovalState] == approvalFailed
	})
	if calls.Load() != 0 || !strings.Contains(propString(approvalRow(t, ds, held[0].ID), "error"), "target or policy changed") {
		t.Fatalf("approved call reached a changed target or failed for the wrong reason, calls=%d", calls.Load())
	}
}

func TestMCPApprovalKeepsTruncatedOutput(t *testing.T) {
	ds, fake, _ := provisionMCPAgent(t)
	const agent = mcpTestPackage + "/helper"
	mustPatchInternal(t, ds, kindAgent, agent, map[string]any{"budgets": map[string]any{"maxToolResultBytes": 1024}})
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "demo", map[string]any{"label": strings.Repeat("large", 410)})
	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{name: "mcp_demo_create_issue", args: `{"title":"Bug"}`}}},
		fakeTurn{content: "Waiting for approval."}, fakeTurn{content: "Truncated."},
	)
	res, err := ds.CallAgent(t.Context(), agent, "create an issue")
	if err != nil {
		t.Fatal(err)
	}
	held := approvalsOf(t, ds, res.Thread)
	if len(held) != 1 {
		t.Fatalf("expected one approval, got %d", len(held))
	}
	if err := decideApproval(t, ds, substrate.ActorPerson, held[0].ID, approvalApproved); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "approved call with bounded output", func() bool {
		_, props := threadStatusOf(t, ds, res.Thread)
		return props[propThreadLastReply] == "Truncated."
	})
	output, _ := approvalRow(t, ds, held[0].ID).Props["output"].(map[string]any)
	requests := fake.requestsOf("mcp")
	if output["truncated"] != true || !strings.Contains(toolJSON(requests[len(requests)-1]["messages"]), "tool-result cap") {
		t.Fatalf("approval lost its bounded result: %+v", output)
	}
}

func openOAuthServer(t *testing.T) *dataset {
	t.Helper()
	svc, err := OpenForTest(t, context.Background(), MigratedDSN(t), WithDataRoot(t.TempDir()), WithKindsFS(SeedKinds), WithCredentialKey(TestCredentialKey))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	ds, err := enginetest.OAuthRepository(svc, testdb.Repository(t))
	if err != nil {
		t.Fatal(err)
	}
	return ds.(*dataset)
}
