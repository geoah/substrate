package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
)

type worktreeFixture struct {
	t          *testing.T
	dir        string
	remote     string
	mirror     string
	stateDir   string
	configPath string
	image      string
	baseSHA    string
	store      *workspaceStore
	now        time.Time
	exitCode   int
	lastCmd    string
	lastWtDir  string
	execFn     func(ctx context.Context, wtDir, command string, background bool) (result, error)
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test",
		"GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test",
		"GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newWorktreeFixture(t *testing.T, brokerPublish bool, sourceDir string) *worktreeFixture {
	t.Helper()
	dir := t.TempDir()
	remote := filepath.Join(dir, "remote")
	mirror := filepath.Join(dir, "mirror.git")
	stateDir := filepath.Join(dir, "state")

	if err := os.MkdirAll(filepath.Join(remote, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(remote, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "README.md"), []byte("# Demo\nneedle line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "src", "app.go"), []byte("package src\n\nconst Version = \"v1\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, "src", "run.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(remote, ".github", "workflows", "ci.yml"), []byte("name: ci\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A binary asset larger than agentgithub.MaxFileBytes proves worktree mode
	// does not reject large repositories at preflight or open.
	largeBin := bytes.Repeat([]byte{0x00, 0x01, 0x02, 0x03}, (agentgithub.MaxFileBytes/4)+1024)
	if err := os.WriteFile(filepath.Join(remote, "big.bin"), largeBin, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("README.md", filepath.Join(remote, "LINK.md")); err != nil {
		t.Fatal(err)
	}

	runTestGit(t, remote, "init", "-b", "main")
	runTestGit(t, remote, "add", ".")
	runTestGit(t, remote, "commit", "-m", "initial commit")
	baseSHA := runTestGit(t, remote, "rev-parse", "HEAD")

	runTestGit(t, dir, "clone", "--bare", remote, mirror)
	runTestGit(t, mirror, "remote", "set-url", "origin", remote)

	tokenFile := ""
	if !brokerPublish {
		tokenFile = filepath.Join(dir, "token")
		if err := os.WriteFile(tokenFile, []byte("ghs_test_token\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	cfg := project{
		Directory:         stateDir,
		SourceDirectory:   sourceDir,
		Repository:        "team/project",
		Base:              "main",
		TokenFile:         tokenFile,
		Check:             "go test ./...",
		AllowPullRequests: true,
		AllowExec:         true,
		Worktree: &worktreeConfig{
			Mirror:            mirror,
			RemoteURL:         remote,
			FetchBeforeOpen:   true,
			BrokerPublish:     brokerPublish,
			CPUs:              "2",
			Memory:            "1g",
			PIDsLimit:         128,
			TimeoutSeconds:    30,
			BackgroundSeconds: 120,
		},
	}
	configPath := filepath.Join(dir, "project.json")
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &worktreeFixture{
		t:          t,
		dir:        dir,
		remote:     remote,
		mirror:     mirror,
		stateDir:   stateDir,
		configPath: configPath,
		image:      "sha256:" + strings.Repeat("c", 64),
		baseSHA:    baseSHA,
		now:        time.Now().UTC(),
	}
	f.restart()
	t.Cleanup(func() {
		if f.store != nil {
			_ = f.store.disk.Close()
		}
	})
	return f
}

func (f *worktreeFixture) restart() {
	f.t.Helper()
	if f.store != nil {
		_ = f.store.disk.Close()
	}
	store, err := openWorkspaces(f.configPath, f.image)
	if err != nil {
		f.t.Fatal(err)
	}
	f.store = store
	store.now = func() time.Time { return f.now }
	store.runWorktree = func(ctx context.Context, wtDir, command string, background bool) (result, error) {
		f.lastWtDir = wtDir
		f.lastCmd = command
		if f.execFn != nil {
			return f.execFn(ctx, wtDir, command, background)
		}
		return result{ExitCode: f.exitCode, Output: "ran: " + command}, nil
	}
}

func (f *worktreeFixture) call(scope, name string, args workspaceArgs) (any, error) {
	args.Scope = scope
	return f.store.call(f.t.Context(), name, args)
}

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

func TestWorktreeLifecycleSearchEditPublishAndCleanup(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("1", 64)

	// Push a new commit to remote main and verify preflight fetches it.
	if err := os.WriteFile(filepath.Join(f.remote, "src", "extra.txt"), []byte("fresh commit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.remote, "add", "src/extra.txt")
	runTestGit(t, f.remote, "commit", "-m", "second commit")
	newSHA := runTestGit(t, f.remote, "rev-parse", "HEAD")

	preRaw, err := f.call(scope, "workspace_preflight", workspaceArgs{})
	if err != nil {
		t.Fatalf("workspace_preflight: %v", err)
	}
	pre := preRaw.(map[string]any)
	if pre["sha"] != newSHA || pre["mode"] != "worktree" {
		t.Fatalf("unexpected preflight: %+v", pre)
	}

	statusRaw, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatalf("workspace_status: %v", err)
	}
	status := statusRaw.(map[string]any)
	if status["mode"] != "worktree" || status["runtime"] != "docker" || status["backgroundCheckSeconds"] != 120 {
		t.Fatalf("unexpected status: %+v", status)
	}

	// Open the worktree at the fetched commit even though big.bin > 1 MiB.
	cpRaw, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: ".", SHA: newSHA,
		Goal: "Bump version", Criteria: "Tests pass",
	})
	if err != nil {
		t.Fatalf("workspace_open: %v", err)
	}
	cp := cpRaw.(checkpoint)

	// Listing, reading, line ranges, and refusals for symlink/binary.
	listRaw, err := f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Glob: "*.go"})
	if err != nil {
		t.Fatalf("workspace_read list: %v", err)
	}
	if !strings.Contains(listRaw.(map[string]any)["chunk"].(string), "src/app.go") {
		t.Fatalf("expected src/app.go in listing: %+v", listRaw)
	}
	rangeRaw, err := f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "src/app.go", StartLine: 1, EndLine: 3})
	if err != nil {
		t.Fatalf("workspace_read range: %v", err)
	}
	if !strings.Contains(rangeRaw.(map[string]any)["chunk"].(string), `3: const Version = "v1"`) {
		t.Fatalf("unexpected line range: %+v", rangeRaw)
	}
	if _, err := f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "LINK.md"}); err == nil {
		t.Fatal("expected symlink read refusal")
	}
	if _, err := f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "big.bin"}); err == nil {
		t.Fatal("expected oversized binary read refusal")
	}

	// Refuse unsafe edits (.github, symlinks, traversal).
	for _, bad := range []string{".github/workflows/ci.yml", "LINK.md", "../outside", ".git/config"} {
		if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: bad, Content: strPtr("x")}); err == nil {
			t.Fatalf("expected refusal editing %s", bad)
		}
	}

	// Edit tracked file, add new executable file, and delete extra.txt.
	edit1, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/app.go",
		Replace: strPtr(`"v1"`), Content: strPtr(`"v2"`),
	})
	if err != nil {
		t.Fatalf("workspace_edit replace: %v", err)
	}
	cp = edit1.(checkpoint)

	edit2, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/helper.sh",
		Content: strPtr("#!/bin/sh\necho fresh_untracked_token\n"), Executable: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("workspace_edit create: %v", err)
	}
	cp = edit2.(checkpoint)

	edit3, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/extra.txt", Delete: true,
	})
	if err != nil {
		t.Fatalf("workspace_edit delete: %v", err)
	}
	cp = edit3.(checkpoint)

	// Search finds both tracked text and newly added untracked text.
	trackedSearch, err := f.call(scope, "workspace_search", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Query: "needle line"})
	if err != nil || !strings.Contains(trackedSearch.(map[string]any)["chunk"].(string), "README.md:2:needle line") {
		t.Fatalf("tracked search = %+v, %v", trackedSearch, err)
	}
	untrackedSearch, err := f.call(scope, "workspace_search", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Query: "fresh_untracked_token", Path: "src"})
	if err != nil || !strings.Contains(untrackedSearch.(map[string]any)["chunk"].(string), "src/helper.sh:2:echo fresh_untracked_token") {
		t.Fatalf("untracked search = %+v, %v", untrackedSearch, err)
	}
	emptySearch, err := f.call(scope, "workspace_search", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Query: "does_not_exist_anywhere"})
	if err != nil || emptySearch.(map[string]any)["chunk"].(string) != "" {
		t.Fatalf("empty search = %+v, %v", emptySearch, err)
	}

	// Restart persistence keeps both the task checkpoint and the worktree edits.
	f.restart()

	// Foreground exec and check.
	execRes, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "echo hi"})
	if err != nil {
		t.Fatalf("workspace_exec: %v", err)
	}
	cp.Revision = execRes.(map[string]any)["revision"].(int)

	checkRes, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "go test ./...", Image: f.image})
	if err != nil {
		t.Fatalf("workspace_check: %v", err)
	}
	if checkRes.(map[string]any)["verified"] != true {
		t.Fatalf("expected verified check: %+v", checkRes)
	}
	cp.Revision = checkRes.(map[string]any)["revision"].(int)

	diffRaw, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatalf("workspace_diff: %v", err)
	}
	review := diffRaw.(map[string]any)["chunk"].(string)
	if !strings.Contains(review, "src/app.go") || !strings.Contains(review, "src/helper.sh") || !strings.Contains(review, "src/extra.txt") {
		t.Fatalf("incomplete diff review: %s", review)
	}

	// Broker publish returns githubDelta payload without holding a GitHub token.
	pubRaw, err := f.call(scope, "workspace_publish", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Bump version", Body: "Verified",
	})
	if err != nil {
		t.Fatalf("workspace_publish: %v", err)
	}
	large, ok := pubRaw.(mcp.LargeResult)
	if !ok {
		t.Fatalf("expected LargeResult payload, got %T", pubRaw)
	}
	payload := large.Value.(map[string]any)
	delta := payload["githubDelta"].(agentgithub.Delta)
	if !delta.Verified || len(delta.Changed) != 2 || !slices.Equal(delta.Deleted, []string{"src/extra.txt"}) {
		t.Fatalf("unexpected delta: %+v", delta)
	}
	if !delta.Changed["src/helper.sh"].Executable {
		t.Fatalf("expected executable bit on src/helper.sh")
	}

	// workspace_ci returns broker stub when brokerPublish is true.
	ciStub, err := f.call(scope, "workspace_ci", workspaceArgs{Task: cp.Task, Revision: cp.Revision, IncludeReviews: true})
	if err != nil || ciStub.(map[string]any)["includeReviews"] != true {
		t.Fatalf("unexpected ci stub: %+v, %v", ciStub, err)
	}

	// Confirm PR, make a follow-up edit, re-check, and verify expectedHead.
	head1 := strings.Repeat("7", 40)
	confirmRaw, err := f.call(scope, "workspace_confirm", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision,
		PullRequest: &agentgithub.PullRequest{Number: 9, Branch: "substrate/" + cp.Task, Commit: head1, State: "open", URL: "https://github.com/team/project/pull/9"},
	})
	if err != nil {
		t.Fatalf("workspace_confirm: %v", err)
	}
	cp = confirmRaw.(checkpoint)

	edit4, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/app.go",
		Replace: strPtr(`"v2"`), Content: strPtr(`"v3"`),
	})
	if err != nil {
		t.Fatalf("follow-up edit: %v", err)
	}
	cp = edit4.(checkpoint)
	check2, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "go test ./...", Image: f.image})
	if err != nil {
		t.Fatalf("follow-up check: %v", err)
	}
	cp.Revision = check2.(map[string]any)["revision"].(int)
	diff2, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatalf("follow-up diff: %v", err)
	}
	pub2, err := f.call(scope, "workspace_publish", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Review: diff2.(map[string]any)["chunk"].(string), Title: "Follow-up", Body: "v3",
	})
	if err != nil {
		t.Fatalf("follow-up publish: %v", err)
	}
	if pub2.(mcp.LargeResult).Value.(map[string]any)["expectedHead"] != head1 {
		t.Fatalf("expected expectedHead=%s, got %+v", head1, pub2)
	}

	// Closing removes the detached worktree directory.
	wtDir := f.store.worktreePath(scope)
	if _, err := os.Stat(wtDir); err != nil {
		t.Fatalf("expected worktree before close: %v", err)
	}
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatalf("workspace_close: %v", err)
	}
	if _, err := os.Stat(wtDir); !os.IsNotExist(err) {
		t.Fatalf("expected worktree removed after close, err=%v", err)
	}
}

func TestWorktreeScopedSourceDirectoryAndExpirySweep(t *testing.T) {
	f := newWorktreeFixture(t, false, "src")
	scope := strings.Repeat("2", 64)
	gitStub := &workspaceSource{}
	f.store.github = gitStub

	cpRaw, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: "src", SHA: f.baseSHA,
		Goal: "Scoped edit", Criteria: "Check passes",
	})
	if err != nil {
		t.Fatalf("workspace_open: %v", err)
	}
	cp := cpRaw.(checkpoint)

	// Cannot read or edit outside sourceDirectory.
	if _, err := f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md"}); err == nil {
		t.Fatal("expected read outside sourceDirectory to fail")
	}
	if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "README.md", Content: strPtr("nope")}); err == nil {
		t.Fatal("expected edit outside sourceDirectory to fail")
	}
	editRaw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "src/app.go", Replace: strPtr(`"v1"`), Content: strPtr(`"v2"`)})
	if err != nil {
		t.Fatal(err)
	}
	cp = editRaw.(checkpoint)
	checkRaw, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "go test ./...", Image: f.image})
	if err != nil {
		t.Fatal(err)
	}
	cp.Revision = checkRaw.(map[string]any)["revision"].(int)
	diffRaw, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatal(err)
	}
	gitStub.sha = f.baseSHA
	prRaw, err := f.call(scope, "workspace_publish", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Review: diffRaw.(map[string]any)["chunk"].(string), Title: "Direct", Body: "Scoped",
	})
	if err != nil || prRaw.(agentgithub.PullRequest).Number != 34 {
		t.Fatalf("direct worktree publish = %+v, %v", prRaw, err)
	}

	// Expire the task and confirm sweep removes wt-<scope>.
	f.now = f.now.Add(taskLifetime + time.Minute)
	count, err := f.store.sweep()
	if err != nil || count != 0 {
		t.Fatalf("sweep = %d, %v", count, err)
	}
	if _, err := os.Stat(f.store.worktreePath(scope)); !os.IsNotExist(err) {
		t.Fatalf("expected expired worktree to be removed, err=%v", err)
	}
}

func TestWorktreeBackgroundCheckCallbackAndCancel(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("3", 64)
	cpRaw, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: ".", SHA: f.baseSHA,
		Goal: "Bg check", Criteria: "Callback fires",
	})
	if err != nil {
		t.Fatal(err)
	}
	cp := cpRaw.(checkpoint)

	var mu sync.Mutex
	var gotBody []byte
	var gotSig, gotTS string
	doneCB := make(chan struct{}, 1)
	cbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotBody, _ = io.ReadAll(r.Body)
		gotTS = r.Header.Get("X-Substrate-Watch-Timestamp")
		gotSig = r.Header.Get("X-Substrate-Watch-Signature")
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		doneCB <- struct{}{}
	}))
	defer cbSrv.Close()

	token := "watch-secret-token-0123456789"
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	f.execFn = func(ctx context.Context, _, command string, background bool) (result, error) {
		if !background {
			return result{ExitCode: 0, Output: "fg"}, nil
		}
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-release:
			return result{ExitCode: 0, Output: "bg ok: " + command}, nil
		case <-ctx.Done():
			return result{}, ctx.Err()
		}
	}

	startRaw, err := f.call(scope, "workspace_check", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Command: "go test ./...", Image: f.image,
		Background: true, CallbackURL: cbSrv.URL, CallbackToken: token,
	})
	if err != nil || startRaw.(map[string]any)["running"] != true {
		t.Fatalf("background start = %+v, %v", startRaw, err)
	}
	rev := startRaw.(map[string]any)["revision"].(int)
	<-started
	close(release)

	select {
	case <-doneCB:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for watch callback")
	}
	mu.Lock()
	mac := hmac.New(sha256.New, []byte(token))
	_, _ = mac.Write([]byte(gotTS + "\n"))
	_, _ = mac.Write(gotBody)
	wantSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	mu.Unlock()
	if gotSig != wantSig || !strings.Contains(string(gotBody), `"phase":"verified"`) {
		t.Fatalf("bad callback: sig=%s want=%s body=%s", gotSig, wantSig, gotBody)
	}

	// Verify workspace_cancel stops a running background command without deleting the draft.
	started2 := make(chan struct{}, 1)
	f.execFn = func(ctx context.Context, _, _ string, _ bool) (result, error) {
		started2 <- struct{}{}
		<-ctx.Done()
		return result{}, ctx.Err()
	}
	execStart, err := f.call(scope, "workspace_exec", workspaceArgs{
		Task: cp.Task, Revision: rev, Command: "sleep 60", Background: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	rev = execStart.(map[string]any)["revision"].(int)
	<-started2
	cancelRaw, err := f.call(scope, "workspace_cancel", workspaceArgs{Task: cp.Task, Revision: rev})
	if err != nil || cancelRaw.(map[string]any)["canceled"] != true {
		t.Fatalf("workspace_cancel = %+v, %v", cancelRaw, err)
	}
	if _, err := os.Stat(f.store.worktreePath(scope)); err != nil {
		t.Fatalf("worktree should survive cancel: %v", err)
	}
}

func TestWorktreeDockerArgsHardening(t *testing.T) {
	cfg := &worktreeConfig{
		Mirror:    "/srv/mirror.git",
		CacheDir:  "/srv/cache",
		CPUs:      "4",
		Memory:    "4g",
		PIDsLimit: 512,
	}
	args := worktreeDockerArgs("sha256:"+strings.Repeat("a", 64), "substrate-wt-test", "/srv/state/wt-abc", cfg, 120, "go test ./...")
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"--network=none",
		"--read-only",
		"--cap-drop=ALL",
		"--security-opt=no-new-privileges",
		"--user=65532:65532",
		"--cpus=4",
		"--memory=4g",
		"--memory-swap=4g",
		"--pids-limit=512",
		"type=bind,src=/srv/state/wt-abc,dst=/workspace,readonly",
		"type=bind,src=/dev/null,dst=/workspace/.git,readonly",
		"type=bind,src=/srv/cache,dst=/var/cache/substrate",
		"--env=HOME=/var/cache/substrate",
		"--env=GOPROXY=off",
		"--env=GOTOOLCHAIN=local",
		"--env=HTTP_PROXY=",
		"--env=HTTPS_PROXY=",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in docker args: %s", want, joined)
		}
	}
}

func TestWorktreeDeltaPublishesThroughAgentGitHubWithSymlinkAndLargeBinary(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("4", 64)
	cpRaw, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: ".", SHA: f.baseSHA,
		Goal: "Update app", Criteria: "Publishes cleanly",
	})
	if err != nil {
		t.Fatal(err)
	}
	cp := cpRaw.(checkpoint)
	editRaw, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/app.go",
		Replace: strPtr(`"v1"`), Content: strPtr(`"v2"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	cp = editRaw.(checkpoint)
	checkRaw, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "go test ./...", Image: f.image})
	if err != nil {
		t.Fatal(err)
	}
	cp.Revision = checkRaw.(map[string]any)["revision"].(int)
	delta, err := f.store.worktreeDelta(t.Context(), scope, func() *workspace {
		w, _ := f.store.load(scope)
		return w
	}())
	if err != nil {
		t.Fatalf("worktreeDelta: %v", err)
	}
	review, err := delta.Review()
	if err != nil {
		t.Fatal(err)
	}

	// Build the exact Git tree map from the mirror for base and post-edit commits
	// and feed the worker's delta directly into agentgithub.Client.PublishDirectoryDelta.
	readTree := func(treeSHA string) []map[string]any {
		out := runTestGit(t, f.mirror, "ls-tree", "-z", treeSHA)
		var entries []map[string]any
		for item := range strings.SplitSeq(out, "\x00") {
			if item == "" {
				continue
			}
			meta, name, _ := strings.Cut(item, "\t")
			fields := strings.Fields(meta)
			entries = append(entries, map[string]any{
				"path": name, "mode": fields[0], "type": fields[1], "sha": fields[2],
			})
		}
		return entries
	}
	// Compute post-edit root tree using a temporary index in the fixture dir.
	wtDir := f.store.worktreePath(scope)
	runTestGit(t, wtDir, "add", "src/app.go")
	afterTree := runTestGit(t, wtDir, "write-tree")
	headCommit := strings.Repeat("8", 40)
	branch := "substrate/" + cp.Task

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/repos/team/project")
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && path == "/git/commits/"+f.baseSHA:
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": f.baseSHA, "tree": map[string]string{"sha": delta.OriginalTreeSHA}})
		case r.Method == http.MethodGet && path == "/git/commits/"+headCommit:
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": headCommit, "tree": map[string]string{"sha": afterTree}, "parents": []map[string]string{{"sha": f.baseSHA}}})
		case r.Method == http.MethodGet && strings.HasPrefix(path, "/git/trees/"):
			sha := strings.TrimPrefix(path, "/git/trees/")
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": sha, "tree": readTree(sha)})
		case r.Method == http.MethodGet && path == "/git/ref/heads/main":
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "refs/heads/main", "object": map[string]string{"sha": f.baseSHA, "type": "commit"}})
		case r.Method == http.MethodGet && path == "/git/ref/heads/"+branch:
			if r.Header.Get("X-Created") != "" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "refs/heads/" + branch, "object": map[string]string{"sha": headCommit, "type": "commit"}})
		case r.Method == http.MethodGet && path == "/pulls":
			_ = json.NewEncoder(w).Encode([]any{})
		case r.Method == http.MethodPost && path == "/git/trees":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": afterTree})
		case r.Method == http.MethodPost && path == "/git/commits":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"sha": headCommit, "tree": map[string]string{"sha": afterTree}, "parents": []map[string]string{{"sha": f.baseSHA}}})
		case r.Method == http.MethodPost && path == "/git/refs":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"ref": "refs/heads/" + branch, "object": map[string]string{"sha": headCommit, "type": "commit"}})
		case r.Method == http.MethodPost && path == "/pulls":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 42, "state": "open",
				"head": map[string]any{"ref": branch, "sha": headCommit, "repo": map[string]string{"full_name": "team/project"}},
				"base": map[string]any{"ref": "main", "sha": f.baseSHA, "repo": map[string]string{"full_name": "team/project"}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	var createdRef bool
	client, err := agentgithub.NewBroker("team/project", "main", func(context.Context) (string, error) { return "tok", nil })
	if err != nil {
		t.Fatal(err)
	}
	client.WithTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		cloned := req.Clone(req.Context())
		cloned.URL.Scheme = "http"
		cloned.URL.Host = strings.TrimPrefix(srv.URL, "http://")
		if req.Method == http.MethodGet && strings.HasSuffix(req.URL.Path, "/git/ref/heads/"+branch) && !createdRef {
			cloned.Header.Set("X-Created", "no")
		}
		if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/git/refs") {
			createdRef = true
		}
		return http.DefaultTransport.RoundTrip(cloned)
	}))

	pr, err := client.PublishDirectoryDelta(t.Context(), ".", delta, review, "Update app", "End-to-end worktree delta")
	if err != nil || pr.Number != 42 || pr.Commit != headCommit {
		t.Fatalf("PublishDirectoryDelta = %+v, %v", pr, err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
