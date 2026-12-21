package runner

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

const (
	scriptInputBytes  = 64 << 10
	scriptOutputBytes = 12 << 10
	scriptTimeout     = 25 * time.Second
)

// RunIsolatedScript runs one POSIX shell script in the sandbox worker. It
// shares the function runner's confinement and launch path, but never a
// function's interpreter, environment, credentials or working directory.
// A nonzero shell exit is a tool result. A launch failure, cancellation or
// failure to confine the process is an error.
func RunIsolatedScript(ctx context.Context, script string) (output string, exitCode int, truncated bool, err error) {
	if len(script) > scriptInputBytes || strings.TrimSpace(script) == "" || strings.ContainsRune(script, 0) {
		return "", -1, false, fmt.Errorf("runner: expected a nonempty script of at most %d bytes without NUL", scriptInputBytes)
	}
	ctx, cancel := context.WithTimeout(ctx, scriptTimeout)
	defer cancel()
	work, err := os.MkdirTemp("/tmp", "substrate-script-")
	if err != nil {
		return "", -1, false, fmt.Errorf("runner: create scratch: %w", err)
	}
	defer func() {
		if removeErr := removeScriptWork(work); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("runner: clean scratch: %w", removeErr))
		}
	}()

	policy := policyFor(Spec{}, work)
	policy.IsolatedScript = true
	policy.ReadExec = []string{"/bin", "/usr/bin", "/lib", "/lib64", "/usr/lib", "/usr/lib64"}
	policy.ReadOnly = nil
	policy.NoFile = 256
	policy.FileSize = 16 << 20

	cmd := exec.CommandContext(ctx, "/bin/sh", "-s")
	cmd.Dir = work
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "HOME=" + work, "TMPDIR=" + work}
	cmd.Stdin = strings.NewReader(script)
	var capture scriptOutput
	cmd.Stdout, cmd.Stderr = &capture, &capture
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// The shell can exit while a background job holds one of the pipes.
	cmd.WaitDelay = 250 * time.Millisecond
	if err := Shared.sandbox.Wrap(cmd, policy); err != nil {
		return "", -1, false, err
	}
	err = Shared.runGatedCmd(cmd, "")
	// On normal exit too, discard any remaining background jobs. The script
	// policy refuses setsid and setpgid so children cannot leave this group.
	if cmd.Process != nil {
		if killErr := cmd.Cancel(); killErr != nil && !errors.Is(killErr, syscall.ESRCH) {
			return "", -1, false, fmt.Errorf("runner: stop script group: %w", killErr)
		}
	}
	output, truncated = strings.ToValidUTF8(string(capture.data), "?"), capture.truncated
	if ctx.Err() != nil {
		return output, -1, truncated, ctx.Err()
	}
	if err == nil || errors.Is(err, exec.ErrWaitDelay) {
		return output, 0, truncated, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.Exited() {
		if exit.ExitCode() == 126 && strings.HasPrefix(output, "substrate sandbox: ") {
			return "", -1, false, errors.New(strings.TrimSpace(output))
		}
		return output, exit.ExitCode(), truncated, nil
	}
	return output, -1, truncated, fmt.Errorf("runner: script: %w", err)
}

// A script can create a writable but unreadable directory and fill it. If
// ordinary removal cannot list it, restore owner access to directories under
// the scratch root only, without following symlinks left by the script.
func removeScriptWork(work string) error {
	if err := os.RemoveAll(work); !errors.Is(err, fs.ErrPermission) {
		return err
	}
	root, err := os.OpenRoot(work)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.IsDir() {
			return err
		}
		return root.Chmod(path, 0o700)
	}); err != nil {
		return err
	}
	return os.RemoveAll(work)
}

// Keep draining after reaching the cap so a prolific writer can exit normally.
// os/exec serializes the writes when stdout and stderr share the same writer.
type scriptOutput struct {
	data      []byte
	truncated bool
}

func (s *scriptOutput) Write(p []byte) (int, error) {
	keep := min(len(p), scriptOutputBytes-len(s.data))
	s.data = append(s.data, p[:keep]...)
	s.truncated = s.truncated || keep < len(p)
	return len(p), nil
}
