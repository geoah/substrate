package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

func TestCheckedDirectory(t *testing.T) {
	t.Parallel()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("outside", []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := install(root, "src", agentgithub.Files{"src/file": {Data: []byte("ok")}}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"outside", "src/../outside", "src/.git/config"} {
		if install(root, "src", agentgithub.Files{name: {}}) == nil {
			t.Fatalf("wrote %s", name)
		}
	}
	files, err := readFiles(root, "src")
	if err != nil || string(files["src/file"].Data) != "ok" {
		t.Fatalf("%v %v", files, err)
	}
	if err := root.Symlink("../outside", "src/link"); err != nil {
		t.Fatal(err)
	}
	if _, err := readFiles(root, "src"); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestLargeDraftRoundTrip(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	files := make(agentgithub.Files)
	for i := range 1025 {
		files[fmt.Sprintf("src/%04d", i)] = agentgithub.File{Data: []byte("ok")}
	}
	if err := install(root, "src", files); err != nil {
		t.Fatal(err)
	}
	got, err := readFiles(root, "src")
	if err != nil || len(got) != len(files) {
		t.Fatal(len(got), err)
	}
}

func TestCheckEnvPreservesToolchainAndStripsSecrets(t *testing.T) {
	t.Parallel()
	base := []string{
		"PATH=/opt/tools/bin:/usr/bin",
		"GOPATH=/var/cache/go",
		"BAZEL_USER_ROOT=/var/cache/bazel",
		"WORKSPACE_SHA=deadbeef",
		"HTTP_PROXY=http://proxy.example:8080",
		"http_proxy=http://proxy.example:8080",
		"HOME=/root",
		"CGO_ENABLED=1",
	}
	env := checkEnv(base, true)
	joined := strings.Join(env, "\n")
	for _, forbidden := range []string{"WORKSPACE_SHA=", "HTTP_PROXY=", "http_proxy=", "HOME=/root"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("leaked env entry %q in %v", forbidden, env)
		}
	}
	for _, want := range []string{
		"PATH=/usr/local/go/bin:/opt/tools/bin:/usr/bin",
		"GOPATH=/var/cache/go",
		"BAZEL_USER_ROOT=/var/cache/bazel",
		"CGO_ENABLED=1",
		"GOPROXY=off",
		"HOME=/var/cache/substrate",
		"GOCACHE=/var/cache/substrate/go-build",
	} {
		if !slices.Contains(env, want) {
			t.Fatalf("missing expected env %q in %v", want, env)
		}
	}
	// Ensure no duplicate keys exist.
	seen := make(map[string]bool)
	for _, pair := range env {
		k, _, _ := strings.Cut(pair, "=")
		if seen[k] {
			t.Fatalf("duplicate env key %s in %v", k, env)
		}
		seen[k] = true
	}
}

func TestRunCheckKillsProcessGroupOnTimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := runCheck(ctx, dir, "sleep 30 & wait", false); err == nil {
		t.Fatal("expected timeout error")
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Fatalf("process group cleanup stalled for %s", elapsed)
	}
}

func TestAtomicInstallPreservesOutsideOnFailure(t *testing.T) {
	t.Parallel()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := install(root, "src", agentgithub.Files{"src/a": {Data: []byte("one")}}); err != nil {
		t.Fatal(err)
	}
	if install(root, "src", agentgithub.Files{"other/b": {Data: []byte("bad")}}) == nil {
		t.Fatal("accepted file outside dir")
	}
	files, err := readFiles(root, "src")
	if err != nil || string(files["src/a"].Data) != "one" {
		t.Fatalf("failed install corrupted existing dir: %v %v", files, err)
	}
}

func initTestGitRepo(t *testing.T, dir string, files map[string]string) (headSHA, treeSHA string) {
	t.Helper()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for name, body := range files {
		full := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test")
	runGit("add", "-A")
	runGit("commit", "-m", "init")
	return runGit("rev-parse", "HEAD"), runGit("rev-parse", "HEAD^{tree}")
}

func TestRootCheckoutInstallPreservesGitAndCleansAddedFiles(t *testing.T) {
	t.Parallel()
	work := t.TempDir()
	state := t.TempDir()
	_, wantTree := initTestGitRepo(t, work, map[string]string{
		".github/workflows/ci.yml": "name: ci\n",
		"README.md":                "original\n",
		"remove.txt":               "delete me\n",
		"src/keep.txt":             "keep\n",
	})
	workRoot, err := os.OpenRoot(work)
	if err != nil {
		t.Fatal(err)
	}
	defer workRoot.Close()
	stateRoot, err := os.OpenRoot(state)
	if err != nil {
		t.Fatal(err)
	}
	defer stateRoot.Close()

	if err := checkDirectory(workRoot, "."); err != nil {
		t.Fatalf("checkDirectory(\".\") = %v", err)
	}
	files, gotTree, err := readRootFiles(t.Context(), work, workRoot)
	if err != nil || gotTree != wantTree {
		t.Fatalf("readRootFiles = err=%v tree=%s want=%s", err, gotTree, wantTree)
	}
	if _, hasGH := files[".github/workflows/ci.yml"]; hasGH {
		t.Fatal("readRootFiles leaked .github path")
	}
	if string(files["README.md"].Data) != "original\n" || string(files["src/keep.txt"].Data) != "keep\n" {
		t.Fatalf("unexpected root files: %+v", files)
	}

	if err := installRoot(t.Context(), workRoot, stateRoot, work, agentgithub.Files{
		".github/workflows/evil.yml": {Data: []byte("evil\n")},
	}, nil); err == nil {
		t.Fatal("accepted .github write in installRoot")
	}
	if err := installRoot(t.Context(), workRoot, stateRoot, work, nil, []string{".github/workflows/ci.yml"}); err == nil {
		t.Fatal("accepted .github delete in installRoot")
	}

	// Revision 1: modify README, add added/one.txt, delete remove.txt.
	if err := installRoot(t.Context(), workRoot, stateRoot, work, agentgithub.Files{
		"README.md":     {Data: []byte("edited\n")},
		"added/one.txt": {Data: []byte("new1\n")},
	}, []string{"remove.txt"}); err != nil {
		t.Fatalf("installRoot rev1: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "remove.txt")); !os.IsNotExist(err) {
		t.Fatal("remove.txt was not deleted")
	}
	if b, err := os.ReadFile(filepath.Join(work, "added/one.txt")); err != nil || string(b) != "new1\n" {
		t.Fatalf("added/one.txt = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(work, ".git")); err != nil {
		t.Fatalf(".git missing after installRoot: %v", err)
	}

	// Revision 2: drop added/one.txt and stop deleting remove.txt; add added/two.txt.
	if err := installRoot(t.Context(), workRoot, stateRoot, work, agentgithub.Files{
		"added/two.txt": {Data: []byte("new2\n")},
	}, nil); err != nil {
		t.Fatalf("installRoot rev2: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "added/one.txt")); !os.IsNotExist(err) {
		t.Fatal("stale added/one.txt remained after revision 2")
	}
	if b, err := os.ReadFile(filepath.Join(work, "remove.txt")); err != nil || string(b) != "delete me\n" {
		t.Fatalf("remove.txt was not restored: %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(work, "README.md")); err != nil || string(b) != "original\n" {
		t.Fatalf("README.md was not restored: %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(work, ".github/workflows/ci.yml")); err != nil || string(b) != "name: ci\n" {
		t.Fatalf(".github modified or lost: %q, %v", b, err)
	}
}

func TestRunCheckCapturesSixtyFourKiB(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	res, err := runCheck(t.Context(), dir, `awk 'BEGIN { for (i = 0; i < 50000; i++) printf "a" }'`, false)
	if err != nil || res.ExitCode != 0 || res.Truncated || len(res.Output) != 50000 {
		t.Fatalf("50k output: len=%d truncated=%v exit=%d err=%v", len(res.Output), res.Truncated, res.ExitCode, err)
	}
	over, err := runCheck(t.Context(), dir, fmt.Sprintf(`awk 'BEGIN { for (i = 0; i < %d; i++) printf "b" }'`, agentguest.MaxOutput+1024), false)
	if err != nil || over.ExitCode != 0 || !over.Truncated || len(over.Output) != agentguest.MaxOutput {
		t.Fatalf("70k output: len=%d truncated=%v exit=%d err=%v", len(over.Output), over.Truncated, over.ExitCode, err)
	}
}

func TestValidWorktreeRequest(t *testing.T) {
	t.Parallel()
	validCheck := agentguest.Request{Check: "make test", Directory: "."}
	validCommand := agentguest.Request{Command: "make test", Directory: "src", Background: true}
	if !validWorktreeRequest(validCheck, ".", "make test", false) {
		t.Fatal("valid check request rejected")
	}
	if !validWorktreeRequest(validCommand, "src", "make test", true) {
		t.Fatal("valid command request rejected")
	}
	for _, req := range []agentguest.Request{
		{},
		{Check: "make test", Command: "make test", Directory: "."},
		{Check: "other", Directory: "."},
		{Check: "make test", Directory: "elsewhere"},
		{Check: "make test", Directory: ".", SHA: strings.Repeat("a", 40)},
		{Check: "make test", Directory: ".", Binding: agentguest.Binding{Task: strings.Repeat("a", 32), Revision: 1}},
		{Check: "make test", Directory: ".", Initialize: true},
	} {
		if validWorktreeRequest(req, ".", "make test", true) {
			t.Fatalf("accepted invalid request: %+v", req)
		}
	}
}

func TestWorktreeHandlerHasSeparateSingleUseEndpoint(t *testing.T) {
	t.Parallel()
	h := guestHandler(nil, ".", "true", false, true)
	for path, want := range map[string]int{"/ready": http.StatusNoContent, "/wakeup": http.StatusOK, "/run": http.StatusMethodNotAllowed} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != want {
			t.Fatalf("GET %s = %d, want %d", path, r.Code, want)
		}
	}
	r := httptest.NewRecorder()
	h.ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/run", strings.NewReader(`{"sha":"abc"}`)))
	if r.Code != http.StatusBadRequest {
		t.Fatalf("POST /run = %d", r.Code)
	}
}
