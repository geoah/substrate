package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
)

type workspaceSource struct {
	fetches, attempts int
	task, sha         string
}

func (g *workspaceSource) Fetch(_ context.Context, sha string) (agentgithub.Files, error) {
	g.fetches++
	g.sha = sha
	return agentgithub.Files{"src/file": {Data: []byte("old line\n")}}, nil
}

func (g *workspaceSource) Publish(_ context.Context, task, sha string, original, files agentgithub.Files, title, body string) (agentgithub.PullRequest, error) {
	g.attempts++
	if g.task != "" && g.task != task || sha != g.sha || string(original["src/file"].Data) != "old line\n" || string(files["src/file"].Data) != "new line\n" || title != "Change" || body != "Tests passed" {
		return agentgithub.PullRequest{}, errors.New("unexpected publication")
	}
	if g.task == "" {
		g.task = task
		return agentgithub.PullRequest{}, context.DeadlineExceeded
	}
	return agentgithub.PullRequest{Number: 12, Branch: "substrate/" + task}, nil
}

type projectFixture struct {
	t     *testing.T
	store *workspaceStore
	path  string
	git   workspaceSource
	now   time.Time
	exit  int
}

func workspaceFixture(t *testing.T) *projectFixture {
	t.Helper()
	dir := t.TempDir()
	cfg := project{Directory: filepath.Join(dir, "state"), Repository: "team/project", Base: "main", TokenFile: filepath.Join(dir, "token"), Check: "make check", ArtifactPath: "app", AllowPullRequests: true}
	f := &projectFixture{t: t, path: filepath.Join(dir, "project.json"), now: time.Now().UTC()}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	t.Cleanup(func() { _ = f.store.disk.Close() })
	return f
}

func (f *projectFixture) restart() {
	f.t.Helper()
	if f.store != nil {
		_ = f.store.disk.Close()
	}
	store, err := openWorkspaces(f.path, "sha256:"+strings.Repeat("d", 64))
	if err != nil {
		f.t.Fatal(err)
	}
	f.store = store
	store.github = &f.git
	store.now = func() time.Time { return f.now }
	store.run = func(_ context.Context, image string, files agentgithub.Files, command, path string) (result, []byte, error) {
		if image != store.image || command != "make check" || path != "app" || files["src/file"].Data == nil {
			f.t.Fatal("wrong guest snapshot or build configuration")
		}
		return result{ExitCode: f.exit, Output: "test output"}, []byte("artifact"), nil
	}
}

func (f *projectFixture) call(name string, a workspaceArgs) any {
	f.t.Helper()
	out, err := f.store.call(f.t.Context(), "workspace_"+name, a)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return out
}

func (f *projectFixture) refuse(name string, a workspaceArgs) {
	f.t.Helper()
	if _, err := f.store.call(f.t.Context(), "workspace_"+name, a); err == nil {
		f.t.Fatalf("%s unexpectedly succeeded", name)
	}
}

func (f *projectFixture) open() workspaceArgs {
	f.t.Helper()
	a := workspaceArgs{Scope: strings.Repeat("1", 64), Repository: "team/project", Base: "main", SHA: strings.Repeat("a", 40), Goal: "Update text", Criteria: "Check output"}
	initial := f.git.fetches
	c := f.call("open", a).(checkpoint)
	if c.Task == "" || c.Revision != 1 || c.Task != f.call("open", a).(checkpoint).Task || f.git.fetches != initial+1 || f.git.sha != a.SHA {
		f.t.Fatal("opening did not pin one task")
	}
	return workspaceArgs{Scope: a.Scope, Task: c.Task, Revision: c.Revision, Command: f.store.config.Check, Image: f.store.image}
}

func TestWorkspaceRestartAndReviewedPublication(t *testing.T) {
	f := workspaceFixture(t)
	a := f.open()
	a.Path = "src/file"
	a.Replace = new("old")
	a.Content = new("new")
	f.call("edit", a)
	f.refuse("edit", a)
	a.Revision++
	a.Completed, a.Next, a.Evidence = "Changed text", "Run tests", "src/file"
	f.call("checkpoint", a)
	a.Revision++
	f.restart()
	cp := f.call("status", a).(map[string]any)["checkpoint"].(checkpoint)
	if cp.Evidence != a.Evidence || cp.Completed != a.Completed || cp.Next != a.Next || cp.Revision != a.Revision || cp.Task != a.Task || f.git.fetches != 1 {
		t.Fatalf("resume = %+v", cp)
	}
	if got := f.call("read", a).(map[string]any)["chunk"]; got != "new line\n" {
		t.Fatalf("saved edit = %q", got)
	}
	a.Title, a.Body = "Change", "Tests passed"
	f.refuse("publish", a)
	f.call("check", a)
	a.Revision++
	f.restart()
	w, err := f.store.load(a.Scope)
	if err != nil || !w.Verified || w.OutputDigest != digest([]byte("test output")) || string(w.Build) != "artifact" || w.Artifact != digest(w.Build) {
		t.Fatalf("proof = %+v %v", w, err)
	}
	a.Review = f.call("diff", a).(map[string]any)["chunk"].(string)
	for _, want := range []string{"team/project", f.git.sha, "substrate/" + a.Task, `- "old line"`, `+ "new line"`, w.OutputDigest} {
		if !strings.Contains(a.Review, want) {
			t.Fatalf("missing review detail %s: %q", want, a.Review)
		}
	}
	tamper := a
	tamper.Review = strings.Replace(a.Review, "new line", "other line", 1)
	f.refuse("publish", tamper)
	if f.git.attempts != 0 {
		t.Fatal("published before review")
	}
	if _, err := f.store.call(t.Context(), "workspace_publish", a); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("lost response = %v", err)
	}
	f.restart()
	f.refuse("edit", a)
	f.refuse("check", a)
	tamper = a
	tamper.Title = "Changed"
	f.refuse("publish", tamper)
	if f.git.attempts != 1 {
		t.Fatal("uncertain publication was replayed with a changed request")
	}
	f.call("publish", a)
	f.restart()
	f.call("publish", a)
	cp = f.call("status", a).(map[string]any)["checkpoint"].(checkpoint)
	if cp.PR == nil || cp.PR.Number != 12 || cp.PR.Branch != "substrate/"+a.Task || f.git.attempts != 2 || cp.PublishAttempts != 2 {
		t.Fatalf("reconciled = %+v, attempts=%d", cp, f.git.attempts)
	}
}

func TestWorkspaceCheckInvalidationAndExpiry(t *testing.T) {
	f := workspaceFixture(t)
	a := f.open()
	bad := a
	bad.Command = "different"
	f.refuse("check", bad)
	bad = a
	bad.Image = "unverified"
	f.refuse("check", bad)
	f.call("check", a)
	a.Revision++
	f.exit = 1
	f.call("check", a)
	a.Revision++
	w, err := f.store.load(a.Scope)
	if err != nil || w.Verified || len(w.Build) != 0 || w.Artifact != "" || w.LastCheck.ExitCode != 1 || w.Checks != 2 {
		t.Fatalf("failed check left stale proof: %+v, %v", w, err)
	}
	f.exit = 0
	f.call("check", a)
	a.Revision++
	a.Path = "new-file"
	a.Content = new("additional text")
	if cp := f.call("edit", a).(checkpoint); cp.Verified || cp.Artifact != "" || cp.OutputDigest != "" {
		t.Fatal("edit retained stale verification")
	}
	a.Revision++
	f.now = f.now.Add(taskLifetime)
	f.refuse("read", a)
	if n, err := f.store.sweep(); err != nil || n != 0 {
		t.Fatalf("expired snapshot retained: %d %v", n, err)
	}
	next := f.open()
	if next.Task == a.Task {
		t.Fatal("expired task id reused")
	}
}

func TestWorkspaceScopePathsAndPermissions(t *testing.T) {
	f := workspaceFixture(t)
	a := f.open()
	for _, scope := range []string{"", "../other", strings.Repeat("2", 64)} {
		bad := a
		bad.Scope = scope
		f.refuse("read", bad)
		f.refuse("close", bad)
	}
	for _, name := range []string{"../out", "/etc/hosts", "./unsafe", ".gIt/config", "src/file/nested", "src", "dir\\file", "bad\nname"} {
		bad := a
		bad.Path = name
		bad.Content = new("changed")
		f.refuse("edit", bad)
	}
	a.Path = "src/file"
	a.Content = new(strings.Repeat("x", maxScript+1))
	f.refuse("edit", a)
	if n, err := f.store.sweep(); err != nil || n != 1 {
		t.Fatalf("valid task count = %d %v", n, err)
	}
	w, err := f.store.load(a.Scope)
	if err != nil {
		t.Fatal(err)
	}
	w.Edits, w.Checks = maxEdits, maxChecks
	if err := f.store.save(a.Scope, w); err != nil {
		t.Fatal(err)
	}
	a.Content = new("new")
	f.refuse("edit", a)
	f.refuse("check", a)
	f.call("close", a)
	f.refuse("read", a)
	f.store.config.AllowPullRequests = false
	for _, tool := range f.store.tools() {
		if tool.Name == "workspace_publish" {
			t.Fatal("published tool offered with publishing disabled")
		}
	}
	if err := os.Chmod(f.store.config.Directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if s, err := openWorkspaces(f.path, f.store.image); err == nil {
		_ = s.disk.Close()
		t.Fatal("accepted shared directory")
	}
}

func TestWorkspaceGuestSnapshot(t *testing.T) {
	image := os.Getenv("SUBSTRATE_TEST_SANDBOX_WORKER_IMAGE")
	if !imageID.MatchString(image) {
		t.Skip("set SUBSTRATE_TEST_SANDBOX_WORKER_IMAGE for the local Docker test")
	}
	t.Setenv("SUBSTRATE_SANDBOX_WORKER_TOKEN", "test-only")
	files := agentgithub.Files{"src/input": {Data: []byte("artifact")}, "make-app": {Data: []byte("#!/bin/sh\ncat src/input > app\necho built\n"), Executable: true}}
	command := `set -eu
test "$(id -u)" = 65532
test ! -e .git
test ! -e /sys/class/net/eth0
test ! -S /var/run/docker.sock
test -z "${SUBSTRATE_SANDBOX_WORKER_TOKEN:-}"
test ! -e app
./make-app`
	for range 2 {
		out, build, err := runSnapshot(t.Context(), image, files, command, "app")
		if err != nil || out.ExitCode != 0 || out.Output != "built\n" || string(build) != "artifact" {
			t.Fatalf("snapshot result = %+v, artifact %q, err %v", out, build, err)
		}
	}
	out, build, err := runSnapshot(t.Context(), image, files, "ln -s src/input app", "app")
	if err != nil || out.ExitCode == 0 || len(build) != 0 {
		t.Fatalf("symlink artifact = %+v %q %v", out, build, err)
	}
}

func TestWorkspacePageBoundaries(t *testing.T) {
	t.Parallel()
	input := strings.Repeat("a", 8191) + "€"
	for _, offset := range []int{-1, 8192, 8193, len(input) + 1, int(^uint(0) >> 1)} {
		if _, err := page(input, offset); err == nil {
			t.Fatalf("accepted offset %d", offset)
		}
	}
	first, err := page(input, 0)
	if err != nil || first["nextOffset"] != 8191 || first["chunk"] != input[:8191] {
		t.Fatal("split a multibyte character")
	}
	last, err := page(input, 8191)
	if err != nil || last["chunk"] != "€" || last["nextOffset"] != nil {
		t.Fatal("lost final character")
	}
	for _, text := range []string{"", input} {
		end, err := page(text, len(text))
		if err != nil || end["chunk"] != "" || end["nextOffset"] != nil {
			t.Fatal("invalid end of file")
		}
	}
}
