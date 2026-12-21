package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

// The diff is one line, but the broker needs both complete versions to
// validate the base and reconstruct the approved review.
func TestBrokerLargeFileRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name  string
		lines int
		fits  bool
	}{{"large", 21000, true}, {"oversized", 25000, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWorktreeFixture(t, true, ".")
			text := strings.Repeat("0123456789abcde\n", tc.lines)
			if err := os.WriteFile(filepath.Join(f.remote, "README.md"), []byte(text+"base\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			runTestGit(t, f.remote, "commit", "-am", "large source")
			f.baseSHA = runTestGit(t, f.remote, "rev-parse", "HEAD")
			scope := strings.Repeat("a", 64)
			cp := f.open(scope)
			before, after := "base\n", "next\n"
			raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md", Replace: &before, Content: &after})
			if err != nil {
				t.Fatal(err)
			}
			cp = f.check(scope, raw.(checkpoint))
			args := map[string]any{"_scope": scope, "task": cp.Task, "revision": cp.Revision}
			diff, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
			if err != nil {
				t.Fatal(err)
			}
			review := diff.(map[string]any)["chunk"].(string)
			server := mcp.NewToolServer("worker", "1", f.store.tools())
			for _, op := range []string{"workspace_publish", "workspace_ci"} {
				if op == "workspace_publish" {
					args["title"] = "Update docs"
					args["body"] = "Checked"
					args["review"] = review
				} else {
					delete(args, "title")
					delete(args, "body")
					delete(args, "review")
					args["includeReviews"] = true
				}
				req, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": op, "arguments": args}})
				if err != nil {
					t.Fatal(err)
				}
				code, body := server.Handle(t.Context(), nil, req, "")
				var res struct {
					Result struct {
						Content []struct{ Text string }
						IsError bool
					}
				}
				if code != 200 || len(body) > 1<<20 || json.Unmarshal(body, &res) != nil || len(res.Result.Content) != 1 {
					t.Fatalf("%s: status %d, bytes %d", op, code, len(body))
				}
				msg := res.Result.Content[0].Text
				if !tc.fits {
					if !res.Result.IsError || !strings.Contains(msg, "maximum MCP payload") {
						t.Fatalf("oversized: %.150s", msg)
					}
					w, err := f.store.load(scope)
					if err != nil || w.PublishIntent != "" || w.PublishAttempts != 0 || !w.Verified {
						t.Fatal("oversized response froze or lost the draft")
					}
					return
				}
				var payload struct{ GithubDelta agentgithub.Delta }
				if res.Result.IsError || len(msg) <= mcp.MaxLargeResult || json.Unmarshal([]byte(msg), &payload) != nil {
					t.Fatalf("%s: %.150s", op, msg)
				}
				if got, err := payload.GithubDelta.Review(); err != nil || got != review {
					t.Fatalf("%s: review changed: %v", op, err)
				}
			}
		})
	}
}
