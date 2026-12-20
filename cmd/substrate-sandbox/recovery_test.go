package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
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
	if _, err = f.call(scope, "workspace_publish", a); err != nil {
		t.Fatal(err)
	}
	f.restart()
	// GitHub accepted the change but the response was lost. Only the
	// original task's CI receipt may reconcile the locked patch.
	if _, err = f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md", Content: strPtr("other")}); err == nil {
		t.Fatal("ambiguous publish unlocked")
	}
	runTestGit(t, f.remote, "commit", "--allow-empty", "-m", "Advance during publication")
	if _, err = f.call(scope, "workspace_publish", a); err == nil || !strings.Contains(err.Error(), "workspace_ci") {
		t.Fatalf("re-issued stale dispatch: %v", err)
	}
	if _, err = f.call(scope, "workspace_ci", a); err != nil {
		t.Fatal(err)
	}
	a.PullRequest = &agentgithub.PullRequest{Number: 11, Branch: "substrate/" + cp.Task, State: "open", Commit: strings.Repeat("b", 40)}
	for range 2 {
		if _, err = f.call(scope, "workspace_confirm", a); err != nil {
			t.Fatal(err)
		}
	}
	f.restart()
	prior, err := f.call(scope, "workspace_publish", a)
	if err != nil || prior.(*agentgithub.PullRequest).Number != 11 {
		t.Fatalf("repeated publication: %v %v", prior, err)
	}
	a.PullRequest.Number = 12
	if _, err = f.call(scope, "workspace_confirm", a); err == nil {
		t.Fatal("switched PRs")
	}
}

func TestWorktreeMovedBaseStopsBeforePublishing(t *testing.T) {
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
	runTestGit(t, f.remote, "commit", "--allow-empty", "-m", "New base")
	if _, err = f.call(scope, "workspace_publish", args); err == nil || !strings.Contains(err.Error(), "base changed") {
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
}
