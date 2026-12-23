package engine

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/substrate"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestMCPEvidenceRunScopeAndRevocationDB(t *testing.T) {
	ds, _, _ := provisionMCPAgent(t)
	ctx := t.Context()
	const agent = mcpTestPackage + "/helper"
	mustPatchInternal(t, ds, kindAgent, agent, map[string]any{
		"budgets":   map[string]any{"maxToolResultBytes": 1024},
		"toolsFrom": []any{map[string]any{"mcp": "*", "effect": []any{"read"}}},
	})
	_, err := ds.Put(ctx, substrate.ActorPerson, substrate.PutInput{
		Kind: vocabulary.KindLLMMCPServer, ID: "other",
		Properties: map[string]any{
			"url": "https://other.example.test/mcp", "toolPrefix": "other",
			"auth": map[string]any{"type": "bearer"}, "authToken": "mcp-secret-token-xyz",
			"policy": map[string]any{"mode": "readonly", "allowedTools": []any{"list_issues"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ds.RefreshMCPServer(ctx, substrate.ActorPerson, "other"); err != nil {
		t.Fatal(err)
	}
	tr := ds.svc.mcpHTTPClient.Transport
	ds.svc.mcpHTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		resp, err := tr.RoundTrip(r)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			return nil, err
		}
		data := toolJSON([]map[string]any{{"id": 1, "title": r.URL.Host, "omit": strings.Repeat("z", 3100), "tail": "needle mcp-secret-token-xyz"}})
		raw := strings.ReplaceAll(string(body), `"ran list_issues token=mcp-secret-token-xyz"`, toolJSON(data))
		resp.Body = io.NopCloser(strings.NewReader(raw))
		return resp, nil
	})
	ag, err := ds.registry().ResolveAgent(agent)
	if err != nil {
		t.Fatal(err)
	}
	loop := &agentLoop{ag: ag, ds: ds}
	if err := loop.buildTools(ctx); err != nil {
		t.Fatal(err)
	}
	read := func(name string) string {
		t.Helper()
		out, ok := loop.dispatchMCPTool(ctx, &toolRun{}, loop.byName[name].mcp, nil)
		var head struct{ Handle, Reader string }
		if !ok || len(out) > 1024 || json.Unmarshal([]byte(out), &head) != nil || head.Handle == "" || head.Reader != mcpEvidenceBuiltin || strings.Contains(out, "needle") {
			t.Fatalf("preview for %s = %s", name, out)
		}
		if omitted := loop.evidence.omitted(out, false); !strings.Contains(omitted, head.Handle) || strings.Contains(omitted, "zzzz") {
			t.Fatalf("compacted preview = %s", omitted)
		}
		return head.Handle
	}
	left, right := read("mcp_demo_list_issues"), read("mcp_other_list_issues")
	loop.publishEvidenceReader()
	call := func(args map[string]any, wantOK bool) string {
		t.Helper()
		run := &toolRun{}
		run.call.Name = mcpEvidenceBuiltin
		run.call.Arguments = toolJSON(args)
		loop.prepareCall(run, 1)
		if run.settled {
			t.Fatalf("reader unavailable: %s", run.out)
		}
		out, ok := loop.dispatch(ctx, run)
		if ok != wantOK || len(out) > 1024 || strings.Contains(out, "mcp-secret-token-xyz") {
			t.Fatalf("page = %s, ok=%v", out, ok)
		}
		return out
	}
	if out := call(map[string]any{"handle": left, "find": "needle"}, true); !strings.Contains(out, "needle [redacted]") {
		t.Fatalf("missing scrubbed match %s", out)
	}
	query := map[string]any{"handle": left, "joinHandle": right, "key": "id", "fields": []string{"title"}}
	if out := call(query, true); !strings.Contains(out, "other.example.test") || !strings.Contains(out, "mcp.example.test") {
		t.Fatalf("join failed %s", out)
	}
	first := call(map[string]any{"handle": left}, true)
	env, _ := evidenceOutput(t, first)
	call(map[string]any{"handle": left, "cursor": env["nextCursor"]}, true)
	call(map[string]any{"handle": left, "cursor": env["nextCursor"], "find": "needle"}, false)
	call(map[string]any{"handle": right, "cursor": env["nextCursor"]}, false)
	sibling := &agentLoop{ag: ag, ds: ds, evidence: newMCPEvidence(nil)}
	if out, ok := sibling.readEvidence(ctx, query); ok || !strings.Contains(out, "expired") {
		t.Fatalf("another run read evidence: %s", out)
	}
	mustPatchInternal(t, ds, vocabulary.KindLLMMCPServer, "other", map[string]any{"authToken": "different"})
	if out := call(query, false); !strings.Contains(out, "permission changed") {
		t.Fatalf("changed join source: %s", out)
	}
	loop.evidence.remaining = 1
	if out := call(map[string]any{"handle": left}, false); !strings.Contains(out, "budget exhausted") {
		t.Fatalf("budget failure: %s", out)
	}
	loop.evidence.remaining = evidenceReadLimit
	mustPatchInternal(t, ds, kindAgent, agent, map[string]any{"toolsFrom": []any{map[string]any{"mcp": "other"}}})
	if out := call(map[string]any{"handle": left, "cursor": env["nextCursor"]}, false); !strings.Contains(out, "permission changed") {
		t.Fatalf("revoked cursor: %s", out)
	}
}
