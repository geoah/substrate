package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestMCPServerRefreshAndApprovalDBFlow(t *testing.T) {
	ds := openInternalDataset(t)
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

	const pkg = "mcptest.example.dev/mcp"
	docs := []map[string]any{
		vocabulary.PackageManifest(pkg, 0),
		vocabulary.AgentManifest(pkg, "helper", map[string]any{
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

	fake.script("mcp",
		fakeTurn{calls: []fakeCall{{name: "mcp_demo_list_issues", args: `{}`}}},
		fakeTurn{calls: []fakeCall{{name: "mcp_demo_create_issue", args: `{"title":"Bug"}`}}},
		fakeTurn{content: "Waiting for approval."},
		fakeTurn{content: "Issue created."},
	)

	res, err := ds.CallAgent(ctx, pkg+"/helper", "list and create")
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
