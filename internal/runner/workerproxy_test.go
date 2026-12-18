package runner

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/geoah/substrate/internal/sandbox"
)

// The provider that disables ambient proxies and a client that honors them
// must each reach the listener once. The stand-in never opens a connection.
func TestWorkerProxyDirectAndProxyAwareClients(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method == http.MethodConnect {
			if req.Host != "direct.example.com:80" {
				t.Errorf("unexpected tunnel %q", req.Host)
				w.WriteHeader(http.StatusForbidden)
				return
			}
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_, _ = io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			inner, err := http.ReadRequest(rw.Reader)
			if err != nil {
				t.Error(err)
				return
			}
			inner.Body.Close()
			if inner.Host != "direct.example.com" || inner.URL.Path != "/records" {
				t.Errorf("unexpected request through tunnel %q %q", inner.Host, inner.URL)
			}
			_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 6\r\n\r\ndirect")
			return
		}
		if req.URL.String() != "http://aware.example.com/records" {
			t.Errorf("unexpected proxy request %q", req.URL)
		}
		_, _ = io.WriteString(w, "aware")
	}))
	defer proxy.Close()
	const script = `
import socket
import urllib.request
lookup = socket.getaddrinfo
def local_lookup(host, *args, **kwargs):
    assert host == "127.0.0.1"
    return lookup(host, *args, **kwargs)
socket.getaddrinfo = local_lookup
direct = urllib.request.build_opener(urllib.request.ProxyHandler({}))
assert direct.open("http://direct.example.com/records", timeout=2).read() == b"direct"
assert urllib.request.urlopen("http://aware.example.com/records", timeout=2).read() == b"aware"
`
	cmd := exec.CommandContext(t.Context(), "python3", "-c", workerProxy+"\n"+script)
	cmd.Env = childEnv("HTTPS_PROXY="+proxy.URL, "http_proxy="+proxy.URL, "no_proxy=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("worker proxy adapter: %v\n%s", err, out)
	}
}

func TestWorkerBodyUsesGateWithoutOutsideFlag(t *testing.T) {
	t.Setenv("SUBSTRATE_SANDBOX", string(sandbox.ModeEnforce))
	t.Setenv("SUBSTRATE_WORKER_EGRESS_DENY", "")
	t.Setenv(sandbox.EgressAllowVar, "127.0.0.0/8,::1")
	r := New()
	r.worker = true
	requireSandbox(t, r)
	requireConnectGate(t, r)
	spec := Spec{Repository: "worker", Function: "~/tasks/probe", Runtime: "python", Network: []string{"localhost"}, Source: `
import os
import socket
import urllib.request

def main(input, host):
    for action in [lambda: socket.socket(socket.AF_INET, socket.SOCK_DGRAM),
                   lambda: socket.socket(socket.AF_UNIX),
                   lambda: socket.socket().connect(("127.0.0.77", 80)),
                   lambda: socket.socket().listen(),
                   lambda: os.setpgid(0, 0),
                   lambda: os.chmod(".", 0o700)]:
        try:
            action()
        except PermissionError:
            continue
        raise RuntimeError("missing worker filter")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    try:
        opener.open("https://localhost/", timeout=1)
    except OSError as e:
        return {"output": str(e)}
    raise RuntimeError("connected to loopback")
`}
	defer r.Reconcile(t.Context(), spec.Repository, nil)
	probe := func() {
		t.Helper()
		res, err := r.Invoke(t.Context(), spec, testInput(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if out, ok := res.Output.(string); !ok || !strings.Contains(out, "403") {
			t.Fatalf("expected a proxy refusal, got %v", res.Output)
		}
	}
	probe()
	if hasUV() {
		// Exercise a real wheel sync under the worker policy offline.
		spec.Source = "# /// script\n# dependencies = []\n# ///\n" + spec.Source
		probe()
	}
}
