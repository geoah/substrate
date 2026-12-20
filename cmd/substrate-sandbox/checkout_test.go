package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Opt-in integration check. Share only the local object store, pin the fetched
// main commit in a disposable bare mirror and create a private checkout. No
// remote, GitHub credential, push or change to the developer's working tree.
func TestWorktreeLocalCheckout(t *testing.T) {
	source, pkg, image := os.Getenv("SUBSTRATE_TEST_WORKTREE_CHECKOUT"), os.Getenv("SUBSTRATE_TEST_WORKTREE_PACKAGE"), os.Getenv("SUBSTRATE_TEST_WORKTREE_GO_IMAGE")
	if source == "" {
		t.Skip("set SUBSTRATE_TEST_WORKTREE_CHECKOUT, SUBSTRATE_TEST_WORKTREE_PACKAGE and SUBSTRATE_TEST_WORKTREE_GO_IMAGE")
	}
	if !imageID.MatchString(image) || !regexp.MustCompile(`^\./[A-Za-z0-9_/-]+$`).MatchString(pkg) {
		t.Fatal("use a pinned Go image and a repository-local Go package")
	}
	dir := t.TempDir()
	mirror := filepath.Join(dir, "mirror.git")
	sha := runTestGit(t, source, "rev-parse", "refs/remotes/origin/main^{commit}")
	runTestGit(t, dir, "clone", "--bare", "--shared", "--", source, mirror)
	runTestGit(t, mirror, "update-ref", "refs/heads/main", sha)
	p := project{Repository: "team/project", Base: "main", SourceDirectory: ".", Directory: filepath.Join(dir, "state"), Check: "go test -count=1 " + pkg, AllowExec: true, Worktree: &worktreeConfig{Mirror: mirror, BrokerPublish: true, TimeoutSeconds: 120}}
	store, err := configuredStore(p, image)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.disk.Close() }()
	f := worktreeFixture{t: t, store: store, baseSHA: sha}
	scope := strings.Repeat("2", 64)
	pre, err := f.call(scope, "workspace_preflight", workspaceArgs{})
	if err != nil || pre.(map[string]any)["sha"] != sha {
		t.Fatalf("preflight %v", err)
	}
	t.Log("checkout", sha, "files", pre.(map[string]any)["files"])
	cp := f.open(scope)
	args := func() workspaceArgs { return workspaceArgs{Task: cp.Task, Revision: cp.Revision} }
	a := args()
	a.Path, a.Query = "go.mod", "module "
	if _, err = f.call(scope, "workspace_search", a); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"sandbox-probe.txt", "internal/sandbox-probe.txt"} {
		cp = f.edit(scope, cp, name, "proof\n")
	}
	a = args()
	a.Background, a.Command, a.Image = true, "sleep 60", image
	job, err := f.call(scope, "workspace_exec", a)
	if err != nil {
		t.Fatal(err)
	}
	cp.Revision = job.(map[string]any)["revision"].(int)
	time.Sleep(time.Second)
	canceled, err := f.call(scope, "workspace_cancel", args())
	if err != nil || canceled.(map[string]any)["canceled"] != true {
		t.Fatalf("cancel %v %v", canceled, err)
	}
	cp = f.check(scope, cp)
	diff, err := f.call(scope, "workspace_diff", args())
	if err != nil {
		t.Fatal(err)
	}
	review := diff.(map[string]any)["chunk"].(string)
	if !strings.Contains(review, "Verified true") || !strings.Contains(review, "internal/sandbox-probe.txt") || !strings.Contains(review, sha) {
		t.Fatal("missing verified change")
	}
	if err = store.disk.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := configuredStore(p, image)
	if err != nil {
		t.Fatal(err)
	}
	store, f.store = reopened, reopened
	status, err := f.call(scope, "workspace_status", workspaceArgs{})
	if err != nil {
		t.Fatal(err)
	}
	saved := status.(map[string]any)
	restored := saved["checkpoint"].(checkpoint)
	if !restored.Verified || restored.Task != cp.Task || restored.Revision != cp.Revision || saved["lastCheck"].(*result).ExitCode != 0 {
		t.Fatal("verification or result lost on restart")
	}
	again, err := f.call(scope, "workspace_diff", args())
	if err != nil || again.(map[string]any)["chunk"] != review {
		t.Fatal("patch changed after restart")
	}
	if _, err = f.call(scope, "workspace_close", args()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(store.worktreePath(scope)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("checkout remains after close")
	}
	t.Log("canceled, checked", pkg, "review bytes", len(review), "reopened, verified and released")
}
