package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestStaleRevisionNamesTheCurrentOne(t *testing.T) {
	t.Parallel()
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	opened := f.open(scope)
	cp := f.edit(scope, opened, "README.md", "first\n")

	// A second call with the revision that the first one used.
	content := "second\n"
	_, err := f.call(scope, "workspace_edit", workspaceArgs{Task: opened.Task, Revision: opened.Revision, Path: "README.md", Content: &content})
	want := fmt.Sprintf("call again with revision %d", cp.Revision)
	if !errors.Is(err, errStale) || !strings.Contains(err.Error(), want) {
		t.Fatalf("old revision: %v", err)
	}

	// Another task is told nothing about this draft.
	_, err = f.call(scope, "workspace_diff", workspaceArgs{Task: strings.Repeat("0", 32), Revision: opened.Revision})
	if err == nil || err.Error() != errStale.Error() {
		t.Fatalf("another task: %v", err)
	}

	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatal(err)
	}
	_, err = f.call(scope, "workspace_diff", workspaceArgs{Task: opened.Task, Revision: opened.Revision})
	if err == nil || err.Error() != errStale.Error() {
		t.Fatalf("closed draft: %v", err)
	}
}
