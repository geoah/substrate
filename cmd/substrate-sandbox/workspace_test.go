package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

type workspaceSource struct {
	fetches, attempts    int
	task, sha, directory string
	titles, described    []string
}

func (g *workspaceSource) Preflight(_ context.Context, dir string) (agentgithub.SourceInfo, error) {
	g.directory = dir
	return agentgithub.SourceInfo{SHA: strings.Repeat("a", 40), Files: 1, Bytes: 9}, nil
}

func (g *workspaceSource) Fetch(_ context.Context, sha, dir string) (agentgithub.Files, error) {
	g.fetches++
	g.directory = dir
	g.sha = sha
	return agentgithub.Files{"src/file": {Data: []byte("old line\n")}}, nil
}

func (g *workspaceSource) Checks(_ context.Context, task, sha string) (any, error) {
	if task == "" || sha == "" {
		return nil, errors.New("missing task or sha")
	}
	return map[string]any{"pullRequest": agentgithub.PullRequest{Number: 12, Commit: sha, Branch: "substrate/" + task}, "checks": []any{}}, nil
}

func (g *workspaceSource) ChecksDetailed(ctx context.Context, task, sha string, _ agentgithub.Detail) (any, error) {
	return g.Checks(ctx, task, sha)
}

func (g *workspaceSource) PublishDirectory(_ context.Context, dir string, patch agentgithub.Patch, review, _, _ string) (agentgithub.PullRequest, error) {
	want, err := patch.Review()
	if err != nil || dir != "src" || review != want || !patch.Verified || patch.SHA != g.sha {
		return agentgithub.PullRequest{}, errors.New("invalid directory publication")
	}
	return agentgithub.PullRequest{Number: 34}, nil
}

func (g *workspaceSource) PublishDirectoryDelta(_ context.Context, dir string, delta agentgithub.Delta, review, _, _ string) (agentgithub.PullRequest, error) {
	want, err := delta.Review()
	if err != nil || dir != "src" || review != want || !delta.Verified || delta.SHA != g.sha {
		return agentgithub.PullRequest{}, errors.New("invalid directory publication")
	}
	return agentgithub.PullRequest{Number: 34}, nil
}

func (g *workspaceSource) Publish(_ context.Context, task, sha string, original, files agentgithub.Files, title, body string) (agentgithub.PullRequest, error) {
	g.attempts++
	g.titles = append(g.titles, title)
	if g.task != "" && g.task != task || sha != g.sha || string(original["src/file"].Data) != "old line\n" || string(files["src/file"].Data) != "new line\n" || body != "Tests passed" {
		return agentgithub.PullRequest{}, errors.New("unexpected publication")
	}
	if g.task == "" {
		g.task = task
		return agentgithub.PullRequest{}, context.DeadlineExceeded
	}
	return agentgithub.PullRequest{Number: 12, Branch: "substrate/" + task}, nil
}

func (g *workspaceSource) UpdatePullRequest(_ context.Context, _, _, _ string, _, _ agentgithub.Files, _ string) (agentgithub.PullRequest, error) {
	return agentgithub.PullRequest{Number: 12, Commit: g.sha}, nil
}

func (g *workspaceSource) UpdateDirectoryDelta(_ context.Context, _ string, _ agentgithub.Delta, _, _, _ string) (agentgithub.PullRequest, error) {
	return agentgithub.PullRequest{Number: 34, Commit: g.sha}, nil
}

func (g *workspaceSource) DescribePullRequest(_ context.Context, task string, published agentgithub.PullRequest, title, body string) (agentgithub.PullRequest, error) {
	if title == "Refused" {
		return agentgithub.PullRequest{}, errors.New("pull request is no longer open")
	}
	g.described = append(g.described, fmt.Sprintf("%s %d %s: %s, %s", task, published.Number, published.Commit, title, body))
	return published, nil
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

func TestWorkspaceScopedProject(t *testing.T) {
	f := workspaceFixture(t)
	p := f.store.config
	configure := func(dir string) {
		t.Helper()
		p.SourceDirectory = dir
		raw, err := json.Marshal(p)
		if err != nil || os.WriteFile(f.path, raw, 0o600) != nil {
			t.Fatal("cannot write project")
		}
	}
	for _, dir := range []string{".github", "../outside", "src/.git", "/src"} {
		configure(dir)
		if s, err := openWorkspaces(f.path, f.store.image); err == nil {
			_ = s.disk.Close()
			t.Fatalf("accepted sourceDirectory %q", dir)
		}
	}
	configure("src")
	f.restart()
	a := workspaceArgs{Scope: strings.Repeat("2", 64), Repository: p.Repository, Base: p.Base, Goal: "Fix tests", Criteria: "Tests pass"}
	info := f.call("preflight", a).(map[string]any)
	if info["sourceDirectory"] != "src" || f.git.directory != "src" || info["files"] != 1 || f.git.fetches != 0 {
		t.Fatal(info)
	}
	a.SHA = info["sha"].(string)
	f.refuse("open", a)
	a.SourceDirectory = "sibling"
	f.refuse("open", a)
	if f.git.fetches != 0 {
		t.Fatal("started a different checkout")
	}
	a.SourceDirectory = "src"
	cp := f.call("open", a).(checkpoint)
	if f.git.directory != "src" || f.call("status", a).(map[string]any)["sourceDirectory"] != "src" {
		t.Fatal("lost directory at open")
	}
	a.Task, a.Revision = cp.Task, cp.Revision
	a.Content = new("changed")
	for _, a.Path = range []string{"src2/file", "src/../file", "other", "src"} {
		f.refuse("edit", a)
	}
	a.Path = "src/file"
	f.call("edit", a)
	a.Revision++
	f.restart()
	a.Command, a.Image = p.Check, f.store.image
	f.call("check", a)
	a.Revision++
	a.Title, a.Body = "Fix", "Checked"
	a.Review = f.call("diff", a).(map[string]any)["chunk"].(string)
	if got := f.call("publish", a).(agentgithub.PullRequest); got.Number != 34 || f.git.attempts != 0 {
		t.Fatal("used whole repository publisher")
	}
	configure("")
	f.restart()
	f.refuse("status", a)
	a.Scope = strings.Repeat("3", 64)
	f.refuse("open", a)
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
	f.refuse("close", workspaceArgs{Task: a.Task, Revision: a.Revision, Scope: a.Scope, IdleOnly: true})
	f.refuse("edit", a)
	f.refuse("check", a)
	f.refuse("publish", tamper)
	if f.git.attempts != 1 {
		t.Fatal("uncertain publication was replayed with a changed patch")
	}
	a.Title = "Changed"
	f.call("publish", a)
	f.restart()
	f.call("publish", a)
	cp = f.call("status", a).(map[string]any)["checkpoint"].(checkpoint)
	if cp.PR == nil || cp.PR.Number != 12 || cp.PR.Branch != "substrate/"+a.Task || !slices.Equal(f.git.titles, []string{"Change", "Changed"}) || cp.PublishAttempts != 2 {
		t.Fatalf("reconciled = %+v, attempts=%q", cp, f.git.titles)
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

func TestWorkspaceDeleteLastFileDockerCIAndReadsDuringCheck(t *testing.T) {
	f := workspaceFixture(t)
	hasCI := false
	for _, tool := range f.store.tools() {
		if tool.Name == "workspace_ci" {
			hasCI = true
		}
	}
	if !hasCI {
		t.Fatal("workspace_ci missing in Docker mode")
	}

	a := f.open()
	del := a
	del.Path = "src/file"
	del.Delete = true
	f.refuse("edit", del)

	started := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	f.store.run = func(_ context.Context, image string, files agentgithub.Files, command, path string) (result, []byte, error) {
		once.Do(func() { close(started) })
		<-release
		return result{ExitCode: 0, Output: "ok"}, []byte("artifact"), nil
	}

	var wg sync.WaitGroup
	var checkErr error
	wg.Go(func() {
		_, checkErr = f.store.call(t.Context(), "workspace_check", a)
	})
	<-started
	statusRes, err := f.store.call(t.Context(), "workspace_status", workspaceArgs{Scope: a.Scope})
	if err != nil {
		t.Fatalf("status blocked during foreground check: %v", err)
	}
	readArgs := a
	readArgs.Revision = statusRes.(map[string]any)["checkpoint"].(checkpoint).Revision
	if _, err := f.store.call(t.Context(), "workspace_read", readArgs); err != nil {
		t.Fatalf("read blocked during foreground check: %v", err)
	}
	close(release)
	wg.Wait()
	if checkErr != nil {
		t.Fatal(checkErr)
	}

	a.Revision++
	a.Path = "src/file"
	a.Replace = new("old")
	a.Content = new("new")
	f.call("edit", a)
	a.Revision++
	f.call("check", a)
	a.Revision++
	a.Title, a.Body = "Change", "Tests passed"
	a.Review = f.call("diff", a).(map[string]any)["chunk"].(string)
	_, _ = f.store.call(t.Context(), "workspace_publish", a) // simulated lost response on first attempt
	f.call("publish", a)
	// Whole at any size: the server reads the pull request out of it.
	ci := f.call("ci", a).(mcp.LargeResult).Value.(map[string]any)
	if pr, ok := ci["pullRequest"].(agentgithub.PullRequest); !ok || pr.Number != 12 {
		t.Fatalf("docker workspace_ci = %+v", ci)
	}
}

func TestSweepOrderIndependentAndSkipsCorrupt(t *testing.T) {
	f := workspaceFixture(t)
	scope1 := strings.Repeat("a", 64)
	scope2 := strings.Repeat("b", 64)
	// Write expiresAt BEFORE task in JSON key order to ensure sweep decodes both keys.
	expiredRaw := fmt.Sprintf(`{"expiresAt":%q,"task":%q}`, f.now.Add(-time.Minute).Format(time.RFC3339), strings.Repeat("1", 32))
	validRaw := fmt.Sprintf(`{"expiresAt":%q,"task":%q}`, f.now.Add(time.Hour).Format(time.RFC3339), strings.Repeat("2", 32))
	if err := f.store.disk.WriteFile(scope1+".task", []byte(expiredRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.store.disk.WriteFile(scope2+".task", []byte(validRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.store.disk.WriteFile(strings.Repeat("c", 64)+".task", []byte("{not-json"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := f.store.sweep()
	if err != nil || n != 1 {
		t.Fatalf("sweep = %d, %v", n, err)
	}
	if _, err := f.store.disk.Stat(scope1 + ".task"); !os.IsNotExist(err) {
		t.Fatal("expired snapshot with expiresAt-first ordering was retained")
	}
}

type iterativeGitHub struct {
	*workspaceSource
	commit1, commit2 string
	updateCalls      int
	gotExpectedHead  string
	gotDetail        agentgithub.Detail
}

func (g *iterativeGitHub) Publish(_ context.Context, task, sha string, _, _ agentgithub.Files, _, _ string) (agentgithub.PullRequest, error) {
	return agentgithub.PullRequest{Number: 77, State: "open", Branch: "substrate/" + task, Commit: g.commit1}, nil
}

func (g *iterativeGitHub) UpdatePullRequest(_ context.Context, task, _, expectedHead string, _, files agentgithub.Files, message string) (agentgithub.PullRequest, error) {
	g.updateCalls++
	g.gotExpectedHead = expectedHead
	want := map[string]string{"Commit two": g.commit1, "Commit three": g.commit2, "Refused": g.commit2}[message]
	if want == "" || expectedHead != want || !strings.Contains(string(files["src/file"].Data), "commit2") {
		return agentgithub.PullRequest{}, fmt.Errorf("unexpected UpdatePullRequest: head=%s msg=%q", expectedHead, message)
	}
	return agentgithub.PullRequest{Number: 77, State: "open", Branch: "substrate/" + task, Commit: g.commit2}, nil
}

func (g *iterativeGitHub) ChecksDetailed(_ context.Context, task, _ string, detail agentgithub.Detail) (any, error) {
	g.gotDetail = detail
	return map[string]any{
		"pullRequest": agentgithub.PullRequest{Number: 77, State: "open", Branch: "substrate/" + task, Commit: g.commit2},
		"checks":      []any{},
		"reviews":     []any{map[string]any{"author": "reviewer", "state": "COMMENTED"}},
	}, nil
}

func TestWorkspaceReadRangeSearchExecAndDockerPRIteration(t *testing.T) {
	f0 := workspaceFixture(t)
	a0 := f0.open()

	// Exec is refused until AllowExec is enabled.
	execArgs := a0
	execArgs.Command = "cat src/file"
	f0.refuse("exec", execArgs)

	f := workspaceFixture(t)
	cfg := f.store.config
	cfg.AllowExec = true
	cfg.AllowedExecPrefixes = []string{"go test", "cat "}
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(f.path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f.restart()
	a := f.open()
	iterGit := &iterativeGitHub{
		workspaceSource: &f.git,
		commit1:         strings.Repeat("b", 40),
		commit2:         strings.Repeat("c", 40),
	}
	f.store.github = iterGit
	var ranCommands []string
	f.store.run = func(_ context.Context, _ string, files agentgithub.Files, command, _ string) (result, []byte, error) {
		ranCommands = append(ranCommands, command)
		if command == "make check" {
			return result{ExitCode: 0, Output: "checked"}, []byte("artifact"), nil
		}
		return result{ExitCode: 0, Output: "exec:" + command + ":" + string(files["src/file"].Data)}, nil, nil
	}

	// Verify status exposes allowExec & allowedExecPrefixes.
	st := f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if st["allowExec"] != true || len(st["allowedExecPrefixes"].([]string)) != 2 {
		t.Fatalf("status missing exec config: %+v", st)
	}

	// Edit a multi-line file and add a large searchable file to exercise glob, range read, and search paging.
	a.Path = "src/file"
	a.Content = new("line1\nmatch-here one\nline3\nline4\n")
	a.Revision = f.call("edit", a).(checkpoint).Revision

	var bigSearch strings.Builder
	for i := range 450 {
		fmt.Fprintf(&bigSearch, "row %03d needle\n", i)
	}
	a.Path = "src/big.txt"
	a.Content = new(bigSearch.String())
	a.Revision = f.call("edit", a).(checkpoint).Revision

	// Glob filter in workspace_read list mode.
	listArgs := workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Glob: "*.txt"}
	listed := f.call("read", listArgs).(map[string]any)
	if !strings.Contains(listed["chunk"].(string), "src/big.txt") || strings.Contains(listed["chunk"].(string), "src/file") {
		t.Fatalf("glob list mismatch: %+v", listed)
	}
	f.refuse("read", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Glob: "["})

	// Line-range read on src/file.
	ranged := f.call("read", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Path: "src/file", StartLine: 2, EndLine: 3}).(map[string]any)
	if ranged["chunk"] != "2: match-here one\n3: line3\n" || ranged["totalLines"] != 4 {
		t.Fatalf("line-range read mismatch: %+v", ranged)
	}
	clamped := f.call("read", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Path: "src/file", StartLine: 3, EndLine: 99}).(map[string]any)
	if clamped["endLine"] != 4 {
		t.Fatalf("expected clamped endLine 4, got %+v", clamped)
	}
	f.refuse("read", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Path: "src/file", StartLine: 4, EndLine: 2})
	f.refuse("read", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Path: "src/file", StartLine: 10})
	f.refuse("read", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, StartLine: 1})

	// Search across live edits and page results.
	sr := f.call("search", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Query: "match-here", Glob: "file"}).(map[string]any)
	if sr["chunk"] != "src/file:2:match-here one" {
		t.Fatalf("search mismatch: %+v", sr)
	}
	p1 := f.call("search", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Query: "needle", Path: "src/big.txt"}).(map[string]any)
	next, hasNext := p1["nextOffset"].(int)
	if !hasNext || next <= 0 {
		t.Fatalf("expected paged search output, got %+v", p1)
	}
	p2 := f.call("search", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Query: "needle", Path: "src/big.txt", Offset: next}).(map[string]any)
	if p2["chunk"] == "" {
		t.Fatal("second search page empty")
	}
	f.refuse("search", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Query: "bad\nline"})

	// workspace_exec allows valid prefix without setting Verified, rejects blocked prefix/boundary.
	ex := workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "cat src/file"}
	exRes := f.call("exec", ex).(map[string]any)
	if exRes["exitCode"] != 0 || !strings.Contains(exRes["output"].(string), "exec:cat src/file:") {
		t.Fatalf("exec failed: %+v", exRes)
	}
	a.Revision = exRes["revision"].(int)
	f.refuse("exec", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "go testevil"})
	f.refuse("exec", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "rm -rf /"})
	st = f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if st["checkpoint"].(checkpoint).Verified {
		t.Fatal("workspace_exec unexpectedly marked task Verified")
	}

	// Check -> Commit 1 -> Exec preserves Verified -> Edit2 -> Check2 -> Commit 2 -> CI with includeReviews.
	a.Command, a.Image = f.store.config.Check, f.store.image
	chk1 := f.call("check", a).(map[string]any)
	a.Revision = chk1["revision"].(int)
	postVerifiedExec := f.call("exec", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, Command: "go test ./pkg"}).(map[string]any)
	a.Revision = postVerifiedExec["revision"].(int)
	st = f.call("status", workspaceArgs{Scope: a.Scope}).(map[string]any)
	if !st["checkpoint"].(checkpoint).Verified || st["checkpoint"].(checkpoint).Phase != "verified" {
		t.Fatalf("exec after check cleared verified status: %+v", st["checkpoint"])
	}

	fullDiff := func(args workspaceArgs) string {
		var b strings.Builder
		off := 0
		for {
			args.Offset = off
			page := f.call("diff", args).(map[string]any)
			b.WriteString(page["chunk"].(string))
			next, ok := page["nextOffset"].(int)
			if !ok {
				return b.String()
			}
			off = next
		}
	}

	pub1 := a
	pub1.Title, pub1.Body = "Commit one", "Initial fix"
	pub1.Review, pub1.Retitle = fullDiff(a), true // It opens with these words, so nothing is left to change.
	pr1 := f.call("publish", pub1).(agentgithub.PullRequest)
	if pr1.Commit != iterGit.commit1 {
		t.Fatalf("commit 1 = %+v", pr1)
	}

	a.Path, a.Content = "src/file", new("commit2\n")
	a.Revision = f.call("edit", a).(checkpoint).Revision
	a.Revision = f.call("check", a).(map[string]any)["revision"].(int)
	pub2 := a
	pub2.Title, pub2.Body = "Commit two", "Follow-up"
	pub2.Review = fullDiff(a)
	pr2 := f.call("publish", pub2).(agentgithub.PullRequest)
	if pr2.Commit != iterGit.commit2 || iterGit.updateCalls != 1 || iterGit.gotExpectedHead != iterGit.commit1 {
		t.Fatalf("commit 2 = %+v calls=%d expectedHead=%s", pr2, iterGit.updateCalls, iterGit.gotExpectedHead)
	}

	// The pull request has the revision now. Publishing it again changes nothing
	// there, which a retry after a lost answer counts on.
	words := pub2
	words.Title, words.Body = "Both commits", "Why"
	for _, again := range []workspaceArgs{pub2, words} {
		got := f.call("publish", again).(publishReceipt)
		if got.PullRequest != pr2 || got.PublishedBase != strings.Repeat("a", 40) || !strings.Contains(got.Note, "keeps its title and body. Pass retitle=true") {
			t.Fatalf("published revision again = %+v, want %+v", got, pr2)
		}
	}
	if len(iterGit.described) != 0 {
		t.Fatalf("the pull request's words changed unasked: %q", iterGit.described)
	}
	// Unless the agent asks for its words to change, however often it does.
	words.Retitle = true
	want := []string{}
	for range 2 {
		got := f.call("publish", words).(publishReceipt)
		want = append(want, fmt.Sprintf("%s 77 %s: Both commits, Why", a.Task, iterGit.commit2))
		if got.PullRequest != pr2 || got.Note != "" || !slices.Equal(iterGit.described, want) {
			t.Fatalf("retitled %+v with %q, want %q", got, iterGit.described, want)
		}
		var receipt agentgithub.PullRequest
		if raw, err := json.Marshal(got); err != nil || json.Unmarshal(raw, &receipt) != nil || receipt != pr2 {
			t.Fatalf("the answer is no receipt: %s", raw)
		}
	}
	words.Title = "Refused"
	f.refuse("publish", words)
	words.Title, words.Review = "Another", "another review"
	f.refuse("publish", words)
	if iterGit.updateCalls != 1 || !slices.Equal(iterGit.described, want) {
		t.Fatalf("%d commits and %q", iterGit.updateCalls, iterGit.described)
	}

	// A commit brings new words along where the agent asks for it.
	a.Content = new("commit2 and 3\n")
	a.Revision = f.call("edit", a).(checkpoint).Revision
	a.Revision = f.call("check", a).(map[string]any)["revision"].(int)
	pub3 := a
	pub3.Title, pub3.Body, pub3.Review, pub3.Retitle = "Commit three", "All of it", fullDiff(a), true
	want = append(want, fmt.Sprintf("%s 77 %s: Commit three, All of it", a.Task, iterGit.commit2))
	if pr := f.call("publish", pub3).(agentgithub.PullRequest); pr != pr2 || iterGit.updateCalls != 2 || !slices.Equal(iterGit.described, want) {
		t.Fatalf("commit 3 = %+v, %d commits and %q, want %q", pr, iterGit.updateCalls, iterGit.described, want)
	}
	// One that GitHub has without its words is published all the same.
	a.Content = new("commit2, 3 and 4\n")
	a.Revision = f.call("edit", a).(checkpoint).Revision
	a.Revision = f.call("check", a).(map[string]any)["revision"].(int)
	pub4 := a
	pub4.Title, pub4.Body, pub4.Review, pub4.Retitle = "Refused", "All of it", fullDiff(a), true
	if got := f.call("publish", pub4).(publishReceipt); got.PullRequest != pr2 || iterGit.updateCalls != 3 ||
		got.Note != "The commit is published. Giving the pull request its title and body failed: pull request is no longer open." {
		t.Fatalf("commit 4 = %+v after %d commits", got, iterGit.updateCalls)
	}
	pub4.Title = "Commit four"
	want = append(want, fmt.Sprintf("%s 77 %s: Commit four, All of it", a.Task, iterGit.commit2))
	if got := f.call("publish", pub4).(publishReceipt); got.PullRequest != pr2 || got.Note != "" || iterGit.updateCalls != 3 || !slices.Equal(iterGit.described, want) {
		t.Fatalf("commit 4 again = %+v after %d commits", got, iterGit.updateCalls)
	}
	for _, tool := range f.store.tools() {
		props, _ := tool.Input["properties"].(map[string]any)
		retitle, _ := props["retitle"].(map[string]any)
		required, _ := tool.Input["required"].([]string)
		if publish := tool.Name == "workspace_publish"; publish != (retitle["type"] == "boolean") || slices.Contains(required, "retitle") {
			t.Fatalf("%s takes %v and needs %v", tool.Name, props, required)
		}
	}

	ci := f.call("ci", workspaceArgs{Scope: a.Scope, Task: a.Task, Revision: a.Revision, IncludeReviews: true}).(mcp.LargeResult).Value.(map[string]any)
	if (iterGit.gotDetail != agentgithub.Detail{Reviews: true, Logs: true}) || len(ci["reviews"].([]any)) != 1 {
		t.Fatalf("ci includeReviews mismatch: gotDetail=%+v ci=%+v", iterGit.gotDetail, ci)
	}
	if len(ranCommands) < 4 {
		t.Fatalf("expected exec + check runs, got %v", ranCommands)
	}
}
