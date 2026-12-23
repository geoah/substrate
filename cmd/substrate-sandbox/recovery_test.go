package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
	"github.com/geoah/substrate/internal/mcp"
)

func TestWorktreeRecoveryBeforeAndAfterDispatch(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	cp := f.edit(scope, f.open(scope), "README.md", "reviewed\n")
	cp = f.check(scope, cp)
	// Lose the result after a real dispatch. A new worker has only the
	// checkpoint written before entering the runner.
	dispatched := 0
	f.execFn = func(context.Context, string, string, bool) (result, error) {
		dispatched++
		w, err := f.store.load(scope)
		if err != nil || w.Executions != 1 || w.Phase != "checking" || w.Revision != cp.Revision+1 {
			t.Fatalf("missing dispatch receipt: %v %v", w, err)
		}
		return result{}, context.Canceled
	}
	if _, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "pwd", Image: f.image}); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost dispatch: %v", err)
	}
	revision := cp.Revision + 1
	f.lastCmd = ""
	f.restart()
	f.store.config.Profile = &repositoryProfile{MaxExecutions: 1}
	r, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	cp = r.(map[string]any)["checkpoint"].(checkpoint)
	if cp.Verified || cp.Phase != "interrupted" || cp.Executions != 1 || cp.Checks != 1 || cp.Edits != 1 || cp.Revision != revision || f.lastCmd != "" || dispatched != 1 {
		t.Fatalf("wrong recovery %+v", cp)
	}
	if _, err = f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "pwd", Image: f.image}); err == nil || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("execution budget reset: %v", err)
	}
	f.execFn = nil
	cp = f.check(scope, cp)
	raw, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatal(err)
	}
	a := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: raw.(map[string]any)["chunk"].(string), Title: "Update notes", Body: "Checked"}
	first, err := f.call(scope, "workspace_publish", a)
	if err != nil {
		t.Fatal(err)
	}
	f.restart()
	// GitHub accepted the change but the response was lost. Only the
	// original task's CI receipt may reconcile the locked patch.
	if _, err = f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md", Content: strPtr("other")}); err == nil {
		t.Fatal("ambiguous publish unlocked")
	}
	// The base may move on meanwhile: the same request goes out again as it was.
	runTestGit(t, f.remote, "commit", "--allow-empty", "-m", "Advance during publication")
	if again, err := f.call(scope, "workspace_publish", a); err != nil || !reflect.DeepEqual(again, first) {
		t.Fatalf("the pending publication became %+v, %v", again, err)
	}
	// Whoever asks for it again may word it anew. The patch stays the same.
	a.Title, a.Body = "docs: update notes", "Checked again"
	if again, err := f.call(scope, "workspace_publish", a); err != nil || !reflect.DeepEqual(again, first) {
		t.Fatalf("in other words the pending publication became %+v, %v", again, err)
	}
	runTestGit(t, f.remote, "reset", "--hard", "HEAD~1")
	runTestGit(t, f.remote, "commit", "--amend", "--allow-empty", "-m", "Rewritten during publication")
	if _, err = f.call(scope, "workspace_publish", a); err == nil || !strings.Contains(err.Error(), "workspace_ci") {
		t.Fatalf("re-issued stale dispatch: %v", err)
	}
	receipt, err := f.call(scope, "workspace_ci", a)
	if err != nil {
		t.Fatal(err)
	}
	frozen := receipt.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta)
	if frozen.Revision != cp.Revision || frozen.Task != cp.Task || !frozen.Verified {
		t.Fatal("lost frozen publication")
	}
	a.PullRequest = &agentgithub.PullRequest{Number: 11, Branch: "substrate/" + cp.Task, State: "open", Commit: strings.Repeat("b", 40)}
	for range 2 {
		if _, err = f.call(scope, "workspace_confirm", a); err != nil {
			t.Fatal(err)
		}
	}
	f.restart()
	// The pull request has the revision. Its words are the server's to change,
	// and the note says what is so where no server does.
	for retitle, note := range map[bool]string{false: "Pass retitle=true to change them.", true: "no GitHub account publishes for this sandbox."} {
		a.Retitle = retitle
		prior, err := f.call(scope, "workspace_publish", a)
		if err != nil {
			t.Fatal(err)
		}
		if got := prior.(publishReceipt); got.PullRequest != *a.PullRequest || got.PublishedBase != cp.SHA || !strings.HasSuffix(got.Note, note) {
			t.Fatalf("repeated publication, retitle %t: %+v", retitle, got)
		}
	}
	a.PullRequest.Number = 12
	if _, err = f.call(scope, "workspace_confirm", a); err == nil {
		t.Fatal("switched PRs")
	}
}

// A busy base branch moves on between the check, the request and its approval.
func TestWorktreePublishesATestedDraftWhenItsBaseMovedOn(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("c", 64)
	cp := f.edit(scope, f.open(scope), "README.md", "pending\n")
	cp = f.check(scope, cp)
	args := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Title: "Edit", Body: "Checked"}
	diff, err := f.call(scope, "workspace_diff", args)
	if err != nil {
		t.Fatal(err)
	}
	args.Review = diff.(map[string]any)["chunk"].(string)
	runTestGit(t, f.remote, "commit", "--allow-empty", "-m", "One")
	f.advance("src/app.go", "package src\n")
	raw, err := f.call(scope, "workspace_publish", args)
	if err != nil {
		t.Fatal(err)
	}
	delta := raw.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta)
	if delta.SHA != f.baseSHA || !delta.Verified || delta.Revision != cp.Revision || delta.BaseUpdate != nil || string(delta.Changed["README.md"].Data) != "pending\n" {
		t.Fatalf("the draft was submitted as %+v", delta)
	}
	if w, err := f.store.load(scope); err != nil || w.PublishIntent == "" || w.PublishAttempts != 1 || w.Revision != cp.Revision {
		t.Fatalf("wrong checkpoint %+v, %v", w.checkpoint, err)
	}
}

func TestWorktreeRewrittenBaseStopsBeforePublishing(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("c", 64)
	cp := f.edit(scope, f.open(scope), "README.md", "pending\n")
	cp = f.check(scope, cp)
	args := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Title: "Edit", Body: "Checked"}
	diff, err := f.call(scope, "workspace_diff", args)
	if err != nil {
		t.Fatal(err)
	}
	args.Review = diff.(map[string]any)["chunk"].(string)
	runTestGit(t, f.remote, "commit", "--amend", "--allow-empty", "-m", "Rewritten")
	if _, err = f.call(scope, "workspace_publish", args); err == nil || !strings.Contains(err.Error(), "was rewritten and no longer has the draft's commit") {
		t.Fatalf("accepted old review: %v", err)
	}
	f.restart()
	w, err := f.store.load(scope)
	if err != nil || w.Verified || w.PublishIntent != "" || w.PublishAttempts != 0 || w.Revision != cp.Revision+1 {
		t.Fatalf("wrong checkpoint %v %v", w, err)
	}
	if _, err = f.call(scope, "workspace_publish", args); !errors.Is(err, errStale) {
		t.Fatal("stale approval accepted")
	}
	data, err := os.ReadFile(filepath.Join(f.store.worktreePath(scope), "README.md"))
	if err != nil || string(data) != "pending\n" {
		t.Fatal("draft lost")
	}
	// The draft cannot follow a rewritten branch, but its patch can be saved.
	head := runTestGit(t, f.remote, "rev-parse", "HEAD")
	if _, err = f.call(scope, "workspace_edit", workspaceArgs{Task: w.Task, Revision: w.Revision, RefreshBase: head}); err == nil || !strings.Contains(err.Error(), "history diverged") {
		t.Fatalf("refreshed onto a rewritten branch: %v", err)
	}
	if diff, err = f.call(scope, "workspace_diff", workspaceArgs{Task: w.Task, Revision: w.Revision}); err != nil || !strings.Contains(diff.(map[string]any)["chunk"].(string), "pending") {
		t.Fatalf("the patch is lost: %v, %v", diff, err)
	}
	if _, err = f.store.baseSince(t.Context(), strings.Repeat("0", 40)); err == nil || !strings.Contains(err.Error(), "cannot compare") {
		t.Fatalf("compared a commit that nobody has: %v", err)
	}
}

// GitHub refuses a branch that starts with a workflow file no branch has now.
func TestWorktreeWantsARefreshWhenWorkflowsChangedOnTheBase(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("c", 64)
	ready := func(cp checkpoint) workspaceArgs {
		t.Helper()
		cp = f.check(scope, cp)
		args := workspaceArgs{Task: cp.Task, Revision: cp.Revision}
		diff, err := f.call(scope, "workspace_diff", args)
		if err != nil {
			t.Fatal(err)
		}
		args.Review, args.Title, args.Body = diff.(map[string]any)["chunk"].(string), "Edit", "Checked"
		return args
	}
	args := ready(f.edit(scope, f.open(scope), "README.md", "pending\n"))
	head := f.advance(".github/workflows/ci.yml", "name: newer\n")
	if _, err := f.call(scope, "workspace_publish", args); err == nil || !strings.Contains(err.Error(), "workflow files changed") {
		t.Fatalf("submitted a branch that GitHub refuses: %v", err)
	}
	w, err := f.store.load(scope)
	if err != nil || !w.Verified || w.Revision != args.Revision || w.PublishIntent != "" || w.PublishAttempts != 0 {
		t.Fatalf("the refusal changed the draft: %+v, %v", w.checkpoint, err)
	}

	raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: args.Task, Revision: args.Revision, RefreshBase: head})
	if err != nil {
		t.Fatal(err)
	}
	args = ready(raw.(checkpoint))
	if _, err = f.call(scope, "workspace_publish", args); err != nil {
		t.Fatal(err)
	}
	// What was sent already goes out again as it was, and a pull request has
	// its branch.
	f.advance(".github/workflows/ci.yml", "name: newest\n")
	if _, err = f.call(scope, "workspace_publish", args); err != nil {
		t.Fatalf("the pending publication: %v", err)
	}
	pr := &agentgithub.PullRequest{Number: 11, Branch: "substrate/" + args.Task, State: "open", Commit: strings.Repeat("b", 40)}
	if raw, err = f.call(scope, "workspace_confirm", workspaceArgs{Task: args.Task, Revision: args.Revision, PullRequest: pr}); err != nil {
		t.Fatal(err)
	}
	args = ready(f.edit(scope, raw.(checkpoint), "README.md", "again\n"))
	if _, err = f.call(scope, "workspace_publish", args); err != nil {
		t.Fatalf("the update of an open pull request: %v", err)
	}
}

func TestResumeThroughMCPAfterLongLogs(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("b", 64)
	cp := f.open(scope)
	for _, char := range []string{"x", "<"} {
		t.Run(char, func(t *testing.T) {
			log := strings.Repeat(char, agentguest.MaxOutput)
			w, err := f.store.load(scope)
			if err != nil {
				t.Fatal(err)
			}
			w.LastExec = &result{Output: log}
			w.LastCheck = &result{ExitCode: 1, Output: log}
			if err = f.store.save(scope, w); err != nil {
				t.Fatal(err)
			}
			f.restart()
			// Exercise the actual server. A generic MCP summary wraps the
			// checkpoint under "answer", breaking callers that need its revision.
			server := mcp.NewToolServer("worker", "1", f.store.tools())
			request := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"workspace_status","arguments":{"_scope":"` + scope + `"}}}`)
			code, body := server.Handle(t.Context(), nil, request, "")
			var reply struct {
				Result struct {
					Content []struct{ Text string }
					IsError bool
				}
			}
			if code != http.StatusOK || json.Unmarshal(body, &reply) != nil || reply.Result.IsError || len(reply.Result.Content) != 1 {
				t.Fatalf("status RPC failed (HTTP %d)", code)
			}
			var status struct {
				Checkpoint          checkpoint
				LastCheck, LastExec result
			}
			if err := json.Unmarshal([]byte(reply.Result.Content[0].Text), &status); err != nil {
				t.Fatal(err)
			}
			if status.Checkpoint.Task != cp.Task || status.Checkpoint.Revision != cp.Revision || status.LastCheck.ExitCode != 1 {
				t.Fatal("missing resume checkpoint or exit status")
			}
			for _, out := range []result{status.LastExec, status.LastCheck} {
				if char == "x" && (out.Output != log || out.Truncated) {
					t.Fatal("lost a log that fits")
				}
				if char == "<" && (!out.Truncated || len(out.Output) == 0 || len(out.Output) >= len(log)) {
					t.Fatal("oversized encoded log was not visibly bounded")
				}
			}
			saved, err := f.store.load(scope)
			if err != nil || saved.LastCheck.Output != log || saved.LastExec.Output != log {
				t.Fatal("status modified stored logs")
			}
		})
	}
}
