package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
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

// An environment whose commands run on the machine has no image, and its
// commands get their variables as those in a container do.
func TestCatalogRunsOnTheMachine(t *testing.T) {
	t.Parallel()
	f, home := newHostFixture(t, preparation{Command: "true"})
	entry := func(change func(*workerEnvironment, *repositoryProfile)) workspaceCatalog {
		c := testCatalog(f.worktreeFixture)
		e, p := c.Environments["go"], c.Repositories["team/project"]
		e.Runtime, e.Image, p.Check, p.Prepare = runtimeHost, "", "true", &preparation{Command: preparedTools}
		if change != nil {
			change(&e, &p)
		}
		c.Environments["go"], c.Repositories["team/project"] = e, p
		return c
	}
	for name, one := range map[string]struct {
		change func(*workerEnvironment, *repositoryProfile)
		want   string
	}{
		"an image too":         {func(e *workerEnvironment, _ *repositoryProfile) { e.Image = "sha256:" + strings.Repeat("a", 64) }, "leave out image"},
		"no image with Docker": {func(e *workerEnvironment, _ *repositoryProfile) { e.Runtime = "" }, "the ID of its image"},
		"no preparation":       {func(_ *workerEnvironment, p *repositoryProfile) { p.Prepare = nil }, "needs prepare"},
		"another runtime": {func(e *workerEnvironment, _ *repositoryProfile) {
			e.Runtime, e.Image = "other", "sha256:"+strings.Repeat("a", 64)
		}, "unknown runtime"},
	} {
		cfg, image, err := entry(one.change).resolve("personal", "demo")
		if err == nil {
			_, err = configuredStore(cfg, image)
		}
		if err == nil || !strings.Contains(err.Error(), one.want) {
			t.Errorf("%s: %v, want it to say %q", name, err, one.want)
		}
	}

	cfg, image, err := entry(nil).resolve("personal", "demo")
	if err != nil {
		t.Fatal(err)
	}
	f.image = image
	f.configure(func(p *project) {
		*p = cfg
		p.Worktree.RemoteURL = f.remote
	})
	call := variablesWorker(f)
	f.store.config.binding = cfg.binding
	cp := f.ready(strings.Repeat("a", 64))
	code, text := call("workspace_exec", workspaceArgs{
		Task: cp.Task, Revision: cp.Revision, Command: `echo "$HOME, $MODE, $WORD"; cat cache/tools`,
	}, encoded(t, testVariables()))
	if want := home + `, it's a test, [WORD]\\nready\\n`; code != http.StatusOK || !strings.Contains(text, want) {
		t.Fatalf("the command answered %d %s, want %s", code, text, want)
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

func TestCatalogDraftHours(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	configure := func(idle bool, hours *int) (project, error) {
		c := testCatalog(f)
		b := c.Bindings["demo"]
		b.ThreadIdle, b.DraftHours, b.Publish = idle, hours, true
		c.Bindings["demo"] = b
		cfg, _, err := c.resolve("personal", "demo")
		return cfg, err
	}
	for _, bad := range []struct {
		idle  bool
		hours int
	}{{true, 0}, {true, 23}, {true, 721}, {false, 72}} {
		if _, err := configure(bad.idle, &bad.hours); err == nil || !strings.Contains(err.Error(), "draftHours") {
			t.Fatalf("accepted draftHours %d with threadIdle %v: %v", bad.hours, bad.idle, err)
		}
	}
	use := func(hours *int) {
		t.Helper()
		cfg, err := configure(true, hours)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Worktree.RemoteURL = f.remote
		f.store.config = cfg
	}
	describes := func(want string) {
		t.Helper()
		for _, tool := range f.store.tools() {
			if tool.Name == "workspace_open" && strings.Contains(tool.Description, want) {
				return
			}
		}
		t.Fatalf("workspace_open does not say %q", want)
	}
	use(nil)
	describes("kept for 24 hours")
	scope := strings.Repeat("a", 64)
	old := f.open(scope)
	if old.ExpiresAt != f.now.Add(taskLifetime) {
		t.Fatal("wrong default deadline")
	}
	id := f.store.projectID()
	hours := 72
	long := 72 * time.Hour
	use(&hours)
	describes("kept for 72 hours")
	if f.store.projectID() != id {
		t.Fatal("draftHours changed the project digest")
	}
	f.now = f.now.Add(time.Hour)
	cp := f.edit(scope, old, "README.md", "new\n")
	if cp.ExpiresAt != f.now.Add(long) {
		t.Fatalf("existing draft did not take the new lifetime: %v", cp.ExpiresAt)
	}
	if fresh := f.open(strings.Repeat("b", 64)); fresh.ExpiresAt != f.now.Add(long) {
		t.Fatal("opening ignored draftHours")
	}

	// An unconfirmed publication is never renewed, a confirmed one is.
	cp = f.check(scope, cp)
	diff, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatal(err)
	}
	review := diff.(map[string]any)["chunk"].(string)
	f.now = f.now.Add(time.Hour)
	if _, err := f.call(scope, "workspace_publish", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Change", Body: "Checked"}); err != nil {
		t.Fatal(err)
	}
	w, err := f.store.load(scope)
	if err != nil || w.ExpiresAt != cp.ExpiresAt {
		t.Fatalf("pending publication renewed: %v", err)
	}
	cp = w.checkpoint
	f.now = f.now.Add(time.Hour)
	raw, err := f.call(scope, "workspace_confirm", workspaceArgs{Task: cp.Task, Revision: cp.Revision, PullRequest: &agentgithub.PullRequest{Number: 9, Branch: "substrate/" + cp.Task, State: "open", Commit: strings.Repeat("7", 40)}})
	if err != nil {
		t.Fatal(err)
	}
	cp = raw.(checkpoint)
	if cp.ExpiresAt != f.now.Add(long) {
		t.Fatal("confirmation did not renew the draft")
	}
	f.now = f.now.Add(time.Hour)
	cp = f.edit(scope, cp, "README.md", "after review\n")
	if cp.ExpiresAt != f.now.Add(long) {
		t.Fatal("work on a published draft did not renew it")
	}
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision, IdleOnly: true}); err == nil {
		t.Fatal("idle close discarded a publication")
	}

	// A follow-up that has not landed leaves the deadline alone.
	cp = f.check(scope, cp)
	if diff, err = f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatal(err)
	}
	review = diff.(map[string]any)["chunk"].(string)
	if _, err := f.call(scope, "workspace_publish", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: review, Title: "Follow-up", Body: "Checked"}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	unchanged := *cp.PR
	raw, err = f.call(scope, "workspace_confirm", workspaceArgs{Task: cp.Task, Revision: cp.Revision, PullRequest: &unchanged})
	if err != nil {
		t.Fatal(err)
	}
	if got := raw.(checkpoint).ExpiresAt; got != cp.ExpiresAt {
		t.Fatalf("pending follow-up renewed the draft: %v", got)
	}
}

func TestWorktreeDirectPublishRenews(t *testing.T) {
	f := newWorktreeFixture(t, false, "src")
	f.store.config.threadIdle = true
	f.store.github = &workspaceSource{sha: f.baseSHA}
	scope := strings.Repeat("a", 64)
	cp := f.open(scope)
	cp = f.check(scope, f.edit(scope, cp, "src/app.go", "package src\n"))
	diff, err := f.call(scope, "workspace_diff", workspaceArgs{Task: cp.Task, Revision: cp.Revision})
	if err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(time.Hour)
	if _, err := f.call(scope, "workspace_publish", workspaceArgs{Task: cp.Task, Revision: cp.Revision, Review: diff.(map[string]any)["chunk"].(string), Title: "Change", Body: "Checked"}); err != nil {
		t.Fatal(err)
	}
	w, err := f.store.load(scope)
	if err != nil || w.ExpiresAt != f.now.Add(taskLifetime) {
		t.Fatalf("confirmed publication was not renewed: %v", err)
	}
}
