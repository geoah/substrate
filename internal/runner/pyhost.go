package runner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The Python path: ONE process per installation, no exceptions. The process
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
// TRUST POSTURE: a body that declares dependencies pulls arbitrary code off
// PyPI at resolution time: the same trust surface as running the inline body,
// which is already arbitrary code execution. The declaration is legible on the
// manifest and the resolve is the author's, not a hidden fetch. The RESOLVED
// code then runs under the same sandbox as the body itself.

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
	base, err := r.pyDir()
	if err != nil {
		return nil, err
	}
	work := filepath.Join(base, spec.workID())
	modsDir := filepath.Join(work, "mods")
	if err := os.MkdirAll(modsDir, 0o755); err != nil {
		return nil, err
	}
	tmpDir, err := scratch(work)
	if err != nil {
		return nil, err
	}

	block, uv := spec.pep723()
	hostSrc := hostPy
	if uv {
		// The block rides ATOP the host script so uv resolves exactly the deps
		// the author declared; the rest of host.py is ordinary comments uv
		// ignores.
		hostSrc = block + "\n" + hostPy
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
	var extraExec []string
	if uv {
		// A sibling of work, never beneath it. Only provisioning may write
		// the environment, even for two installations of identical source.
		uvCache := work + "-uv"
		interpreter, err = r.provisionUV(ctx, work, uvCache, spec.timeout())
		if err != nil {
			return nil, err
		}
		extraExec = append(extraExec, uvCache)
	}
	// The interpreter's own tree, which is not under /usr on a dev box or a
	// CI runner, where a version manager owns it.
	extraExec = append(extraExec, runtimeRoot(interpreter)...)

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
	policy.EgressOnly = r.bodyEgressOnly()
	p, err := r.startCmd(cmd, policy)
	if err != nil {
		return nil, fmt.Errorf("runner: start python: %w", err)
	}
	return p, nil
}

// provisionUV resolves a PEP 723 script's dependencies and returns the
// interpreter of the environment uv built for it.
//
// `uv sync --script` then `uv python find --script` rather than `uv run
// --script`: `uv run` would be uv, in the invocation path, needing network and
// write access to its cache on every start. Running the resolved interpreter
// directly leaves uv entirely on the registration side of the boundary.
func (r *Runner) provisionUV(ctx context.Context, work, uvCache string, timeout time.Duration) (string, error) {
	if timeout < uvProvisionTimeout {
		timeout = uvProvisionTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// A stable UV_CACHE_DIR keys uv's resolved environments so a restart
	// reuses them rather than re-resolving. TMPDIR is the installation's own
	// scratch for the same reason the body gets one: the resolve unpacks
	// archives through a temp dir, and the shared /tmp is neither granted nor
	// somewhere a resolve should be writing.
	tmpDir, err := scratch(work)
	if err != nil {
		return "", err
	}
	// The resolve talks TLS to a package index, so it carries the same
	// certificate store the body will: an interpreter with no trust store
	// would otherwise fail the resolve too, and a uv that falls back to its own
	// roots would trust a different set than the bodies it provisions.
	env := childEnv(append([]string{"UV_CACHE_DIR=" + uvCache, "TMPDIR=" + tmpDir}, trustEnv(pctx)...)...)
	// The cache dir is created HERE, by the parent, because the confined
	// resolve cannot make it: a Landlock rule names an existing path, and
	// creating a directory needs the right on its PARENT, which uv is not
	// granted. Granting the parent instead would hand the resolve every other
	// installation's work dir.
	if err := os.MkdirAll(uvCache, 0o700); err != nil {
		return "", err
	}
	// Pin the interpreter rather than letting uv search PATH. PATH may hold a
	// version manager's SHIM, which the resolve is not granted and which uv
	// reports as a hard failure rather than skipping. This is the same reason
	// the body execs a resolved interpreter instead of `python3`.
	interpreter, err2 := pythonInterpreter(pctx)
	if err = err2; err != nil {
		return "", err
	}
	// Provisioning has network and cache write access. Never run package
	// build hooks there, regardless of who declared the function.
	// Both commands run in work. Their script argument is always the
	// same literal name, independent of the installation's path.
	sync := exec.CommandContext(pctx, "uv", "sync", "--quiet", "--no-build",
		"--no-config", "--no-python-downloads", "--python", interpreter, "--script", "host.py")
	find := exec.CommandContext(pctx, "uv", "python", "find", "--no-config", "--no-python-downloads", "--script", "host.py")
	if sync.Err != nil {
		return "", fmt.Errorf("runner: uv is not on PATH: %w", sync.Err)
	}
	if find.Err != nil || find.Path != sync.Path || !filepath.IsAbs(sync.Path) {
		return "", fmt.Errorf("runner: uv needs a stable absolute path")
	}
	uvBin := sync.Path
	// PATH may hold a SYMLINK into a different tree (mise's `.mise-bins/uv`
	// is one), and Landlock checks the RESOLVED file: a grant derived from
	// the symlink's directory denies the exec of what it points at. The grant
	// and the exec both name the target, the same reason pythonInterpreter
	// asks python for sys.executable instead of trusting PATH. The basename
	// check leaves a version manager's SHIM alone: that symlink resolves to
	// the manager's own binary (mise's shims all point at `mise`), which only
	// re-execs uv when invoked under uv's name.
	if resolved, errLink := filepath.EvalSymlinks(uvBin); errLink == nil && filepath.Base(resolved) == "uv" {
		uvBin = resolved
	}
	// The sandbox stub execs argv[0] directly. Pin both commands and
	// their filesystem grant to the same absolute executable before
	// either command runs.
	sync.Path, sync.Args[0] = uvBin, uvBin
	find.Path, find.Args[0] = uvBin, uvBin
	policy := provisionPolicy(work, uvCache, uvBin, interpreter)
	sync.Dir, sync.Env = work, env
	if err := r.sandbox.Wrap(sync, policy); err != nil {
		return "", err
	}
	syncOut := capBuf{cap: stderrCap}
	sync.Stdout, sync.Stderr = &syncOut, &syncOut
	if err := r.runGatedCmd(sync); err != nil {
		return "", fmt.Errorf("runner: uv sync: %w\n%s", err, syncOut.tail())
	}
	// What comes back is the interpreter OF THE SCRIPT'S ENVIRONMENT, which is
	// the venv uv just built, not the one pinned above.
	find.Dir, find.Env = work, env
	if err := r.sandbox.Wrap(find, policy); err != nil {
		return "", err
	}
	var findOut scriptOutput
	findErr := capBuf{cap: stderrCap}
	find.Stdout, find.Stderr = &findOut, &findErr
	if err := r.runGatedCmd(find); err != nil {
		return "", fmt.Errorf("runner: uv python find: %w\n%s", err, findErr.tail())
	}
	venv := strings.TrimSpace(string(findOut.data))
	// Check the path uv names, before resolving the venv's interpreter
	// symlink. runtimeRoot grants its parent to the body.
	rel, err := filepath.Rel(uvCache, venv)
	if findOut.truncated || err != nil || !filepath.IsLocal(rel) || rel == "." {
		return "", fmt.Errorf("runner: uv python find returned no interpreter in the installation cache")
	}
	return venv, nil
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
