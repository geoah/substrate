package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/mcp"
)

// Every tool says what it is called and how a call reads, whichever arguments
// the worker's configuration makes required, and no words are left over.
func TestEveryWorkToolDeclaresATitleAndALine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cloud.json")
	raw, err := json.Marshal(cloudTarget{CLI: "/cli", ConfigDirectory: "/config", Configuration: "agent", Account: "build@example.org", Project: "work-project"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cloud, err := cloudTool(path)
	if err != nil {
		t.Fatal(err)
	}
	all := append([]mcp.Tool{cloud}, workerTools("isolated", nil)...)
	all = append(all, (&sourceSeed{}).toolsForAgent()...)
	for _, worktree := range []*worktreeConfig{nil, {}, {FetchBeforeOpen: true}, {Actor: &actorConfig{}}} {
		for _, directory := range []string{"", "docs"} {
			s := &workspaceStore{config: project{SourceDirectory: directory, Worktree: worktree, AllowExec: true, AllowPullRequests: true}}
			all = append(all, s.tools()...)
		}
	}
	worded := map[string]bool{}
	for _, tool := range all {
		worded[tool.Name] = true
		if tool.Title == "" || tool.Line == nil {
			t.Errorf("%s has no title or no line", tool.Name)
			continue
		}
		if err := tool.Line.Check(tool.Input); err != nil {
			t.Errorf("%s: %v", tool.Name, err)
		}
	}
	for name := range mcp.WorkerTools {
		if !worded[name] && !strings.HasPrefix(name, "desktop_") {
			t.Errorf("%s has words and is no tool", name)
		}
	}
}
