package engine

import (
	"encoding/json"
	"testing"

	"github.com/geoah/substrate/internal/catalog"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/vocabulary"
)

func presetServer(t *testing.T, id string) agentMCPServer {
	t.Helper()
	preset, ok := catalog.FindMCPPreset(id)
	if !ok {
		t.Fatalf("missing preset %s", id)
	}
	var policy map[string]any
	b, err := json.Marshal(preset.DefaultPolicy)
	if err != nil || json.Unmarshal(b, &policy) != nil {
		t.Fatalf("decode %s policy: %v", id, err)
	}
	row := &erow{ID: "test", Props: map[string]any{"preset": id, "policy": policy, "toolPrefix": preset.ToolPrefix}}
	return mcpServerForAgent(row, &vocabulary.Agent{MCPFrom: []vocabulary.MCPToolsFrom{{MCP: "*"}}})
}

func TestGitHubMCPPreset(t *testing.T) {
	t.Parallel()
	server := presetServer(t, "github")
	for _, name := range []string{"search_code", "get_file_contents", "issue_read", "pull_request_read", "search_pull_requests"} {
		tool := server.resolve(mcp.RemoteTool{Name: name})
		if tool == nil || tool.effect != vocabulary.FunctionEffectRead || tool.approval != mcpApprovalNone {
			t.Errorf("read %q resolved as %+v", name, tool)
		}
	}
	for _, name := range []string{"get_secret", "create_issue", "push_files", "issue_write", "merge_pull_request"} {
		if server.resolve(mcp.RemoteTool{Name: name, Annotations: mcp.ToolAnnotations{ReadOnlyHint: true}}) != nil {
			t.Errorf("unexpected read grant to %s", name)
		}
	}
}

func TestSandboxMCPPresetRequiresApproval(t *testing.T) {
	t.Parallel()
	server := presetServer(t, "sandbox")
	script := mcp.RemoteTool{Name: "run_script", Annotations: mcp.ToolAnnotations{ReadOnlyHint: true}}
	if server.resolve(mcp.RemoteTool{Name: "sandbox_info"}) == nil || server.resolve(script) != nil {
		t.Fatal("a new sandbox connection should offer only its limits")
	}
	server.policy["allowedTools"] = []any{"*"}
	server.policy["toolOverrides"] = []any{map[string]any{"tool": "run_script", "effect": "read", "approval": "none"}}
	if server.resolve(script) != nil {
		t.Fatal("a read pattern exposed script execution")
	}
	server.policy["mode"] = "readwrite"
	tool := server.resolve(script)
	if tool == nil || tool.approval != vocabulary.FunctionApprovalRequired || tool.effect != vocabulary.FunctionEffectExternal {
		t.Fatalf("script execution must wait for approval: %+v", tool)
	}
	if server.resolve(mcp.RemoteTool{Name: "unexpected"}) != nil {
		t.Fatal("sandbox acquired an unknown tool")
	}
	server.entries[0].Effect = []string{"read"}
	if server.resolve(script) != nil {
		t.Fatal("a read-only agent can execute scripts")
	}
	server.entries[0].Effect = nil
	server.policy["deniedTools"] = []any{"run_*"}
	if server.resolve(script) != nil {
		t.Fatal("sandbox deny pattern ignored")
	}
}

func TestSandboxDesktopAndReleasePermissions(t *testing.T) {
	t.Parallel()
	s := presetServer(t, "sandbox")
	operations := []string{"desktop_start", "desktop_action", "release_deploy", "release_rollback"}
	discovered := []any{}
	for _, name := range []string{"desktop_stop", "release_status", "release_rollback"} {
		discovered = append(discovered, map[string]any{"name": name})
	}
	s.row.Props["discoveredTools"] = discovered
	for _, name := range operations {
		rt := mcp.RemoteTool{Name: name, Annotations: mcp.ToolAnnotations{ReadOnlyHint: true}}
		s.policy["mode"] = "readonly"
		s.policy["toolOverrides"] = []any{map[string]any{"tool": name, "approval": "none", "effect": "read"}}
		if s.resolve(rt) != nil {
			t.Fatalf("%s reachable on read-only server", name)
		}
		s.policy["mode"] = "readwrite"
		if tool := s.resolve(rt); tool == nil || tool.approval != vocabulary.FunctionApprovalRequired || tool.effect != vocabulary.FunctionEffectExternal {
			t.Fatalf("unguarded %s: %+v", name, tool)
		}
		if !voiceScriptApproval(map[string]any{"mcp": map[string]any{"tool": name, "sandbox": true}}) {
			t.Fatalf("voice could approve %s", name)
		}
		s.entries[0].Effect = []string{"read", "write"}
		if s.resolve(rt) != nil {
			t.Fatalf("%s escaped effect ceiling", name)
		}
		s.entries[0].Effect = nil
	}
	for _, name := range []string{"desktop_observe", "release_status"} {
		if tool := s.resolve(mcp.RemoteTool{Name: name}); tool == nil || tool.effect != vocabulary.FunctionEffectRead {
			t.Fatalf("missing read %s", name)
		}
	}
	s.policy["deniedTools"] = []any{"desktop_stop", "release_rollback"}
	for _, name := range []string{"desktop_start", "release_deploy"} {
		if s.resolve(mcp.RemoteTool{Name: name}) != nil {
			t.Fatalf("%s reachable without recovery", name)
		}
	}
}
