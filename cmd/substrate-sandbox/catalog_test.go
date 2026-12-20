package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
			if _, err = client.Discover(t.Context()); token != name {
				if err == nil {
					t.Fatal("cross-repository credential accepted")
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			result, err := client.CallTool(t.Context(), "workspace_status", map[string]any{"_scope": strings.Repeat("1", 64)})
			if err != nil || result.IsError || !strings.Contains(result.Content, "Read "+name+" guide") || !strings.Contains(result.Content, "team/"+name) || strings.Contains(result.Content, root) {
				t.Fatalf("status %v %v", result, err)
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
