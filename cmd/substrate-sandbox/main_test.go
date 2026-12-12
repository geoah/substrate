package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/agentdesktop"
	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/mcp"
)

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
	args := containerArgs("local", "test")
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

func TestOptionalWorkerToolsThroughMCP(t *testing.T) {
	t.Setenv(egress.AllowVar, "127.0.0.1/32")
	f := newReleaseFixture(t)
	f.build()
	desktop, err := agentdesktop.New("sha256:" + strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	tools := append(f.store.tools(), desktop...)
	srv := httptest.NewServer(workerHandler("test-client", f.store.image, nil, tools...))
	defer srv.Close()
	client, err := mcp.NewClient(mcp.ClientConfig{URL: srv.URL + "/mcp", BearerToken: "test-client", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	found, err := client.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]bool{"release_status": true, "release_deploy": false, "release_rollback": false, "desktop_start": false, "desktop_observe": true, "desktop_action": false, "desktop_stop": false}
	for _, tool := range found.Tools {
		read, ok := expected[tool.Name]
		if !ok {
			continue
		}
		fields, _ := tool.InputSchema["properties"].(map[string]any)
		if fields == nil || fields["_scope"] != nil || fields["expiresAt"] != nil || read != tool.Annotations.ReadOnlyHint {
			t.Fatalf("incorrect discovery for %s", tool.Name)
		}
		delete(expected, tool.Name)
	}
	if len(expected) > 0 {
		t.Fatalf("missing optional tools: %v", expected)
	}
	input := map[string]any{"task": f.task.Task, "revision": f.task.Revision}
	if out, err := client.CallTool(ctx, "release_status", input); err != nil || !out.IsError {
		t.Fatal("unscoped status was accepted")
	}
	input["_scope"] = f.task.Scope
	out, err := client.CallTool(ctx, "release_status", input)
	var response struct{ Deploy map[string]any }
	if err != nil || out.IsError || json.Unmarshal([]byte(out.Content), &response) != nil || response.Deploy["artifact"] != f.artifact {
		t.Fatalf("status %+v: %v", out, err)
	}
	response.Deploy["_scope"] = f.task.Scope
	if result, err := client.CallTool(ctx, "release_deploy", response.Deploy); err != nil || !result.IsError || len(f.writes) > 0 {
		t.Fatal("release without engine expiry")
	}
	response.Deploy["expiresAt"] = f.now.Add(time.Minute).Format(time.RFC3339)
	result, err := client.CallTool(ctx, "release_deploy", response.Deploy)
	if err != nil || result.IsError || !strings.Contains(result.Content, `"phase":"deployed"`) {
		t.Fatalf("deployment %+v: %v", result, err)
	}
	f.verify("deployed", "publish", "5")
}
