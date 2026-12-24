package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

// diff reads the whole review of a draft, and whether something runs on it.
func (f *worktreeFixture) diff(scope string, cp checkpoint) (review string, running bool) {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		f.t.Fatal(err)
	}
	page := raw.(map[string]any)
	return page["chunk"].(string), page["running"] == true
}

// A person may want the pull request without the check. The review that they
// approve says what the check came to, and what goes out says the same.
func TestADraftWhoseCheckHasNotPassedIsPublished(t *testing.T) {
	ends := func(exitCode int) func(*worktreeFixture, string, checkpoint) checkpoint {
		return func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			f.exitCode = exitCode
			raw, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image})
			if err != nil || raw.(map[string]any)["verified"] != false {
				f.t.Fatalf("the check answered %+v, %v", raw, err)
			}
			cp.Revision = raw.(map[string]any)["revision"].(int)
			return cp
		}
	}
	for name, c := range map[string]struct {
		check  func(f *worktreeFixture, scope string, cp checkpoint) checkpoint
		phase  string
		output string // what the check printed, if it ran to its end
	}{
		"never checked":              {check: func(_ *worktreeFixture, _ string, cp checkpoint) checkpoint { return cp }, phase: "edited"},
		"the check failed":           {check: ends(1), phase: "check failed", output: "ran: go test ./..."},
		"a limit stopped the check":  {check: ends(137), phase: "check interrupted"},
		"a signal stopped the check": {check: ends(-1), phase: "check interrupted"},
		"edited after the check": {check: func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			return f.edit(scope, f.check(scope, cp), "README.md", "two\n")
		}, phase: "edited"},
		"edited after it failed": {check: func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			return f.edit(scope, ends(1)(f, scope, cp), "README.md", "two\n")
		}, phase: "edited"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorktreeFixture(t, true, ".")
			scope := strings.Repeat("a", 64)
			cp := c.check(f, scope, f.edit(scope, f.open(scope), "README.md", "one\n"))
			want := ""
			if c.output != "" {
				want = digest([]byte(c.output))
			}
			if w, err := f.store.load(scope); err != nil || w.Phase != c.phase {
				t.Fatalf("the draft is at %+v, %v", w, err)
			}
			review, running := f.diff(scope, cp)
			if running || !strings.Contains(review, "\nVerified false\nCheck output SHA-256 "+want+"\n") {
				t.Fatalf("running %v, the review says %.300s", running, review)
			}
			a := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Update notes", Body: "Not checked"}
			forged := a
			forged.Review = strings.Replace(review, "Verified false", "Verified true", 1)
			if _, err := f.call(scope, "workspace_publish", forged); err == nil {
				t.Fatal("published on a review that calls the draft verified")
			}
			raw, err := f.call(scope, "workspace_publish", a)
			if err != nil {
				t.Fatal(err)
			}
			d := raw.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta)
			if d.Verified || d.OutputDigest != want || d.Revision != cp.Revision {
				t.Fatalf("published %+v", d)
			}
			// Its receipt is confirmed like any other, and the draft goes on.
			raw, err = f.call(scope, "workspace_ci", a)
			if err != nil || raw.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta).Verified {
				t.Fatalf("the pending publication is %+v, %v", raw, err)
			}
			a.PullRequest = &agentgithub.PullRequest{Number: 11, Branch: "substrate/" + cp.Task, State: "open", Commit: strings.Repeat("b", 40)}
			raw, err = f.call(scope, "workspace_confirm", a)
			if err != nil {
				t.Fatal(err)
			}
			f.exitCode = 0
			cp = f.check(scope, f.edit(scope, raw.(checkpoint), "README.md", "three\n"))
			a.Revision, a.PullRequest = cp.Revision, nil
			a.Review, _ = f.diff(scope, cp)
			raw, err = f.call(scope, "workspace_publish", a)
			if err != nil {
				t.Fatal(err)
			}
			next := raw.(mcp.LargeResult).Value.(map[string]any)
			if !next["githubDelta"].(agentgithub.Delta).Verified || next["expectedHead"] != strings.Repeat("b", 40) {
				t.Fatalf("the follow-up is %+v", next)
			}
		})
	}
}

// While something runs on a draft its review is not final and nothing is
// published. The diff says so, for whoever would ask to publish it.
func TestADraftIsNotPublishedWhileItsCheckRuns(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	cp := f.edit(scope, f.open(scope), "README.md", "one\n")
	beside := f.edit(other, f.open(other), "README.md", "two\n")
	started := make(chan struct{})
	f.execFn = func(ctx context.Context, _, _ string, _ bool) (result, error) {
		close(started)
		<-ctx.Done()
		return result{}, ctx.Err()
	}
	raw, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image, Background: true})
	if err != nil {
		t.Fatal(err)
	}
	cp.Revision = raw.(map[string]any)["revision"].(int)
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the check did not start")
	}
	if _, running := f.diff(other, beside); running {
		t.Error("another draft's check counts as this one's")
	}
	review, running := f.diff(scope, cp)
	if !running {
		t.Error("the diff does not say that a check runs")
	}
	a := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Update notes", Body: "Not checked"}
	if _, err := f.call(scope, "workspace_publish", a); err == nil || !strings.Contains(err.Error(), "workspace_cancel") {
		t.Fatalf("publishing under a running check answered %v", err)
	}
	if _, err := f.call(scope, "workspace_cancel", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatal(err)
	}
	if review, running = f.diff(scope, cp); running {
		t.Fatal("the canceled check still counts as running")
	}
	a.Review = review
	if _, err := f.call(scope, "workspace_publish", a); err != nil {
		t.Fatalf("after the check was canceled: %v", err)
	}
}
