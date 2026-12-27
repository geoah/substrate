package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/agentguest"
)

type result struct {
	ExitCode  int    `json:"exitCode"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
	// changes are the draft's files that a command left different in its copy.
	changes    []draftChange
	screenshot []byte
}

// killed reports whether SIGKILL ended the command, as its limits of time and
// memory do. A shell and timeout(1) answer 128+9 then, and a guest that ran the
// command as its own child answers -1.
func (r result) killed() bool { return r.ExitCode == 128+9 || r.ExitCode == -1 }

// Drain even after the cap so a writer cannot block the guest on a full
// pipe. os/exec serializes stdout and stderr when given the same writer.
type capture struct {
	bytes     []byte
	truncated bool
	limit     int
	skip      int
}

func (c *capture) Write(p []byte) (int, error) {
	size := len(p)
	skip := min(c.skip, size)
	c.skip -= skip
	p = p[skip:]
	limit := c.limit
	if limit == 0 {
		limit = maxOutput
	}
	n := min(len(p), limit-len(c.bytes))
	c.bytes = append(c.bytes, p[:n]...)
	c.truncated = c.truncated || n < len(p)
	return size, nil
}

const defaultPIDs = 64

func containerArgs(image, name string, pids int) []string {
	// Only the worker chooses the image, name and options. The program
	// arrives on stdin, never in argv or a host filesystem mount.
	return []string{
		"run", "--rm", "--pull=never", "--name", name, "--interactive",
		"--network=none", "--read-only", "--no-healthcheck", "--cap-drop=ALL", "--security-opt=no-new-privileges",
		"--user=65532:65532", "--pids-limit=" + strconv.Itoa(pids), "--cpus=1", "--memory=512m", "--memory-swap=512m",
		"--ulimit=nofile=256:256", "--ulimit=cpu=25:25", "--log-driver=none",
		"--tmpfs=/workspace:rw,exec,nosuid,nodev,size=128m,mode=1777", "--workdir=/workspace",
		"--env=HOME=/workspace", "--env=TMPDIR=/workspace",
		// Docker can inject proxy credentials from its client configuration.
		"--env=HTTP_PROXY=", "--env=HTTPS_PROXY=", "--env=ALL_PROXY=", "--env=NO_PROXY=", "--env=FTP_PROXY=",
		"--env=http_proxy=", "--env=https_proxy=", "--env=all_proxy=", "--env=no_proxy=", "--env=ftp_proxy=",
		// The guest timer also bounds work after a worker crash.
		"--entrypoint=/usr/bin/timeout", image, "-s", "KILL", "25", "/bin/sh",
	}
}

func execute(ctx context.Context, image, script string) (result, error) {
	return runGuest(ctx, image, defaultPIDs, maxOutput, strings.NewReader(script), nil, "-s")
}

// The source goes into a private tmpfs. Only the command configured on the
// worker runs here, with no Git data or host paths. An optional build artifact
// travels on stdout, separate from diagnostic output. Both are untrusted.
func runSnapshot(ctx context.Context, image string, files agentgithub.Files, command, artifactPath string) (result, []byte, error) {
	if err := agentgithub.Validate(files); err != nil {
		return result{}, nil, err
	}
	var input bytes.Buffer
	t := tar.NewWriter(&input)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f := files[name]
		mode := int64(0o600)
		if f.Executable {
			mode = 0o700
		}
		if err := t.WriteHeader(&tar.Header{Name: name, Size: int64(len(f.Data)), Mode: mode, Typeflag: tar.TypeReg}); err != nil {
			return result{}, nil, err
		}
		if _, err := t.Write(f.Data); err != nil {
			return result{}, nil, err
		}
	}
	if err := t.Close(); err != nil {
		return result{}, nil, err
	}
	artifact := capture{limit: 8 << 20}
	const bootstrap = `set -eu
tar -xf -
/bin/sh -c "$1" </dev/null >&2
if test -n "$2"; then
  test -f "./$2" && test ! -L "./$2" || exit 1
  cat "./$2"
fi`
	out, err := runGuest(ctx, image, defaultPIDs, agentguest.MaxOutput, &input, &artifact, "-c", bootstrap, "workspace", command, artifactPath)
	if err != nil || out.ExitCode != 0 || artifactPath == "" {
		return out, nil, err
	}
	if artifact.truncated {
		return out, nil, errors.New("build artifact exceeds 8 MiB")
	}
	return out, artifact.bytes, nil
}

func runGuest(ctx context.Context, image string, pids, outLimit int, stdin io.Reader, artifact *capture, shellArgs ...string) (result, error) {
	if !imageID.MatchString(image) {
		return result{}, errors.New("sandbox requires a local image ID")
	}
	ctx, cancel := context.WithTimeout(ctx, runWindow)
	defer cancel()
	name := "substrate-" + strings.ToLower(rand.Text())
	cidDir, err := os.MkdirTemp("", "substrate-cid-*")
	if err != nil {
		return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
	}
	defer func() { _ = os.RemoveAll(cidDir) }()
	cidFile := filepath.Join(cidDir, "cid")
	args := containerArgs(image, name, pids)
	dockerArgs := make([]string, 0, len(args)+len(shellArgs)+1)
	dockerArgs = append(dockerArgs, args[0], "--cidfile="+cidFile)
	dockerArgs = append(dockerArgs, args[1:]...)
	dockerArgs = append(dockerArgs, shellArgs...)
	// Fixed executable, pinned image, and operator command; model data is stdin only.
	cmd := exec.CommandContext(ctx, "docker", dockerArgs...)
	cmd.Env = dockerEnv()
	cmd.Stdin = stdin
	output := capture{limit: outLimit}
	cmd.Stdout, cmd.Stderr = &output, &output
	if artifact != nil {
		cmd.Stdout = artifact
	}
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	if ctx.Err() != nil {
		// Killing the client alone leaves the daemon running the guest.
		cleanup, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		remove := exec.CommandContext(cleanup, "docker", "rm", "--force", "--volumes", name)
		remove.Env = dockerEnv()
		_ = remove.Run()
		return result{}, ctx.Err()
	}
	var exit *exec.ExitError
	if err != nil {
		if !errors.As(err, &exit) || exit.ExitCode() < 0 {
			return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
		}
		if exit.ExitCode() == 125 {
			cid, cidErr := os.ReadFile(cidFile)
			if cidErr != nil || isDockerDaemonFailure(cid, output.bytes) {
				return result{}, errors.New("sandbox unavailable, check the worker runtime and local image")
			}
		}
	}
	return result{
		ExitCode: cmd.ProcessState.ExitCode(), Output: strings.ToValidUTF8(string(output.bytes), "?"), Truncated: output.truncated,
	}, nil
}

// isDockerDaemonFailure distinguishes a Docker CLI/daemon failure on exit 125
// from a guest script intentionally exiting 125.
func isDockerDaemonFailure(cid, output []byte) bool {
	return len(bytes.TrimSpace(cid)) == 0 || bytes.HasPrefix(bytes.TrimSpace(output), []byte("docker:"))
}

// Neither the Docker client nor any of its helpers needs the MCP token.
func dockerEnv() []string {
	var env []string
	for _, pair := range os.Environ() {
		if !strings.HasPrefix(pair, "SUBSTRATE_SANDBOX_WORKER_TOKEN=") {
			env = append(env, pair)
		}
	}
	return env
}
