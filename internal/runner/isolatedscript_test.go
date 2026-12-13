package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/geoah/substrate/internal/sandbox"
)

func TestIsolatedScriptRefusesInvalidInput(t *testing.T) {
	for _, script := range []string{"", "    \n", "echo ok\x00", strings.Repeat("a", scriptInputBytes+1)} {
		if out, code, truncated, err := RunIsolatedScript(t.Context(), script); err == nil || code != -1 || out != "" || truncated {
			t.Fatalf("invalid script returned %q, %d, %t, %v", out, code, truncated, err)
		}
	}
}

func TestIsolatedScriptNoUnconfinedFallback(t *testing.T) {
	if rep := Shared.Sandbox().Report(); rep.FS() && rep.Seccomp && Shared.Sandbox().Mode() != sandbox.ModeOff {
		return
	}
	if out, code, _, err := RunIsolatedScript(t.Context(), "echo unsafe"); err == nil || out != "" || code != -1 {
		t.Fatalf("unconfined run returned %q, %d, %v", out, code, err)
	}
}

func TestIsolatedScript(t *testing.T) {
	requireSandbox(t, Shared)
	t.Run("private scratch and environment", func(t *testing.T) {
		t.Setenv("SCRIPT_TEST_SECRET", "do not copy")
		outside := filepath.Join(t.TempDir(), "private")
		if err := os.WriteFile(outside, []byte("private"), 0o600); err != nil {
			t.Fatal(err)
		}
		script := fmt.Sprintf(`
set -eu
test -z "${SCRIPT_TEST_SECRET-}"
test "$PWD" = "$HOME"
test "$PWD" = "$TMPDIR"
if cat /proc/1/environ >/dev/null 2>&1; then exit 1; fi
if cat %[1]q >/dev/null 2>&1; then exit 2; fi
if (echo changed > %[1]q) 2>/dev/null; then exit 3; fi
if chmod 777 %[1]q 2>/dev/null; then exit 4; fi
echo private > scratch
cat scratch >&2
pwd
exit 7
`, outside)
		out, code, truncated, err := RunIsolatedScript(t.Context(), script)
		if err != nil || code != 7 || truncated || !strings.HasPrefix(out, "private\n/tmp/substrate-script-") {
			t.Fatalf("script returned %q, %d, %t, %v", out, code, truncated, err)
		}
		dir := strings.TrimSpace(strings.TrimPrefix(out, "private\n"))
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("scratch %q survived exit: %v", dir, err)
		}
	})
	t.Run("offline and bounded", func(t *testing.T) {
		const script = `python3 - <<'PY'
import os, resource, socket
# A non-root worker must still be able to clean this up on exit.
os.mkdir("blind", 0o300)
open("blind/file", "w").close()
for kind, ceiling in [
    (resource.RLIMIT_CPU, 25),
    (resource.RLIMIT_AS, 512 << 20),
    (resource.RLIMIT_NPROC, 512),
    (resource.RLIMIT_NOFILE, 256),
    (resource.RLIMIT_FSIZE, 16 << 20),
    (resource.RLIMIT_CORE, 0),
]:
    soft, hard = resource.getrlimit(kind)
    assert 0 <= soft <= hard <= ceiling, (kind, soft, hard)
for blocked in [
    lambda: socket.socket(socket.AF_INET),
    lambda: socket.socket(socket.AF_INET6),
    lambda: socket.socket(socket.AF_UNIX),
    socket.socketpair,
    lambda: os.setpgid(0, 0),
    lambda: os.kill(os.getpid(), 0),
    lambda: resource.prlimit(os.getppid(), resource.RLIMIT_CORE),
]:
    try:
        blocked()
    except OSError:
        continue
    raise AssertionError(blocked)
print("ok")
PY`
		if out, code, _, err := RunIsolatedScript(t.Context(), script); err != nil || code != 0 || out != "ok\n" {
			t.Fatalf("script returned %q, %d, %v", out, code, err)
		}
	})
	t.Run("bounded combined output", func(t *testing.T) {
		out, code, truncated, err := RunIsolatedScript(t.Context(), "printf first; head -c 65536 /dev/zero >&2; exit 9")
		if err != nil || code != 9 || !truncated || len(out) != scriptOutputBytes || !strings.HasPrefix(out, "first") {
			t.Fatalf("script returned %d bytes, %d, %t, %v (prefix %.240q)", len(out), code, truncated, err, out)
		}
	})
	t.Run("cancellation stops the group", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
		defer cancel()
		start := time.Now()
		out, code, _, err := RunIsolatedScript(ctx, "sleep 30 & wait")
		if !errors.Is(err, context.DeadlineExceeded) || code != -1 || time.Since(start) > 5*time.Second {
			t.Fatalf("script returned %q, %d, %v after %s", out, code, err, time.Since(start))
		}
	})
	t.Run("an exited shell cannot leave a job", func(t *testing.T) {
		out, code, _, err := RunIsolatedScript(t.Context(), "sleep 30 >/dev/null 2>&1 & echo $!")
		pid, parseErr := strconv.Atoi(strings.TrimSpace(out))
		if err != nil || code != 0 || parseErr != nil || pid <= 1 {
			t.Fatalf("script returned %q, %d, %v", out, code, err)
		}
		// A container without an init process may still have the zombie.
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
			if errors.Is(err, os.ErrNotExist) || strings.Contains(string(status), "State:\tZ") {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("script left a running job with pid %d", pid)
	})
}
