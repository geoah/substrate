package main

import (
	"encoding/json"
	"maps"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
)

func TestSourcePinsAndReadBoundary(t *testing.T) {
	t.Parallel()
	s := &sourceSeed{seedConfig: seedConfig{Repository: "example/project", SHA: strings.Repeat("a", 40), Image: "sha256:" + strings.Repeat("b", 64), Checkout: "/opt/private-path"}, files: 140000, tools: []string{"git"}}
	inspect := func(a seedArgs, run bool) (any, error) {
		t.Helper()
		raw, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		return s.call(t.Context(), raw, run)
	}
	info, err := inspect(seedArgs{Scope: strings.Repeat("c", 64)}, false)
	data, _ := json.Marshal(info)
	if err != nil || !strings.Contains(string(data), "140000") || strings.Contains(string(data), s.Checkout) {
		t.Fatalf("info = %s, %v", data, err)
	}
	pins := seedArgs{Scope: strings.Repeat("c", 64), Repository: s.Repository, SHA: s.SHA, Image: s.Image}
	for _, change := range []func(*seedArgs){
		func(a *seedArgs) { a.SHA = "main" },
		func(a *seedArgs) { a.Repository = "other/project" },
		func(a *seedArgs) { a.Image = "other" },
		func(a *seedArgs) { a.Scope = "" },
	} {
		a := pins
		change(&a)
		a.Path = "file"
		if _, err := inspect(a, false); err == nil {
			t.Fatal("accepted read after pin change")
		}
		a.Path, a.Script = "", "true"
		if _, err := inspect(a, true); err == nil {
			t.Fatal("accepted execution after pin change")
		}
	}
	for _, path := range []string{"../file", ".git/config", "/etc/passwd", "a/../b"} {
		a := pins
		a.Path = path
		if _, err := inspect(a, false); err == nil {
			t.Fatal("accepted", path)
		}
	}
	a := pins
	a.Script = "true"
	if _, err := inspect(a, false); err == nil {
		t.Fatal("read accepted script")
	}
	a.Script = ""
	a.List, a.Query = true, "needle"
	if _, err := inspect(a, false); err == nil {
		t.Fatal("combined list and query")
	}
	a.List, a.Query, a.Path = true, "", "../outside"
	if _, err := inspect(a, false); err == nil {
		t.Fatal("list accepted unsafe path")
	}
	srcTool := s.toolsForAgent()[0]
	srcProps, _ := srcTool.Input["properties"].(map[string]any)
	if listProp, _ := srcProps["list"].(map[string]any); listProp["type"] != "boolean" {
		t.Fatalf("workspace_source list schema type = %v, want boolean", listProp)
	}
	a = pins
	a.Script = strings.Repeat("a", maxScript+1)
	if _, err := inspect(a, true); err == nil {
		t.Fatal("oversized script")
	}
	a.Script, a.Query = "", "first\nsecond"
	if _, err := inspect(a, false); err == nil {
		t.Fatal("multiple queries")
	}
	raw, _ := json.Marshal(s.seedConfig)
	config := filepath.Join(t.TempDir(), "seed.json")
	if err := os.WriteFile(config, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openSeed(t.Context(), config, s.Image); err == nil || !strings.Contains(err.Error(), "separate") {
		t.Fatalf("seed reused by general scripts: %v", err)
	}
}

func TestSeedProcessBound(t *testing.T) {
	for _, v := range []int{-1, 257} {
		p := filepath.Join(t.TempDir(), "seed.json")
		raw, _ := json.Marshal(seedConfig{PIDsLimit: v})
		if os.WriteFile(p, raw, 0o600) != nil {
			t.Fatal("write config")
		}
		if _, err := openSeed(t.Context(), p, ""); err == nil || !strings.Contains(err.Error(), "pidsLimit") {
			t.Fatal(err)
		}
	}
}

// The operator supplies an image built from a disposable test repository.
// Keep the fixture content out of test diagnostics.
func TestRepositoryImageThroughMCP(t *testing.T) {
	file := os.Getenv("SUBSTRATE_TEST_SANDBOX_SEED")
	if file == "" {
		t.Skip("set SUBSTRATE_TEST_SANDBOX_SEED to the test seed JSON file")
	}
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	ctx := t.Context()
	s, err := openSeed(ctx, file, "isolated")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("image contains %d tracked paths", s.files)
	const token = "test-client"
	server := httptest.NewServer(workerHandler(token, "isolated", nil, s.toolsForAgent()...))
	defer server.Close()
	client, err := mcp.NewClient(mcp.ClientConfig{URL: server.URL + "/mcp", BearerToken: token, HTTPClient: server.Client()})
	if err != nil {
		t.Fatal(err)
	}
	discovery, err := client.Discover(ctx)
	if err != nil || len(discovery.Tools) != 4 || !discovery.Tools[2].Annotations.ReadOnlyHint || discovery.Tools[3].Annotations.ReadOnlyHint {
		t.Fatalf("bad source tool discovery: %v", err)
	}
	scope := strings.Repeat("1", 64)
	info, err := client.CallTool(ctx, "workspace_source", map[string]any{"_scope": scope})
	if err != nil || info.IsError || !strings.Contains(info.Content, s.SHA) {
		t.Fatal("source inspection failed")
	}
	pins := map[string]any{"_scope": scope, "repository": s.Repository, "sha": s.SHA, "image": s.Image}
	call := func(tool, key, value string) result {
		t.Helper()
		input := maps.Clone(pins)
		input[key] = value
		out, err := client.CallTool(ctx, tool, input)
		var got result
		if err != nil || out.IsError || json.Unmarshal([]byte(out.Content), &got) != nil || got.ExitCode != 0 {
			t.Fatalf("%s %s failed: %v", tool, key, err)
		}
		return got
	}
	probe := call("workspace_run", "script", `set -eu
test ! -w .
test ! -e /sys/class/net/eth0
test ! -S /var/run/docker.sock
test ! -e "$TMPDIR/marker"
touch "$TMPDIR/marker"
git ls-files | head -n 1`)
	name := strings.TrimSpace(probe.Output)
	if name == "" {
		t.Fatal("missing checkout")
	}
	fileRead := call("workspace_source", "path", name)
	line, _, _ := strings.Cut(fileRead.Output, "\n")
	if line = strings.TrimSpace(line); line == "" || len(line) > 512 {
		t.Fatal("the first test file needs a nonempty first line of up to 512 bytes")
	}
	pins["path"] = name
	if got := call("workspace_source", "query", line); !strings.Contains(got.Output, name+":1:") {
		t.Fatal("search did not find the first line at the pinned revision")
	}
	delete(pins, "path")
	// A seed of this repository contains the probe itself. Include the
	// pinned revision so a literal search cannot match this source line.
	probeQuery := `$(echo unsafe)'; exit 2; #` + s.SHA
	if got := call("workspace_source", "query", probeQuery); got.Output != "" {
		t.Fatal("query was not literal")
	}
	call("workspace_run", "script", `test ! -e "$TMPDIR/marker"`)
}

func TestSourcePageAcrossWrites(t *testing.T) {
	t.Parallel()
	text := strings.Repeat("x", maxOutput-1) + "€tail"
	pageAt := func(offset int) (map[string]any, error) {
		buf := capture{skip: offset, limit: maxOutput + 1}
		for _, chunk := range []string{text[:8], text[8:maxOutput], text[maxOutput:]} {
			if n, err := buf.Write([]byte(chunk)); n != len(chunk) || err != nil {
				t.Fatal("short write")
			}
		}
		return sourcePage(buf, offset)
	}
	first, err := pageAt(0)
	if err != nil || first["nextOffset"] != maxOutput-1 || first["truncated"] != true {
		t.Fatal("wrong first page")
	}
	second, err := pageAt(maxOutput - 1)
	if err != nil || second["nextOffset"] != nil || second["truncated"] != false || first["output"].(string)+second["output"].(string) != text {
		t.Fatal("split a multibyte character")
	}
	for _, offset := range []int{maxOutput, len(text) + 1} {
		if _, err := pageAt(offset); err == nil {
			t.Fatal("invalid offset", offset)
		}
	}
}
