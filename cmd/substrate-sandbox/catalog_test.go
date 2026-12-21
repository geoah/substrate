package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
)

func TestCatalogWorker(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	root := t.TempDir()
	c := workspaceCatalog{
		Environments: map[string]workerEnvironment{"go": {Image: "sha256:" + strings.Repeat("a", 64), Realm: "personal", Repositories: []string{"team/one", "team/two"}}},
		Repositories: map[string]repositoryProfile{},
		Bindings:     map[string]workerBinding{},
	}
	save := func() string {
		f := filepath.Join(root, "catalog.json")
		raw, err := json.Marshal(c)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	for _, name := range []string{"one", "two"} {
		repo := "team/" + name
		c.Repositories[repo] = repositoryProfile{Realm: "personal", Base: "main", Scope: ".", Check: "go test ./...", Setup: "Dependencies baked into the image", Instructions: "Read " + name + " guide", Review: "Inspect test output", Environments: []string{"go"}}
		b := workerBinding{Environment: "go", Repository: repo, Directory: filepath.Join(root, name), Mirror: filepath.Join(root, name+".git"), TokenFile: filepath.Join(root, name+".token")}
		b.ThreadIdle = name == "one"
		runTestGit(t, root, "init", "--bare", b.Mirror)
		if err := os.Mkdir(b.Directory, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(b.TokenFile, []byte(strings.Repeat(name, 12)), 0o600); err != nil {
			t.Fatal(err)
		}
		c.Bindings[name] = b
	}
	if _, err := catalogWorker(t.Context(), save(), "business"); err == nil {
		t.Fatal("wrong worker realm accepted")
	}
	h, err := catalogWorker(t.Context(), save(), "personal")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	for _, name := range []string{"one", "two"} {
		for _, token := range []string{"one", "two"} {
			client, err := mcp.NewClient(mcp.ClientConfig{URL: srv.URL + "/" + name + "/mcp", BearerToken: strings.Repeat(token, 12), HTTPClient: srv.Client()})
			if err != nil {
				t.Fatal(err)
			}
			discovery, err := client.Discover(t.Context())
			if token != name {
				if err == nil {
					t.Fatal("cross-repository credential accepted")
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			var idleOnly bool
			for _, tool := range discovery.Tools {
				if tool.Name == "workspace_close" {
					props, _ := tool.InputSchema["properties"].(map[string]any)
					idle, _ := props["idleOnly"].(map[string]any)
					idleOnly = idle["type"] == "boolean"
				}
			}
			if !idleOnly {
				t.Fatal("worker did not advertise conditional close")
			}
			result, err := client.CallTool(t.Context(), "workspace_status", map[string]any{"_scope": strings.Repeat("1", 64)})
			if err != nil || result.IsError || !strings.Contains(result.Content, "Read "+name+" guide") || !strings.Contains(result.Content, "team/"+name) || strings.Contains(result.Content, root) {
				t.Fatalf("status %v %v", result, err)
			}
			var status struct{ ThreadIdle bool }
			if json.Unmarshal([]byte(result.Content), &status) != nil || status.ThreadIdle != (name == "one") {
				t.Fatal("wrong thread renewal policy")
			}
			spoof, err := client.CallTool(t.Context(), "workspace_status", map[string]any{"_scope": strings.Repeat("1", 64), "threadIdle": true})
			if err == nil && !spoof.IsError {
				t.Fatal("accepted a tool-supplied renewal policy")
			}
		}
	}
	b := c.Bindings["two"]
	b.TokenFile = c.Bindings["one"].TokenFile
	c.Bindings["two"] = b
	if _, err := catalogWorker(t.Context(), save(), "personal"); err == nil {
		t.Fatal("reused credential")
	}
	b.TokenFile = filepath.Join(root, "two.token")
	b.Directory = c.Bindings["one"].Directory
	c.Bindings["two"] = b
	if _, err := catalogWorker(t.Context(), save(), "personal"); err == nil {
		t.Fatal("shared storage")
	}
	p := c.Repositories["team/one"]
	p.Environments = []string{"other"}
	c.Repositories["team/one"] = p
	if _, _, err := c.resolve("personal", "one"); err == nil {
		t.Fatal("forbidden environment")
	}
	p.Environments = []string{"go"}
	p.Realm = "business"
	c.Repositories["team/one"] = p
	if _, _, err := c.resolve("personal", "one"); err == nil {
		t.Fatal("work repository on personal worker")
	}
}

func testCatalog(f *worktreeFixture) workspaceCatalog {
	return workspaceCatalog{
		Environments: map[string]workerEnvironment{"go": {Realm: "personal", Image: f.image, Repositories: []string{"team/project"}}},
		Repositories: map[string]repositoryProfile{"team/project": {Realm: "personal", Base: "main", Scope: ".", Instructions: "Read guide", Setup: "Vendored", Check: "go test ./...", Review: "Inspect output", Environments: []string{"go"}}},
		Bindings:     map[string]workerBinding{"demo": {Repository: "team/project", Environment: "go", Directory: f.stateDir, Mirror: f.mirror, TokenFile: filepath.Join(f.dir, "token"), Exec: true}},
	}
}

func TestCatalogThreadIdle(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	scope := strings.Repeat("a", 64)
	policy := func(enabled bool) {
		t.Helper()
		c := testCatalog(f)
		b := c.Bindings["demo"]
		b.ThreadIdle = enabled
		c.Bindings["demo"] = b
		cfg, _, err := c.resolve("personal", "demo")
		if err != nil {
			t.Fatal(err)
		}
		cfg.Worktree.RemoteURL = f.remote
		f.store.config = cfg
	}
	policy(false)
	old := f.open(scope)
	f.now = f.now.Add(time.Hour)
	policy(true)
	cp := f.edit(scope, old, "README.md", "old\n")
	if cp.ExpiresAt != old.ExpiresAt {
		t.Fatal("enabling renewal changed the deadline of an existing draft")
	}
	closeArgs := workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true}
	if _, err := f.call(scope, "workspace_close", closeArgs); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.store.worktreePath(scope)); !os.IsNotExist(err) {
		t.Fatal("idle close left a checkout")
	}
	cp = f.open(scope)
	if _, err := f.call(scope, "workspace_close", closeArgs); err == nil {
		t.Fatal("stale close discarded a new checkout")
	}
	opened := cp
	f.now = f.now.Add(23 * time.Hour)
	if repeated := f.open(scope); !reflect.DeepEqual(repeated, cp) {
		t.Fatal("opening the same draft changed the checkpoint")
	}
	call := func(name string, a workspaceArgs) any {
		t.Helper()
		a.Task, a.Revision = cp.Task, cp.Revision
		out, err := f.call(scope, name, a)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	status := func() checkpoint {
		t.Helper()
		return call("workspace_status", workspaceArgs{}).(map[string]any)["checkpoint"].(checkpoint)
	}
	call("workspace_read", workspaceArgs{})
	call("workspace_read", workspaceArgs{Path: "README.md"})
	call("workspace_search", workspaceArgs{Query: "needle"})
	if _, err := f.call(scope, "workspace_edit", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Path: "LINK.md", Content: strPtr("invalid")}); err == nil {
		t.Fatal("edited symlink")
	}
	if !reflect.DeepEqual(status(), opened) {
		t.Fatal("read or failed edit changed the draft")
	}
	cp = f.edit(scope, cp, "README.md", "new\n")
	if cp.ExpiresAt != f.now.Add(taskLifetime) {
		t.Fatal("edit did not renew the draft")
	}
	f.now = f.now.Add(2 * time.Hour)
	f.restart()
	policy(true)
	if restored := status(); !reflect.DeepEqual(restored, cp) || !restored.ExpiresAt.After(opened.ExpiresAt) {
		t.Fatal("lost the renewed draft on restart")
	}
	before := cp.ExpiresAt
	cp = f.edit(scope, cp, "README.md", "new\n")
	if cp.ExpiresAt != before {
		t.Fatal("unchanged content renewed the draft")
	}
	progress := workspaceArgs{Completed: "Updated guide", Next: "Run checks", Evidence: "README.md"}
	cp = call("workspace_checkpoint", progress).(checkpoint)
	if cp.ExpiresAt != f.now.Add(taskLifetime) {
		t.Fatal("progress did not renew the draft")
	}
	before = cp.ExpiresAt
	f.now = f.now.Add(time.Hour)
	cp = call("workspace_checkpoint", progress).(checkpoint)
	if cp.ExpiresAt != before {
		t.Fatal("unchanged progress renewed the draft")
	}
	for _, op := range []string{"workspace_check", "workspace_exec"} {
		for _, code := range []int{1, 0} {
			f.exitCode = code
			f.now = f.now.Add(time.Hour)
			want := cp.ExpiresAt
			if code == 0 {
				want = f.now.Add(taskLifetime)
			}
			result := call(op, workspaceArgs{Command: f.store.config.Check, Image: f.image}).(map[string]any)
			cp = status()
			if result["expiresAt"] != want || cp.ExpiresAt != want || result["revision"] != cp.Revision {
				t.Fatalf("%s exit %d deadline or revision mismatch", op, code)
			}
		}
	}
	if !cp.Verified || cp.Executions != 2 || cp.Checks != 2 {
		t.Fatal("renewal changed verification or reset the budget")
	}
	policy(false)
	f.now = f.now.Add(time.Hour)
	if got := f.check(scope, cp); got.ExpiresAt != cp.ExpiresAt {
		t.Fatal("revoked renewal still active")
	}
	policy(true)
	f.now = cp.ExpiresAt
	if n, err := f.store.reapOnce(); err != nil || n != 0 {
		t.Fatalf("expiry left %d drafts, error %v", n, err)
	}
	if _, err := os.Stat(f.store.worktreePath(scope)); !os.IsNotExist(err) {
		t.Fatal("expiry left a checkout")
	}
}
