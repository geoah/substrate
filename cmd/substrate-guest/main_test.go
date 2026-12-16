package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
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
