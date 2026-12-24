package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/machine"
	"github.com/geoah/substrate/internal/mcp"
)

func TestCatalogCheckoutToken(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	f := newWorktreeFixture(t, true, ".")
	c := testCatalog(f)
	b := c.Bindings["demo"]
	b.Publish = true
	c.Bindings["demo"] = b
	configure := func() http.Handler {
		t.Helper()
		cfg, _, err := c.resolve("personal", "demo")
		if err != nil {
			t.Fatal(err)
		}
		f.store.config = cfg
		return toolHandler("worker", f.store.tools(), f.store)
	}
	const first = "first-checkout-token"
	const second = "rotated-checkout-token"
	key, keyText, _ := deployKey(t)
	noLeak := func(text string) {
		t.Helper()
		for _, secret := range append(machine.CheckoutTexts(keyText, key), first, second, fetchAuthorization(first), fetchAuthorization(second)) {
			if strings.Contains(text, secret) {
				t.Fatal("checkout credential escaped the fetch")
			}
		}
	}
	srv := configure()
	scope := strings.Repeat("a", 64)
	pin := agentgithub.CheckoutPin("team/project", "main", ".")
	pins := []string{pin}
	post := func(method, name string, args workspaceArgs, auth, origin string, code int, tokens ...string) string {
		t.Helper()
		args.Scope = scope
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+auth)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		for _, token := range tokens {
			req.Header.Add(checkoutHeader, token)
		}
		if len(tokens) > 0 {
			for _, target := range pins {
				req.Header.Add(checkoutPinHeader, target)
			}
		}
		res := httptest.NewRecorder()
		srv.ServeHTTP(res, req)
		text := res.Body.String()
		noLeak(text)
		if res.Code != code {
			t.Fatalf("%s returned %d, want %d", name, res.Code, code)
		}
		return text
	}
	discovery := func(enabled bool) *mcp.Client {
		t.Helper()
		endpoint := httptest.NewServer(srv)
		t.Cleanup(endpoint.Close)
		client, err := mcp.NewClient(mcp.ClientConfig{
			URL: endpoint.URL + "/mcp", HTTPClient: endpoint.Client(), BearerToken: "worker",
			Secrets:     []string{first},
			ToolHeaders: map[string]map[string]string{"workspace_preflight": {checkoutHeader: first, checkoutPinHeader: pin}},
		})
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Discover(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range response.Tools {
			if tool.Name != "workspace_preflight" {
				continue
			}
			meta, _ := tool.InputSchema["x-substrate-checkout"].(map[string]any)
			// A worker that takes no credential says nothing about keys.
			key, said := meta[machine.CheckoutKeyMark]
			if said != enabled || said && key != true {
				t.Fatal("the worker does not say whether it takes an SSH key")
			}
			delete(meta, machine.CheckoutKeyMark)
			if len(meta) != 4 || meta["token"] != enabled || meta["directory"] != "." || meta["repository"] != "team/project" || meta["base"] != "main" {
				t.Fatal("incorrect checkout binding advertised")
			}
			return client
		}
		t.Fatal("no preflight tool")
		return nil
	}
	id := f.store.projectID()
	discovery(false)
	post("tools/call", "workspace_preflight", workspaceArgs{}, "worker", "", 400, first)
	b.AllowCheckoutToken = true
	c.Bindings["demo"] = b
	srv = configure()
	client := discovery(true)
	if f.store.projectID() != id {
		t.Fatal("enrolling a worker invalidated existing checkout receipts")
	}
	b.FetchTokenFile = filepath.Join(f.dir, "fetch")
	c.Bindings["demo"] = b
	if _, _, err := c.resolve("personal", "demo"); err == nil {
		t.Fatal("worker accepted two sources of credentials")
	}
	post("tools/call", "workspace_preflight", workspaceArgs{}, "wrong", "", 401, "")
	post("tools/call", "workspace_preflight", workspaceArgs{}, "worker", "https://example.com", 403, "")
	post("initialize", "", workspaceArgs{}, "worker", "", 400, first)
	for _, pins = range [][]string{nil, {""}, {agentgithub.CheckoutPin("team/other", "main", ".")}, {agentgithub.CheckoutPin("team/project", "next", ".")}, {agentgithub.CheckoutPin("team/project", "main", "lib")}, {pin, pin}} {
		post("tools/call", "workspace_preflight", workspaceArgs{}, "worker", "", 400, first)
	}
	pins = []string{pin}
	for _, name := range []string{"workspace_status", "workspace_exec", "workspace_check", "workspace_read", "workspace_edit", "workspace_close"} {
		post("tools/call", name, workspaceArgs{}, "worker", "", 400, first)
	}
	for _, tokens := range [][]string{{""}, {"short"}, {first + " "}, {first + "," + second}, {first, second}, {strings.Repeat("x", 4097)}, {key[:len(key)-9]}, {key, key}} {
		post("tools/call", "workspace_preflight", workspaceArgs{}, "worker", "", 400, tokens...)
	}

	// Stand in only for network fetches. Real Git resolves the target, reads
	// the URL-scoped HTTP settings and checks out the fixture's local mirror.
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(f.dir, "requests")
	script := fmt.Sprintf(`#!/bin/sh
set -eu
git=%q
if [ "$2" != "fetch" ]; then
  [ -z "${GIT_CONFIG_VALUE_0-}" ] || echo "credential for $2" >> %q
  exec "$git" "$@"
fi
test "$#" = 8
test "$7" = "https://github.com/team/project.git"
if [ -z "${GIT_CONFIG_COUNT-}" ]; then
  echo public >> %q
  exit 0
fi
test "$GIT_ALLOW_PROTOCOL" = https
test "$("$git" config --get-urlmatch http.followRedirects "$7")" = false
test -z "$("$git" config --get-urlmatch http.extraHeader https://github.com/other/project.git || true)"
case "$("$git" config --get-urlmatch http.extraHeader "$7")" in
  %q) echo first >> %q ;;
  %q) echo second >> %q ;;
  *) exit 1 ;;
esac
`, git, log, log, fetchAuthorization(first), log, fetchAuthorization(second), log)
	if err = os.WriteFile(filepath.Join(f.dir, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", f.dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	call := func(name string, args workspaceArgs, tokens ...string) {
		t.Helper()
		text := post("tools/call", name, args, "worker", "", 200, tokens...)
		if strings.Contains(text, `"isError":true`) || !strings.Contains(text, `"result"`) {
			t.Fatalf("%s rejected: %s", name, text)
		}
	}
	preflight, err := client.CallTool(t.Context(), "workspace_preflight", map[string]any{"_scope": scope})
	if err != nil || preflight.IsError || !strings.Contains(preflight.Content, f.baseSHA) {
		t.Fatal("could not fetch through the scoped MCP header")
	}
	noLeak(preflight.Content)
	call("workspace_open", workspaceArgs{Goal: "Review", Criteria: "Pass"}, second)
	call("workspace_preflight", workspaceArgs{})
	w, err := f.store.load(scope)
	if err != nil || w == nil {
		t.Fatal("checkout missing")
	}
	// Simulate a new remote-tracking ref in the local mirror.
	next := f.advance("src/app.go", "package src\n")
	runTestGit(t, f.mirror, "fetch", "--no-tags", f.remote, "refs/heads/main:refs/remotes/origin/main")
	call("workspace_edit", workspaceArgs{Task: w.Task, Revision: w.Revision, RefreshBase: next}, second)
	w, err = f.store.load(scope)
	if err != nil || w.SHA != next {
		t.Fatal("scoped refresh failed")
	}
	cp := f.check(scope, f.edit(scope, w.checkpoint, "README.md", "updated\n"))
	args := workspaceArgs{Task: cp.Task, Revision: cp.Revision, Title: "Edit", Body: "Checked"}
	diff, err := f.call(scope, "workspace_diff", args)
	if err != nil {
		t.Fatal(err)
	}
	args.Review = diff.(map[string]any)["chunk"].(string)
	call("workspace_publish", args, first)
	data, err := f.store.disk.ReadFile(scope + ".task")
	if err != nil {
		t.Fatal(err)
	}
	noLeak(string(data))
	runTestGit(t, f.mirror, "config", "url.https://example.com/.insteadOf", "https://github.com/")
	if text := post("tools/call", "workspace_preflight", workspaceArgs{}, "worker", "", 200, second); !strings.Contains(text, "checkout destination changed") {
		t.Fatal("rewritten checkout target accepted")
	}
	got, err := os.ReadFile(log)
	if err != nil || string(got) != "first\nsecond\npublic\nsecond\nfirst\n" {
		t.Fatalf("unexpected fetch sequence %s: %v", got, err)
	}
}

// A proxy for HTTPS has to see the fetch, and only where it goes.
func TestCheckoutGoesThroughTheProxy(t *testing.T) {
	const token = "an-invented-checkout-token"
	type request struct {
		line string
		head http.Header
	}
	seen := make(chan request, 10)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- request{r.Method + " " + r.Host, r.Header.Clone()}
		http.Error(w, "no way out", http.StatusBadGateway)
	}))
	defer proxy.Close()
	for _, key := range []string{"https_proxy", "http_proxy", "all_proxy", "no_proxy"} {
		t.Setenv(key, "")
		t.Setenv(strings.ToUpper(key), "")
	}
	for _, key := range []string{"https_proxy", "HTTPS_PROXY"} {
		t.Setenv("https_proxy", "")
		t.Setenv("HTTPS_PROXY", "")
		t.Setenv(key, proxy.URL)
		f := newWorktreeFixture(t, true, ".")
		c := testCatalog(f)
		b := c.Bindings["demo"]
		b.Publish, b.AllowCheckoutToken = true, true
		c.Bindings["demo"] = b
		cfg, _, err := c.resolve("personal", "demo")
		if err != nil {
			t.Fatal(err)
		}
		f.store.config = cfg
		for _, ctx := range []context.Context{t.Context(), context.WithValue(t.Context(), checkoutTokenKey{}, token)} {
			if _, err := f.store.liveBase(ctx); !errors.As(err, new(fetchError)) {
				t.Fatalf("the proxy refused, and the fetch gave %v", err)
			}
			select {
			case r := <-seen:
				if r.line != "CONNECT github.com:443" || strings.Contains(fmt.Sprint(r.head), "uthorization") {
					t.Errorf("with %s the proxy saw %q with %v", key, r.line, slices.Collect(maps.Keys(r.head)))
				}
			default:
				t.Fatalf("with %s the fetch went past the proxy", key)
			}
		}
	}
	// What stays on the machine needs no proxy, and its password goes no further.
	if env := gitCmd(t.Context(), nil, "version").Env; slices.ContainsFunc(env, func(pair string) bool { return strings.Contains(strings.ToLower(pair), "proxy") }) {
		t.Error("a Git call without the network has the proxy")
	}
}
