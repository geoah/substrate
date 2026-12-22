package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/geoah/substrate/internal/sandbox"
)

// CheckPythonWheels checks one stored body against the local toolchain. Only
// the metadata goes to uv. The operator never starts the resulting interpreter,
// reuses an installation's files or relaxes confinement for an untrusted input.
// The bool distinguishes a successful check from a body with no script block.
func CheckPythonWheels(ctx context.Context, source string) (bool, error) {
	block, ok := pep723Block(source)
	if !ok {
		return false, nil
	}
	r := &Runner{sandbox: sandbox.New(sandbox.ModeEnforce)}
	python, err := pythonInterpreter(ctx)
	if err != nil {
		return true, err
	}
	root, err := os.MkdirTemp("", "substrate-wheel-check-")
	if err != nil {
		return true, err
	}
	defer func() { _ = os.RemoveAll(root) }()
	_, err = r.provisionUV(ctx, "", root, block, python, uvProvisionTimeout)
	// uv can echo a private dependency URL or parts of the source. An
	// operator report spans repositories, so keep those diagnostics local.
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if errors.Is(err, ErrPackageHosts) {
			return true, fmt.Errorf("uv could not install compatible wheels: %w; check requirements and Python version too", ErrPackageHosts)
		}
		return true, fmt.Errorf("uv could not install compatible wheels: check requirements, Python version and index access")
	}
	return true, err
}

// provisionUV returns a directory the caller removes after the interpreter
// exits. Only the wheel cache survives. uv probes an existing venv by running
// its Python, which can execute .pth files with provisioning's network and
// write access. Even simultaneous starts must each give uv a new environment.
func (r *Runner) provisionUV(ctx context.Context, repository, root, block, python string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, max(timeout, uvProvisionTimeout))
	defer cancel()
	cache := filepath.Join(root, "cache")
	r.mu.Lock()
	offline := r.wheels != ""
	if offline {
		cache = r.wheels
	}
	r.mu.Unlock()
	for _, dir := range []string{root, cache} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
	}
	dir, err := os.MkdirTemp(root, "run-")
	if err != nil {
		return "", err
	}
	if err := r.syncWheels(ctx, repository, dir, cache, block, python, offline); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

func (r *Runner) syncWheels(ctx context.Context, repository, dir, cache, block, python string, offline bool) error {
	_, restricted := packageHosts()
	if restricted {
		if err := r.packageHostsUnenforceable(); err != nil {
			return err
		}
	}
	if err := writeFileRO(filepath.Join(dir, "dependencies.py"), []byte(block+"\n")); err != nil {
		return err
	}
	// Forward cancellation (including the caller's deadline) without carrying
	// any request values into command construction.
	process, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	if err := ctx.Err(); err != nil {
		return err
	}
	// Copy installed files so chmod on a wheel's contents cannot change
	// the private cache through a hard link.
	cmd := exec.CommandContext(process, "uv", "sync", "--quiet", "--active", "--no-build", "--link-mode", "copy",
		"--no-config", "--no-managed-python", "--no-python-downloads", "--script", "dependencies.py")
	if cmd.Err != nil {
		return fmt.Errorf("runner: uv is not on PATH: %w", cmd.Err)
	}
	if offline {
		cmd.Args = append(cmd.Args, "--offline")
	}
	if !filepath.IsAbs(cmd.Path) {
		return fmt.Errorf("runner: uv needs an absolute path")
	}
	// Grant and execute the same target even when PATH names a symlink.
	// Leave a version manager's multicall shim invoked under the name uv.
	if resolved, err := filepath.EvalSymlinks(cmd.Path); err == nil && filepath.Base(resolved) == "uv" {
		cmd.Path = resolved
	}
	cmd.Args[0] = cmd.Path
	venv := filepath.Join(dir, "venv")
	// --python overrides requires-python with only a warning. Restrict
	// discovery to the server interpreter's directory and verify the result
	// without running it. --active fixes the output path before resolution.
	cmd.Dir = dir
	cmd.Env = childEnv(append([]string{
		"PATH=" + filepath.Dir(python), "HOME=" + dir, "TMPDIR=" + dir,
		"UV_CACHE_DIR=" + cache, "VIRTUAL_ENV=" + venv,
	}, trustEnv(ctx)...)...)
	if err := r.sandbox.Wrap(cmd, provisionPolicy(dir, cache, cmd.Path, python)); err != nil {
		return err
	}
	out := capBuf{cap: stderrCap}
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := r.runGatedCmd(cmd, repository); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if restricted {
			err = fmt.Errorf("%w; %w", err, ErrPackageHosts)
		}
		return fmt.Errorf("runner: uv sync (compatible wheels required): %w\n%s", err, out.tail())
	}
	base, err := os.Stat(python)
	if err != nil {
		return err
	}
	selected, err := os.Stat(filepath.Join(venv, "bin", "python"))
	if err != nil || !os.SameFile(base, selected) {
		return fmt.Errorf("runner: uv did not provision the server's Python in the installation environment")
	}
	return nil
}
