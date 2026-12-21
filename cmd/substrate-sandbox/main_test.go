package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
)

func TestLoopbackAddress(t *testing.T) {
	for port, want := range map[string]string{"": "127.0.0.1:8091", "18092": "127.0.0.1:18092", "0": "", "65536": "", "0.0.0.0:8091": "", "-1": ""} {
		got, err := loopbackAddress(port)
		if got != want || (err != nil) != (want == "") {
			t.Fatalf("port %q got %q %v", port, got, err)
		}
	}
}

func TestWorkerThroughMCP(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	const token = "test-client"
	calls := 0
	srv := httptest.NewServer(workerHandler(token, "local", func(_ context.Context, image, script string) (result, error) {
		calls++
		if image != "local" || script != "echo test" {
			t.Errorf("image %q, script %q", image, script)
		}
		return result{Output: "test\n"}, nil
	}))
	defer srv.Close()
	client := func(token string) *mcp.Client {
		c, err := mcp.NewClient(mcp.ClientConfig{URL: srv.URL + "/mcp", BearerToken: token, HTTPClient: srv.Client()})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	ctx := t.Context()
	if _, err := client("wrong").Discover(ctx); err == nil {
		t.Fatal("unauthenticated discovery succeeded")
	}
	c := client(token)
	discovery, err := c.Discover(ctx)
	if err != nil || len(discovery.Tools) != 2 || !discovery.Tools[0].Annotations.ReadOnlyHint || discovery.Tools[1].Annotations.ReadOnlyHint {
		t.Fatalf("discovery %+v, error %v", discovery, err)
	}
	if info, err := c.CallTool(ctx, "sandbox_info", map[string]any{}); err != nil || info.IsError || !strings.Contains(info.Content, `"network":false`) {
		t.Fatalf("limits %+v, error %v", info, err)
	}
	for _, args := range []map[string]any{{}, {"script": "  "}, {"script": "echo test", "image": "other"}, {"script": strings.Repeat("x", maxScript+1)}} {
		if out, err := c.CallTool(ctx, "run_script", args); err != nil || !out.IsError {
			t.Fatalf("invalid arguments: %+v, %v", out, err)
		}
	}
	out, err := c.CallTool(ctx, "run_script", map[string]any{"script": "echo test"})
	var got result
	if err != nil || out.IsError || json.Unmarshal([]byte(out.Content), &got) != nil || got.Output != "test\n" || calls != 1 {
		t.Fatalf("outcome %+v, error %v, executions %d", out, err, calls)
	}
}

func TestWorkerRejectsBrowserRequests(t *testing.T) {
	t.Parallel()
	req := httptest.NewRequest(http.MethodPost, "/mcp", nil)
	req.Header.Set("Authorization", "Bearer secret")
	req.Header.Set("Origin", "https://example.com")
	w := httptest.NewRecorder()
	workerHandler("secret", "unused", nil).ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("browser answered %d", w.Code)
	}
}

func TestGuestLimits(t *testing.T) {
	t.Parallel()
	args := containerArgs("local", "test", defaultPIDs)
	for _, arg := range []string{"--rm", "--pull=never", "--user=65532:65532", "--network=none", "--cap-drop=ALL", "--read-only", "--no-healthcheck", "--security-opt=no-new-privileges", "--memory=512m", "--pids-limit=64", "--cpus=1", "--log-driver=none"} {
		if !slices.Contains(args, arg) {
			t.Errorf("guest missing %s", arg)
		}
	}
	var output capture
	for range 2 {
		if n, err := output.Write(make([]byte, maxOutput)); n != maxOutput || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(output.bytes) != maxOutput || !output.truncated {
		t.Fatal("unbounded or unmarked output")
	}
}

func TestDisposableGuest(t *testing.T) {
	image := os.Getenv("SUBSTRATE_TEST_SANDBOX_WORKER_IMAGE")
	if !imageID.MatchString(image) {
		t.Skip("set SUBSTRATE_TEST_SANDBOX_WORKER_IMAGE to the local image ID to run the Docker test")
	}
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	const token = "test-worker-token"
	t.Setenv("SUBSTRATE_SANDBOX_WORKER_TOKEN", token)
	srv := httptest.NewServer(workerHandler(token, image, execute))
	defer srv.Close()
	client, err := mcp.NewClient(mcp.ClientConfig{URL: srv.URL + "/mcp", BearerToken: token, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	call := func(script string) string {
		t.Helper()
		out, err := client.CallTool(t.Context(), "run_script", map[string]any{"script": script})
		var got result
		if err != nil || out.IsError || json.Unmarshal([]byte(out.Content), &got) != nil || got.ExitCode != 0 || got.Truncated {
			t.Fatalf("guest failed: %+v, %v", out, err)
		}
		return got.Output
	}
	guest := `set -eu
test "$(id -u)" = 65532
test ! -S /var/run/docker.sock
test ! -e /sys/class/net/eth0
test -z "${SUBSTRATE_SANDBOX_WORKER_TOKEN:-}"
echo hello > marker
cat marker
if command -v cc >/dev/null; then
  echo 'int main(void) { return 0; }' > check.c
  cc check.c -o check
  ./check
  echo compiled
fi`
	if got := call(guest); got == "hello\ncompiled\n" {
		t.Log("compiled and ran a program in the guest")
	} else if got != "hello\n" {
		t.Fatalf("first guest returned %q", got)
	}
	if got := call("set -eu\ntest ! -e marker\ntest ! -e check\necho clean"); got != "clean\n" {
		t.Fatalf("second guest returned %q", got)
	}
}

func TestScriptRuntime(t *testing.T) {
	id := "sha256:" + strings.Repeat("0", 64)
	for _, name := range []string{"", "docker"} {
		if image, run, err := scriptRuntime(name, id); err != nil || image != id || run == nil {
			t.Fatalf("Docker runtime %q: %v", name, err)
		}
		if _, _, err := scriptRuntime(name, ""); err == nil {
			t.Fatal("accepted Docker without a pinned image")
		}
	}
	if _, _, err := scriptRuntime("unknown", id); err == nil {
		t.Fatal("unexpected fallback")
	}
	image, run, err := scriptRuntime("isolated", "")
	if os.Geteuid() == 0 {
		if err == nil {
			t.Fatal("accepted root")
		}
		return
	}
	if err != nil || run == nil || image != "isolated" {
		t.Fatalf("function runner without Docker: %v", err)
	}
}

func TestDockerDaemonFailureDistinction(t *testing.T) {
	t.Parallel()
	if !isDockerDaemonFailure(nil, nil) {
		t.Fatal("missing cid must be treated as docker failure")
	}
	if !isDockerDaemonFailure([]byte("abc123\n"), []byte("docker: Error response from daemon: oci error\n")) {
		t.Fatal("daemon error prefix must be treated as docker failure")
	}
	if isDockerDaemonFailure([]byte("abc123\n"), []byte("script exited intentionally\n")) {
		t.Fatal("guest script exit 125 misclassified as daemon failure")
	}
}

// Checks from two approved helper drafts may arrive together. They share
// one execution slot, and a canceled waiter must not launch a guest.
func TestHelperChecksWaitForWorker(t *testing.T) {
	entered := make(chan struct{}, 3)
	release := make(chan struct{})
	tools := []mcp.Tool{{Name: "workspace_check", Run: func(ctx context.Context, _ mcp.API, _ json.RawMessage) (any, error) {
		entered <- struct{}{}
		select {
		case <-release:
			return true, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}}}
	_ = toolHandler("token", tools, nil)
	run := func(ctx context.Context) error { _, err := tools[0].Run(ctx, nil, nil); return err }
	first := make(chan error, 1)
	go func() { first <- run(t.Context()) }()
	<-entered
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled waiter: %v", err)
	}
	next := make(chan error, 1)
	go func() { next <- run(t.Context()) }()
	select {
	case <-entered:
		t.Fatal("overlapping guests")
	case err := <-next:
		t.Fatalf("dropped concurrent check: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	close(release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if err := <-next; err != nil {
		t.Fatal(err)
	}
	if len(entered) != 1 {
		t.Fatalf("second check should run exactly once; calls %d", len(entered))
	}
}
