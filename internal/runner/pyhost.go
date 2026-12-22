package runner

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// The Python path: ONE process per installation, no exceptions. The process
// runs host.py's protocol loop (register / describe / invoke, host-call frames,
// more/resume, scrubbing) against exactly one body in a fresh directory,
// so even byte-identical bodies never share writable files.
//
// Two things are provisioned around it:
//
//   - uv: when the body carries a `# /// script … # ///` block, its declared
//     dependencies are resolved AT REGISTRATION by `uv sync --script`, and the
//     interpreter uv built for that script environment is then run DIRECTLY.
//     uv is not in the invocation path at all, which matters because the
//     resolve needs the network and broad filesystem access and the invocation
//     is entitled to neither: splitting them is what lets a connector declare
//     `import googleapiclient` inline and still run confined.
//   - PYTHONPATH: the bundle's shared `.py` modules are written into the program
//     dir and appended to sys.path after the interpreter boots (never the
//     startup PYTHONPATH, which would let a sitecustomize.py auto-run before
//     the host is established and a json.py shadow the serializer).
//
// Only prebuilt wheels can cross from provisioning into the body. No build
// hook or installed Python startup hook may run under uv's broader policy.

// uvProvisionTimeout is the floor for provisioning: a cold uv resolve
// (download, build a venv) can outlast a body's invoke timeout, so it gets its
// own budget. Warm gives the provisioning and the register roundtrip this
// floor each; a cold Invoke gives the two of them this floor together, before
// the manifest timeout starts (invokeOnce).
const uvProvisionTimeout = 120 * time.Second

// registerTimeout is the floor for the register roundtrip of a body with no
// PEP 723 block. The roundtrip waits for a fresh interpreter to boot and exec
// the module, which is not the work a body's `timeout` bounds: a body that
// declares PT0.25S so an overrun parks still has to start, and on a loaded
// machine the start alone outlasts 250 ms. Five seconds because a register
// measured about 50 ms on a 16-core box at load 9, and 190 ms for the first
// start in a fresh test binary: the floor is more than 25 times the slow case,
// and it is the bound a body that declares no `timeout`
// (vocabulary.DefaultRunTimeout) already registers under. It stays short
// because a module whose import hangs fails admission only when the floor
// runs out.
const registerTimeout = 5 * time.Second

// registerBound is how long starting a body may take: the body's own timeout,
// lifted to registerTimeout, and to uvProvisionTimeout for a PEP 723 body.
// Warm bounds the register roundtrip by it, and a cold Invoke bounds the uv
// provisioning and the register roundtrip together by it (invokeOnce).
func registerBound(spec Spec) time.Duration {
	bound := max(spec.timeout(), registerTimeout)
	if _, uv := spec.pep723(); uv {
		bound = max(bound, uvProvisionTimeout)
	}
	return bound
}

// pythonProc returns the live process for one installation, provisioning,
// starting and registering it if needed: one supervised process per Spec.Key,
// proved to speak the protocol by its register roundtrip before anyone invokes
// through it.
func (r *Runner) pythonProc(ctx context.Context, spec Spec) (*proc, error) {
	key := spec.Key()
	for {
		r.mu.Lock()
		if p := r.pys[key]; p != nil && p.alive() {
			p.touch()
			r.mu.Unlock()
			return p, nil
		}
		starts := r.starts[spec.Repository]
		if starts == nil {
			starts = newPythonStarts()
			r.starts[spec.Repository] = starts
		}
		if pending := starts.pending[key]; pending != nil {
			r.mu.Unlock()
			select {
			case <-ctx.Done():
				return nil, context.Cause(ctx)
			case <-pending.done:
				// A canceled starter cannot cancel another caller's work.
				if pending.retry && ctx.Err() == nil {
					continue
				}
				return pending.proc, pending.err
			}
		}
		startCtx, cancel := context.WithCancelCause(ctx)
		start := &pythonStart{done: make(chan struct{}), cancel: cancel}
		starts.pending[key] = start
		r.mu.Unlock()

		p, err := starts.run(startCtx, r, spec, key)
		cancel(nil)
		r.mu.Lock()
		// Reconcile can withdraw a registration during provisioning or
		// while it waits for a slot. Publish under the same lock.
		if start.retired {
			err = fmt.Errorf("%w: %s", ErrRetired, spec.Function)
		} else if err == nil {
			r.pys[key] = p
			delete(r.retired, key)
			r.reap()
			start.proc = p
		} else {
			start.retry = ctx.Err() != nil
		}
		start.err = err
		delete(starts.pending, key)
		if len(starts.pending) == 0 {
			delete(r.starts, spec.Repository)
		}
		close(start.done)
		r.mu.Unlock()
		if p != nil && start.retired {
			p.kill()
		}
		return start.proc, start.err
	}
}

// Keep slow wheel installs from occupying every start slot. Each repository
// has its own queues. A warm invocation never takes a slot, and a cold one
// releases its slot before serving host calls, including nested calls.
type pythonStarts struct {
	pending       map[string]*pythonStart
	plain, wheels chan struct{}
}

type pythonStart struct {
	done    chan struct{}
	proc    *proc
	err     error
	cancel  context.CancelCauseFunc
	retired bool // guarded by Runner.mu until removed from pending
	retry   bool
}

func newPythonStarts() *pythonStarts {
	return &pythonStarts{
		pending: make(map[string]*pythonStart),
		plain:   make(chan struct{}, 4),
		wheels:  make(chan struct{}, 2),
	}
}

func (starts *pythonStarts) run(ctx context.Context, r *Runner, spec Spec, key string) (*proc, error) {
	slots := starts.plain
	if _, ok := spec.pep723(); ok {
		slots = starts.wheels
	}
	select {
	case <-ctx.Done():
		return nil, context.Cause(ctx)
	case slots <- struct{}{}:
		defer func() { <-slots }()
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	p, err := r.startPython(ctx, spec)
	if err != nil {
		return nil, err
	}
	// The register frame is also the verification: a syntax error or a failed
	// module-level import surfaces to the caller, which is what lets schema
	// admission refuse a body that cannot load.
	bound := registerBound(spec)
	rctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	resp, err := p.roundtrip(rctx, allowance{timeout: bound, until: time.Now().Add(bound)}, frame{Op: "register", ID: key, Source: spec.Source}, nil)
	if err != nil {
		p.kill()
		if ctx.Err() != nil {
			// The caller's context ended the roundtrip, not bound, so bound is
			// not what was exceeded: the cause names what was (a cold Invoke's
			// process start, or the invocation of the body that Called this one).
			err = context.Cause(ctx)
		}
		return nil, fmt.Errorf("runner: python register: %w%s", err, p.stderrTail())
	}
	if !resp.OK {
		p.kill()
		return nil, fmt.Errorf("runner: python register: %s", resp.Error)
	}
	p.registered[key] = true
	return p, nil
}

// startPython keeps the program and the writable working directory in
// separate trees. A replacement interpreter never reads the previous
// process's files, even if the old process is still being reaped.
func (r *Runner) startPython(ctx context.Context, spec Spec) (*proc, error) {
	base, err := r.pyDir()
	if err != nil {
		return nil, err
	}
	// Leave room for Unix socket names under TMPDIR (108 bytes on Linux).
	// Only the persistent wheel cache needs the installation key.
	root, err := os.MkdirTemp(base, "run-")
	if err != nil {
		return nil, err
	}
	var environment, cache string
	var measured *processTree
	cleanup := func() {
		// The body owned part of this tree and may have a descendant left
		// that still does (removeTree).
		if err := removeTree(root); err != nil {
			slog.Warn("a function's working directory was not removed", "error", err)
		}
		if environment != "" {
			_ = os.RemoveAll(environment)
		}
	}
	var child *proc
	defer func() {
		if child == nil {
			cleanup()
			return
		}
		go func() {
			<-child.waited
			r.meter.ended(measured, child.cmd.ProcessState)
			cleanup()
		}()
	}()
	program := filepath.Join(root, "program")
	work := filepath.Join(root, "work")
	modsDir := filepath.Join(program, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return nil, err
	}
	tmpDir, err := scratch(work)
	if err != nil {
		return nil, err
	}

	hostFile := filepath.Join(program, "host.py")
	if err := writeFileRO(hostFile, []byte(hostPy)); err != nil {
		return nil, err
	}
	for name, src := range spec.pythonModules() {
		if filepath.Base(name) != name {
			return nil, fmt.Errorf("runner: invalid Python module name %q", name)
		}
		if err := writeFileRO(filepath.Join(modsDir, name), []byte(src)); err != nil {
			return nil, err
		}
	}

	interpreter, err := pythonInterpreter(ctx)
	if err != nil {
		return nil, err
	}
	extraExec := runtimeRoot(interpreter)
	if block, ok := spec.pep723(); ok {
		// Only the wheel cache survives a restart. The body's writable
		// files are never inputs to uv.
		installation := filepath.Join(base, spec.wheelCacheID()+"-uv")
		cache = filepath.Join(installation, "cache")
		environment, err = r.provisionUV(ctx, spec.Repository, installation, block, interpreter, spec.timeout())
		if err != nil {
			return nil, err
		}
		venv := filepath.Join(environment, "venv")
		extraExec = append(extraExec, venv)
		interpreter = filepath.Join(venv, "bin", "python")
	}

	cmd := exec.Command(interpreter, "-u", hostFile)
	cmd.Dir = work
	// SUBSTRATE_PY_MODULES carries the shared-module dir; host.py appends it to
	// the END of sys.path AFTER detaching its protocol FDs.
	// PYTHONUNBUFFERED keeps the line protocol from stalling in a pipe buffer;
	// PYTHONDONTWRITEBYTECODE keeps the interpreter from dropping __pycache__
	// beside the read-only module files, and out of the read-only venv.
	// TMPDIR is the installation's OWN scratch, not the shared /tmp: the
	// sandbox grants exactly this directory, so a body's tempfile lands
	// somewhere no other installation can read.
	// trustEnv adds SSL_CERT_FILE, and only when this interpreter ships a
	// certificate store that does not exist — without it a `network:` body on
	// the python.org macOS build cannot verify any peer (trust.go).
	cmd.Env = childEnv(append([]string{
		"SUBSTRATE_PY_MODULES=" + modsDir,
		"PYTHONUNBUFFERED=1",
		"PYTHONDONTWRITEBYTECODE=1",
		"TMPDIR=" + tmpDir,
	}, trustEnv(ctx)...)...)
	policy := policyFor(spec, work, extraExec...)
	policy.ReadOnly = append(append([]string{}, policy.ReadOnly...), program)
	policy.EgressOnly = r.bodyEgressOnly()
	child, err = r.startCmd(cmd, policy)
	if err != nil {
		return nil, fmt.Errorf("runner: start python: %w", err)
	}
	measured = r.meter.start(spec.Repository, child.cmd.Process.Pid, work, environment, cache)
	return child, nil
}

// writeFileRO materializes one file atomically as READ-ONLY: write a temp file
// in the destination directory, flush it to mode 0o444, then rename it over the
// target. Rename is atomic within a directory and replaces any prior read-only
// copy (the file mode does not block rename: the directory's write bit does,
// and the work dir stays 0o755). A restart re-materializes deterministically.
func writeFileRO(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o444); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// pyDir holds per-process work directories and per-installation uv caches.
func (r *Runner) pyDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "substrate-runner", "py")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}
