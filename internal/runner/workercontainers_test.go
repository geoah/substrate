package runner

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/substrate"
)

const (
	workerA = "rnd-00000000000000000000000001"
	workerB = "rnd-00000000000000000000000002"
)

type workerSignal struct {
	*fakeBackend
	signal chan string
}

func (b *workerSignal) Log(line string) { b.signal <- line }

// TestWorkerContainers is run by mise run test:workers. The test process
// mounts both socket directories read-only. Each worker mounts only its own.
func TestWorkerContainers(t *testing.T) {
	directory := os.Getenv("SUBSTRATE_TEST_WORKER_DIR")
	if directory == "" {
		t.Skip("run mise run test:workers for the Linux container boundary")
	}
	w := &Worker{Directory: directory}
	ctx := t.Context()
	for _, id := range []string{workerA, workerB} {
		if err := w.Check(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	spec := Spec{Repository: workerA, Function: "~/tasks/work", Runtime: "python", TimeoutMs: 5000}
	neighbor := spec
	neighbor.Repository = workerB
	neighbor.Source = "def main(input, host): return {'output': 'healthy'}"
	checkNeighbor := func(t *testing.T) {
		t.Helper()
		res, err := w.Invoke(ctx, neighbor, testInput(), nil)
		if err != nil || res.Output != "healthy" {
			t.Fatalf("neighbor: %+v, %v", res, err)
		}
	}
	t.Run("installation routes", func(t *testing.T) { testWorkerRoutes(t, w) })
	t.Run("wheel and provider", func(t *testing.T) { testWorkerProvider(t, w, neighbor) })
	t.Run("preparation, delivery modes, nested calls and effects", func(t *testing.T) {
		child := spec
		child.Function = "~/tasks/child"
		child.Source = "def main(input, host): return {'output': input['args']}"
		parent := spec
		parent.CallTargets = []string{child.Function}
		parent.ReadTypes = []string{"g.test/widgets/widget"}
		parent.Modules = map[string]string{"shared.py": "record = 'w1'"}
		parent.Source = `# /// script
# dependencies = []
# ///
import shared, os, pathlib, sys
def main(input, host):
    env = pathlib.Path(sys.prefix)
    assert sys.prefix != sys.base_prefix
    try:
        list((env.parent.parent / "cache").iterdir())
    except PermissionError:
        pass
    else:
        raise RuntimeError("readable wheel cache")
    assert not os.path.exists("old")
    open("old", "w").write("private")
    for path in [shared.__file__, os.path.join(sys.prefix, "poison")]:
        try:
            open(path, "w")
        except PermissionError:
            continue
        raise RuntimeError("writable installation")
    assert input["config"]["token"] == "synthetic"
    r = host.get("g.test/widgets/widget", shared.record)
    host.log("read")
    value = host.call("~/tasks/child", input["mode"])
    return {"output": value, "effects": [{"id": r["id"], "ifVersion": 9007199254740993}],
            "more": {"cursor": "next"}}
`
		if err := w.Warm(ctx, parent); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{ModeRecord, ModeSchedule, ModeCall, ModeWebhook, ModeManual} {
			backend := widgetBackend()
			backend.call = func(fn string, args any) (any, error) {
				res, err := w.Invoke(ctx, child, Input{Mode: ModeCall, Args: args}, nil)
				if err != nil {
					return nil, err
				}
				return res.Output, nil
			}
			res, err := w.Invoke(ctx, parent, Input{Mode: mode, Config: map[string]any{"token": "synthetic"}}, backend)
			if err != nil || len(res.Effects) != 1 || res.Output != mode || res.More == nil || res.More.Cursor != "next" ||
				len(backend.logs) != 1 || backend.logs[0] != "read" || backend.getCalls != 1 {
				t.Fatalf("mode %s: %+v %v", mode, res, err)
			}
			if got := res.Effects[0].(map[string]any)["ifVersion"]; got != json.Number("9007199254740993") {
				t.Fatalf("lost integer precision: %v", got)
			}
		}
	})
	t.Run("same kind and id are local to each backend", func(t *testing.T) {
		for _, id := range []string{workerA, workerB} {
			s := spec
			s.Repository = id
			s.ReadTypes = []string{"g.test/widgets/widget"}
			s.Source = `
def main(input, host):
    return {"output": host.get("g.test/widgets/widget", "w1")["properties"]["owner"]}
`
			b := widgetBackend()
			b.records["w1"] = &substrate.Record{Kind: s.ReadTypes[0], ID: "w1", Properties: map[string]any{"owner": id}}
			res, err := w.Invoke(ctx, s, testInput(), b)
			if err != nil || res.Output != id {
				t.Fatalf("wrong backend: %+v %v", res, err)
			}
		}
	})
	t.Run("filesystem, environment, sockets and canceled execution", func(t *testing.T) {
		s := spec
		s.Source = `
import time, os
def main(input, host):
    open("marker", "w").write("only here")
    host.log(os.path.abspath("marker"))
    time.sleep(30)
`
		stop, path, done := startWorkerBody(t, w, s)
		defer stop()
		n := neighbor
		n.Network = []string{"localhost"}
		n.Source = `
import os, socket, urllib.request
def main(input, host):
    for key in ("DATABASE_URL", "SUBSTRATE_CREDENTIAL_KEY", "SUBSTRATE_DATA_ROOT"):
        assert key not in os.environ
    for path in (input["args"], "/proc/1/environ", "/run/substrate/worker.sock", "/workers", "/keys", "/var/lib/substrate"):
        try:
            open(path, "rb")
        except OSError:
            continue
        raise RuntimeError("read outside scratch")
    for family, kind in ((socket.AF_UNIX, socket.SOCK_STREAM), (socket.AF_INET, socket.SOCK_DGRAM)):
        try:
            socket.socket(family, kind)
        except PermissionError:
            continue
        raise RuntimeError("unexpected socket")
    for url in ("http://localhost:5432/", "http://169.254.169.254/", "http://undeclared.example.com/"):
        try:
            urllib.request.urlopen(url, timeout=1)
        except urllib.error.HTTPError as e:
            assert e.code == 403
            continue
        raise RuntimeError("proxy failed open")
    return {"output": "confined"}
`
		res, err := w.Invoke(ctx, n, Input{Mode: ModeCall, Args: path}, nil)
		if err != nil || res.Output != "confined" {
			t.Fatalf("neighbor confinement: %+v %v", res, err)
		}
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled: %v", err)
		}
	})
	t.Run("revocation interrupts a running body", func(t *testing.T) {
		s := spec
		s.ReadTypes = []string{"g.test/widgets/widget"}
		s.Source = "import time\ndef main(input, host): host.log('started'); time.sleep(30)"
		stop, _, done := startWorkerBody(t, w, s)
		defer stop()
		s.ReadTypes = nil
		w.Reconcile(ctx, workerA, []Spec{s})
		if err := <-done; !errors.Is(err, ErrRetired) {
			t.Fatalf("revoked: %v", err)
		}
		checkNeighbor(t)
	})
	t.Run("aggregate disk and process limits and CPU contention", func(t *testing.T) {
		s := spec
		s.TimeoutMs = 15000
		s.Source = `
import errno, subprocess, time
def main(input, host):
    with open("fill", "wb", buffering=0) as f:
        try:
            for _ in range(128):
                f.write(bytes(1 << 20))
        except OSError as e:
            assert e.errno == errno.ENOSPC
        else:
            raise RuntimeError("missing disk limit")
        children = []
        try:
            for _ in range(80):
                children.append(subprocess.Popen(["sleep", "30"]))
        except OSError as e:
            assert e.errno == errno.EAGAIN
        else:
            raise RuntimeError("missing process limit")
        host.log("saturated")
        until = time.monotonic() + 10
        while time.monotonic() < until:
            pass
`
		stop, _, done := startWorkerBody(t, w, s)
		defer stop()
		checkNeighbor(t)
		if err := w.Warm(ctx, s); err == nil {
			t.Fatal("preparation escaped exhausted repository")
		}
		stop()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		checkNeighbor(t)
		// Cancellation closes the API's socket. The worker still has to
		// reap the process group and reclaim the full scratch filesystem.
		// Require a fresh preparation before starting the memory test.
		recovery, cancel := context.WithTimeout(t.Context(), 3*time.Second)
		defer cancel()
		for {
			err := w.Check(recovery, workerA)
			if err == nil {
				break
			}
			select {
			case <-recovery.Done():
				t.Fatalf("worker failed to recover after cancellation: %v", err)
			case <-time.After(50 * time.Millisecond):
			}
		}
	})
	t.Run("memory exhaustion stays in the worker", func(t *testing.T) {
		s := spec
		s.Source = "def main(input, host): host.log('allocating'); return {'output': len(bytearray(320 << 20))}"
		stop, _, done := startWorkerBody(t, w, s)
		defer stop()
		checkNeighbor(t)
		if err := <-done; err == nil || errors.Is(err, ErrNotStarted) {
			t.Fatalf("expected a failed run under memory.max: %v", err)
		}
		checkNeighbor(t)
	})
}

func startWorkerBody(t *testing.T, w *Worker, s Spec) (context.CancelFunc, string, <-chan error) {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	backend := &workerSignal{widgetBackend(), make(chan string, 1)}
	done := make(chan error, 1)
	go func() {
		_, err := w.Invoke(ctx, s, testInput(), backend)
		done <- err
	}()
	select {
	case line := <-backend.signal:
		return stop, line, done
	case err := <-done:
		stop()
		t.Fatalf("worker stopped before signal: %v", err)
	case <-time.After(10 * time.Second):
		stop()
		t.Fatal("worker did not signal")
	}
	return nil, "", nil
}

// Both names resolve to the same address on an isolated loopback interface.
// The only index traffic possible is to the synthetic wheel below.
func testWorkerProvider(t *testing.T, w *Worker, spec Spec) {
	var wheel bytes.Buffer
	z := zip.NewWriter(&wheel)
	for path, data := range map[string]string{
		"tiny/__init__.py":            "mark = 'imported'",
		"tiny-0.1.dist-info/METADATA": "Metadata-Version: 2.1\nName: tiny\nVersion: 0.1\n",
		"tiny-0.1.dist-info/WHEEL":    "Wheel-Version: 1.0\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
		"tiny-0.1.dist-info/RECORD":   "tiny/__init__.py,,\ntiny-0.1.dist-info/METADATA,,\ntiny-0.1.dist-info/WHEEL,,\ntiny-0.1.dist-info/RECORD,,\n",
	} {
		file, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp4", "0.0.0.0:443")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		switch r.Host {
		case "files.pythonhosted.org:443":
			_, _ = rw.Write(wheel.Bytes())
		case "provider.example.com:443":
			_, _ = io.WriteString(rw, "ok")
		default:
			t.Errorf("unexpected host %q", r.Host)
			rw.WriteHeader(http.StatusForbidden)
		}
	})}
	go func() { _ = server.Serve(ln) }()
	defer server.Close()
	spec.Network = []string{"provider.example.com:443", "control.example.com:443"}
	spec.Source = `# /// script
# dependencies = ["tiny @ http://files.pythonhosted.org:443/tiny-0.1-py3-none-any.whl"]
# ///
import urllib.request, tiny
def main(input, host):
    url = "http://provider.example.com:443/records"
    for opener in (urllib.request.build_opener(), urllib.request.build_opener(urllib.request.ProxyHandler({}))):
        assert opener.open(url, timeout=2).read() == b"ok"
        for blocked in ("other", "control"):
            try:
                opener.open(url.replace("provider", blocked), timeout=2)
            except OSError:
                continue
            raise RuntimeError("protected or undeclared host accepted")
    return {"output": tiny.mark}
`
	if err := w.Warm(t.Context(), spec); err != nil {
		t.Fatal(err)
	}
	res, err := w.Invoke(t.Context(), spec, testInput(), nil)
	if err != nil || res.Output != "imported" {
		t.Fatalf("worker provider: %+v %v", res, err)
	}
}
