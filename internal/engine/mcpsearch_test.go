package engine

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/vocabulary"
)

func TestMCPSearchPagingAndEviction(t *testing.T) {
	t.Parallel()
	loop := &agentLoop{byName: map[string]agentTool{mcpSearchBuiltin: {builtin: vocabulary.AgentToolQuery}}}
	var catalog []*resolvedMCPTool
	for i := range vocabulary.MaxAgentMCPTools + mcpSearchPage {
		name := fmt.Sprintf("list_%02d", i)
		catalog = append(catalog, &resolvedMCPTool{
			wireName: mcpToolName("demo", name), remoteName: name, effect: vocabulary.FunctionEffectRead,
		})
	}
	loop.addMCPSearch(catalog, []string{"demo"}, map[string]bool{mcpSearchBuiltin: true})
	helper := mcpSearchBuiltin + "_2"
	if loop.byName[mcpSearchBuiltin].builtin != vocabulary.AgentToolQuery || loop.byName[helper].builtin != mcpSearchBuiltin || loop.toolConcurrentSafe(helper) {
		t.Fatalf("shadowed alias or concurrent search: %v", loop.byName)
	}
	for offset := 0; offset < len(catalog); offset += mcpSearchPage {
		old := loop.byName
		out, ok := loop.mcpSearch.search(map[string]any{"query": "*", "offset": offset})
		var page struct {
			Tools      []struct{ Name string }
			NextOffset int
		}
		if !ok || json.Unmarshal([]byte(out), &page) != nil || len(page.Tools) != mcpSearchPage {
			t.Fatalf("page at %d = %s", offset, out)
		}
		next := offset + mcpSearchPage
		if next == len(catalog) {
			next = 0
		}
		if next != page.NextOffset {
			t.Fatalf("nextOffset = %d, want %d", page.NextOffset, next)
		}
		loop.publishMCPSelection()
		for i, item := range page.Tools {
			if old[item.Name].mcp != nil || loop.byName[item.Name].mcp != catalog[offset+i] {
				t.Fatalf("wrong selection for %s at %d", item.Name, offset+i)
			}
		}
	}
	if len(loop.defs) != vocabulary.MaxAgentMCPTools+1 || loop.byName[catalog[0].wireName].mcp != nil {
		t.Fatalf("selection after eviction = %v", loop.defs)
	}
	if !loop.removableRead(0, catalog[0].wireName) {
		t.Fatal("evicting a tool pinned its old read results in context")
	}
	for range 2 {
		if out, ok := loop.mcpSearch.search(map[string]any{"query": catalog[0].wireName}); !ok {
			t.Fatal(out)
		}
	}
	loop.publishMCPSelection()
	if len(loop.defs) != vocabulary.MaxAgentMCPTools+1 || loop.byName[catalog[0].wireName].mcp != catalog[0] || loop.byName[catalog[mcpSearchPage+1].wireName].mcp == nil {
		t.Fatal("reselecting an evicted name should evict exactly one older tool")
	}
}

func TestMCPSearchRankingAndValidation(t *testing.T) {
	t.Parallel()
	exact := &resolvedMCPTool{wireName: "mcp_git_issue", remoteName: "issue", serverLabel: "Source", description: "Join tickets"}
	partial := &resolvedMCPTool{wireName: "mcp_git_list_issues", remoteName: "list_issues"}
	description := &resolvedMCPTool{wireName: "mcp_git_comment", description: "Comment on an issue"}
	search := &mcpToolSearch{catalog: []*resolvedMCPTool{description, partial, exact}}
	if got := search.matches("issue"); !slices.Equal(got, []*resolvedMCPTool{exact, partial, description}) {
		t.Fatalf("unexpected order %v", got)
	}
	for _, args := range []map[string]any{
		nil,
		{"query": " "},
		{"query": 27},
		{"query": strings.Repeat("x", 257)},
		{"query": "*", "offset": -1},
		{"query": "*", "offset": 0.2},
		{"query": "*", "offset": "1"},
	} {
		if out, ok := search.search(args); ok || search.dirty {
			t.Fatalf("search for %v = %q, %v", args, out, ok)
		}
	}
	if out, ok := search.search(map[string]any{"query": "SOURCE Tickets"}); !ok || !slices.Equal(search.selected, []*resolvedMCPTool{exact}) {
		t.Fatalf("mixed search = %s", out)
	}
}

func TestMCPDiscoveryRequiresMatchingGrant(t *testing.T) {
	t.Parallel()
	row := &erow{ID: "demo", Props: map[string]any{"policy": map[string]any{"mode": "readwrite"}}}
	agent := &vocabulary.Agent{MCPFrom: []vocabulary.MCPToolsFrom{
		{MCP: "different"},
		{MCP: "demo", Effect: []string{"read"}},
		{MCP: "demo", Tools: []string{"create_issue"}},
	}}
	server := mcpServerForAgent(row, agent)
	if tool := server.resolve(mcp.RemoteTool{Name: "forbidden"}); tool != nil {
		t.Fatalf("visible without a matching grant: %v", tool)
	}
	tool := server.resolve(mcp.RemoteTool{Name: "create_issue"})
	if tool == nil || tool.approval != vocabulary.FunctionApprovalRequired {
		t.Fatalf("missing approval on grant from second matching selector: %v", tool)
	}
}

func TestSandboxCardsIdentifyConnection(t *testing.T) {
	t.Parallel()
	loop := agentLoop{byName: map[string]agentTool{}}
	loop.mountMCPTools([]*resolvedMCPTool{
		{sandbox: true, wireName: "mcp_work_workspace_run", serverID: "build", description: "Run"},
		{sandbox: true, wireName: "mcp_work_workspace_source", serverID: "research", description: "Read"},
		{sandbox: true, wireName: "mcp_work_workspace_source_2", serverID: "build", description: "Read"},
	})
	for i, want := range []string{"build", "research", "build"} {
		if got := loop.defs[i].Description; !strings.Contains(got, fmt.Sprintf("%q", want)) {
			t.Fatalf("%s omits %s", got, want)
		}
	}
}

func TestMCPSearchStartsWithSelectedSandbox(t *testing.T) {
	t.Parallel()
	var catalog []*resolvedMCPTool
	for i := range vocabulary.MaxAgentMCPTools + 1 {
		catalog = append(catalog, &resolvedMCPTool{wireName: fmt.Sprintf("list_%02d", i), serverID: "mail"})
	}
	for _, name := range []string{"workspace_status", "workspace_preflight", "workspace_open"} {
		catalog = append(catalog, &resolvedMCPTool{
			wireName: mcpToolName("code", name), remoteName: name, serverID: "dev",
			sandbox: true, registered: true,
		})
	}
	catalog = append(catalog,
		&resolvedMCPTool{wireName: "other", serverID: "other", sandbox: true, registered: true},
		&resolvedMCPTool{wireName: "unmanaged", serverID: "dev", sandbox: true},
		&resolvedMCPTool{wireName: "ordinary", serverID: "dev", registered: true})
	for _, env := range []string{"", noSandbox, "unknown", "dev"} {
		l := agentLoop{in: agentInvocation{environment: env}, byName: map[string]agentTool{}}
		l.addMCPSearch(catalog, []string{"mail", "code"}, map[string]bool{})
		if env != "dev" {
			if len(l.defs) != 1 || len(l.mcpSearch.selected) != 0 {
				t.Fatalf("%q inherited a selection", env)
			}
			continue
		}
		if len(l.defs) != 4 || len(l.mcpSearch.selected) != 3 || l.byName["mcp_code_workspace_status"].mcp == nil ||
			l.byName["mcp_code_workspace_preflight"].mcp == nil || l.byName["mcp_code_workspace_open"].mcp == nil {
			t.Fatalf("first turn did not expose exactly the selected worker: %v", l.defs)
		}
		if _, ok := l.mcpSearch.search(map[string]any{"query": "workspace_open"}); !ok {
			t.Fatal("could not rediscover an existing tool")
		}
		l.publishMCPSelection()
		if len(l.defs) != 4 || len(l.byName) != 4 {
			t.Fatal("search duplicated a preloaded tool")
		}
	}
}
