//go:build unix

package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

// Kill a real worker process with no defers at dispatch and after it
// exports a verified delta. The broker receipt is simulated. Recovery
// must not dispatch the command or the publication a second time.
func TestWorktreeProcessCrash(t *testing.T) {
	scope := strings.Repeat("a", 64)
	if dir := os.Getenv("SUBSTRATE_WORKTREE_CRASH_DIR"); dir != "" {
		f := &worktreeFixture{
			t: t, dir: dir, configPath: filepath.Join(dir, "project.json"),
			image: "sha256:" + strings.Repeat("c", 64), now: time.Now().UTC(),
		}
		f.restart()
		raw, err := os.ReadFile(filepath.Join(dir, "args.json"))
		if err != nil {
			t.Fatal(err)
		}
		var a workspaceArgs
		if err = json.Unmarshal(raw, &a); err != nil {
			t.Fatal(err)
		}
		die := func(mark string) {
			if err := os.WriteFile(filepath.Join(dir, "marker"), []byte(mark), 0o600); err != nil {
				t.Fatal(err)
			}
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				t.Fatal(err)
			}
			if err := self.Kill(); err != nil {
				t.Fatal(err)
			}
			// The signal can land after Kill returns.
			time.Sleep(time.Minute)
		}
		switch os.Getenv("SUBSTRATE_WORKTREE_CRASH_PHASE") {
		case "dispatch":
			f.execFn = func(context.Context, string, string, bool) (result, error) {
				w, err := f.store.load(scope)
				if err != nil || w.Executions != 1 || w.Phase != "checking" || w.Revision != a.Revision+1 {
					t.Fatal("missing durable receipt", err)
				}
				die("dispatch")
				return result{}, context.Canceled
			}
			_, err = f.call(scope, "workspace_exec", workspaceArgs{Task: a.Task, Revision: a.Revision, Command: "pwd", Image: f.image})
		case "publish":
			var raw any
			raw, err = f.call(scope, "workspace_publish", a)
			if err != nil {
				t.Fatal(err)
			}
			d := raw.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta)
			if d.Revision != a.Revision || d.Task != a.Task || !d.Verified {
				t.Fatal("wrong delta")
			}
			die("publish")
		}
		t.Fatalf("expected hard termination: %v", err)
	}
	f := newWorktreeFixture(t, true, ".")
	cp := f.edit(scope, f.open(scope), "README.md", "reviewed\n")
	cp = f.check(scope, cp)
	crash := func(phase string, a workspaceArgs) {
		t.Helper()
		b, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.dir, "args.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := f.store.disk.Close(); err != nil {
			t.Fatal(err)
		}
		f.store = nil
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestWorktreeProcessCrash$")
		cmd.Env = append(os.Environ(), "SUBSTRATE_WORKTREE_CRASH_DIR="+f.dir, "SUBSTRATE_WORKTREE_CRASH_PHASE="+phase)
		out, err := cmd.CombinedOutput()
		var ex *exec.ExitError
		ok := errors.As(err, &ex)
		if !ok || ex.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
			t.Fatalf("missing hard stop: %v %s", err, out)
		}
		mark, err := os.ReadFile(filepath.Join(f.dir, "marker"))
		if err != nil || string(mark) != phase {
			t.Fatalf("wrong marker %s", mark)
		}
		t.Log("confirmed SIGKILL at", phase)
		f.restart()
	}
	crash("dispatch", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	reply, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	got := reply.(map[string]any)["checkpoint"].(checkpoint)
	if got.Verified || got.Phase != "interrupted" || got.Executions != 1 || got.Checks != 1 || got.Edits != 1 || got.Revision != cp.Revision+1 {
		t.Fatalf("wrong recovery %+v", got)
	}
	cp = f.check(scope, got)
	raw, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatal(err)
	}
	a := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: raw.(map[string]any)["chunk"].(string), Title: "Update notes", Body: "Checked"}
	crash("publish", a)
	if _, err = f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md", Content: strPtr("other")}); err == nil {
		t.Fatal("ambiguous publish unlocked")
	}
	// The base may move on meanwhile. The same request goes out again as it was.
	runTestGit(t, f.remote, "commit", "--allow-empty", "-m", "Advance")
	again, err := f.call(scope, "workspace_publish", a)
	if err != nil || again.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta).Revision != cp.Revision {
		t.Fatalf("the pending publication became %+v, %v", again, err)
	}
	receipt, err := f.call(scope, "workspace_ci", a)
	if err != nil {
		t.Fatal(err)
	}
	frozen := receipt.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta)
	if frozen.Revision != cp.Revision || frozen.Task != cp.Task || !frozen.Verified {
		t.Fatal("lost frozen revision")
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
		t.Fatalf("duplicate publication %v %v", prior, err)
	}
	w, err := f.store.load(scope)
	if err != nil || w.PublishAttempts != 2 || w.Edits != 1 {
		t.Fatalf("duplicate effect %+v %v", w, err)
	}
}
