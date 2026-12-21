package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentguest"
	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
)

func TestWorktreeActorFreshSourceAndCleanup(t *testing.T) {
	f := newWorktreeFixture(t, true, "src")
	dest := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/ready" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/worktree" || r.Header.Get("Authorization") != "" || r.Header.Get(checkoutHeader) != "" {
			t.Error("unexpected guest request")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		req, err := agentguest.ExtractSnapshot(r.Body, dest)
		if err != nil || req.Directory != "src" || req.Check != "go test ./..." || req.SHA != "" || req.Command != "" || req.Background {
			t.Errorf("unexpected input: %+v %v", req, err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, err := os.Lstat(filepath.Join(dest, ".git")); !errors.Is(err, os.ErrNotExist) {
			t.Error("transferred .git")
		}
		for name, want := range map[string]string{"src/app.go": "updated draft\n", "LINK.md": "# Demo\nneedle line\n", "src/fresh.txt": "latest\n"} {
			data, err := os.ReadFile(filepath.Join(dest, name))
			if err != nil || string(data) != want {
				t.Errorf("wrong guest source for %s: %q %v", name, data, err)
			}
		}
		if info, err := os.Stat(filepath.Join(dest, "src", "run.sh")); err != nil || info.Mode()&0o111 == 0 {
			t.Error("lost executable bit")
		}
		_ = json.NewEncoder(w).Encode(agentguest.Response{Output: "ok"})
	}))
	defer server.Close()
	cli := filepath.Join(f.dir, "proxy")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\necho 'Proxying "+strings.TrimPrefix(server.URL, "http://")+" -> 80' >&2\nexec sleep 60\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := f.store.config
	cfg.Worktree.Mirror = filepath.Join(f.dir, "cold.git")
	cfg.Worktree.Actor = &actorConfig{CLI: cli, TokenFile: "/private/api-token", Space: "builds", Context: "kind-kind", Template: "go", Image: f.image}
	store, err := configuredStore(cfg, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.store.disk.Close()
	f.store = store
	actors := &testActors{}
	store.actors = actors
	scope := strings.Repeat("d", 64)
	// Use the same tools/list discovery path as the server's connection refresh.
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	worker := httptest.NewServer(toolHandler("worker", store.tools(), store))
	defer worker.Close()
	client, err := mcp.NewClient(mcp.ClientConfig{
		URL: worker.URL + "/mcp", HTTPClient: worker.Client(), BearerToken: "worker",
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Discover(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range res.Tools {
		if tool.Name == "workspace_preflight" {
			desc, _ := tool.InputSchema["x-substrate-checkout"].(map[string]any)
			found = desc["runtime"] == "agentsubstrate" && desc["directory"] == "src" && desc["token"] == false && desc["repository"] == cfg.Repository && desc["base"] == "main"
		}
	}
	if !found {
		t.Fatal("private VM checkout did not survive discovery")
	}
	if err := os.WriteFile(filepath.Join(f.remote, "src/fresh.txt"), []byte("latest\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, f.remote, "add", ".")
	runTestGit(t, f.remote, "commit", "-m", "update main")
	f.baseSHA = runTestGit(t, f.remote, "rev-parse", "HEAD")
	raw, err := f.call(scope, "workspace_preflight", workspaceArgs{})
	if err != nil || raw.(map[string]any)["sha"] != f.baseSHA {
		t.Fatalf("preflight: %v %v", raw, err)
	}
	cp := f.open(scope)
	cp = f.edit(scope, cp, "src/app.go", "updated draft\n")
	cp = f.check(scope, cp)
	if !slices.Equal(actors.events, []string{"create", "resume", "remove"}) || !slices.Equal(actors.created, actors.removed) || store.actorState(scope, nil) != "unassigned" {
		t.Fatalf("unexpected lifecycle: %+v", actors)
	}
	// A diagnostic command gets the same source validation as a check.
	stray := filepath.Join(store.worktreePath(scope), ".env.local")
	if err := os.WriteFile(stray, []byte("local only"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.execWorktreeActor(t.Context(), store.worktreePath(scope), "go env", false); err == nil || len(actors.created) != 1 {
		t.Fatal("would send a local credential to the guest")
	}
	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	actors.fail = "create"
	if _, err := store.execWorktreeActor(t.Context(), store.worktreePath(scope), "go env", true); err == nil || !slices.Equal(actors.created, actors.removed) {
		t.Fatal("failed allocation not collected")
	}
	if err := store.persist(scope, ".actor", actorLease{ID: actors.created[0], Target: cfg.Worktree.Actor.target()}); err != nil {
		t.Fatal(err)
	}
	actors.fail = "remove"
	if _, err := store.reapOnce(); err != nil || store.actorState(scope, nil) != "cleanup pending" {
		t.Fatal("lost failed cleanup receipt")
	}
	actors.fail = ""
	if _, err := store.reapOnce(); err != nil || store.actorState(scope, nil) != "unassigned" {
		t.Fatal("did not collect interrupted check")
	}
	if _, err := f.call(scope, "workspace_close", workspaceArgs{Task: cp.Task, Revision: cp.Revision}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(store.worktreePath(scope)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("checkout left after close")
	}
}

func TestWorktreeActorRejectsUnsafeSnapshots(t *testing.T) {
	for _, name := range []string{"escape", "credential", "control", "oversize"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var err error
			switch name {
			case "escape":
				err = os.Symlink("../outside", filepath.Join(dir, "link"))
			case "credential":
				err = os.WriteFile(filepath.Join(dir, ".git-credentials"), []byte("sensitive"), 0o600)
			case "control":
				err = os.WriteFile(filepath.Join(dir, agentguest.SnapshotControlFile), nil, 0o600)
			case "oversize":
				var f *os.File
				f, err = os.Create(filepath.Join(dir, "big"))
				if err == nil {
					err = f.Truncate(agentguest.MaxSnapshotFileBytes + 1)
					_ = f.Close()
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := writeSnapshot(t.Context(), new(bytes.Buffer), dir, agentguest.Request{Directory: ".", Check: "true"}); err == nil {
				t.Fatal("unsafe snapshot accepted")
			}
		})
	}
}

func TestWorktreeActorRejectsConflictingConfiguration(t *testing.T) {
	f := newWorktreeFixture(t, true, ".")
	for _, change := range []func(*worktreeConfig){
		func(c *worktreeConfig) { c.Actor.SHA = f.baseSHA },
		func(c *worktreeConfig) { c.Actor.Stateful = true },
		func(c *worktreeConfig) { c.FetchBeforeOpen = false },
		func(c *worktreeConfig) { c.BrokerPublish = false },
		func(c *worktreeConfig) { c.RemoteURL = "" },
		func(c *worktreeConfig) { c.Actor.Directory = "src" },
	} {
		cfg := f.store.config
		wt := *cfg.Worktree
		wt.Actor = &actorConfig{CLI: "/bin/cli", TokenFile: "/run/api", Context: "private", Space: "builds", Template: "go", Image: f.image}
		change(&wt)
		cfg.Worktree = &wt
		if _, err := configuredStore(cfg, ""); err == nil {
			t.Fatal("conflicting config accepted")
		}
	}
}
