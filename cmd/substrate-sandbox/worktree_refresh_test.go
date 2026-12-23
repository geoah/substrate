package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

func (f *worktreeFixture) advance(file, content string) string {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.remote, file), []byte(content), 0o600); err != nil {
		f.t.Fatal(err)
	}
	runTestGit(f.t, f.remote, "add", file)
	runTestGit(f.t, f.remote, "commit", "-m", "Advance base")
	return runTestGit(f.t, f.remote, "rev-parse", "HEAD")
}

func TestWorktreeRefreshPublishedConflict(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	call := func(name string, a workspaceArgs) any {
		t.Helper()
		a.Task, a.Revision = cp.Task, cp.Revision
		raw, err := f.call(scope, "workspace_"+name, a)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return raw
	}
	reject := func(name string, a workspaceArgs) {
		t.Helper()
		a.Task, a.Revision = cp.Task, cp.Revision
		if _, err := f.call(scope, "workspace_"+name, a); err == nil {
			t.Fatalf("accepted invalid %s", name)
		}
	}
	diff := func(previous bool) string {
		t.Helper()
		return call("diff", workspaceArgs{Previous: previous}).(map[string]any)["chunk"].(string)
	}
	publish := func(review string) workspaceArgs {
		return workspaceArgs{Review: review, Title: "Change notes", Body: "Tests passed"}
	}
	cp = f.edit(scope, cp, "README.md", "draft notes\n")
	cp = f.edit(scope, cp, "extra.txt", "new file\n")
	cp = call("edit", workspaceArgs{Path: "src/app.go", Delete: true}).(checkpoint)
	cp = f.check(scope, cp)
	first := publish(diff(false))
	call("publish", first)
	head := strings.Repeat("b", 40)
	pr := &agentgithub.PullRequest{Number: 11, Branch: "substrate/" + cp.Task, State: "open", Commit: head}
	cp = call("confirm", workspaceArgs{PullRequest: pr}).(checkpoint)
	original := cp
	base := f.advance("README.md", "upstream notes\n")
	reject("edit", workspaceArgs{RefreshBase: base, Delete: true})
	reject("edit", workspaceArgs{RefreshBase: strings.Repeat("0", 40)})
	if diff(false) != first.Review {
		t.Fatal("failed refresh lost original patch")
	}
	cp = call("edit", workspaceArgs{RefreshBase: base}).(checkpoint)
	if cp.Task != original.Task || cp.PR.Number != 11 || cp.SHA != base || cp.Revision != original.Revision+1 || cp.Verified || cp.OutputDigest != "" || cp.Checks != original.Checks || cp.PublishAttempts != original.PublishAttempts || !slices.Equal(cp.Conflicts, []string{"README.md"}) {
		t.Fatalf("wrong refresh checkpoint %+v", cp)
	}
	f.restart()
	if diff(true) != first.Review {
		t.Fatal("cannot recover prior patch")
	}
	if got := call("read", workspaceArgs{Path: "README.md"}).(map[string]any)["chunk"]; got != "upstream notes\n" {
		t.Fatalf("overwrote upstream: %v", got)
	}
	if got := call("read", workspaceArgs{Path: "extra.txt"}).(map[string]any)["chunk"]; got != "new file\n" {
		t.Fatal("lost addition")
	}
	reject("read", workspaceArgs{Path: "src/app.go"})
	reject("edit", workspaceArgs{Path: "extra.txt", KeepBase: true})
	reject("check", workspaceArgs{Command: f.store.config.Check, Image: f.image})
	reject("publish", first)
	if got := call("ci", workspaceArgs{}).(map[string]any)["sha"]; got != original.SHA {
		t.Fatal("read CI against an unpublished base")
	}
	cp = f.edit(scope, cp, "README.md", "upstream notes\ndraft notes\n")
	reject("diff", workspaceArgs{Previous: true})
	cp = f.check(scope, cp)
	reject("publish", first)
	approved := publish(diff(false))
	if !strings.Contains(approved.Review, head) || !strings.Contains(approved.Review, base) || !strings.Contains(approved.Review, `+ "draft notes"`) {
		t.Fatalf("missing refreshed review pins %s", approved.Review)
	}
	res := call("publish", approved).(mcp.LargeResult).Value.(map[string]any)
	delta := res["githubDelta"].(agentgithub.Delta)
	if res["expectedHead"] != head || delta.BaseUpdate == nil || delta.BaseUpdate.PreviousBase != original.SHA || delta.BaseUpdate.Number != 11 || delta.BaseUpdate.Head != head || delta.SHA != base || !delta.Verified {
		t.Fatal("wrong merge proposal")
	}
	f.restart()
	newer := f.advance("README.md", "later\n")
	reject("edit", workspaceArgs{RefreshBase: newer})
	receipt := call("ci", workspaceArgs{}).(mcp.LargeResult).Value.(map[string]any)
	frozen := receipt["githubDelta"].(agentgithub.Delta)
	if frozen.SHA != base || frozen.BaseUpdate == nil || frozen.BaseUpdate.Head != head {
		t.Fatal("lost frozen merge")
	}
	pr.Commit = strings.Repeat("c", 40)
	cp = call("confirm", workspaceArgs{PullRequest: pr}).(checkpoint)
	if got := call("publish", approved).(publishReceipt); got.Commit != pr.Commit || got.PublishedBase != base {
		t.Fatalf("replayed update: %+v", got)
	}
	cp = call("edit", workspaceArgs{RefreshBase: newer}).(checkpoint)
	cp = call("edit", workspaceArgs{Path: "README.md", KeepBase: true}).(checkpoint)
	cp = f.check(scope, cp)
	if len(cp.Conflicts) != 0 || !strings.Contains(diff(false), pr.Commit) || strings.Contains(diff(false), `+ "draft notes"`) {
		t.Fatal("explicit upstream resolution failed")
	}
	call("close", workspaceArgs{})
	for _, slot := range []string{scope, scope + alternateSuffix} {
		if _, err := os.Stat(f.store.worktreePath(slot)); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("leaked checkout")
		}
	}
}

func TestRefreshRefusesUnsafePathAndKeepsScopedDraft(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, "src")
	scope := strings.Repeat("e", 64)
	cp := f.edit(scope, f.open(scope), "src/app.go", "package draft\n")
	cp = f.check(scope, cp)
	name := filepath.Join(f.remote, "src", "app.go")
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../README.md", name); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.remote, "commit", "-am", "Change file type")
	sha := runTestGit(t, f.remote, "rev-parse", "HEAD")
	if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, RefreshBase: sha}); err == nil {
		t.Fatal("replayed through symlink")
	}
	f.restart()
	w, err := f.store.load(scope)
	if err != nil || w.SHA != cp.SHA || w.Revision != cp.Revision || !w.Verified {
		t.Fatal("lost previous verified draft")
	}
	d, err := f.store.worktreeDelta(t.Context(), scope, w)
	if err != nil || string(d.Changed["src/app.go"].Data) != "package draft\n" {
		t.Fatal("lost draft bytes")
	}
}

func TestRefreshUnpublishedDraftThenExpiry(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, "src")
	scope := strings.Repeat("8", 64)
	cp := f.edit(scope, f.open(scope), "src/app.go", "package draft\n")
	cp = f.check(scope, cp)
	base := f.advance("README.md", "upstream\n")
	args := workspaceArgs{Task: cp.Task, Revision: cp.Revision, RefreshBase: base}
	raw, err := f.call(scope, "workspace_edit", args)
	if err != nil {
		t.Fatal(err)
	}
	next := raw.(checkpoint)
	if next.Verified || next.PR != nil || len(next.Conflicts) != 0 || next.SHA != base || next.Task != cp.Task || !next.ExpiresAt.Equal(cp.ExpiresAt) {
		t.Fatalf("wrong unpublished refresh: %+v", next)
	}
	if _, err = f.call(scope, "workspace_edit", args); !errors.Is(err, errStale) {
		t.Fatalf("accepted stale revision: %v", err)
	}
	f.restart()
	next = f.check(scope, next)
	w, err := f.store.load(scope)
	if err != nil || w == nil {
		t.Fatal("lost refreshed workspace")
	}
	delta, err := f.store.worktreeDelta(t.Context(), scope, w)
	if err != nil || delta.BaseUpdate != nil || string(delta.Changed["src/app.go"].Data) != "package draft\n" {
		t.Fatal("wrong unsubmitted change")
	}
	// Emulate a remote rewinding to the earlier commit. The worker must
	// neither select it nor invalidate the successfully checked draft.
	runTestGit(t, f.remote, "reset", "--hard", cp.SHA)
	if _, err = f.call(scope, "workspace_edit", workspaceArgs{Task: next.Task, Revision: next.Revision, RefreshBase: cp.SHA}); err == nil || !strings.Contains(err.Error(), "diverged") {
		t.Fatalf("wrong base error: %v", err)
	}
	w, err = f.store.load(scope)
	if err != nil || w.SHA != base || !w.Verified || w.Revision != next.Revision {
		t.Fatal("failed refresh changed the active checkout")
	}
	f.now = next.ExpiresAt
	if n, e := f.store.sweep(); e != nil || n != 0 {
		t.Fatalf("sweep: %d %v", n, e)
	}
	if _, err := os.Stat(f.store.worktreePath(scope + alternateSuffix)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired alternate checkout leaked")
	}
}
