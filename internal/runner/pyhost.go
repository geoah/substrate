package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Each Python process belongs to one installation. The process
// runs host.py's protocol loop (register / describe / invoke, host-call frames,
// more/resume, scrubbing) against exactly one body, materialized in a work dir
// keyed by Spec.workID(): the full installation key, so two byte-identical
// bodies in different repositories or bundles never share a file.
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
//   - PYTHONPATH: the bundle's shared `.py` modules are written into the work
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
	r.mu.Lock()
	if p, ok := r.pys[key]; ok && p.alive() {
		p.touch()
		r.mu.Unlock()
		return p, nil
	}
	r.mu.Unlock()

	p, err := r.startPython(ctx, spec)
	if err != nil {
		return nil, err
	}
	if err := p.registerPython(ctx, spec); err != nil {
		return nil, err
	}
	r.mu.Lock()
	if cur, ok := r.pys[key]; ok && cur.alive() {
		r.mu.Unlock()
		p.kill()
		return cur, nil
	}
	p.registered[key] = true
	r.pys[key] = p
	// A start is the engine admitting the installation again.
	delete(r.retired, key)
	r.reap()
	r.mu.Unlock()
	return p, nil
}

func (p *proc) registerPython(ctx context.Context, spec Spec) error {
	// The register frame is also the verification: a syntax error or a failed
	// module-level import surfaces to the caller, which is what lets schema
	// admission refuse a body that cannot load.
	bound := registerBound(spec)
	rctx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	resp, err := p.roundtrip(rctx, allowance{timeout: bound, until: time.Now().Add(bound)}, frame{Op: "register", ID: spec.Key(), Source: spec.Source}, nil)
	if err != nil {
		p.kill()
		if ctx.Err() != nil {
			// The caller's context ended the roundtrip, not bound, so bound is
			// not what was exceeded: the cause names what was (a cold Invoke's
			// process start, or the invocation of the body that Called this one).
			err = context.Cause(ctx)
		}
		return fmt.Errorf("runner: python register: %w%s", err, p.stderrTail())
	}
	if !resp.OK {
		p.kill()
		return fmt.Errorf("runner: python register: %s", resp.Error)
	}
	return nil
}

// pythonFiles are immutable in a worker. Only the supervisor and uv write
// them, and only before the first invocation starts.
type pythonFiles struct {
	work, interpreter, environment string
	readExec                       []string
}

// startPython materializes the host script and shared modules for one
// installation and launches its interpreter.
//
// The work dir is keyed by Spec.workID(): a hash of the full installation KEY
// (repository + function + content hash), NOT the bare content hash, so two
// byte-identical modules in different repositories or bundles get SEPARATE
// physical files. Files are materialized ATOMICALLY as READ-ONLY (temp +
// rename, mode 0o444), which stops an accident; what stops a hostile body is
// the sandbox, which grants that body its own work dir and nothing else.
func (r *Runner) startPython(ctx context.Context, spec Spec) (*proc, error) {
	files, err := r.preparePython(ctx, spec)
	if err != nil {
		return nil, err
	}
	tmpDir, err := scratch(files.work)
	var p *proc
	if err == nil {
		p, err = r.launchPython(ctx, spec, files, files.work, tmpDir)
	}
	// A local process owns its fresh environment. In the worker the
	// installation owns it until the last caller releases it on retirement.
	if files.environment != "" {
		if err != nil {
			_ = os.RemoveAll(files.environment)
		} else {
			go func() {
				<-p.waited
				_ = os.RemoveAll(files.environment)
			}()
		}
	}
	return p, err
}

func (r *Runner) preparePython(ctx context.Context, spec Spec) (*pythonFiles, error) {
	base, err := r.pyDir()
	if err != nil {
		return nil, err
	}
	work := filepath.Join(base, spec.workID())
	modsDir := filepath.Join(work, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return nil, err
	}
	hostSrc := hostPy
	if r.worker && len(spec.Network) > 0 {
		hostSrc = workerProxy + "\n" + hostSrc
	}
	hostFile := filepath.Join(work, "host.py")
	if err := writeFileRO(hostFile, []byte(hostSrc)); err != nil {
		return nil, err
	}
	for name, src := range spec.pythonModules() {
		if err := writeFileRO(filepath.Join(modsDir, name), []byte(src)); err != nil {
			return nil, err
		}
	}

	interpreter, err := pythonInterpreter(ctx)
	if err != nil {
		return nil, err
	}
	extraExec := runtimeRoot(interpreter)
	var environment string
	if block, ok := spec.pep723(); ok {
		// A sibling of work. No body-writable file (including its scratch,
		// a script lockfile or a Python startup hook) is an input to uv.
		environment, err = r.provisionUV(ctx, work+"-uv", block, interpreter, spec.timeout())
		if err != nil {
			return nil, err
		}
		venv := filepath.Join(environment, "venv")
		extraExec = append(extraExec, venv)
		interpreter = filepath.Join(venv, "bin", "python")
	}

	return &pythonFiles{work: work, interpreter: interpreter, environment: environment, readExec: extraExec}, nil
}

func (r *Runner) launchPython(ctx context.Context, spec Spec, files *pythonFiles, cwd, tmpDir string) (*proc, error) {
	// The interpreter is pinned by pythonInterpreter or checked against
	// the pinned executable by provisionUV. The body supplies neither path.
	cmd := exec.Command(files.interpreter, "-u", filepath.Join(files.work, "host.py")) //nolint:gosec // pinned interpreter and runner-owned script above
	cmd.Dir = cwd
	modsDir := filepath.Join(files.work, "mods")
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
	policy := policyFor(spec, cwd, files.readExec...)
	if r.worker {
		route, err := r.routes.route(spec)
		if err != nil {
			return nil, err
		}
		policy.Worker = true
		policy.Route = route
		if route.Alias != "" {
			cmd.Env = append(cmd.Env, "SUBSTRATE_RELAY_ALIAS="+route.Alias)
		}
		policy.Beeper = spec.Beeper
		policy.BeeperSend = spec.Beeper && spec.Function == "providers.substrate.reamde.dev/beeper/sendmessage"
		policy.ReadOnly = append(append([]string{}, policy.ReadOnly...), files.work)
	}
	policy.EgressOnly = r.bodyEgressOnly()
	p, err := r.startCmd(cmd, policy)
	if err != nil {
		return nil, fmt.Errorf("runner: start python: %w", err)
	}
	return p, nil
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

// pyDir is the python scratch root: per-installation work dirs and uv caches,
// stable across processes so a substrate restart reuses them.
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
