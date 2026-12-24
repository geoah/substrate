package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

var tooLargeText = regexp.MustCompile(`This one takes 546\d KiB, and 3071 KiB fit\. The largest: MORE\.md \(2730 KiB\), README\.md \(2730 KiB\)\.`)

// The diff is one line a file, but the broker needs both complete versions to
// validate the base and reconstruct the approved review. The largest file a
// draft may change fits. What does not fit is refused by the names and sizes of
// its files, before the draft is frozen.
func TestBrokerLargeFileRoundTrip(t *testing.T) {
	// 16 bytes a line, so just under agentgithub.MaxFileBytes.
	text := strings.Repeat("0123456789abcde\n", agentgithub.MaxFileBytes/16-1)
	for _, tc := range []struct {
		name  string
		files []string
		fits  bool
	}{{"the largest file", []string{"README.md"}, true}, {"two of them", []string{"README.md", "MORE.md"}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newWorktreeFixture(t, true, ".")
			for _, name := range tc.files {
				if err := os.WriteFile(filepath.Join(f.remote, name), []byte(text+"base\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			runTestGit(t, f.remote, "add", ".")
			runTestGit(t, f.remote, "commit", "-m", "large source")
			f.baseSHA = runTestGit(t, f.remote, "rev-parse", "HEAD")
			scope := strings.Repeat("a", 64)
			cp := f.open(scope)
			before, after := "base\n", "next\n"
			for _, name := range tc.files {
				raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Replace: &before, Content: &after})
				if err != nil {
					t.Fatal(err)
				}
				cp = raw.(checkpoint)
			}
			cp = f.check(scope, cp)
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
				if code != 200 || len(body) > mcp.DefaultClientMaxBytes || json.Unmarshal(body, &res) != nil || len(res.Result.Content) != 1 {
					t.Fatalf("%s: status %d, bytes %d", op, code, len(body))
				}
				msg := res.Result.Content[0].Text
				if !tc.fits {
					if !res.Result.IsError || !tooLargeText.MatchString(msg) {
						t.Fatalf("oversized: %.300s", msg)
					}
					w, err := f.store.load(scope)
					if err != nil || w.PublishIntent != "" || w.PublishAttempts != 0 || !w.Verified {
						t.Fatal("oversized response froze or lost the draft")
					}
					return
				}
				var payload struct{ GithubDelta agentgithub.Delta }
				if res.Result.IsError || len(msg) <= mcp.MaxResultTextLen || json.Unmarshal([]byte(msg), &payload) != nil {
					t.Fatalf("%s: %.150s", op, msg)
				}
				if got, err := payload.GithubDelta.Review(); err != nil || got != review {
					t.Fatalf("%s: review changed: %v", op, err)
				}
			}
		})
	}
}
