package main

import (
	"errors"
	"fmt"
	"testing"
)

// at is a call with the revision that the agent has seen.
func (f *guestFixture) at(scope string, cp checkpoint, name string, a workspaceArgs) (any, error) {
	a.Task, a.Revision = cp.Task, cp.Revision
	if name == "workspace_check" {
		a.Command, a.Image = f.store.config.Check, f.store.image
	}
	return f.call(scope, name, a)
}

func revisionOf(raw any) int {
	switch raw := raw.(type) {
	case checkpoint:
		return raw.Revision
	case editedDraft:
		return raw.Revision
	default:
		return plainAnswer(raw)["revision"].(int)
	}
}

func TestACallMayNameAnEarlierRevision(t *testing.T) {
	t.Parallel()
	f := newGuestFixture(t, ".", preparation{Command: preparedTools})
	f.room(1)
	f.look()
	scope := scopeOf(0)
	seen := f.opened(scope)
	now := seen.Revision
	do := func(name string, a workspaceArgs) any {
		t.Helper()
		raw, err := f.at(scope, seen, name, a)
		if err != nil {
			t.Fatalf("%s at revision %d of %d: %v", name, seen.Revision, now, err)
		}
		return raw
	}
	next := func(name string, a workspaceArgs) {
		t.Helper()
		now++
		if got := revisionOf(do(name, a)); got != now {
			t.Fatalf("%s answered revision %d, and the draft has %d", name, got, now)
		}
	}
	stale := func(cp checkpoint, name string, a workspaceArgs) {
		t.Helper()
		if _, err := f.at(scope, cp, name, a); !errors.Is(err, errStale) {
			t.Fatalf("%s at revision %d of %d: %v", name, cp.Revision, now, err)
		}
	}

	// Calls of one turn, none of which changes a file.
	next("workspace_exec", workspaceArgs{Command: "cat src/app.go"})
	next("workspace_exec", workspaceArgs{Command: "echo gone >> src/app.go"})
	next("workspace_check", workspaceArgs{})
	next("workspace_checkpoint", workspaceArgs{Completed: "c", Next: "n", Evidence: "e"})
	next("workspace_exec", workspaceArgs{Command: "true", Keep: true})
	next("workspace_exec", workspaceArgs{Command: "true", Background: true})
	for _, name := range []string{"workspace_exec", "workspace_check"} {
		if _, err := f.at(scope, seen, name, workspaceArgs{Command: "true"}); err != nil && err.Error() != "check in progress. Wait for it, or stop it with workspace_cancel" {
			t.Fatalf("%s beside a run: %v", name, err)
		} else if err == nil {
			now++ // The run was over.
		}
		waitFor(t, func() bool { return !f.running(scope) })
	}
	do("workspace_read", workspaceArgs{Path: "src/app.go"})
	do("workspace_search", workspaceArgs{Query: "package"})
	for _, name := range []string{"workspace_diff", "workspace_publish", "workspace_confirm", "workspace_cancel", "workspace_close"} {
		stale(seen, name, workspaceArgs{Title: "feat: a", Body: "b"})
	}
	for _, revision := range []int{seen.Revision - 1, now + 1} {
		stale(checkpoint{Task: seen.Task, Revision: revision}, "workspace_read", workspaceArgs{Path: "src/app.go"})
	}
	stale(checkpoint{Task: "other", Revision: now}, "workspace_read", workspaceArgs{Path: "src/app.go"})

	// Another program goes by the same record.
	f.restart()
	f.room(1)
	next("workspace_exec", workspaceArgs{Command: "true"})

	// Whatever changes a file ends that.
	for name, change := range map[string]func(){
		"an edit": func() { next("workspace_edit", workspaceArgs{Path: "note.txt", Content: new("one\n")}) },
		"a command that keeps": func() {
			next("workspace_exec", workspaceArgs{Command: fmt.Sprintf("echo %d >> note.txt", now), Keep: true})
		},
		"a new base": func() {
			sha := f.commit(map[string]string{"other.txt": fmt.Sprintf("%d\n", now)})
			f.look()
			next("workspace_edit", workspaceArgs{RefreshBase: sha})
		},
	} {
		before := seen
		change()
		stale(before, "workspace_read", workspaceArgs{Path: "src/app.go"})
		stale(before, "workspace_exec", workspaceArgs{Command: "true"})
		seen.Revision = now
		next("workspace_exec", workspaceArgs{Command: "true"})
		do("workspace_read", workspaceArgs{Path: "src/app.go"})
		stale(before, "workspace_read", workspaceArgs{Path: "src/app.go"})
		if t.Failed() {
			t.Fatalf("after %s", name)
		}
		seen.Revision = now
	}

	// An edit that no longer fits is refused for that.
	next("workspace_exec", workspaceArgs{Command: "true"})
	if _, err := f.at(scope, seen, "workspace_edit", workspaceArgs{Path: "src/app.go", Replace: new("no such line"), Content: new("x")}); err == nil || err.Error() != "replace must occur exactly once" {
		t.Fatalf("an edit without its place: %v", err)
	}
}

// A run that waits in line changes no file either.
func TestALineKeepsTheFiles(t *testing.T) {
	t.Parallel()
	f, busy := lineFixture(t)
	scope := scopeOf(0)
	seen := f.opened(scope)
	cp := seen
	f.enqueue(scope, &cp, "true")
	if _, err := f.at(scope, seen, "workspace_read", workspaceArgs{Path: "src/app.go"}); err != nil {
		t.Fatalf("a read beside a run in line: %v", err)
	}
	busy.end()
	waitFor(t, func() bool { return !f.running(scope) })
	raw, err := f.at(scope, seen, "workspace_exec", workspaceArgs{Command: "true"})
	if err != nil || revisionOf(raw) != cp.Revision+1 {
		t.Fatalf("a command after a run in line: %v, %v", raw, err)
	}
}

// The record of an earlier program says nothing of the files.
func TestARecordWithoutTheRevisionOfItsFiles(t *testing.T) {
	t.Parallel()
	f := workspaceFixture(t)
	first := f.open()
	note := first
	note.Completed, note.Next, note.Evidence = "c", "n", "e"
	f.call("checkpoint", note)
	f.call("read", first)
	w, err := f.store.load(first.Scope)
	if err != nil {
		t.Fatal(err)
	}
	w.SameSince, w.SameUntil = 0, 0
	if err := f.store.save(first.Scope, w); err != nil {
		t.Fatal(err)
	}
	f.refuse("read", first)
	second := note
	second.Revision = w.Revision
	f.call("checkpoint", second)
	f.call("read", second)
	f.refuse("read", first)

	edit := second
	edit.Path, edit.Replace, edit.Content = "src/file", new("old"), new("new")
	f.call("edit", edit)
	f.refuse("read", second)
}

// The server asks this way whether a draft whose check a restart cut off still
// has the files that it knows, and then discards it.
func TestARunThatWasCutOffKeepsTheFiles(t *testing.T) {
	t.Parallel()
	f, _ := lineFixture(t)
	scope := scopeOf(5)
	f.restart()
	raw, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	now := plainAnswer(raw)["checkpoint"].(checkpoint)
	seen := now
	seen.Revision--
	if _, err := f.at(scope, seen, "workspace_read", workspaceArgs{}); err != nil {
		t.Fatalf("the files at revision %d of %d: %v", seen.Revision, now.Revision, err)
	}
	if _, err := f.at(scope, seen, "workspace_close", workspaceArgs{IdleOnly: true}); !errors.Is(err, errStale) {
		t.Fatalf("closed at an earlier revision: %v", err)
	}
	if _, err := f.at(scope, now, "workspace_close", workspaceArgs{IdleOnly: true}); err != nil {
		t.Fatal(err)
	}
}
