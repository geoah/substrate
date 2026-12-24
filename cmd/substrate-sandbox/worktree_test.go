package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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

func TestWorktreeCloseRetriesFailedRemoval(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("2", 64)
	cp := f.open(scope)
	wt := f.store.worktreePath(scope)
	runTestGit(t, f.mirror, "worktree", "lock", wt)
	closeArgs := workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true}
	if _, err := f.call(scope, "workspace_close", closeArgs); err == nil {
		t.Fatal("reported removal of a locked worktree")
	}
	f.restart()
	status, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	saved := status.(map[string]any)["checkpoint"].(checkpoint)
	if saved.Task != cp.Task || saved.Revision != cp.Revision || saved.Phase != "cleanup pending" {
		t.Fatal("lost the cleanup receipt")
	}
	if _, err := f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err == nil {
		t.Fatal("read a closing checkout")
	}
	runTestGit(t, f.mirror, "worktree", "unlock", wt)
	if _, err := f.call(scope, "workspace_close", closeArgs); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatal("checkout survived the retry")
	}
	if w, err := f.store.load(scope); err != nil || w != nil {
		t.Fatal("workspace survived the retry")
	}
}

func TestWorktreeExpiryRetriesFailedRemoval(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("2", 64)
	cp := f.open(scope)
	wt := f.store.worktreePath(scope)
	runTestGit(t, f.mirror, "worktree", "lock", wt)
	f.now = cp.ExpiresAt
	if count, err := f.store.reapOnce(); err != nil || count != 1 {
		t.Fatalf("orphan lost its capacity reservation: %d, %v", count, err)
	}
	if count, err := f.store.sweep(); err != nil || count != 1 {
		t.Fatalf("startup failed to reserve capacity: %d, %v", count, err)
	}
	runTestGit(t, f.mirror, "worktree", "unlock", wt)
	if count, err := f.store.reapOnce(); err != nil || count != 0 {
		t.Fatalf("orphan retry: %d, %v", count, err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatal("expired checkout survived the retry")
	}
}

func TestWorktreeLifecycleSearchEditPublishAndCleanup(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	f.store.config.threadIdle = true
	scope := strings.Repeat("1", 64)

	// Push a new commit to remote main and verify preflight fetches it.
	if err := os.WriteFile(filepath.Join(f.remote, "src", "extra.txt"), []byte("fresh commit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.remote, "add", "src/extra.txt")
	runTestGit(t, f.remote, "commit", "-m", "second commit")
	newSHA := runTestGit(t, f.remote, "rev-parse", "HEAD")

	// The old SHA is still present in the mirror. A fresh open must fetch
	// and reject the stale approval, even without an intervening preflight.
	if _, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: ".", SHA: f.baseSHA,
		Goal: "Bump version", Criteria: "Tests pass",
	}); err == nil || !strings.Contains(err.Error(), "base commit changed") {
		t.Fatalf("stale pin accepted or unexpected error: %v", err)
	}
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
	cp := openedCheckpoint(cpRaw)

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
	if err != nil || ciStub.(mcp.LargeResult).Value.(map[string]any)["includeReviews"] != true {
		t.Fatalf("unexpected ci stub: %+v, %v", ciStub, err)
	}

	// Confirm PR, make a follow-up edit, re-check, and verify expectedHead.
	idleClose := workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true}
	if _, err := f.call(scope, "workspace_close", idleClose); err == nil {
		t.Fatal("discarded an unresolved publication")
	}
	head1 := strings.Repeat("7", 40)
	confirmRaw, err := f.call(scope, "workspace_confirm", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision,
		PullRequest: &agentgithub.PullRequest{Number: 9, Branch: "substrate/" + cp.Task, Commit: head1, State: "open", URL: "https://github.com/team/project/pull/9"},
	})
	if err != nil {
		t.Fatalf("workspace_confirm: %v", err)
	}
	cp = confirmRaw.(checkpoint)
	f.now = f.now.Add(time.Hour)

	edit4, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/app.go",
		Replace: strPtr(`"v2"`), Content: strPtr(`"v3"`),
	})
	if err != nil {
		t.Fatalf("follow-up edit: %v", err)
	}
	if edit4.(checkpoint).ExpiresAt != cp.ExpiresAt {
		t.Fatal("editing a published task renewed its deadline")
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
	cp := openedCheckpoint(cpRaw)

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
	f.store.config.threadIdle = true
	scope := strings.Repeat("3", 64)
	cpRaw, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: ".", SHA: f.baseSHA,
		Goal: "Bg check", Criteria: "Callback fires",
	})
	if err != nil {
		t.Fatal(err)
	}
	cp := openedCheckpoint(cpRaw)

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

	f.now = f.now.Add(time.Hour)
	startRaw, err := f.call(scope, "workspace_check", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Command: "go test ./...", Image: f.image,
		Background: true, CallbackURL: cbSrv.URL, CallbackToken: token,
	})
	if err != nil || startRaw.(map[string]any)["running"] != true || startRaw.(map[string]any)["limitSeconds"] != 180 {
		t.Fatalf("background start = %+v, %v", startRaw, err)
	}
	rev := startRaw.(map[string]any)["revision"].(int)
	<-started
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: rev, IdleOnly: true}); err == nil {
		t.Fatal("idle close canceled an active check")
	}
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

	w, err := f.store.load(scope)
	if err != nil || !w.Verified || w.CheckedDelta == "" || w.ExpiresAt != f.now.Add(taskLifetime) {
		t.Fatalf("missing background verification: %+v, %v", w, err)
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
		"type=tmpfs,dst=/var/cache/substrate,tmpfs-size=512m",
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
	cp := openedCheckpoint(cpRaw)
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

func (f *worktreeFixture) open(scope string) checkpoint {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_open", workspaceArgs{
		Repository: "team/project", Base: "main", SourceDirectory: f.store.config.SourceDirectory, SHA: f.baseSHA,
		Goal: "Update app", Criteria: "Tests pass",
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return openedCheckpoint(raw)
}

func openedCheckpoint(raw any) checkpoint {
	return raw.(mcp.LargeResult).Value.(openedDraft).checkpoint
}

func (f *worktreeFixture) edit(scope string, cp checkpoint, name, content string) checkpoint {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Content: &content})
	if err != nil {
		f.t.Fatal(err)
	}
	return raw.(checkpoint)
}

func (f *worktreeFixture) check(scope string, cp checkpoint) checkpoint {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.store.image})
	if err != nil {
		f.t.Fatal(err)
	}
	if !raw.(map[string]any)["verified"].(bool) {
		f.t.Fatalf("check failed: %+v", raw)
	}
	w, err := f.store.load(scope)
	if err != nil {
		f.t.Fatal(err)
	}
	return w.checkpoint
}

func TestWorktreeDockerGuest(t *testing.T) {
	image := os.Getenv("SUBSTRATE_TEST_WORKTREE_GO_IMAGE")
	if !imageID.MatchString(image) {
		t.Skip("set SUBSTRATE_TEST_WORKTREE_GO_IMAGE to a local Go image ID for the Docker test")
	}
	t.Setenv("SUBSTRATE_SANDBOX_WORKER_TOKEN", "test-only")
	f := newWorktreeFixture(t, true, ".")
	f.store.image = image
	f.store.runWorktree = f.store.execWorktreeDocker
	f.store.config.Worktree.TimeoutSeconds = 120
	f.store.config.Check = `set -eu
test "$(id -u)" = 65532
test ! -s .git
test ! -e /sys/class/net/eth0
test ! -S /var/run/docker.sock
test -z "${SUBSTRATE_SANDBOX_WORKER_TOKEN:-}"
# Virtualized bind mounts can report writable modes on read-only files.
if ( : >> src/app.go ) 2>/dev/null; then exit 1; fi
test ! -e "$HOME/previous"
touch "$HOME/previous"
go test ./src`
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	cp = f.edit(scope, cp, "go.mod", "module example.org/project\n\ngo 1.23\n")
	cp = f.edit(scope, cp, "src/app_test.go", `package src
import ("os"; "testing")
func TestGolden(t *testing.T) {
	data, err := os.ReadFile("testdata/golden.out")
	if err != nil || string(data) != Version {t.Fatal("missing fixture")}
}
`)
	cp = f.edit(scope, cp, ".gitignore", "*.out\n")
	cp = f.edit(scope, cp, "src/testdata/golden.out", "v1")
	cp = f.check(scope, cp)
	// The second guest must see both the fresh base and the ignored
	// fixture carried over from the first checkout.
	sha := f.advance("src/app.go", "package src\nconst Version = \"v2\"\n")
	raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, RefreshBase: sha})
	if err != nil {
		t.Fatal(err)
	}
	cp = raw.(checkpoint)
	raw, err = f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/testdata/golden.out", Replace: strPtr("v1"), Content: strPtr("v2"),
	})
	if err != nil {
		t.Fatal(err)
	}
	cp = raw.(checkpoint)
	f.check(scope, cp)
}

func TestWorktreePublishIncludesInputsIgnoredBeforeAndAfterCreation(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	cp = f.edit(scope, cp, "src/testdata/first.out", "golden-one")
	cp = f.edit(scope, cp, ".gitignore", "*.out\n")
	cp = f.edit(scope, cp, "src/testdata/second.out", "golden-two")
	cp = f.check(scope, cp)
	f.restart()
	// Checkpoints advance the revision without changing the verified bytes.
	raw, err := f.call(scope, "workspace_checkpoint", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Completed: "Add fixtures", Next: "Publish", Evidence: "Tests passed",
	})
	if err != nil {
		t.Fatal(err)
	}
	cp = raw.(checkpoint)
	var review string
	for _, tool := range []string{"workspace_read", "workspace_search", "workspace_diff"} {
		raw, err := f.call(scope, tool, workspaceArgs{Task: cp.Task, Revision: cp.Revision, Query: "golden-"})
		if err != nil {
			t.Fatal(err)
		}
		review = raw.(map[string]any)["chunk"].(string)
		for _, name := range []string{"src/testdata/first.out", "src/testdata/second.out"} {
			if !strings.Contains(review, name) {
				t.Errorf("%s omitted %s", tool, name)
			}
		}
	}
	pub, err := f.call(scope, "workspace_publish", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "New inputs", Body: "Verified"})
	if err != nil {
		t.Fatal(err)
	}
	d := pub.(mcp.LargeResult).Value.(map[string]any)["githubDelta"].(agentgithub.Delta)
	if !d.Verified || len(d.Changed) != 3 || string(d.Changed["src/testdata/first.out"].Data) != "golden-one" || string(d.Changed["src/testdata/second.out"].Data) != "golden-two" {
		t.Fatalf("verified delta omitted inputs: %+v", d)
	}
}

func TestWorktreeInterruptedEditRefusesStaleVerification(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	cp = f.edit(scope, cp, "new.txt", "verified")
	cp = f.check(scope, cp)
	wt := f.store.worktreePath(scope)
	// A failed checkpoint must leave the old verified file intact.
	pending := filepath.Join(f.stateDir, scope+".pending")
	if err := os.Mkdir(pending, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "new.txt", Content: strPtr("unchecked")}); err == nil {
		t.Fatal("expected checkpoint failure")
	}
	if err := os.Remove(pending); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(wt, "new.txt")
	if data, err := os.ReadFile(name); err != nil || string(data) != "verified" {
		t.Errorf("failed checkpoint altered verified file: %q, %v", data, err)
	}
	// Simulate a worker restarting with the old snapshot but new bytes.
	if err := os.WriteFile(name, []byte("changed on disk"), 0o644); err != nil {
		t.Fatal(err)
	}
	f.restart()
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	d := agentgithub.Delta{
		Repository: "team/project", Base: "main", SHA: cp.SHA, Task: cp.Task, Revision: cp.Revision,
		Verified: true, OutputDigest: cp.OutputDigest, OriginalTreeSHA: w.RootTreeSHA,
		Changed: agentgithub.Files{"new.txt": {Data: []byte("changed on disk")}},
	}
	review, err := d.Review()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.call(scope, "workspace_publish", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Stale", Body: "Old verification"}); err == nil {
		t.Fatal("published an exact review of unchecked bytes")
	}
	f.check(scope, cp)
}

func TestWorktreeRejectsChangesDuringCheck(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	f.execFn = func(_ context.Context, wtDir, _ string, _ bool) (result, error) {
		return result{}, os.WriteFile(filepath.Join(wtDir, "new.txt"), []byte("unexpected"), 0o644)
	}
	if _, err := f.call(scope, "workspace_check", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: f.store.config.Check, Image: f.image}); err == nil {
		t.Fatal("verified files that changed during the check")
	}
	w, err := f.store.load(scope)
	if err != nil || w.Verified {
		t.Fatalf("changed check persisted as verified: %+v, %v", w, err)
	}
}

func TestWorktreeRejectsMixedBackendAndExcessiveWatchTime(t *testing.T) {
	f := newWorktreeFixture(t, true, "")
	cfg := f.store.config
	for _, tc := range []struct {
		actor   *actorConfig
		vm      *actorConfig
		timeout int
		image   string
		want    string
	}{
		{&actorConfig{}, nil, 120, f.image, "cannot be combined with agentSubstrate"},
		{nil, nil, 3601, f.image, "backgroundSeconds must be between 30 and 3600"},
		{nil, &actorConfig{CLI: "/bin/true", TokenFile: "/private/api-token", Space: "builds", Context: "kind-kind", Template: "go", Image: f.image}, 901, "", "backgroundSeconds must be between 30 and 900"},
	} {
		cfg.Actor, cfg.Worktree.Actor, cfg.Worktree.BackgroundSeconds = tc.actor, tc.vm, tc.timeout
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f.configPath, data, 0o600); err != nil {
			t.Fatal(err)
		}
		store, err := openWorkspaces(f.configPath, tc.image)
		if store != nil {
			_ = store.disk.Close()
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("openWorkspaces = %v, want %q", err, tc.want)
		}
	}
}

func TestWorktreeRejectsEditsBelowSubmodulesAndSymlinks(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	runTestGit(t, f.remote, "update-index", "--add", "--cacheinfo", "160000,"+f.baseSHA+",src/vendor/dep")
	if err := os.Symlink("src", filepath.Join(f.remote, "lib")); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.remote, "add", "lib")
	runTestGit(t, f.remote, "commit", "-m", "add nested submodule and symlink")
	f.baseSHA = runTestGit(t, f.remote, "rev-parse", "HEAD")
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	for _, name := range []string{"src/vendor/dep/new/input.txt", "lib/new/input.txt"} {
		_, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Content: strPtr("unchecked")})
		if err == nil {
			t.Fatalf("unexpected edit accepted: %s", name)
		}
		if _, err := os.Stat(filepath.Join(f.store.worktreePath(scope), name)); !os.IsNotExist(err) {
			t.Fatalf("unexpected file %s: %v", name, err)
		}
	}
	cp = f.edit(scope, cp, "src/vendor/dependency.txt", "ok")
	f.check(scope, cp)
}

func TestWorktreeRejectsBinaryAndOversizedDeletesBeforeInvalidation(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	if err := os.WriteFile(filepath.Join(f.remote, "small.bin"), []byte{1, 0, 2}, 0o644); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.remote, "add", "small.bin")
	runTestGit(t, f.remote, "commit", "-m", "add binary")
	f.baseSHA = runTestGit(t, f.remote, "rev-parse", "HEAD")
	scope := strings.Repeat("a", 64)
	cp := f.check(scope, f.open(scope))
	for _, name := range []string{"small.bin", "big.bin"} {
		if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Delete: true}); err == nil {
			t.Fatalf("deleted %s", name)
		}
		if _, err := os.Stat(filepath.Join(f.store.worktreePath(scope), name)); err != nil {
			t.Fatal(err)
		}
	}
	w, err := f.store.load(scope)
	if err != nil || w.Revision != cp.Revision || !w.Verified {
		t.Fatalf("rejected deletion changed checkpoint: %+v, %v", w, err)
	}
}

func TestWorktreeDeltaUsesExactBytesAndModesDespiteGitNormalization(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	runTestGit(t, f.mirror, "config", "core.filemode", "false")
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	cp = f.edit(scope, cp, ".gitattributes", "*.go text eol=lf\n")
	const crlf = "package src\r\n\r\nconst Version = \"v1\"\r\n"
	cp = f.edit(scope, cp, "src/app.go", crlf)
	raw, err := f.call(scope, "workspace_edit", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Path: "src/run.sh",
		Content: strPtr("#!/bin/sh\necho ok\n"), Executable: boolPtr(false),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.restart()
	f.check(scope, raw.(checkpoint))
	w, err := f.store.load(scope)
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.store.worktreeDelta(t.Context(), scope, w)
	if err != nil || len(d.Changed) != 3 || string(d.Changed["src/app.go"].Data) != crlf ||
		!d.OriginalChanged["src/run.sh"].Executable || d.Changed["src/run.sh"].Executable {
		t.Fatalf("normalized away a verified edit: %+v, %v", d, err)
	}
}

func TestWorktreeOpenFromGoal(t *testing.T) {
	f := newWorktreeFixture(t, true, "src")
	f.store.config.Profile = &repositoryProfile{Instructions: "Read the guide", Setup: "Vendored", Review: "Inspect output", MaxExecutions: 7}
	for _, tool := range f.store.tools() {
		if tool.Name == "workspace_open" && !slices.Equal(tool.Input["required"].([]string), []string{"goal", "criteria"}) {
			t.Fatalf("workspace_open requires %v", tool.Input["required"])
		}
	}
	// The head moves after the mirror was made: the call must fetch it itself.
	head := f.advance("src/app.go", "package src\n")
	scope := strings.Repeat("a", 64)
	goal := workspaceArgs{Goal: "Update app", Criteria: "Tests pass"}
	for _, bad := range []workspaceArgs{
		{Repository: "team/other"},
		{Base: "next"},
		{SourceDirectory: "lib"},
		{SHA: f.baseSHA},
		{SHA: "main"},
	} {
		bad.Goal, bad.Criteria = goal.Goal, goal.Criteria
		if _, err := f.call(scope, "workspace_open", bad); err == nil {
			t.Fatalf("accepted a wrong pin: %+v", bad)
		}
	}
	open := func() openedDraft {
		t.Helper()
		raw, err := f.call(scope, "workspace_open", goal)
		if err != nil {
			t.Fatal(err)
		}
		return raw.(mcp.LargeResult).Value.(openedDraft)
	}
	got := open()
	if got.SHA != head || got.Repository != "team/project" || got.Base != "main" || got.Command != "go test ./..." ||
		got.Image != f.image || !got.AllowExec || got.BackgroundCheckSeconds != 120 ||
		got.Instructions != "Read the guide" || got.Setup != "Vendored" || got.Review != "Inspect output" || got.MaxExecutions != 7 {
		t.Fatalf("unexpected draft: %+v", got)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"task", "revision", "phase", "expiresAt", "sha"} {
		if top[key] == nil {
			t.Fatalf("%s is not at the top level: %s", key, raw)
		}
	}
	// Reopening keeps the draft and its pin, even after the base moves.
	f.advance("src/app.go", "package src // moved\n")
	if again := open(); !reflect.DeepEqual(again, got) {
		t.Fatalf("reopening changed the answer: %+v", again)
	}
	other := goal
	other.Goal = "Something else"
	if _, err := f.call(scope, "workspace_open", other); err == nil {
		t.Fatal("replaced a live draft")
	}
}

func TestWorktreeOpenWithoutLiveFetchKeepsPins(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	f.store.config.Worktree.FetchBeforeOpen = false
	if _, err := f.call(strings.Repeat("a", 64), "workspace_open", workspaceArgs{Goal: "Update app", Criteria: "Tests pass"}); err == nil {
		t.Fatal("opened without pins from a mirror that is not fetched")
	}
}

// Git's helpers would load on after a fetch is stopped, and leave their part of
// a pack in the mirror.
func TestWorktreeStoppedFetchLeavesNothing(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	random := make([]byte, 256<<10)
	if _, err := rand.Read(random); err != nil {
		t.Fatal(err)
	}
	head := f.commit(map[string]string{"random.bin": string(random)})
	resume, survived := filepath.Join(f.dir, "resume"), filepath.Join(f.dir, "survived")
	stalls := filepath.Join(f.dir, "stalls")
	if err := os.WriteFile(stalls, []byte(`#!/bin/sh
eval "git ${2#git-}" | {
	dd bs=1 count=100000 2>/dev/null
	until [ -e "`+resume+`" ] || ! [ -d "`+f.dir+`" ]; do sleep 0.1; done
	: >"`+survived+`"
}
`), 0o700); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.mirror, "config", "core.sshCommand", stalls)
	runTestGit(t, f.mirror, "config", "ssh.variant", "simple")
	runTestGit(t, f.mirror, "config", "fetch.unpackLimit", "1") // a pack, however few objects come
	partial := func() []string {
		names, err := filepath.Glob(filepath.Join(f.mirror, "objects", "pack", "tmp_*"))
		if err != nil {
			t.Fatal(err)
		}
		return names
	}

	f.store.config.Worktree.RemoteURL = "ssh://example.com" + f.remote
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := f.store.liveBase(ctx)
		done <- err
	}()
	for len(partial()) == 0 {
		select {
		case err := <-done:
			t.Fatalf("the fetch ended before it stalled: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a stopped fetch succeeded")
	}
	if left := partial(); len(left) != 0 {
		t.Fatalf("a stopped fetch left %v", left)
	}
	if err := os.WriteFile(resume, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if _, err := os.Stat(survived); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a process of the stopped fetch went on: %v", err)
	}

	f.store.config.Worktree.RemoteURL = f.remote
	if sha, err := f.store.liveBase(t.Context()); err != nil || sha != head {
		t.Fatalf("the next fetch gave %q instead of %q: %v", sha, head, err)
	}
}

// A caller who leaves must not stop Git as it tidies the mirror.
func TestWorktreeTidiesItsMirrorApartFromTheFetch(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	began, resume := filepath.Join(f.dir, "began"), filepath.Join(f.dir, "resume")
	hook := filepath.Join(f.mirror, "hooks", "pre-auto-gc")
	if err := os.MkdirAll(filepath.Dir(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n: >\""+began+"\"\nuntil [ -e \""+resume+"\" ] || ! [ -d \""+f.dir+"\" ]; do sleep 0.1; done\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.mirror, "config", "fetch.unpackLimit", "1") // every fetch adds a pack
	runTestGit(t, f.mirror, "config", "gc.autoDetach", "false")
	for _, content := range []string{"one", "two"} {
		f.commit(map[string]string{"packs.txt": content})
		if _, err := f.store.liveBase(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	runTestGit(t, f.mirror, "config", "gc.autoPackLimit", "1")
	f.commit(map[string]string{"packs.txt": "three"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		f.store.gitMu.Lock()
		defer f.store.gitMu.Unlock()
		done <- f.store.fetchMirrorLocked(ctx)
	}()
	for {
		if _, err := os.Stat(began); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("nothing was tidied: %v", err)
		case <-time.After(10 * time.Millisecond):
		}
	}
	cancel()
	if err := os.WriteFile(resume, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if packs, err := filepath.Glob(filepath.Join(f.mirror, "objects", "pack", "pack-*.pack")); err != nil || len(packs) != 1 {
		t.Fatalf("%d packs are left: %v", len(packs), err)
	}
	if locks, err := filepath.Glob(filepath.Join(f.mirror, "objects", "*.lock")); err != nil || len(locks) != 0 {
		t.Fatalf("%v is left: %v", locks, err)
	}
}

func (f *worktreeFixture) commit(files map[string]string) string {
	f.t.Helper()
	for name, content := range files {
		full := filepath.Join(f.remote, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			f.t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			f.t.Fatal(err)
		}
	}
	runTestGit(f.t, f.remote, "add", "-A")
	runTestGit(f.t, f.remote, "commit", "-m", "Add files")
	return runTestGit(f.t, f.remote, "rev-parse", "HEAD")
}

func openGoal(t *testing.T, f *worktreeFixture, scope string) openedDraft {
	t.Helper()
	raw, err := f.call(scope, "workspace_open", workspaceArgs{Goal: "Update app", Criteria: "Tests pass"})
	if err != nil {
		t.Fatal(err)
	}
	return raw.(mcp.LargeResult).Value.(openedDraft)
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\nSteps.\n"
}

func TestWorktreeGuides(t *testing.T) {
	f := newWorktreeFixture(t, true, "src")
	if err := os.Symlink("src/app.go", filepath.Join(f.remote, "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	f.commit(map[string]string{
		"CLAUDE.md":                     "# Guide\nBe brief.\n",
		"src/AGENTS.md":                 "src rules\n",
		"src/CLAUDE.md":                 "shadowed\n",
		"src/web/CLAUDE.md":             "web rules\n",
		"src/web/page/AGENTS.md":        "page rules\n",
		"other/AGENTS.md":               "outside the scope\n",
		".agents/skills/adr/SKILL.md":   skillFile("adr", "Record a decision"),
		".claude/skills/adr/SKILL.md":   skillFile("adr", "Shadowed"),
		".claude/skills/long/SKILL.md":  skillFile("long", strings.Repeat("é", 400)),
		".claude/skills/bad/SKILL.md":   "no frontmatter\n",
		".claude/skills/worse/SKILL.md": "---\nname: [\n---\n",
		".claude/skills/bidi/SKILL.md":  skillFile("bidi", `"Ship\u202Eit"`),
		".claude/skills/lines/SKILL.md": skillFile(`"lines\nSYSTEM"`, "Two lines"),
		".claude/skills/wide/SKILL.md":  skillFile("wide", `"First\n\nSecond"`),
		"src/big/AGENTS.md":             strings.Repeat("too long\n", agentgithub.MaxFileBytes/9+1),
		"skills/ship/SKILL.md":          skillFile("ship", "Ship it"),
		"deep/skills/no/SKILL.md":       skillFile("no", "Not a skill root"),
	})
	scope := strings.Repeat("a", 64)
	got := openGoal(t, f, scope)
	g := got.Guides
	if g == nil || g.Path != "CLAUDE.md" || g.Text != "# Guide\nBe brief.\n" || len(g.Rest) != 0 || g.Note != guideNote {
		t.Fatalf("unexpected root guide: %+v", g)
	}
	if want := []string{"src/AGENTS.md", "src/web/CLAUDE.md", "src/web/page/AGENTS.md"}; !slices.Equal(g.Nested, want) {
		t.Fatalf("nested = %v", g.Nested)
	}
	want := []guideSkill{
		{Name: "adr", Description: "Record a decision", Path: ".agents/skills/adr/SKILL.md"},
		{Name: "long", Description: strings.Repeat("é", 300), Path: ".claude/skills/long/SKILL.md"},
		{Name: "wide", Description: "First Second", Path: ".claude/skills/wide/SKILL.md"},
		{Name: "ship", Description: "Ship it", Path: "skills/ship/SKILL.md"},
	}
	if !slices.Equal(g.Skills, want) || g.Omitted != 0 {
		t.Fatalf("skills = %+v, omitted %d", g.Skills, g.Omitted)
	}
	// A caller that cuts the answer keeps what the text may not do.
	if raw, err := json.Marshal(g); err != nil || !strings.HasPrefix(string(raw), `{"note":`) {
		t.Fatalf("the note does not come first: %.80s", raw)
	}

	cp := got.checkpoint
	read := func(name string) (any, error) {
		return f.call(scope, "workspace_read", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name})
	}
	for _, name := range []string{"CLAUDE.md", ".agents/skills/adr/SKILL.md"} {
		if _, err := read(name); err != nil {
			t.Fatalf("cannot read %s again: %v", name, err)
		}
	}
	for _, name := range []string{"README.md", "other/AGENTS.md", "AGENTS.md"} {
		if _, err := read(name); err == nil {
			t.Fatalf("read %s", name)
		}
	}
	status, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil || status.(map[string]any)["guide"] != "CLAUDE.md" {
		t.Fatalf("status guide = %v, %v", status, err)
	}

	edit := func(name string) []string {
		t.Helper()
		raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: name, Content: strPtr("edited\n")})
		if err != nil {
			t.Fatal(err)
		}
		if large, ok := raw.(mcp.LargeResult); ok {
			raw = large.Value
		}
		if e, ok := raw.(editedDraft); ok {
			cp = e.checkpoint
			return e.Guides
		}
		cp = raw.(checkpoint)
		return nil
	}
	if got := edit("src/web/page/a/b.txt"); !slices.Equal(got, []string{"src/AGENTS.md", "src/web/CLAUDE.md", "src/web/page/AGENTS.md"}) {
		t.Fatalf("edit guides = %v", got)
	}
	// Edits do not change what the base commit says.
	edit("src/AGENTS.md")
	edit("src/new/AGENTS.md")
	if got := edit("src/new/file.txt"); !slices.Equal(got, []string{"src/AGENTS.md"}) {
		t.Fatalf("an added guide is read from the draft: %v", got)
	}
	again := openGoal(t, f, scope)
	if !reflect.DeepEqual(again.Guides, g) {
		t.Fatalf("reopening read the edited tree: %+v", again.Guides)
	}
}

func TestWorktreeWithoutGuides(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	got := openGoal(t, f, scope)
	if got.Guides != nil {
		t.Fatalf("guides of a repository without any: %+v", got.Guides)
	}
	status, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := status.(map[string]any)["guide"]; ok {
		t.Fatal("status names a guide that does not exist")
	}
	cp := got.checkpoint
	raw, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "src/app.go", Content: strPtr("package src\n")})
	if _, ok := raw.(checkpoint); err != nil || !ok {
		t.Fatalf("edit = %T, %v", raw, err)
	}
}

func TestWorktreeLongGuideFits(t *testing.T) {
	// Angle brackets and quotes grow the most under two rounds of encoding.
	body := strings.Repeat("Use \"<tag>\" and \\ here.\n", 40)
	sections := func(n int) string {
		var b strings.Builder
		b.WriteString("# Guide\n")
		for i := range n {
			fmt.Fprintf(&b, "## Part %d\n```sh\n# not a heading\n```\n%s", i, body)
		}
		return b.String()
	}
	for name, guide := range map[string]string{
		"headings":       sections(60),
		"one section":    "# Guide\n## All of it\n" + strings.Repeat(body, 60),
		"one long line":  strings.Repeat("<", 60<<10),
		"many headings":  "# Guide\n" + strings.Repeat("## <a>\n"+body, 300),
		"no last break":  strings.TrimSuffix(sections(60), "\n"),
		"fits untouched": sections(3),
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorktreeFixture(t, true, ".")
			files := map[string]string{"AGENTS.md": guide}
			for i := range 45 {
				files[fmt.Sprintf("skills/s%02d/SKILL.md", i)] = skillFile(fmt.Sprintf("s%02d", i), strings.Repeat("d", 300))
				files[fmt.Sprintf("pkg%02d/AGENTS.md", i)] = "rules\n"
			}
			f.commit(files)
			got := openGoal(t, f, strings.Repeat("a", 64))
			raw, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			quoted, err := json.Marshal(string(raw))
			if err != nil {
				t.Fatal(err)
			}
			if len(quoted) >= 44<<10 {
				t.Fatalf("result is %d bytes encoded twice", len(quoted))
			}
			g := got.Guides
			if len(g.Skills) != maxSkills || len(g.Nested) != 45 || g.Path != "AGENTS.md" {
				t.Fatalf("lists cut before the text: %d skills, %d nested", len(g.Skills), len(g.Nested))
			}
			if g.Omitted != 45-maxSkills {
				t.Fatalf("omitted = %d", g.Omitted)
			}
			lines := strings.Split(strings.TrimSuffix(guide, "\n"), "\n")
			if name == "fits untouched" {
				if g.Text != guide || len(g.Rest) != 0 {
					t.Fatal("cut a guide that fits")
				}
				return
			}
			if !strings.HasPrefix(guide, g.Text) || len(g.Rest) == 0 || len(g.Rest) > maxRestSections {
				t.Fatalf("text %d bytes, %d rest entries", len(g.Text), len(g.Rest))
			}
			next := strings.Count(g.Text, "\n") + 1
			for _, part := range g.Rest {
				if part.StartLine != next || part.EndLine < part.StartLine {
					t.Fatalf("gap in rest at line %d: %+v", next, part)
				}
				next = part.EndLine + 1
			}
			if next != len(lines)+1 {
				t.Fatalf("rest ends at %d of %d lines", next-1, len(lines))
			}
			if name != "one long line" && len(g.Text) < 2<<10 {
				t.Fatalf("kept only %d bytes", len(g.Text))
			}
			if name == "headings" {
				first := g.Rest[0]
				if !strings.HasPrefix(first.Heading, "## Part ") || lines[first.StartLine-1] != first.Heading {
					t.Fatalf("not cut at a heading: %+v", first)
				}
				for _, part := range g.Rest {
					if part.Heading == "# not a heading" {
						t.Fatal("read a heading inside a code fence")
					}
				}
			}
		})
	}
}

// publish opens the draft's pull request without a check.
func (f *worktreeFixture) publish(scope string, cp checkpoint) {
	f.t.Helper()
	review, _ := f.diff(scope, cp)
	if _, err := f.call(scope, "workspace_publish", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Fix", Body: "Fixes it"}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *worktreeFixture) confirm(scope string, cp checkpoint) checkpoint {
	f.t.Helper()
	raw, err := f.call(scope, "workspace_confirm", workspaceArgs{Task: cp.Task, Revision: cp.Revision, PullRequest: &agentgithub.PullRequest{
		Number: 9, Branch: "substrate/" + cp.Task, State: "open", Commit: strings.Repeat("7", 40),
	}})
	if err != nil {
		f.t.Fatal(err)
	}
	return raw.(checkpoint)
}

// Once a pull request is merged, nobody needs a draft that holds nothing
// more than it, and its conversation is free for the next change.
func TestWorktreeIdleCloseEndsAPublishedDraft(t *testing.T) {
	run := func(exitCode int) func(*worktreeFixture, string, checkpoint) checkpoint {
		return func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			f.exitCode = exitCode
			raw, err := f.call(scope, "workspace_exec", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Command: "go vet ./..."})
			if err != nil {
				f.t.Fatal(err)
			}
			cp.Revision = raw.(map[string]any)["revision"].(int)
			return cp
		}
	}
	for name, tc := range map[string]struct {
		checked bool                                                             // before the publication
		since   func(f *worktreeFixture, scope string, cp checkpoint) checkpoint // the publication was confirmed
		kept    bool
	}{
		"nothing": {since: func(_ *worktreeFixture, _ string, cp checkpoint) checkpoint { return cp }},
		"a note of the progress": {since: func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			raw, err := f.call(scope, "workspace_checkpoint", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Completed: "Published", Next: "Wait", Evidence: "None"})
			if err != nil {
				f.t.Fatal(err)
			}
			return raw.(checkpoint)
		}},
		"a command":                       {since: run(0)},
		"a failed command":                {since: run(1)},
		"a command, the check had passed": {checked: true, since: run(0)},
		"an edit": {since: func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			return f.edit(scope, cp, "README.md", "two\n")
		}, kept: true},
		"a second publication": {since: func(f *worktreeFixture, scope string, cp checkpoint) checkpoint {
			cp = f.edit(scope, cp, "README.md", "two\n")
			f.publish(scope, cp)
			return cp
		}, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWorktreeFixture(t, true, ".")
			scope := strings.Repeat("a", 64)
			cp := f.edit(scope, f.open(scope), "README.md", "one\n")
			if tc.checked {
				cp = f.check(scope, cp)
			}
			f.publish(scope, cp)
			cp = tc.since(f, scope, f.confirm(scope, cp))
			raw, err := f.call(scope, "workspace_status", workspaceArgs{})
			if err != nil {
				t.Fatal(err)
			}
			// The server compares this commit with the one that was merged.
			wire, _ := json.Marshal(raw)
			var status struct {
				Checkpoint struct {
					Task        string
					Revision    int
					PullRequest struct{ Commit string }
				}
			}
			if err := json.Unmarshal(wire, &status); err != nil || status.Checkpoint.Task != cp.Task || status.Checkpoint.Revision != cp.Revision || status.Checkpoint.PullRequest.Commit != strings.Repeat("7", 40) {
				t.Fatalf("the status says %+v, %v", status, err)
			}
			raw, err = f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true})
			if tc.kept {
				if w, loadErr := f.store.load(scope); err == nil || loadErr != nil || w == nil {
					t.Fatalf("discarded what the pull request lacks: %+v, %v, %v", raw, err, loadErr)
				}
				return
			}
			if err != nil || !raw.(map[string]bool)["discarded"] {
				t.Fatalf("the draft stayed: %+v, %v", raw, err)
			}
			if next := f.open(scope); next.Task == cp.Task {
				t.Fatal("the next change got the old draft")
			}
		})
	}
}

// The server ends a draft without an approval if its status counts no edit, and
// holds the close to the revision it read. So every edit has to show in both.
func TestWorktreeStatusCountsWhatADraftHolds(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	status := func() map[string]any {
		t.Helper()
		raw, err := f.call(scope, "workspace_status", workspaceArgs{})
		if err != nil {
			t.Fatal(err)
		}
		wire, _ := json.Marshal(raw)
		var out struct{ Checkpoint map[string]any }
		if err := json.Unmarshal(wire, &out); err != nil {
			t.Fatal(err)
		}
		return out.Checkpoint
	}
	cp := f.open(scope)
	if got := status(); got["edits"] != 0.0 || got["revision"] != float64(cp.Revision) {
		t.Fatalf("a new draft: %v", got)
	}
	cp = f.check(scope, cp)
	before := status()
	if before["edits"] != 0.0 || before["revision"] != float64(cp.Revision) {
		t.Fatalf("a checked draft: %v", before)
	}
	seen := cp
	cp = f.edit(scope, cp, "README.md", "one\n")
	if got := status(); got["edits"] != 1.0 || got["revision"] == before["revision"] {
		t.Fatalf("an edited draft: %v", got)
	}
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: seen.Task, Revision: seen.Revision, IdleOnly: true}); !errors.Is(err, errStale) {
		t.Fatalf("an edit after the status was discarded: %v", err)
	}
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true}); err != nil {
		t.Fatal(err)
	}
}

// A full worker makes room by dropping a draft whose work is all on a pull
// request, and never one that holds anything else.
func TestWorktreeFullWorkerFreesAPublishedDraft(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	f.store.config.threadIdle = true
	id := func(i int) string { return fmt.Sprintf("%064x", i) }
	save := func(i int, expires time.Duration, change func(*workspace)) {
		t.Helper()
		w := &workspace{
			checkpoint: checkpoint{Task: fmt.Sprintf("%032x", i), Revision: 4, SHA: f.baseSHA, Goal: "Goal", Criteria: "Criteria", Phase: "verified", ExpiresAt: f.now.Add(expires)},
			Project:    f.store.projectID(), ThreadIdle: true,
		}
		if change != nil {
			change(w)
		}
		if err := f.store.save(id(i), w); err != nil {
			t.Fatal(err)
		}
	}
	published := func(state, phase string) func(*workspace) {
		return func(w *workspace) {
			w.PR = &agentgithub.PullRequest{Number: 7, State: state, Branch: "substrate/" + w.Task, Commit: strings.Repeat("7", 40)}
			w.PublishedHead, w.PublishedRevision, w.Phase = w.PR.Commit, w.Revision, phase
		}
	}
	const openFirst, openLater, closed, edited, pending = 1, 2, 3, 4, 5
	save(openFirst, 2*time.Hour, published("open", "published"))
	save(openLater, 3*time.Hour, published("open", "published"))
	save(closed, 9*time.Hour, published("closed", "published"))
	save(edited, time.Hour, published("closed", "edited"))
	save(pending, time.Hour, func(w *workspace) {
		published("open", "published")(w)
		w.PublishIntent, w.PublishRevision = "intent", w.Revision
	})
	for i := pending + 1; i <= maxTasks; i++ {
		save(i, time.Hour, nil)
	}
	kept := func(i int) bool {
		_, err := f.store.disk.Lstat(id(i) + ".task")
		return err == nil
	}
	for n, want := range []int{closed, openFirst, openLater} {
		f.open(fmt.Sprintf("%064x", 100+n))
		if kept(want) {
			t.Fatalf("opening draft %d kept draft %d", n, want)
		}
	}
	if _, err := f.call(strings.Repeat("a", 64), "workspace_open", workspaceArgs{Goal: "One more", Criteria: "None"}); err == nil || !strings.Contains(err.Error(), "has 16 drafts, which is its limit") || !strings.Contains(err.Error(), "End sandbox") {
		t.Fatalf("opened past capacity: %v", err)
	}
	for i := edited; i <= maxTasks; i++ {
		if !kept(i) {
			t.Fatalf("lost draft %d, which holds unpublished work", i)
		}
	}
}
