package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPythonInstallationBindsSourceAndHostsSeparately(t *testing.T) {
	a := Spec{Repository: "alpha", Function: "~/tasks/check", Runtime: "python", Outside: true, Source: "# comment", Network: []string{"provider.example.com"}}
	b := a
	b.Source += "outside:provider.example.com"
	b.Outside = false
	if a.Key() == b.Key() {
		t.Fatal("a source suffix changed the boundary of a host grant")
	}
}

func TestPythonStartQueues(t *testing.T) {
	r := New()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	a := Spec{Repository: "alpha", Function: "~/tasks/check", Runtime: "python", Source: "def main(input, host): return {'output': 'ok'}"}
	t.Cleanup(func() {
		r.Reconcile(t.Context(), a.Repository, nil)
		r.Reconcile(t.Context(), "beta", nil)
	})
	// Saturate only alpha's wheel starts. A plain installation, a warm
	// invocation and another repository must still make progress.
	starts := newPythonStarts()
	for range cap(starts.wheels) {
		starts.wheels <- struct{}{}
	}
	r.starts[a.Repository] = starts
	wheel := a
	wheel.Source = emptyScript + a.Source
	cold, stop := context.WithCancelCause(ctx)
	first := make(chan error, 1)
	go func() { first <- r.Warm(cold, wheel) }()
	for {
		r.mu.Lock()
		pending := starts.pending[wheel.Key()]
		r.mu.Unlock()
		if pending != nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("wheel start was not queued")
		case err := <-first:
			t.Fatalf("bypassed queue: %v", err)
		case <-time.After(time.Millisecond):
		}
	}
	aborted, abort := context.WithCancelCause(ctx)
	cause := errors.New("caller left")
	abort(cause)
	if err := r.Warm(aborted, wheel); !errors.Is(err, cause) {
		t.Fatalf("waiter lost cancellation: %v", err)
	}
	if err := r.Warm(ctx, a); err != nil {
		t.Fatal(err)
	}
	for range cap(starts.plain) {
		starts.plain <- struct{}{}
	}
	for _, name := range []string{"alpha", "beta"} {
		spec := a
		spec.Repository = name
		got, err := r.Invoke(ctx, spec, testInput(), nil)
		if err != nil || got.Output != "ok" {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
	}
	other := a
	other.Function = "~/tasks/another"
	if err := r.Warm(aborted, other); !errors.Is(err, cause) {
		t.Fatalf("queued cancellation: %v", err)
	}
	defer stop(nil)
	r.Reconcile(ctx, a.Repository, []Spec{a})
	if err := <-first; !errors.Is(err, ErrRetired) {
		t.Fatalf("retired installation restarted: %v", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.starts) != 0 {
		t.Fatalf("retained start queues: %d", len(r.starts))
	}
}

func TestPythonProgramAndScratch(t *testing.T) {
	r := New()
	requireSandbox(t, r)
	spec := Spec{Repository: "alpha", Function: "~/tasks/work", Runtime: "python", Modules: map[string]string{"helper.py": "value = 42"}, Source: `
import helper, os, pathlib, sys

def main(input, host):
    assert helper.value == 42
    for path in (pathlib.Path(sys.argv[0]), pathlib.Path(helper.__file__)):
        assert path.is_file()
        for target in (path, path.parent / "inserted.py"):
            try:
                target.write_text("changed")
            except PermissionError:
                continue
            raise RuntimeError("program was writable")
    for target in (pathlib.Path("state"), pathlib.Path(os.environ["TMPDIR"]) / "temp"):
        assert not target.exists()
        target.write_text("scratch")
    return {"output": os.getcwd()}
`}
	var previous string
	for range 2 {
		res, err := r.Invoke(t.Context(), spec, testInput(), nil)
		if err != nil {
			t.Fatal(err)
		}
		dir := res.Output.(string)
		if dir == previous || !strings.HasSuffix(dir, "/work") {
			t.Fatalf("reused or unexpected directory %q", dir)
		}
		previous = dir
		r.Reconcile(t.Context(), spec.Repository, nil)
		deadline := time.Now().Add(5 * time.Second)
		for {
			_, err := os.Stat(filepath.Dir(dir))
			if errors.Is(err, os.ErrNotExist) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("scratch survived retirement: %q (%v)", dir, err)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
}

func TestPythonConcurrentRegistration(t *testing.T) {
	r := New()
	spec := Spec{Repository: "alpha", Function: "~/tasks/work", Runtime: "python", Source: `
import time
time.sleep(0.1)
def main(input, host):
    return {"output": "ok"}
`}
	defer r.Reconcile(t.Context(), spec.Repository, nil)
	var results [10]*proc
	var errs [10]error
	done := make(chan struct{}, len(results))
	for i := range results {
		go func() {
			results[i], errs[i] = r.pythonProc(t.Context(), spec)
			done <- struct{}{}
		}()
	}
	for range results {
		<-done
	}
	for i, p := range results {
		if errs[i] != nil || p == nil || p != results[0] {
			t.Fatalf("start %d: %p %v", i, p, errs[i])
		}
	}
}
